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
	"slices"
	"strconv"
	"strings"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

const (
	sshYes               = "yes"
	sshNo                = "no"
	sshAsk               = "ask"
	sshForce             = "force"
	sshAuto              = "auto"
	sessionTypeNone      = "none"
	sessionTypeSubsystem = "subsystem"
	windowsOS            = "windows"
	optRemoteForward     = "RemoteForward"
)

// OptionDescriptor describes a supported OpenSSH directive name and its deprecated aliases.
type OptionDescriptor struct {
	Canonical string
	Aliases   []string
	Multi     bool
}

// ExtraOptionEntry represents a non-empty advanced OpenSSH directive exported in order.
type ExtraOptionEntry struct {
	Key   string
	Value any
}

type singleOptionSpec struct {
	canonical  string
	aliases    []string
	firstClass bool
	field      func(*domain.Server) *string
	get        func(*domain.Server) string
	set        func(*domain.Server, string) error
	clear      func(*domain.Server)
}

func (s singleOptionSpec) read(srv *domain.Server) string {
	if s.get != nil {
		return s.get(srv)
	}
	return *s.field(srv)
}

func (s singleOptionSpec) write(srv *domain.Server, value string) error {
	if s.set != nil {
		return s.set(srv, value)
	}
	*s.field(srv) = value
	return nil
}

func (s singleOptionSpec) unset(srv *domain.Server) {
	if s.clear != nil {
		s.clear(srv)
		return
	}
	*s.field(srv) = ""
}

type multiOptionSpec struct {
	canonical  string
	firstClass bool
	field      func(*domain.Server) *[]string
}

// singleOptions matches the ordered 59 single-value SSH directives supported by
// lazyssh (see internal/adapters/data/ssh_config_file/mapper.go).
var singleOptions = []singleOptionSpec{
	{canonical: "HostName", firstClass: true, field: func(s *domain.Server) *string { return &s.Host }},
	{canonical: "User", firstClass: true, field: func(s *domain.Server) *string { return &s.User }},
	{
		canonical:  "Port",
		firstClass: true,
		get: func(s *domain.Server) string {
			if s.Port == 0 {
				return ""
			}
			return strconv.Itoa(s.Port)
		},
		set: func(s *domain.Server, value string) error {
			port, err := parsePortValue(value)
			if err != nil {
				return err
			}
			s.Port = port
			return nil
		},
		clear: func(s *domain.Server) { s.Port = 0 },
	},
	{canonical: "ProxyJump", firstClass: true, field: func(s *domain.Server) *string { return &s.ProxyJump }},
	{canonical: "ProxyCommand", firstClass: true, field: func(s *domain.Server) *string { return &s.ProxyCommand }},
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
		aliases:   []string{"PubkeyAcceptedKeyTypes"},
		field:     func(s *domain.Server) *string { return &s.PubkeyAcceptedAlgorithms },
	},
	{
		canonical: "HostbasedAcceptedAlgorithms",
		aliases:   []string{"HostbasedKeyTypes", "HostbasedAcceptedKeyTypes"},
		field:     func(s *domain.Server) *string { return &s.HostbasedAcceptedAlgorithms },
	},
	{canonical: "IdentitiesOnly", field: func(s *domain.Server) *string { return &s.IdentitiesOnly }},
	{canonical: "AddKeysToAgent", field: func(s *domain.Server) *string { return &s.AddKeysToAgent }},
	{canonical: "IdentityAgent", field: func(s *domain.Server) *string { return &s.IdentityAgent }},
	{
		canonical: "KbdInteractiveAuthentication",
		aliases:   []string{"ChallengeResponseAuthentication"},
		field:     func(s *domain.Server) *string { return &s.KbdInteractiveAuthentication },
	},
	{canonical: "NumberOfPasswordPrompts", field: func(s *domain.Server) *string { return &s.NumberOfPasswordPrompts }},
	{canonical: "ForwardAgent", field: func(s *domain.Server) *string { return &s.ForwardAgent }},
	{canonical: "ForwardX11", field: func(s *domain.Server) *string { return &s.ForwardX11 }},
	{canonical: "ForwardX11Trusted", field: func(s *domain.Server) *string { return &s.ForwardX11Trusted }},
	{canonical: "ControlMaster", field: func(s *domain.Server) *string { return &s.ControlMaster }},
	{canonical: "ControlPath", field: func(s *domain.Server) *string { return &s.ControlPath }},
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

var multiOptions = []multiOptionSpec{
	{canonical: "IdentityFile", firstClass: true, field: func(s *domain.Server) *[]string { return &s.IdentityFiles }},
	{canonical: "LocalForward", firstClass: true, field: func(s *domain.Server) *[]string { return &s.LocalForward }},
	{canonical: optRemoteForward, firstClass: true, field: func(s *domain.Server) *[]string { return &s.RemoteForward }},
	{canonical: "DynamicForward", firstClass: true, field: func(s *domain.Server) *[]string { return &s.DynamicForward }},
	{canonical: "SendEnv", field: func(s *domain.Server) *[]string { return &s.SendEnv }},
	{canonical: "SetEnv", field: func(s *domain.Server) *[]string { return &s.SetEnv }},
}

