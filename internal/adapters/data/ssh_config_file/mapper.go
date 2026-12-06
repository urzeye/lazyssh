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
	"strconv"
	"strings"
	"time"

	"github.com/kevinburke/ssh_config"
	"github.com/urzeye/lazyssh/internal/core/domain"
)

type sshOptionSpec struct {
	canonical   string
	aliases     []string
	quotedToken bool
	field       func(*domain.Server) *string
	get         func(*domain.Server) string
	set         func(*domain.Server, string)
}

func (s sshOptionSpec) read(srv *domain.Server) string {
	if s.get != nil {
		return s.get(srv)
	}
	return *s.field(srv)
}

func (s sshOptionSpec) write(srv *domain.Server, value string) {
	if s.set != nil {
		s.set(srv, value)
		return
	}
	*s.field(srv) = value
}

func (s sshOptionSpec) matches(key string) bool {
	if strings.EqualFold(key, s.canonical) {
		return true
	}
	for _, alias := range s.aliases {
		if strings.EqualFold(key, alias) {
			return true
		}
	}
	return false
}

// sshSingleOptions is the single ordered source of truth for all 59 single-value
// SSH directives supported by lazyssh, driving both reads (applyNodes) and writes
// (updateHostNodes). Order matters for new-host serialization (e.g. ProxyJump
// precedes ProxyCommand to keep OpenSSH first-match proxy precedence deterministic).
var sshSingleOptions = []sshOptionSpec{
	{canonical: "HostName", field: func(s *domain.Server) *string { return &s.Host }},
	{canonical: "User", field: func(s *domain.Server) *string { return &s.User }},
	{
		canonical: "Port",
		get: func(s *domain.Server) string {
			if s.Port == 0 {
				return ""
			}
			return strconv.Itoa(s.Port)
		},
		set: func(s *domain.Server, value string) {
			if port, err := strconv.Atoi(value); err == nil {
				s.Port = port
			}
		},
	},
	{canonical: "ProxyJump", field: func(s *domain.Server) *string { return &s.ProxyJump }},
	{canonical: "ProxyCommand", field: func(s *domain.Server) *string { return &s.ProxyCommand }},
	{canonical: "RemoteCommand", field: func(s *domain.Server) *string { return &s.RemoteCommand }},
	{canonical: "RequestTTY", field: func(s *domain.Server) *string { return &s.RequestTTY }},
	{canonical: "SessionType", field: func(s *domain.Server) *string { return &s.SessionType }},
	{canonical: "ConnectTimeout", field: func(s *domain.Server) *string { return &s.ConnectTimeout }},
	{canonical: "ConnectionAttempts", field: func(s *domain.Server) *string { return &s.ConnectionAttempts }},
	{canonical: "BindAddress", field: func(s *domain.Server) *string { return &s.BindAddress }},
	{canonical: "BindInterface", field: func(s *domain.Server) *string { return &s.BindInterface }},
	{canonical: "AddressFamily", field: func(s *domain.Server) *string { return &s.AddressFamily }},
	{canonical: "ExitOnForwardFailure", field: func(s *domain.Server) *string { return &s.ExitOnForwardFailure }},
	{canonical: "IPQoS", field: func(s *domain.Server) *string { return &s.IPQoS }},
	{canonical: "CanonicalizeHostname", field: func(s *domain.Server) *string { return &s.CanonicalizeHostname }},
	{canonical: "CanonicalDomains", field: func(s *domain.Server) *string { return &s.CanonicalDomains }},
	{canonical: "CanonicalizeFallbackLocal", field: func(s *domain.Server) *string { return &s.CanonicalizeFallbackLocal }},
	{canonical: "CanonicalizeMaxDots", field: func(s *domain.Server) *string { return &s.CanonicalizeMaxDots }},
	{canonical: "CanonicalizePermittedCNAMEs", field: func(s *domain.Server) *string { return &s.CanonicalizePermittedCNAMEs }},
	{canonical: "ClearAllForwardings", field: func(s *domain.Server) *string { return &s.ClearAllForwardings }},
	{canonical: "GatewayPorts", field: func(s *domain.Server) *string { return &s.GatewayPorts }},
	{canonical: "PubkeyAuthentication", field: func(s *domain.Server) *string { return &s.PubkeyAuthentication }},
	{canonical: "PasswordAuthentication", field: func(s *domain.Server) *string { return &s.PasswordAuthentication }},
	{canonical: "PreferredAuthentications", field: func(s *domain.Server) *string { return &s.PreferredAuthentications }},
	{
		canonical: "PubkeyAcceptedAlgorithms",
		aliases:   []string{"PubkeyAcceptedKeyTypes"}, // Deprecated alias (since OpenSSH 8.5)
		field:     func(s *domain.Server) *string { return &s.PubkeyAcceptedAlgorithms },
	},
	{
		canonical: "HostbasedAcceptedAlgorithms",
		aliases:   []string{"HostbasedKeyTypes", "HostbasedAcceptedKeyTypes"}, // Deprecated aliases (since OpenSSH 8.5)
		field:     func(s *domain.Server) *string { return &s.HostbasedAcceptedAlgorithms },
	},
	{canonical: "IdentitiesOnly", field: func(s *domain.Server) *string { return &s.IdentitiesOnly }},
	{canonical: "AddKeysToAgent", field: func(s *domain.Server) *string { return &s.AddKeysToAgent }},
	{canonical: "IdentityAgent", quotedToken: true, field: func(s *domain.Server) *string { return &s.IdentityAgent }},
	{
		canonical: "KbdInteractiveAuthentication",
		aliases:   []string{"ChallengeResponseAuthentication"}, // Deprecated alias
		field:     func(s *domain.Server) *string { return &s.KbdInteractiveAuthentication },
	},
	{canonical: "NumberOfPasswordPrompts", field: func(s *domain.Server) *string { return &s.NumberOfPasswordPrompts }},
	{canonical: "ForwardAgent", quotedToken: true, field: func(s *domain.Server) *string { return &s.ForwardAgent }},
	{canonical: "ForwardX11", field: func(s *domain.Server) *string { return &s.ForwardX11 }},
	{canonical: "ForwardX11Trusted", field: func(s *domain.Server) *string { return &s.ForwardX11Trusted }},
	{canonical: "ControlMaster", field: func(s *domain.Server) *string { return &s.ControlMaster }},
	{canonical: "ControlPath", quotedToken: true, field: func(s *domain.Server) *string { return &s.ControlPath }},
	{canonical: "ControlPersist", field: func(s *domain.Server) *string { return &s.ControlPersist }},
	{canonical: "ServerAliveInterval", field: func(s *domain.Server) *string { return &s.ServerAliveInterval }},
	{canonical: "ServerAliveCountMax", field: func(s *domain.Server) *string { return &s.ServerAliveCountMax }},
	{canonical: "Compression", field: func(s *domain.Server) *string { return &s.Compression }},
	{canonical: "TCPKeepAlive", field: func(s *domain.Server) *string { return &s.TCPKeepAlive }},
	{canonical: "BatchMode", field: func(s *domain.Server) *string { return &s.BatchMode }},
	{canonical: "StrictHostKeyChecking", field: func(s *domain.Server) *string { return &s.StrictHostKeyChecking }},
	{canonical: "CheckHostIP", field: func(s *domain.Server) *string { return &s.CheckHostIP }},
	{canonical: "FingerprintHash", field: func(s *domain.Server) *string { return &s.FingerprintHash }},
	{canonical: "UserKnownHostsFile", field: func(s *domain.Server) *string { return &s.UserKnownHostsFile }},
	{canonical: "HostKeyAlgorithms", field: func(s *domain.Server) *string { return &s.HostKeyAlgorithms }},
	{canonical: "MACs", field: func(s *domain.Server) *string { return &s.MACs }},
	{canonical: "Ciphers", field: func(s *domain.Server) *string { return &s.Ciphers }},
	{canonical: "KexAlgorithms", field: func(s *domain.Server) *string { return &s.KexAlgorithms }},
	{canonical: "VerifyHostKeyDNS", field: func(s *domain.Server) *string { return &s.VerifyHostKeyDNS }},
	{canonical: "UpdateHostKeys", field: func(s *domain.Server) *string { return &s.UpdateHostKeys }},
	{canonical: "HashKnownHosts", field: func(s *domain.Server) *string { return &s.HashKnownHosts }},
	{canonical: "VisualHostKey", field: func(s *domain.Server) *string { return &s.VisualHostKey }},
	{canonical: "LocalCommand", field: func(s *domain.Server) *string { return &s.LocalCommand }},
	{canonical: "PermitLocalCommand", field: func(s *domain.Server) *string { return &s.PermitLocalCommand }},
	{canonical: "EscapeChar", field: func(s *domain.Server) *string { return &s.EscapeChar }},
	{canonical: "LogLevel", field: func(s *domain.Server) *string { return &s.LogLevel }},
}

