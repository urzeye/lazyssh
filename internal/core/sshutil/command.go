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

package sshutil

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

// BuildSSHCommand constructs a ready-to-run ssh command for the given server.
// Format: ssh [options] [user@]host
func BuildSSHCommand(s domain.Server) string {
	parts := []string{"ssh"}

	addProxyOptions(&parts, s)
	addConnectionTimingOptions(&parts, s)
	addPortForwardingOptions(&parts, s)
	addAuthOptions(&parts, s)
	addForwardingOptions(&parts, s)
	addMultiplexingOptions(&parts, s)
	addConnectionOptions(&parts, s)
	addSecurityOptions(&parts, s)
	addCommandExecutionOptions(&parts, s)
	if s.RemoteCommand != "" {
		// Keep this a config template: moving it to a positional command
		// bypasses OpenSSH's percent expansion and doubles escapes on reimport.
		addQuotedOption(&parts, "RemoteCommand", s.RemoteCommand)
	}
	addEnvironmentOptions(&parts, s)
	addTTYAndLoggingOptions(&parts, s)

	if s.Port != 0 && s.Port != 22 {
		parts = append(parts, "-p", fmt.Sprintf("%d", s.Port))
	}

	if len(s.IdentityFiles) > 0 {
		for _, keyFile := range s.IdentityFiles {
			parts = append(parts, "-i", QuoteIfNeeded(keyFile))
		}
	}

	target := s.Host
	if target == "" {
		target = s.Alias
	}
	userHost := target
	if s.User != "" {
		userHost = fmt.Sprintf("%s@%s", s.User, target)
	}
	if strings.HasPrefix(userHost, "-") {
		parts = append(parts, "--")
	}
	parts = append(parts, QuoteIfNeeded(userHost))

	return strings.Join(parts, " ")
}

func addOption(parts *[]string, key, value string) {
	if value != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("%s=%s", key, value))
	}
}

func addQuotedOption(parts *[]string, key, value string) {
	if value == "" {
		return
	}
	option := fmt.Sprintf("%s=%s", key, value)
	if NeedsShellQuoting(value) {
		*parts = append(*parts, "-o", ShellQuote(option))
		return
	}
	*parts = append(*parts, "-o", option)
}

// addQuotedPathOption adds an OpenSSH single-token path option (such as
// ControlPath, IdentityAgent, or ForwardAgent socket paths) with internal
// double quotes when the path contains spaces/tabs/quotes so `ssh -o` parses
// the full path as a single argument.
func addQuotedPathOption(parts *[]string, key, value string) {
	if value == "" {
		return
	}
	configVal := value
	if strings.ContainsAny(value, " \t\"") {
		escaped := strings.ReplaceAll(value, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		configVal = `"` + escaped + `"`
	}
	addQuotedOption(parts, key, configVal)
}

func addProxyOptions(parts *[]string, s domain.Server) {
	if strings.EqualFold(s.ProxyJump, sessionTypeNone) {
		// Preserve config semantics; -J also changes ProxyCommand on older clients.
		addOption(parts, "ProxyJump", s.ProxyJump)
	} else if s.ProxyJump != "" {
		*parts = append(*parts, "-J", QuoteIfNeeded(s.ProxyJump))
	}
	addQuotedOption(parts, "ProxyCommand", s.ProxyCommand)
}

func addConnectionTimingOptions(parts *[]string, s domain.Server) {
	addOption(parts, "ConnectTimeout", s.ConnectTimeout)
	addOption(parts, "ConnectionAttempts", s.ConnectionAttempts)
	if s.BindAddress != "" {
		*parts = append(*parts, "-b", QuoteIfNeeded(s.BindAddress))
	}
	if s.BindInterface != "" {
		*parts = append(*parts, "-B", QuoteIfNeeded(s.BindInterface))
	}
	addOption(parts, "AddressFamily", s.AddressFamily)
	addQuotedOption(parts, "IPQoS", s.IPQoS)
	addOption(parts, "CanonicalizeHostname", s.CanonicalizeHostname)
	addQuotedOption(parts, "CanonicalDomains", s.CanonicalDomains)
	addOption(parts, "CanonicalizeFallbackLocal", s.CanonicalizeFallbackLocal)
	addOption(parts, "CanonicalizeMaxDots", s.CanonicalizeMaxDots)
	addQuotedOption(parts, "CanonicalizePermittedCNAMEs", s.CanonicalizePermittedCNAMEs)
}

func addPortForwardingOptions(parts *[]string, s domain.Server) {
	for _, forward := range s.LocalForward {
		*parts = append(*parts, "-L", QuoteIfNeeded(forward))
	}
	for _, forward := range s.RemoteForward {
		*parts = append(*parts, "-R", QuoteIfNeeded(forward))
	}
	for _, forward := range s.DynamicForward {
		*parts = append(*parts, "-D", QuoteIfNeeded(forward))
	}
	if s.ClearAllForwardings != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("ClearAllForwardings=%s", s.ClearAllForwardings))
	}
	if s.ExitOnForwardFailure != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("ExitOnForwardFailure=%s", s.ExitOnForwardFailure))
	}
	if s.GatewayPorts != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("GatewayPorts=%s", s.GatewayPorts))
	}
}

