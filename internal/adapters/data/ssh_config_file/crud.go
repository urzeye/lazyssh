// Copyright 2025.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package ssh_config_file

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kevinburke/ssh_config"
	"github.com/urzeye/lazyssh/internal/core/domain"
)

const (
	MaxBackups     = 10
	TempSuffix     = ".tmp"
	BackupSuffix   = "lazyssh.backup"
	SSHConfigPerms = 0o600
)

func insertHost(hosts []*ssh_config.Host, host *ssh_config.Host, alias string) []*ssh_config.Host {
	for i, existing := range hosts {
		if existing.Implicit || !hostMatchesAlias(existing, alias) {
			continue
		}
		// OpenSSH takes the first value, so specific hosts must precede defaults.
		host.Nodes = append(host.Nodes, &ssh_config.Empty{})
		return slices.Insert(hosts, i, host)
	}
	return append(hosts, host)
}

// findHostByAlias finds a host by its alias in the SSH config.
func (r *Repository) findHostByAlias(cfg *ssh_config.Config, alias string) *ssh_config.Host {
	for _, host := range cfg.Hosts {
		if r.hostContainsPattern(host, alias) {
			return host
		}
	}
	return nil
}

// hostContainsPattern checks if a host contains a specific pattern.
func (r *Repository) hostContainsPattern(host *ssh_config.Host, target string) bool {
	target = normalizeHostAlias(target)
	for _, pattern := range host.Patterns {
		if normalizeHostAlias(pattern.String()) == target {
			return true
		}
	}
	return false
}

// createHostFromServer creates a new ssh_config.Host from a domain.Server.
func (r *Repository) createHostFromServer(server domain.Server) *ssh_config.Host {
	host := &ssh_config.Host{
		Patterns: []*ssh_config.Pattern{
			{Str: server.Alias},
		},
		Nodes:              make([]ssh_config.Node, 0),
		EOLComment:         "Added by lazyssh",
		SpaceBeforeComment: strings.Repeat(" ", 4),
	}

	r.updateHostNodes(host, server)

	return host
}

// addKVNodeIfNotEmpty adds a key-value node to the host if the value is not empty.
func (r *Repository) addKVNodeIfNotEmpty(host *ssh_config.Host, key, value string) {
	if value == "" {
		return
	}

	kvNode := &ssh_config.KV{
		Key:          key,
		Value:        value,
		LeadingSpace: 4,
	}
	r.insertKVNodeAfterLastKV(host, kvNode)
}

// matchBoundaryIndex returns the index of the first Match directive in nodes,
// or len(nodes) if none exists. The ssh_config parser attaches Match blocks to
// the preceding Host's Nodes slice; host edits must not cross that boundary.
func matchBoundaryIndex(nodes []ssh_config.Node) int {
	for i, node := range nodes {
		if kv, ok := node.(*ssh_config.KV); ok && strings.EqualFold(kv.Key, "match") {
			return i
		}
	}
	return len(nodes)
}

// insertKVNodeAfterLastKV inserts a KV node immediately after the last existing KV node in the host.
// This preserves any trailing non-KV nodes (blank lines, comments) that may exist after the host's
// configuration block, preventing formatting shifts when adding new fields to a host entry.
func (r *Repository) insertKVNodeAfterLastKV(host *ssh_config.Host, kvNode *ssh_config.KV) {
	boundary := matchBoundaryIndex(host.Nodes)

	// STEP 1: Find the last KV node before any Match boundary (search backwards),
	// skipping Include directives so host-local options stay ahead of included defaults.
	lastKVIndex := -1
	for i := boundary - 1; i >= 0; i-- {
		if kv, ok := host.Nodes[i].(*ssh_config.KV); ok && !strings.EqualFold(kv.Key, "include") {
			lastKVIndex = i
			break
		}
	}

	// STEP 2: Handle case where no KV nodes exist before the Match boundary
	if lastKVIndex == -1 {
		if len(host.Nodes) == 0 {
			// Case A: Empty host - just append
			host.Nodes = append(host.Nodes, kvNode)
		} else {
			// Case B: Only comments/blanks or Match nodes exist - prepend before them
			host.Nodes = append([]ssh_config.Node{kvNode}, host.Nodes...)
		}
		return
	}

	// STEP 3: We found KV nodes - insert after the last one
	insertAt := lastKVIndex + 1

	if insertAt == len(host.Nodes) {
		// Case C: Last KV is at the end - just append
		host.Nodes = append(host.Nodes, kvNode)
		return
	}

	// Case D: Last KV has trailing nodes (blanks/comments/Match) - insert between them
	host.Nodes = append(host.Nodes[:insertAt], append([]ssh_config.Node{kvNode}, host.Nodes[insertAt:]...)...)
}