func discoverHostAliases(entry discoveredHost) []string {
	aliases := make([]string, 0, len(entry.host.Patterns))
	seenInHost := make(map[string]struct{}, len(entry.host.Patterns))
	for _, pattern := range entry.host.Patterns {
		alias := normalizeHostAlias(pattern.String())
		// Skip if alias contains wildcards or negation (not a concrete Host)
		if alias == "" || strings.ContainsAny(alias, "!*?[]") {
			continue
		}
		// Only discover aliases that satisfy all enclosing conditional Include guards.
		if !guardsMatchAlias(entry.guards, alias) {
			continue
		}
		if _, dup := seenInHost[alias]; dup {
			continue
		}
		seenInHost[alias] = struct{}{}
		aliases = append(aliases, alias)
	}
	return aliases
}

func (r *Repository) toDomainServerFromAliases(
	entry discoveredHost,
	aliases []string,
	effective []effectiveBlock,
	readonly bool,
	readonlyReason string,
) (domain.Server, bool) {
	if len(aliases) == 0 {
		return domain.Server{}, false
	}

	server := domain.Server{
		Alias:          aliases[0],
		Aliases:        aliases,
		Port:           22,
		IdentityFiles:  []string{},
		SourceFile:     entry.sourceFile,
		Readonly:       readonly,
		ReadonlyReason: readonlyReason,
	}

	r.applyEffectiveBlocks(&server, effective)
	return server, true
}