func addAuthOptions(parts *[]string, s domain.Server) {
	if s.PubkeyAuthentication != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("PubkeyAuthentication=%s", s.PubkeyAuthentication))
	}
	addQuotedOption(parts, "PubkeyAcceptedAlgorithms", s.PubkeyAcceptedAlgorithms)
	addQuotedOption(parts, "HostbasedAcceptedAlgorithms", s.HostbasedAcceptedAlgorithms)
	if s.PasswordAuthentication != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("PasswordAuthentication=%s", s.PasswordAuthentication))
	}
	if s.PreferredAuthentications != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("PreferredAuthentications=%s", s.PreferredAuthentications))
	}
	if s.IdentitiesOnly != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("IdentitiesOnly=%s", s.IdentitiesOnly))
	}
	if s.AddKeysToAgent != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("AddKeysToAgent=%s", s.AddKeysToAgent))
	}
	if s.IdentityAgent != "" {
		addQuotedPathOption(parts, "IdentityAgent", s.IdentityAgent)
	}
	if s.KbdInteractiveAuthentication != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("KbdInteractiveAuthentication=%s", s.KbdInteractiveAuthentication))
	}
	if s.NumberOfPasswordPrompts != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("NumberOfPasswordPrompts=%s", s.NumberOfPasswordPrompts))
	}
}

func addForwardingOptions(parts *[]string, s domain.Server) {
	if s.ForwardAgent != "" {
		switch strings.ToLower(s.ForwardAgent) {
		case sshYes:
			*parts = append(*parts, "-A")
		case sshNo:
			*parts = append(*parts, "-a")
		default:
			addQuotedPathOption(parts, "ForwardAgent", s.ForwardAgent)
		}
	}
	if strings.EqualFold(s.ForwardX11, sshNo) {
		*parts = append(*parts, "-x")
		return
	}
	if strings.EqualFold(s.ForwardX11, sshYes) {
		if strings.EqualFold(s.ForwardX11Trusted, sshYes) {
			*parts = append(*parts, "-Y")
			return
		}
		*parts = append(*parts, "-X")
		if s.ForwardX11Trusted != "" {
			addOption(parts, "ForwardX11Trusted", s.ForwardX11Trusted)
		}
		return
	}
	if s.ForwardX11Trusted != "" {
		addOption(parts, "ForwardX11Trusted", s.ForwardX11Trusted)
	}
}

func addMultiplexingOptions(parts *[]string, s domain.Server) {
	if s.ControlMaster != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("ControlMaster=%s", s.ControlMaster))
	}
	if s.ControlPath != "" {
		addQuotedPathOption(parts, "ControlPath", s.ControlPath)
	}
	if s.ControlPersist != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("ControlPersist=%s", s.ControlPersist))
	}
}

func addConnectionOptions(parts *[]string, s domain.Server) {
	if s.ServerAliveInterval != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("ServerAliveInterval=%s", s.ServerAliveInterval))
	}
	if s.ServerAliveCountMax != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("ServerAliveCountMax=%s", s.ServerAliveCountMax))
	}
	if strings.EqualFold(s.Compression, sshYes) {
		*parts = append(*parts, "-C")
	} else if s.Compression != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("Compression=%s", s.Compression))
	}
	if s.TCPKeepAlive != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("TCPKeepAlive=%s", s.TCPKeepAlive))
	}
	if s.BatchMode != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("BatchMode=%s", s.BatchMode))
	}
}

func addCommandExecutionOptions(parts *[]string, s domain.Server) {
	if s.LocalCommand != "" {
		addQuotedOption(parts, "LocalCommand", s.LocalCommand)
	}
	if s.PermitLocalCommand != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("PermitLocalCommand=%s", s.PermitLocalCommand))
	}
	if s.EscapeChar != "" {
		escapeArg := QuoteIfNeeded(s.EscapeChar)
		if strings.HasPrefix(s.EscapeChar, "~") {
			escapeArg = ShellQuote(s.EscapeChar)
		}
		*parts = append(*parts, "-e", escapeArg)
	}
}

func addEnvironmentOptions(parts *[]string, s domain.Server) {
	for _, env := range s.SendEnv {
		addQuotedOption(parts, "SendEnv", env)
	}
	if setEnv := FormatSetEnvList(s.SetEnv); setEnv != "" {
		addQuotedOption(parts, "SetEnv", setEnv)
	}
}