// removeNodesByKey removes all nodes with the specified key before any Match boundary.
func removeNodesByKey(nodes []ssh_config.Node, key string) []ssh_config.Node {
	boundary := matchBoundaryIndex(nodes)
	filtered := make([]ssh_config.Node, 0, len(nodes))
	for _, node := range nodes[:boundary] {
		if kv, ok := node.(*ssh_config.KV); ok {
			if strings.EqualFold(kv.Key, key) {
				continue // skip nodes with matching key
			}
		}
		filtered = append(filtered, node)
	}
	return append(filtered, nodes[boundary:]...)
}

// updateHostNodes updates the nodes of an existing host with new server details.
func (r *Repository) updateHostNodes(host *ssh_config.Host, newServer domain.Server) {
	for _, spec := range sshSingleOptions {
		r.setHostOptionGroup(host, spec, spec.read(&newServer))
	}

	// Replace multi-value entries entirely to reflect the new state
	host.Nodes = removeNodesByKey(host.Nodes, "IdentityFile")
	for _, identityFile := range newServer.IdentityFiles {
		r.addKVNodeIfNotEmpty(host, "IdentityFile", normalizeIdentityFilePath(identityFile))
	}

	host.Nodes = removeNodesByKey(host.Nodes, "LocalForward")
	for _, forward := range newServer.LocalForward {
		configFormat := r.convertCLIForwardToConfigFormat(forward)
		r.addKVNodeIfNotEmpty(host, "LocalForward", configFormat)
	}

	host.Nodes = removeNodesByKey(host.Nodes, "RemoteForward")
	for _, forward := range newServer.RemoteForward {
		configFormat := r.convertCLIForwardToConfigFormat(forward)
		r.addKVNodeIfNotEmpty(host, "RemoteForward", configFormat)
	}

	host.Nodes = removeNodesByKey(host.Nodes, "DynamicForward")
	for _, forward := range newServer.DynamicForward {
		r.addKVNodeIfNotEmpty(host, "DynamicForward", forward)
	}

	host.Nodes = removeNodesByKey(host.Nodes, "SendEnv")
	for _, env := range newServer.SendEnv {
		r.addKVNodeIfNotEmpty(host, "SendEnv", env)
	}

	host.Nodes = removeNodesByKey(host.Nodes, "SetEnv")
	for _, env := range newServer.SetEnv {
		r.addKVNodeIfNotEmpty(host, "SetEnv", env)
	}
}

func (r *Repository) setHostOptionGroup(host *ssh_config.Host, spec sshOptionSpec, value string) {
	boundary := matchBoundaryIndex(host.Nodes)
	hostNodes := host.Nodes[:boundary]

	hasMatch := false
	for _, node := range hostNodes {
		if kvNode, ok := node.(*ssh_config.KV); ok && spec.matches(kvNode.Key) {
			hasMatch = true
			break
		}
	}

	if !hasMatch {
		if value != "" {
			r.addKVNodeIfNotEmpty(host, spec.canonical, value)
		}
		return
	}

	// Update the first matching directive (canonical or deprecated alias) in place
	// when value is non-empty, and remove any redundant duplicates (or all matches
	// when value is empty), without crossing into any trailing Match section.
	kept := false
	filtered := make([]ssh_config.Node, 0, len(host.Nodes))
	for _, node := range hostNodes {
		if kvNode, ok := node.(*ssh_config.KV); ok && spec.matches(kvNode.Key) {
			if value != "" && !kept {
				kvNode.Value = value
				filtered = append(filtered, kvNode)
				kept = true
			}
			continue
		}
		filtered = append(filtered, node)
	}
	host.Nodes = append(filtered, host.Nodes[boundary:]...)
}

