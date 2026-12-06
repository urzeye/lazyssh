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

// findHostsByAlias returns all non-implicit Host blocks that explicitly list alias.
func (r *Repository) findHostsByAlias(cfg *ssh_config.Config, alias string) []*ssh_config.Host {
	matches := make([]*ssh_config.Host, 0, 1)
	for _, host := range cfg.Hosts {
		if host.Implicit {
			continue
		}
		if r.hostContainsPattern(host, alias) {
			matches = append(matches, host)
		}
	}
	return matches
}

func (r *Repository) countExactHosts(cfg *ssh_config.Config, alias string) int {
	return len(r.findHostsByAlias(cfg, alias))
}

// hostSharesSplitAlias reports whether any concrete alias in host is also
// declared in another Host block within cfg.
func (r *Repository) hostSharesSplitAlias(cfg *ssh_config.Config, host *ssh_config.Host) bool {
	for _, pattern := range host.Patterns {
		alias := normalizeHostAlias(pattern.String())
		if alias == "" || strings.ContainsAny(alias, "!*?[]") {
			continue
		}
		if r.countExactHosts(cfg, alias) > 1 {
			return true
		}
	}
	return false
}

// findHostByAlias finds a host by its alias in the SSH config.
func (r *Repository) findHostByAlias(cfg *ssh_config.Config, alias string) *ssh_config.Host {
	hosts := r.findHostsByAlias(cfg, alias)
	if len(hosts) == 0 {
		return nil
	}
	return hosts[0]
}