var (
	singleOptionByKey = buildSingleOptionIndex()
	multiOptionByKey  = buildMultiOptionIndex()
)

func buildSingleOptionIndex() map[string]*singleOptionSpec {
	index := make(map[string]*singleOptionSpec, len(singleOptions)+6)
	for i := range singleOptions {
		spec := &singleOptions[i]
		index[strings.ToLower(spec.canonical)] = spec
		for _, alias := range spec.aliases {
			index[strings.ToLower(alias)] = spec
		}
	}
	return index
}

func buildMultiOptionIndex() map[string]*multiOptionSpec {
	index := make(map[string]*multiOptionSpec, len(multiOptions))
	for i := range multiOptions {
		spec := &multiOptions[i]
		index[strings.ToLower(spec.canonical)] = spec
	}
	return index
}

// SingleOptionDescriptors returns the ordered list of supported single-value OpenSSH options.
func SingleOptionDescriptors() []OptionDescriptor {
	out := make([]OptionDescriptor, 0, len(singleOptions))
	for _, spec := range singleOptions {
		out = append(out, OptionDescriptor{
			Canonical: spec.canonical,
			Aliases:   slices.Clone(spec.aliases),
		})
	}
	return out
}

// MultiOptionDescriptors returns the ordered list of supported multi-value OpenSSH options.
func MultiOptionDescriptors() []OptionDescriptor {
	out := make([]OptionDescriptor, 0, len(multiOptions))
	for _, spec := range multiOptions {
		out = append(out, OptionDescriptor{
			Canonical: spec.canonical,
			Multi:     true,
		})
	}
	return out
}

// CanonicalOptionKey resolves any supported OpenSSH directive name or deprecated
// alias (case-insensitively) to its canonical directive name.
func CanonicalOptionKey(key string) (canonical string, isMulti bool, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(key))
	if spec, found := singleOptionByKey[lower]; found {
		return spec.canonical, false, true
	}
	if spec, found := multiOptionByKey[lower]; found {
		return spec.canonical, true, true
	}
	return "", false, false
}

// ApplySSHOptionFirstWins applies an OpenSSH directive using first-wins semantics
// for single-value directives and SetEnv, matching OpenSSH CLI -o behavior.
func ApplySSHOptionFirstWins(server *domain.Server, key, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("SSH option %s has an empty value", key)
	}
	lower := strings.ToLower(key)
	if lower == "proxyjump" {
		if server.ProxyCommand == "" && server.ProxyJump == "" {
			server.ProxyJump = value
		}
		return nil
	}
	// Keep an explicit disabled jump alongside ProxyCommand. Older clients
	// ignore that command; newer clients allow it. Saving both preserves each
	// client's behavior instead of imposing one version's proxy selection.
	if lower == "proxycommand" && server.ProxyJump != "" && !strings.EqualFold(server.ProxyJump, sessionTypeNone) {
		return nil
	}
	if lower == "port" {
		port, err := parsePortValue(value)
		if err != nil {
			return err
		}
		if server.Port == 0 {
			server.Port = port
		}
		return nil
	}
	if lower == "setenv" {
		parsed := ParseSetEnvList(value)
		if len(parsed) == 0 {
			return fmt.Errorf("SSH option %s has an empty value", key)
		}
		if len(server.SetEnv) == 0 {
			server.SetEnv = parsed
		}
		return nil
	}
	if spec, ok := multiOptionByKey[lower]; ok {
		if spec.canonical == "IdentityFile" {
			value = unquoteSSHConfigToken(value)
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("SSH option %s has an empty value", key)
			}
		}
		field := spec.field(server)
		*field = append(*field, value)
		return nil
	}
	spec, ok := singleOptionByKey[lower]
	if !ok {
		return fmt.Errorf("unsupported SSH configuration option %q", key)
	}
	if isQuotedSinglePathOption(spec.canonical) {
		value = unquoteSSHConfigToken(value)
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("SSH option %s has an empty value", key)
		}
	}
	if spec.read(server) == "" {
		return spec.write(server, value)
	}
	return nil
}