func addSecurityOptions(parts *[]string, s domain.Server) {
	if s.StrictHostKeyChecking != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("StrictHostKeyChecking=%s", s.StrictHostKeyChecking))
	}
	if s.CheckHostIP != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("CheckHostIP=%s", s.CheckHostIP))
	}
	if s.FingerprintHash != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("FingerprintHash=%s", s.FingerprintHash))
	}
	if s.UserKnownHostsFile != "" {
		addQuotedOption(parts, "UserKnownHostsFile", s.UserKnownHostsFile)
	}
	addQuotedOption(parts, "HostKeyAlgorithms", s.HostKeyAlgorithms)
	if s.MACs != "" {
		*parts = append(*parts, "-m", QuoteIfNeeded(s.MACs))
	}
	if s.Ciphers != "" {
		*parts = append(*parts, "-c", QuoteIfNeeded(s.Ciphers))
	}
	addQuotedOption(parts, "KexAlgorithms", s.KexAlgorithms)
	if s.VerifyHostKeyDNS != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("VerifyHostKeyDNS=%s", s.VerifyHostKeyDNS))
	}
	if s.UpdateHostKeys != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("UpdateHostKeys=%s", s.UpdateHostKeys))
	}
	if s.HashKnownHosts != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("HashKnownHosts=%s", s.HashKnownHosts))
	}
	if s.VisualHostKey != "" {
		*parts = append(*parts, "-o", fmt.Sprintf("VisualHostKey=%s", s.VisualHostKey))
	}
}

func addTTYAndLoggingOptions(parts *[]string, s domain.Server) {
	if s.RequestTTY != "" {
		switch strings.ToLower(s.RequestTTY) {
		case sshYes:
			*parts = append(*parts, "-t")
		case sshNo:
			*parts = append(*parts, "-T")
		case sshForce:
			*parts = append(*parts, "-tt")
		case sshAuto:
			// auto is the default behavior, no flag needed
		default:
			*parts = append(*parts, "-o", fmt.Sprintf("RequestTTY=%s", s.RequestTTY))
		}
	}

	if s.LogLevel != "" {
		switch strings.ToLower(s.LogLevel) {
		case "quiet":
			*parts = append(*parts, "-q")
		case "debug", "debug1":
			*parts = append(*parts, "-v")
		case "debug2":
			*parts = append(*parts, "-vv")
		case "debug3":
			*parts = append(*parts, "-vvv")
		default:
			*parts = append(*parts, "-o", fmt.Sprintf("LogLevel=%s", s.LogLevel))
		}
	}

	if s.SessionType != "" {
		switch strings.ToLower(s.SessionType) {
		case sessionTypeNone:
			*parts = append(*parts, "-N")
		case sessionTypeSubsystem:
			*parts = append(*parts, "-s")
		default:
			*parts = append(*parts, "-o", fmt.Sprintf("SessionType=%s", s.SessionType))
		}
	}
}

// ShellQuote wraps a value in platform-appropriate single quotes.
func ShellQuote(value string) string {
	if runtime.GOOS == windowsOS {
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// NeedsShellQuoting reports whether val contains whitespace or shell metacharacters.
func NeedsShellQuoting(val string) bool {
	return strings.ContainsAny(val, " \t\"'`$&;|<>()*?[]{}!#^\\")
}

// QuoteIfNeeded quotes values containing whitespace or shell metacharacters.
func QuoteIfNeeded(val string) string {
	if NeedsShellQuoting(val) {
		return ShellQuote(val)
	}
	return val
}

// UniqueAlias sanitizes base into a valid SSH alias and appends a numeric suffix
// when it collides with any existing alias in servers.
func UniqueAlias(base string, servers []domain.Server) string {
	base = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r) {
			return r
		}
		return '_'
	}, base)
	if base == "" {
		base = "server"
	}
	used := make(map[string]bool)
	for _, server := range servers {
		used[server.Alias] = true
		for _, alias := range server.Aliases {
			used[alias] = true
		}
	}
	alias := base
	for n := 2; used[alias]; n++ {
		alias = fmt.Sprintf("%s_%d", base, n)
	}
	return alias
}

// FormatSetEnvList formats OpenSSH SetEnv KEY=VALUE items into a single
// space-separated string, quoting tokens containing whitespace, quotes, or backslashes.
func FormatSetEnvList(items []string) string {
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

// ParseSetEnvList parses a space-separated OpenSSH SetEnv string into individual
// KEY=VALUE items, preserving quoted whitespace and escaped quotes/backslashes.
func ParseSetEnvList(input string) []string {
	var result []string
	var cur strings.Builder
	inToken := false
	var quote byte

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