// repositionHostIfShadowed moves a renamed host before the first earlier
// non-implicit Host block that matches alias (e.g. a wildcard block like
// `Host web-*`), leaving any trailing Match section in place.
func repositionHostIfShadowed(hosts []*ssh_config.Host, host *ssh_config.Host, alias string) []*ssh_config.Host {
	hostIdx := slices.Index(hosts, host)
	if hostIdx <= 0 {
		return hosts
	}

	targetIdx := -1
	for i := 0; i < hostIdx; i++ {
		if hosts[i].Implicit {
			continue
		}
		if hostMatchesAlias(hosts[i], alias) {
			targetIdx = i
			break
		}
	}
	if targetIdx == -1 {
		return hosts
	}

	boundary := matchBoundaryIndex(host.Nodes)
	if boundary < len(host.Nodes) {
		hosts[hostIdx-1].Nodes = append(hosts[hostIdx-1].Nodes, host.Nodes[boundary:]...)
		host.Nodes = host.Nodes[:boundary]
	}

	hosts = slices.Delete(hosts, hostIdx, hostIdx+1)
	if len(host.Nodes) == 0 {
		host.Nodes = append(host.Nodes, &ssh_config.Empty{})
	} else if _, isEmpty := host.Nodes[len(host.Nodes)-1].(*ssh_config.Empty); !isEmpty {
		host.Nodes = append(host.Nodes, &ssh_config.Empty{})
	}
	return slices.Insert(hosts, targetIdx, host)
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
		value := spec.read(&newServer)
		if spec.quotedToken && value != "" {
			value = quoteSSHConfigValue(value)
		}
		r.setHostOptionGroup(host, spec, value)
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
	if formatted := formatSSHConfigSetEnv(newServer.SetEnv); formatted != "" {
		r.addKVNodeIfNotEmpty(host, "SetEnv", formatted)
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
// Supports TCP<->TCP, TCP<->Unix socket, Unix socket<->TCP, Unix socket<->Unix socket,
// quoted paths with spaces, and single-argument RemoteForward SOCKS ([bind:]port).
func (r *Repository) convertCLIForwardToConfigFormat(forward string) string {
	trimmed := strings.TrimSpace(forward)
	if trimmed == "" {
		return ""
	}

	fields := splitFieldsRespectQuotes(trimmed)
	if len(fields) == 2 {
		hasQuote := strings.ContainsAny(trimmed, `"'`)
		if hasQuote || (isConfigForwardSource(fields[0]) && isConfigForwardTarget(fields[1])) {
			return quoteForwardConfigToken(fields[0]) + " " + quoteForwardConfigToken(fields[1])
		}
	}

	parts := splitColonOutsideBrackets(trimmed)
	switch len(parts) {
	case 4:
		// bind:port:host:hostport (including leading empty bind ":8080:localhost:80")
		return quoteSSHConfigValue(parts[0]+":"+parts[1]) + " " + quoteSSHConfigValue(parts[2]+":"+parts[3])
	case 3:
		if isAllDigits(parts[2]) {
			// port:host:hostport or /local.sock:host:hostport
			return quoteForwardConfigToken(parts[0]) + " " + quoteSSHConfigValue(parts[1]+":"+parts[2])
		}
		// bind:port:/remote.sock
		return quoteSSHConfigValue(parts[0]+":"+parts[1]) + " " + quoteForwardConfigToken(parts[2])
	case 2:
		// Unix domain socket pair or port:/remote.sock (OpenSSH identifies sockets by '/').
		if strings.Contains(parts[0], "/") || strings.Contains(parts[1], "/") {
			return quoteForwardConfigToken(parts[0]) + " " + quoteForwardConfigToken(parts[1])
		}
		// Single-argument RemoteForward SOCKS (e.g. 127.0.0.1:1080, [::1]:1080, *:1080) or partial input.
		return trimmed
	default:
		return trimmed
	}
}

func splitColonOutsideBrackets(s string) []string {
	parts := make([]string, 0, 4)
	bracketDepth := 0
	inSingleQuotes := false
	inDoubleQuotes := false
	start := 0

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inDoubleQuotes {
				inSingleQuotes = !inSingleQuotes
			}
		case '"':
			if !inSingleQuotes {
				inDoubleQuotes = !inDoubleQuotes
			}
		case '[':
			if !inSingleQuotes && !inDoubleQuotes {
				bracketDepth++
			}
		case ']':
			if !inSingleQuotes && !inDoubleQuotes && bracketDepth > 0 {
				bracketDepth--
			}
		case ':':
			if bracketDepth == 0 && !inSingleQuotes && !inDoubleQuotes {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func quoteForwardConfigToken(value string) string {
	unquoted := bracketSocketEndpointIfNeeded(unquoteSSHConfigValue(strings.TrimSpace(value)))
	return quoteSSHConfigValue(unquoted)
}

func quoteSSHConfigValue(value string) string {
	value = unquoteSSHConfigValue(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	if strings.ContainsAny(value, " \t\"") {
		escaped := strings.ReplaceAll(value, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return value
}

func formatSSHConfigSetEnv(items []string) string {
	if len(items) == 0 {
		return ""
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if strings.ContainsAny(item, " \t\"'\\") {
			escaped := strings.ReplaceAll(item, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			out = append(out, `"`+escaped+`"`)
		} else {
			out = append(out, item)
		}
	}
	return strings.Join(out, " ")
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isConfigForwardSource(s string) bool {
	if strings.Contains(s, "/") {
		return !strings.Contains(s, ":") || (strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"))
	}
	parts := splitColonOutsideBrackets(s)
	return (len(parts) == 1 || len(parts) == 2) && isAllDigits(parts[len(parts)-1])
}

func isConfigForwardTarget(s string) bool {
	if strings.Contains(s, "/") {
		return !strings.Contains(s, ":") || (strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"))
	}
	parts := splitColonOutsideBrackets(s)
	return len(parts) == 2 && parts[0] != "" && isAllDigits(parts[1])
}

// removeHostByAlias removes a host by its alias from the list of hosts while
// preserving any trailing Match section attached to that host by the parser.
func (r *Repository) removeHostByAlias(hosts []*ssh_config.Host, alias string) ([]*ssh_config.Host, bool) {
	for i, host := range hosts {
		if host.Implicit {
			continue
		}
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
	path = unquote(strings.TrimSpace(path))
	if path == "" {
		return ""
	}

	normalized := filepath.ToSlash(path)
	if path != "~" && !strings.HasPrefix(path, "~/") && filepath.IsAbs(path) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if relativePath, err := filepath.Rel(home, path); err == nil && relativePath != "." && relativePath != "" {
				prefix := ".." + string(filepath.Separator)
				if relativePath != ".." && !strings.HasPrefix(relativePath, prefix) {
					normalized = "~/" + filepath.ToSlash(relativePath)
				}
			}
		}
	}

	return quoteSSHConfigValue(normalized)
}