// SetSSHOption applies an explicit CLI -o Key=Value directive: it overwrites
// single-value fields and appends to multi-value fields.
func SetSSHOption(server *domain.Server, key, value string) error {
	lower := strings.ToLower(strings.TrimSpace(key))
	if spec, ok := multiOptionByKey[lower]; ok {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("SSH option %s has an empty value", key)
		}
		switch spec.canonical {
		case "SetEnv":
			parsed := ParseSetEnvList(value)
			if len(parsed) == 0 {
				return fmt.Errorf("SSH option %s has an empty value", key)
			}
			server.SetEnv = append(server.SetEnv, parsed...)
			return nil
		case "LocalForward", optRemoteForward:
			normalized, err := NormalizeForwardValue(value, spec.canonical == optRemoteForward)
			if err != nil {
				return err
			}
			field := spec.field(server)
			*field = append(*field, normalized)
			return nil
		case "IdentityFile":
			value = unquoteSSHConfigToken(value)
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("SSH option %s has an empty value", key)
			}
			field := spec.field(server)
			*field = append(*field, value)
			return nil
		default:
			field := spec.field(server)
			*field = append(*field, value)
			return nil
		}
	}
	spec, ok := singleOptionByKey[lower]
	if !ok {
		return fmt.Errorf("unsupported SSH configuration option %q", key)
	}
	if isQuotedSinglePathOption(spec.canonical) {
		value = unquoteSSHConfigToken(value)
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("SSH option %s has an empty value", key)
	}
	return spec.write(server, value)
}

// UnsetSSHOption clears any supported single-value or multi-value OpenSSH directive.
func UnsetSSHOption(server *domain.Server, key string) error {
	lower := strings.ToLower(strings.TrimSpace(key))
	if spec, ok := singleOptionByKey[lower]; ok {
		spec.unset(server)
		return nil
	}
	if spec, ok := multiOptionByKey[lower]; ok {
		*spec.field(server) = nil
		return nil
	}
	return fmt.Errorf("unsupported SSH configuration option %q", key)
}

// ExtraOptionEntries returns all non-empty advanced OpenSSH directives (those
// not promoted to first-class ServerDetail fields) in canonical order.
func ExtraOptionEntries(server domain.Server) []ExtraOptionEntry {
	entries := make([]ExtraOptionEntry, 0)
	for _, spec := range singleOptions {
		if spec.firstClass {
			continue
		}
		if val := spec.read(&server); val != "" {
			entries = append(entries, ExtraOptionEntry{
				Key:   spec.canonical,
				Value: val,
			})
		}
	}
	for _, spec := range multiOptions {
		if spec.firstClass {
			continue
		}
		vals := *spec.field(&server)
		if len(vals) > 0 {
			entries = append(entries, ExtraOptionEntry{
				Key:   spec.canonical,
				Value: slices.Clone(vals),
			})
		}
	}
	return entries
}

// ExtraOptionsMap returns a map of non-empty advanced OpenSSH directives keyed
// by canonical directive name, or nil when none are set.
func ExtraOptionsMap(server domain.Server) map[string]any {
	entries := ExtraOptionEntries(server)
	if len(entries) == 0 {
		return nil
	}
	out := make(map[string]any, len(entries))
	for _, entry := range entries {
		out[entry.Key] = entry.Value
	}
	return out
}

func parsePortValue(value string) (int, error) {
	if strings.HasPrefix(value, "+") {
		return 0, fmt.Errorf("port must be between 1 and 65535")
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("port must be between 1 and 65535")
	}
	return port, nil
}

// NormalizeForwardValue validates and normalizes a LocalForward or RemoteForward
// specification from either OpenSSH config syntax ("src dst") or CLI colon syntax
// into canonical CLI colon format. Unix socket paths containing ':' are wrapped
// in brackets ([path]) matching OpenSSH's socket forwarding syntax.
func NormalizeForwardValue(value string, isRemote bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("invalid forward specification %q", value)
	}
	tokens, err := SplitForwardTokens(trimmed)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(trimmed, `"'`) {
		if len(tokens) != 2 {
			return "", fmt.Errorf("invalid forward specification %q", value)
		}
		if err := validateConfigForwardPair(tokens[0], tokens[1], isRemote); err != nil {
			return "", err
		}
		return bracketSocketIfNeeded(tokens[0]) + ":" + bracketSocketIfNeeded(tokens[1]), nil
	}
	if len(tokens) == 2 &&
		isUnquotedConfigEndpoint(tokens[0]) &&
		isUnquotedConfigEndpoint(tokens[1]) &&
		validateConfigForwardPair(tokens[0], tokens[1], isRemote) == nil {
		return bracketSocketIfNeeded(tokens[0]) + ":" + bracketSocketIfNeeded(tokens[1]), nil
	}
	if err := validateColonForwardSpec(trimmed, isRemote); err != nil {
		return "", err
	}
	return trimmed, nil
}

func bracketSocketIfNeeded(token string) string {
	if isUnixSocketPath(token) && strings.Contains(token, ":") &&
		!(strings.HasPrefix(token, "[") && strings.HasSuffix(token, "]")) {
		return "[" + token + "]"
	}
	return token
}

func isQuotedSinglePathOption(canonical string) bool {
	return canonical == "ControlPath" || canonical == "IdentityAgent" || canonical == "ForwardAgent"
}

func unquoteSSHConfigToken(value string) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < 2 {
		return value
	}
	if trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		inner := trimmed[1 : len(trimmed)-1]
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
	if trimmed[0] == '\'' && trimmed[len(trimmed)-1] == '\'' {
		return trimmed[1 : len(trimmed)-1]
	}
	return value
}