// convertCLIForwardToConfigFormat converts CLI format forwarding spec to SSH config format.
// CLI format: [bind_address:]port:host:hostport
// Config format: [bind_address:]port host:hostport
func (r *Repository) convertCLIForwardToConfigFormat(forward string) string {
	// Handle IPv6 addresses in brackets like [2001:db8::1]
	// These should be treated as a single unit

	// Find the last `:digits` that represents the final port
	lastPortStart := -1
	for i := len(forward) - 1; i >= 0; i-- {
		if forward[i] == ':' {
			// Check if everything after this colon is digits
			if i+1 < len(forward) {
				allDigits := true
				hasDigits := false
				for j := i + 1; j < len(forward); j++ {
					if forward[j] >= '0' && forward[j] <= '9' {
						hasDigits = true
					} else {
						allDigits = false
						break
					}
				}
				if allDigits && hasDigits {
					lastPortStart = i
					break
				}
			}
		}
	}

	if lastPortStart == -1 {
		// No port at the end, return as-is
		return forward
	}

	// Now find the split point between local and remote parts
	// We need to handle bracket-enclosed addresses specially
	inBrackets := 0
	for i := lastPortStart - 1; i >= 0; i-- {
		switch forward[i] {
		case ']':
			inBrackets++
		case '[':
			inBrackets--
		case ':':
			if inBrackets != 0 {
				continue
			}
			// This colon is not inside brackets
			// Check if this looks like it could be the split point
			// The split point would be after a port number (digits after a colon)

			// Look ahead to see what comes after this colon
			nextChar := byte(' ')
			if i+1 < len(forward) {
				nextChar = forward[i+1]
			}

			// If the next character could be start of a host (letter, digit, bracket)
			// then this is our split point
			if nextChar != ':' {
				localPart := forward[:i]
				remotePart := forward[i+1:]
				return localPart + " " + remotePart
			}
		}
	}

	// If no split point found, return as-is
	return forward
}

// removeHostByAlias removes a host by its alias from the list of hosts while
// preserving any trailing Match section attached to that host by the parser.
func (r *Repository) removeHostByAlias(hosts []*ssh_config.Host, alias string) ([]*ssh_config.Host, bool) {
	for i, host := range hosts {
		if r.hostContainsPattern(host, alias) {
			boundary := matchBoundaryIndex(host.Nodes)
			if boundary < len(host.Nodes) {
				if i > 0 {
					hosts[i-1].Nodes = append(hosts[i-1].Nodes, host.Nodes[boundary:]...)
				} else {
					hosts[0] = &ssh_config.Host{
						Implicit: true,
						Nodes:    host.Nodes[boundary:],
					}
					return hosts, true
				}
			}
			return append(hosts[:i], hosts[i+1:]...), true
		}
	}
	return hosts, false
}

func normalizeIdentityFilePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return path
	}

	if path == "~" || strings.HasPrefix(path, "~/") {
		return filepath.ToSlash(path)
	}

	if !filepath.IsAbs(path) {
		return filepath.ToSlash(path)
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.ToSlash(path)
	}

	relativePath, err := filepath.Rel(home, path)
	if err != nil || relativePath == "." || relativePath == "" {
		return filepath.ToSlash(path)
	}

	prefix := ".." + string(filepath.Separator)
	if relativePath == ".." || strings.HasPrefix(relativePath, prefix) {
		return filepath.ToSlash(path)
	}

	return "~/" + filepath.ToSlash(relativePath)
}