func (r *Repository) applyHostsNodes(server *domain.Server, hosts []*ssh_config.Host) {
	nodes := make([]*ssh_config.KV, 0, 16)
	for _, host := range hosts {
		for _, node := range host.Nodes {
			kvNode, ok := node.(*ssh_config.KV)
			if !ok {
				continue
			}
			if strings.EqualFold(kvNode.Key, "match") {
				break
			}
			if strings.EqualFold(kvNode.Key, "include") {
				continue
			}
			nodes = append(nodes, kvNode)
		}
	}
	r.applyNodes(server, nodes)
}

func (r *Repository) applyEffectiveBlocks(server *domain.Server, blocks []effectiveBlock) {
	matchingNodes := make([]*ssh_config.KV, 0, 16)
	for _, block := range blocks {
		if !effectiveBlockMatches(block, server.Alias) {
			continue
		}
		matchingNodes = append(matchingNodes, block.nodes...)
	}

	r.applyNodes(server, matchingNodes)
	resolveEffectiveProxyPrecedence(server, matchingNodes)
}

// resolveEffectiveProxyPrecedence applies OpenSSH first-match proxy precedence
// to the effective server view: a non-"none" ProxyJump suppresses subsequent
// ProxyCommand directives, and any ProxyCommand suppresses subsequent ProxyJump
// directives. An explicit "ProxyJump none" followed by ProxyCommand keeps both.
func resolveEffectiveProxyPrecedence(server *domain.Server, nodes []*ssh_config.KV) {
	if server.ProxyJump == "" || server.ProxyCommand == "" {
		return
	}

	firstJumpIdx, firstCmdIdx := -1, -1
	for i, node := range nodes {
		if node.Value == "" {
			continue
		}
		if firstJumpIdx == -1 && strings.EqualFold(node.Key, "ProxyJump") {
			firstJumpIdx = i
		}
		if firstCmdIdx == -1 && strings.EqualFold(node.Key, "ProxyCommand") {
			firstCmdIdx = i
		}
		if firstJumpIdx != -1 && firstCmdIdx != -1 {
			break
		}
	}
	if firstJumpIdx == -1 || firstCmdIdx == -1 {
		return
	}

	if firstJumpIdx < firstCmdIdx {
		if !strings.EqualFold(strings.TrimSpace(server.ProxyJump), "none") {
			server.ProxyCommand = ""
		}
		return
	}
	server.ProxyJump = ""
}

func (r *Repository) applyNodes(server *domain.Server, nodes []*ssh_config.KV) {
	for _, spec := range sshSingleOptions {
		if value, ok := firstMatchingNodeValue(nodes, spec); ok {
			if spec.quotedToken {
				value = unquoteSSHConfigValue(strings.TrimSpace(value))
			}
			spec.write(server, value)
		}
	}

	for _, node := range nodes {
		if node.Value == "" {
			continue
		}
		switch strings.ToLower(node.Key) {
		case "identityfile":
			if value := unquote(strings.TrimSpace(node.Value)); value != "" {
				server.IdentityFiles = append(server.IdentityFiles, value)
			}
		case "localforward":
			server.LocalForward = append(server.LocalForward, r.convertConfigForwardToCLIFormat(node.Value))
		case "remoteforward":
			server.RemoteForward = append(server.RemoteForward, r.convertConfigForwardToCLIFormat(node.Value))
		case "dynamicforward":
			server.DynamicForward = append(server.DynamicForward, node.Value)
		case "sendenv":
			server.SendEnv = append(server.SendEnv, node.Value)
		case "setenv":
			// OpenSSH SetEnv is first-directive-wins and accepts multiple
			// space-separated KEY=VALUE entries on a single line.
			if len(server.SetEnv) == 0 {
				server.SetEnv = append(server.SetEnv, parseSSHConfigSetEnv(node.Value)...)
			}
		}
	}
}

func guardsMatchAlias(guards []*ssh_config.Host, alias string) bool {
	for _, guard := range guards {
		if !hostMatchesAlias(guard, alias) {
			return false
		}
	}
	return true
}

func effectiveBlockMatches(block effectiveBlock, alias string) bool {
	return guardsMatchAlias(block.guards, alias) && hostMatchesAlias(block.host, alias)
}

func firstMatchingNodeValue(nodes []*ssh_config.KV, spec sshOptionSpec) (string, bool) {
	for _, node := range nodes {
		if node.Value != "" && spec.matches(node.Key) {
			return node.Value, true
		}
	}
	return "", false
}

func hostMatchesAlias(host *ssh_config.Host, alias string) bool {
	if host == nil {
		return false
	}
	if host.Implicit {
		return true
	}

	matched := false
	for _, pattern := range host.Patterns {
		raw := strings.TrimSpace(pattern.String())
		negated := false
		if strings.HasPrefix(raw, "!") {
			negated = true
			raw = raw[1:]
		}
		normalized := normalizeHostAlias(raw)
		if !negated && strings.HasPrefix(normalized, "!") {
			negated = true
			normalized = normalized[1:]
		}
		if normalized == "" {
			continue
		}
		if matchSSHPattern(normalized, alias) {
			if negated {
				return false
			}
			matched = true
		}
	}
	return matched
}

// matchSSHPattern implements OpenSSH '*' and '?' wildcard matching.
func matchSSHPattern(pattern, target string) bool {
	p, t := 0, 0
	starIdx, matchIdx := -1, 0
	for t < len(target) {
		switch {
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == target[t]):
			p++
			t++
		case p < len(pattern) && pattern[p] == '*':
			starIdx = p
			matchIdx = t
			p++
		case starIdx != -1:
			p = starIdx + 1
			matchIdx++
			t = matchIdx
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

func normalizeHostAlias(alias string) string {
	return strings.TrimSpace(unquote(strings.TrimSpace(alias)))
}

// mergeMetadata merges additional metadata into the servers.
func (r *Repository) mergeMetadata(servers []domain.Server, metadata map[string]ServerMetadata) []domain.Server {
	for i, server := range servers {
		servers[i].LastSeen = time.Time{}

		if meta, exists := metadata[server.Alias]; exists {
			servers[i].Tags = meta.Tags
			servers[i].SSHCount = meta.SSHCount

			if meta.LastSeen != "" {
				if lastSeen, err := time.Parse(time.RFC3339, meta.LastSeen); err == nil {
					servers[i].LastSeen = lastSeen
				}
			}

			if meta.PinnedAt != "" {
				if pinnedAt, err := time.Parse(time.RFC3339, meta.PinnedAt); err == nil {
					servers[i].PinnedAt = pinnedAt
				}
			}
		}
	}
	return servers
}

// convertConfigForwardToCLIFormat converts SSH config format forwarding spec to CLI format.
// Config format examples:
//   - [bind_address:]port host:hostport
//   - [bind_address:]port /path/to/remote.sock
//   - /path/to/local.sock host:hostport
//   - "/path with space/local.sock" "/path with space/remote.sock"
//   - [bind_address:]port (RemoteForward SOCKS)
func (r *Repository) convertConfigForwardToCLIFormat(forward string) string {
	trimmed := strings.TrimSpace(forward)
	fields := splitFieldsRespectQuotes(trimmed)
	switch len(fields) {
	case 2:
		src := bracketSocketEndpointIfNeeded(unquoteSSHConfigValue(fields[0]))
		dst := bracketSocketEndpointIfNeeded(unquoteSSHConfigValue(fields[1]))
		return src + ":" + dst
	case 1:
		return unquoteSSHConfigValue(fields[0])
	default:
		return trimmed
	}
}

func bracketSocketEndpointIfNeeded(endpoint string) string {
	if strings.Contains(endpoint, "/") && strings.Contains(endpoint, ":") &&
		!(strings.HasPrefix(endpoint, "[") && strings.HasSuffix(endpoint, "]")) {
		return "[" + endpoint + "]"
	}
	return endpoint
}

func unquoteSSHConfigValue(value string) string {
	if len(value) < 2 {
		return value
	}
	if value[0] == '"' && value[len(value)-1] == '"' {
		inner := value[1 : len(value)-1]
		var out strings.Builder
		out.Grow(len(inner))
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) && (inner[i+1] == '"' || inner[i+1] == '\\') {
				i++
			}
			out.WriteByte(inner[i])
		}
		return out.String()
	}
	if value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	return value
}

// parseSSHConfigSetEnv splits an OpenSSH SetEnv directive value into unquoted
// KEY=VALUE entries matching OpenSSH argv_split quoting/escaping semantics.
func parseSSHConfigSetEnv(input string) []string {
	var result []string
	var cur strings.Builder
	var quote byte
	inToken := false

	for i := 0; i < len(input); i++ {
		ch := input[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
				continue
			}
			if quote == '"' && ch == '\\' && i+1 < len(input) && (input[i+1] == '"' || input[i+1] == '\\') {
				i++
				cur.WriteByte(input[i])
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case ' ', '\t':
			if inToken {
				result = append(result, cur.String())
				cur.Reset()
				inToken = false
			}
		case '"', '\'':
			quote = ch
			inToken = true
		case '\\':
			if i+1 < len(input) && strings.ContainsRune(" \t\"'\\", rune(input[i+1])) {
				i++
				cur.WriteByte(input[i])
			} else {
				cur.WriteByte(ch)
			}
			inToken = true
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inToken {
		result = append(result, cur.String())
	}
	return result
}
