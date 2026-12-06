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
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

var (
	// AliasFieldPattern matches allowed characters in an SSH host alias.
	AliasFieldPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	// HostnameFieldPattern matches allowed characters in an SSH HostName value.
	HostnameFieldPattern = regexp.MustCompile(`^[a-zA-Z0-9._%-]+$`)
	// UserFieldPattern matches allowed SSH usernames.
	UserFieldPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9.@:_\\/+=-]*$`)
	// PositiveIntPattern matches positive base-10 integers.
	PositiveIntPattern = regexp.MustCompile(`^[1-9]\d*$`)
	// openSSHTimePattern matches OpenSSH convtime() durations (e.g. 600, 10m, 1h30m, 1w2d).
	openSSHTimePattern = regexp.MustCompile(`^(\d+[smhdwSMHDW])+\d*$|^\d+$`)
)

var (
	enumYesNo                = []string{"yes", "no"}
	enumYesNoAsk             = []string{"yes", "no", "ask"}
	enumPubkeyAuth           = []string{"yes", "no", "unbound", "host-bound"}
	enumStrictHostKeyCheck   = []string{"yes", "no", "ask", "accept-new", "off"}
	enumAddressFamily        = []string{"any", "inet", "inet6"}
	enumRequestTTY           = []string{"yes", "no", "force", "auto"}
	enumSessionType          = []string{"none", "subsystem", "default"}
	enumGatewayPorts         = []string{"yes", "no", "clientspecified"}
	enumCanonicalizeHostname = []string{"yes", "no", "always"}
	enumControlMaster        = []string{"yes", "no", "ask", "auto", "autoask"}
	enumFingerprintHash      = []string{"md5", "sha256"}
	enumLogLevel             = []string{"quiet", "fatal", "error", "info", "verbose", "debug", "debug1", "debug2", "debug3"}
)

// ValidateServer validates all supported SSH configuration fields on srv.
func ValidateServer(srv domain.Server) error {
	if err := validateServerBasicFields(srv); err != nil {
		return err
	}
	if err := validateServerAdvancedFields(srv); err != nil {
		return err
	}
	if err := validateServerEnumFields(srv); err != nil {
		return err
	}
	return validateServerControlChars(srv)
}

func validateServerBasicFields(srv domain.Server) error {
	if err := ValidateAlias(srv.Alias); err != nil {
		return fmt.Errorf("alias: %w", err)
	}
	if err := ValidateHostName(srv.Host); err != nil {
		return fmt.Errorf("HostName: %w", err)
	}
	if srv.Port != 0 {
		if err := ValidatePortNumber(srv.Port); err != nil {
			return fmt.Errorf("Port: %w", err)
		}
	}
	if srv.User != "" {
		if err := ValidateUser(srv.User); err != nil {
			return fmt.Errorf("User: %w", err)
		}
	}
	for _, key := range srv.IdentityFiles {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("IdentityFile: key path cannot be empty")
		}
		if err := ValidatePathSyntax(key); err != nil {
			return fmt.Errorf("IdentityFile: %w", err)
		}
	}
	return nil
}

func validateServerAdvancedFields(srv domain.Server) error {
	checks := []struct {
		name string
		val  string
		fn   func(string) error
	}{
		{"ConnectTimeout", srv.ConnectTimeout, ValidateConnectTimeout},
		{"ConnectionAttempts", srv.ConnectionAttempts, ValidateConnectionAttempts},
		{"ServerAliveInterval", srv.ServerAliveInterval, ValidateNonNegativeNumber},
		{"ServerAliveCountMax", srv.ServerAliveCountMax, ValidateNonNegativeNumber},
		{"IPQoS", srv.IPQoS, ValidateIPQoS},
		{"BindAddress", srv.BindAddress, ValidateBindAddress},
		{"NumberOfPasswordPrompts", srv.NumberOfPasswordPrompts, ValidatePasswordPrompts},
		{"CanonicalizeMaxDots", srv.CanonicalizeMaxDots, ValidateNonNegativeNumber},
		{"EscapeChar", srv.EscapeChar, ValidateEscapeChar},
		{"UserKnownHostsFile", srv.UserKnownHostsFile, ValidateKnownHostsFiles},
	}
	for _, c := range checks {
		if err := c.fn(c.val); err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
	}
	for _, fwd := range srv.LocalForward {
		if err := ValidateLocalForwardSpec(fwd); err != nil {
			return fmt.Errorf("LocalForward: %w", err)
		}
	}
	for _, fwd := range srv.RemoteForward {
		if err := ValidateRemoteForwardSpec(fwd); err != nil {
			return fmt.Errorf("RemoteForward: %w", err)
		}
	}
	for _, fwd := range srv.DynamicForward {
		if err := ValidateDynamicForwardSpec(fwd); err != nil {
			return fmt.Errorf("DynamicForward: %w", err)
		}
	}
	return nil
}

func validateServerEnumFields(srv domain.Server) error {
	enumChecks := []struct {
		name    string
		val     string
		allowed []string
	}{
		// Pure yes/no boolean directives
		{"ClearAllForwardings", srv.ClearAllForwardings, enumYesNo},
		{"ExitOnForwardFailure", srv.ExitOnForwardFailure, enumYesNo},
		{"CanonicalizeFallbackLocal", srv.CanonicalizeFallbackLocal, enumYesNo},
		{"IdentitiesOnly", srv.IdentitiesOnly, enumYesNo},
		{"PasswordAuthentication", srv.PasswordAuthentication, enumYesNo},
		{"KbdInteractiveAuthentication", srv.KbdInteractiveAuthentication, enumYesNo},
		{"ForwardX11", srv.ForwardX11, enumYesNo},
		{"ForwardX11Trusted", srv.ForwardX11Trusted, enumYesNo},
		{"Compression", srv.Compression, enumYesNo},
		{"TCPKeepAlive", srv.TCPKeepAlive, enumYesNo},
		{"BatchMode", srv.BatchMode, enumYesNo},
		{"CheckHostIP", srv.CheckHostIP, enumYesNo},
		{"HashKnownHosts", srv.HashKnownHosts, enumYesNo},
		{"VisualHostKey", srv.VisualHostKey, enumYesNo},
		{"PermitLocalCommand", srv.PermitLocalCommand, enumYesNo},
		// Specific enumerated directives
		{"PubkeyAuthentication", srv.PubkeyAuthentication, enumPubkeyAuth},
		{"StrictHostKeyChecking", srv.StrictHostKeyChecking, enumStrictHostKeyCheck},
		{"AddressFamily", srv.AddressFamily, enumAddressFamily},
		{"RequestTTY", srv.RequestTTY, enumRequestTTY},
		{"SessionType", srv.SessionType, enumSessionType},
		{"GatewayPorts", srv.GatewayPorts, enumGatewayPorts},
		{"CanonicalizeHostname", srv.CanonicalizeHostname, enumCanonicalizeHostname},
		{"ControlMaster", srv.ControlMaster, enumControlMaster},
		{"VerifyHostKeyDNS", srv.VerifyHostKeyDNS, enumYesNoAsk},
		{"UpdateHostKeys", srv.UpdateHostKeys, enumYesNoAsk},
		{"FingerprintHash", srv.FingerprintHash, enumFingerprintHash},
		{"LogLevel", srv.LogLevel, enumLogLevel},
	}
	for _, c := range enumChecks {
		if err := validateEnumValue(c.val, c.allowed); err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
	}
	if err := ValidateAddKeysToAgent(srv.AddKeysToAgent); err != nil {
		return fmt.Errorf("AddKeysToAgent: %w", err)
	}
	if err := ValidateControlPersist(srv.ControlPersist); err != nil {
		return fmt.Errorf("ControlPersist: %w", err)
	}
	return nil
}

func unquoteDoubleQuotedToken(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if !strings.HasPrefix(trimmed, `"`) && !strings.HasSuffix(trimmed, `"`) {
		return trimmed, true
	}
	if len(trimmed) < 2 || trimmed[0] != '"' || trimmed[len(trimmed)-1] != '"' {
		return "", false
	}
	inner := trimmed[1 : len(trimmed)-1]
	if strings.Contains(inner, `"`) {
		return "", false
	}
	return inner, true
}

func validateEnumValue(value string, allowed []string) error {
	if value == "" {
		return nil
	}
	unquoted, ok := unquoteDoubleQuotedToken(value)
	if ok && unquoted != "" {
		for _, option := range allowed {
			if strings.EqualFold(unquoted, option) {
				return nil
			}
		}
	}
	return fmt.Errorf("invalid value %q; must be one of: %s", value, strings.Join(allowed, ", "))
}

// ValidateAddKeysToAgent validates AddKeysToAgent values: yes, no, ask, confirm,
// an OpenSSH time duration (e.g. 600, 1h, 10m30s), or "confirm <time>".
func ValidateAddKeysToAgent(value string) error {
	if value == "" {
		return nil
	}
	fields := strings.Fields(value)
	switch len(fields) {
	case 1:
		v, ok := unquoteDoubleQuotedToken(fields[0])
		if ok && v != "" && (strings.EqualFold(v, sshYes) || strings.EqualFold(v, sshNo) ||
			strings.EqualFold(v, sshAsk) || strings.EqualFold(v, "confirm") ||
			openSSHTimePattern.MatchString(v)) {
			return nil
		}
	case 2:
		first, ok1 := unquoteDoubleQuotedToken(fields[0])
		second, ok2 := unquoteDoubleQuotedToken(fields[1])
		if ok1 && ok2 && strings.EqualFold(first, "confirm") && openSSHTimePattern.MatchString(second) {
			return nil
		}
	}
	return fmt.Errorf("invalid value %q; must be yes, no, ask, confirm, an OpenSSH time format, or 'confirm <time>'", value)
}

// ValidateControlPersist validates ControlPersist values: yes, no, or an OpenSSH
// time duration (e.g. 0, 600, 10m, 1h30m).
func ValidateControlPersist(value string) error {
	if value == "" {
		return nil
	}
	unquoted, ok := unquoteDoubleQuotedToken(value)
	if ok && unquoted != "" && (strings.EqualFold(unquoted, sshYes) || strings.EqualFold(unquoted, sshNo) ||
		openSSHTimePattern.MatchString(unquoted)) {
		return nil
	}
	return fmt.Errorf("invalid value %q; must be yes, no, or an OpenSSH time format (e.g. 600, 10m, 1h30m)", value)
}

func validateServerControlChars(srv domain.Server) error {
	// Reject newline/NUL control characters and whitespace-only values on all SSH
	// directives to prevent line injection or malformed empty keywords in ssh_config.
	for _, spec := range singleOptions {
		val := spec.read(&srv)
		if val == "" {
			continue
		}
		if strings.ContainsAny(val, "\r\n\x00") {
			return fmt.Errorf("%s: value contains invalid control characters", spec.canonical)
		}
		if strings.TrimSpace(val) == "" {
			return fmt.Errorf("%s: value cannot be whitespace-only", spec.canonical)
		}
	}
	for _, spec := range multiOptions {
		for _, val := range *spec.field(&srv) {
			if strings.ContainsAny(val, "\r\n\x00") {
				return fmt.Errorf("%s: value contains invalid control characters", spec.canonical)
			}
			if strings.TrimSpace(val) == "" {
				return fmt.Errorf("%s: value cannot be empty or whitespace-only", spec.canonical)
			}
		}
	}
	return nil
}

// ValidateAlias validates a required SSH host alias.
func ValidateAlias(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("alias is required")
	}
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("alias cannot start with a hyphen")
	}
	if !AliasFieldPattern.MatchString(value) {
		return fmt.Errorf("alias can only contain letters, numbers, dots, hyphens, and underscores")
	}
	return nil
}

// ValidateAliasPrefix checks only the non-leading-hyphen rule used alongside regex checks.
func ValidateAliasPrefix(value string) error {
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("alias cannot start with a hyphen")
	}
	return nil
}

// ValidateUser validates an optional SSH username.
func ValidateUser(value string) error {
	if value == "" {
		return nil
	}
	if !UserFieldPattern.MatchString(value) {
		return fmt.Errorf("user must start with a letter, digit, or underscore and contain only valid SSH username characters")
	}
	return nil
}

// ValidatePortNumber validates an explicit TCP port number (1..65535).
func ValidatePortNumber(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	return nil
}

// ValidatePort validates an optional port string.
func ValidatePort(value string) error {
	if value == "" {
		return nil
	}
	if strings.HasPrefix(value, "+") {
		return fmt.Errorf("invalid port number")
	}
	port, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid port number")
	}
	return ValidatePortNumber(port)
}

// ValidateConnectTimeout validates ConnectTimeout.
func ValidateConnectTimeout(value string) error {
	if value == "" || value == sessionTypeNone {
		return nil
	}
	if strings.HasPrefix(value, "+") {
		return fmt.Errorf("invalid timeout value")
	}
	timeout, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid timeout value")
	}
	if timeout <= 0 {
		return fmt.Errorf("timeout must be positive or 'none'")
	}
	return nil
}

// ValidateConnectionAttempts validates ConnectionAttempts.
func ValidateConnectionAttempts(value string) error {
	if value == "" {
		return nil
	}
	if !PositiveIntPattern.MatchString(value) {
		return fmt.Errorf("ConnectionAttempts must be a positive number")
	}
	return nil
}

// ValidateNonNegativeNumber validates a non-negative integer string.
func ValidateNonNegativeNumber(value string) error {
	if value == "" {
		return nil
	}
	if strings.HasPrefix(value, "+") {
		return fmt.Errorf("invalid number")
	}
	num, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid number")
	}
	if num < 0 {
		return fmt.Errorf("must be non-negative")
	}
	return nil
}

// ValidatePasswordPrompts validates NumberOfPasswordPrompts (0..10).
func ValidatePasswordPrompts(value string) error {
	if value == "" {
		return nil
	}
	if strings.HasPrefix(value, "+") {
		return fmt.Errorf("invalid number")
	}
	num, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid number")
	}
	if num < 0 || num > 10 {
		return fmt.Errorf("must be between 0 and 10")
	}
	return nil
}

func validateEscapeCharChar(ch byte) bool {
	return ch >= 33 && ch <= 126 && ch != '#' && ch != '"'
}

// ValidateEscapeChar validates EscapeChar format.
func ValidateEscapeChar(value string) error {
	if value == "" || value == sessionTypeNone || value == "~" {
		return nil
	}
	if len(value) == 2 && value[0] == '^' {
		char := value[1]
		if (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') {
			return nil
		}
	}
	if len(value) == 1 && validateEscapeCharChar(value[0]) {
		return nil
	}
	return fmt.Errorf("invalid escape character format")
}

// ValidateIPQoS validates IPQoS values.
func ValidateIPQoS(value string) error {
	if value == "" {
		return nil
	}
	validValues := map[string]bool{
		"af11": true, "af12": true, "af13": true,
		"af21": true, "af22": true, "af23": true,
		"af31": true, "af32": true, "af33": true,
		"af41": true, "af42": true, "af43": true,
		"cs0": true, "cs1": true, "cs2": true, "cs3": true,
		"cs4": true, "cs5": true, "cs6": true, "cs7": true,
		"ef": true, "le": true,
		"lowdelay": true, "throughput": true, "reliability": true, "none": true,
	}
	parts := strings.Fields(value)
	if len(parts) > 2 {
		return fmt.Errorf("IPQoS accepts at most 2 values")
	}
	for _, part := range parts {
		if validValues[strings.ToLower(part)] {
			continue
		}
		if _, err := strconv.ParseUint(part, 0, 8); err == nil {
			continue
		}
		return fmt.Errorf("invalid IPQoS value: %s", part)
	}
	return nil
}

// ValidatePathSyntax validates that file paths do not contain control characters.
func ValidatePathSyntax(value string) error {
	if strings.ContainsAny(value, "\n\r\t\x00") {
		return fmt.Errorf("file path contains invalid control characters")
	}
	return nil
}

// ValidateKeyPaths validates SSH key file paths.
func ValidateKeyPaths(keys string) error {
	return ValidatePathSyntax(keys)
}

// ValidateKnownHostsFiles validates UserKnownHostsFile paths.
func ValidateKnownHostsFiles(files string) error {
	return ValidatePathSyntax(files)
}

func isValidIPAddress(host string) bool {
	// OpenSSH configs escape '%' in IPv6 link-local zones as '%%' (e.g. fe80::1%%en0).
	_, err := netip.ParseAddr(strings.ReplaceAll(host, "%%", "%"))
	return err == nil
}

// ValidateHostName validates an optional SSH HostName (empty omits HostName and defaults to Alias).
func ValidateHostName(host string) error {
	if host == "" {
		return nil
	}
	return ValidateForwardHost(host)
}

// ValidateForwardHost validates a required hostname or IP address for port forwarding.
func ValidateForwardHost(host string) error {
	if host == "" {
		return fmt.Errorf("host is required")
	}
	for _, r := range host {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("host cannot contain whitespace or control characters")
		}
	}
	if isValidIPAddress(host) {
		return nil
	}
	if isNumericDottedFormat(host) {
		return fmt.Errorf("invalid IP address format")
	}
	return validateHostname(host)
}

func validateHostname(host string) error {
	trimmed := strings.TrimSuffix(host, ".")
	if trimmed == "" || len(trimmed) > 253 {
		return fmt.Errorf("invalid hostname length")
	}
	if !HostnameFieldPattern.MatchString(trimmed) {
		return fmt.Errorf("host contains invalid characters")
	}
	if strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") || strings.Contains(trimmed, "..") {
		return fmt.Errorf("hostname cannot start with a dot or contain consecutive dots")
	}
	return validateHostLabels(trimmed)
}

func validateHostLabels(host string) error {
	for _, label := range strings.Split(host, ".") {
		if err := validateHostLabel(label); err != nil {
			return err
		}
	}
	return nil
}

func validateHostLabel(label string) error {
	if label == "" {
		return fmt.Errorf("hostname has empty label")
	}
	if len(label) > 63 {
		return fmt.Errorf("hostname label too long")
	}
	if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return fmt.Errorf("hostname label cannot start or end with hyphen")
	}
	return nil
}

func splitColonOutsideBrackets(value string) ([]string, error) {
	parts := make([]string, 0, 4)
	start := 0
	depth := 0
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '[':
			if depth > 0 {
				return nil, fmt.Errorf("nested brackets")
			}
			depth++
		case ']':
			if depth == 0 {
				return nil, fmt.Errorf("unmatched closing bracket")
			}
			depth--
		case ':':
			if depth == 0 {
				parts = append(parts, value[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("unclosed bracket")
	}
	parts = append(parts, value[start:])
	return parts, nil
}

func unwrapBracketedHost(value string) (string, error) {
	if strings.HasPrefix(value, "[") || strings.HasSuffix(value, "]") {
		if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") || len(value) <= 2 {
			return "", fmt.Errorf("invalid bracketed address %q", value)
		}
		return value[1 : len(value)-1], nil
	}
	return value, nil
}

// SplitForwardTokens splits whitespace-separated OpenSSH forward specs while preserving quoted paths.
func SplitForwardTokens(fwd string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	var quote byte
	inToken := false

	for i := 0; i < len(fwd); i++ {
		ch := fwd[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case ' ', '\t':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '"', '\'':
			quote = ch
			inToken = true
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote in forward specification")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func isUnixSocketPath(s string) bool {
	return strings.Contains(s, "/")
}

func validateSocketPath(path string) error {
	if path == "" || strings.ContainsAny(path, "\r\n\t\x00") {
		return fmt.Errorf("invalid unix socket path %q", path)
	}
	return nil
}

func validateForwardPort(portStr string, allowZero bool) error {
	if strings.HasPrefix(portStr, "+") {
		return fmt.Errorf("invalid port number: %s", portStr)
	}
	port, err := strconv.Atoi(portStr)
	minPort := 1
	if allowZero {
		minPort = 0
	}
	if err != nil || port < minPort || port > 65535 {
		return fmt.Errorf("invalid port number: %s", portStr)
	}
	return nil
}

func validateBindPort(spec string, allowZero bool) error {
	parts, err := splitColonOutsideBrackets(spec)
	if err != nil || len(parts) < 1 || len(parts) > 2 {
		return fmt.Errorf("invalid format, expected [bind_address:]port")
	}
	portStr := parts[0]
	if len(parts) == 2 {
		bindAddr, err := unwrapBracketedHost(parts[0])
		if err != nil {
			return fmt.Errorf("invalid bind address: %w", err)
		}
		if err := ValidateBindAddress(bindAddr); err != nil {
			return fmt.Errorf("invalid bind address: %w", err)
		}
		portStr = parts[1]
	}
	return validateForwardPort(portStr, allowZero)
}

func validateHostPort(spec string) error {
	parts, err := splitColonOutsideBrackets(spec)
	if err != nil || len(parts) != 2 {
		return fmt.Errorf("invalid target, expected host:hostport")
	}
	host, err := unwrapBracketedHost(parts[0])
	if err != nil {
		return fmt.Errorf("invalid host: %w", err)
	}
	if err := ValidateForwardHost(host); err != nil {
		return fmt.Errorf("invalid host: %w", err)
	}
	return validateForwardPort(parts[1], false)
}

func validateSocketEndpoint(spec string) error {
	if strings.HasPrefix(spec, "[") || strings.HasSuffix(spec, "]") {
		inner, err := unwrapBracketedHost(spec)
		if err != nil {
			return err
		}
		return validateSocketPath(inner)
	}
	return validateSocketPath(spec)
}

func validateForwardEndpoint(spec string, isTarget, isRemote bool) error {
	if isUnixSocketPath(spec) {
		return validateSocketEndpoint(spec)
	}
	if isTarget {
		return validateHostPort(spec)
	}
	return validateBindPort(spec, isRemote)
}

func isUnquotedConfigEndpoint(spec string) bool {
	if !isUnixSocketPath(spec) || !strings.Contains(spec, ":") {
		return true
	}
	return strings.HasPrefix(spec, "[") && strings.HasSuffix(spec, "]") && len(spec) > 2
}

func validateConfigForwardPair(source, target string, isRemote bool) error {
	if err := validateForwardEndpoint(source, false, isRemote); err != nil {
		return err
	}
	return validateForwardEndpoint(target, true, isRemote)
}

func validateForwardSpec(fwd string, isRemote bool) error {
	tokens, err := SplitForwardTokens(fwd)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return fmt.Errorf("invalid forward specification")
	}

	if strings.ContainsAny(fwd, `"'`) {
		if len(tokens) != 2 {
			return fmt.Errorf("invalid forward specification")
		}
		return validateConfigForwardPair(tokens[0], tokens[1], isRemote)
	}

	if len(tokens) == 2 &&
		isUnquotedConfigEndpoint(tokens[0]) &&
		isUnquotedConfigEndpoint(tokens[1]) &&
		validateConfigForwardPair(tokens[0], tokens[1], isRemote) == nil {
		return nil
	}

	return validateColonForwardSpec(fwd, isRemote)
}

func validateColonForwardSpec(fwd string, isRemote bool) error {
	parts, err := splitColonOutsideBrackets(fwd)
	if err != nil {
		return err
	}
	switch len(parts) {
	case 1:
		if isRemote {
			return validateBindPort(fwd, true)
		}
	case 2:
		if isUnixSocketPath(parts[0]) && isUnixSocketPath(parts[1]) {
			if err := validateSocketEndpoint(parts[0]); err != nil {
				return err
			}
			return validateSocketEndpoint(parts[1])
		}
		if !isUnixSocketPath(parts[0]) && isUnixSocketPath(parts[1]) {
			if err := validateForwardPort(parts[0], isRemote); err != nil {
				return err
			}
			return validateSocketEndpoint(parts[1])
		}
		if isRemote && !isUnixSocketPath(parts[0]) {
			return validateBindPort(fwd, true)
		}
	case 3:
		if isUnixSocketPath(parts[0]) {
			if err := validateSocketEndpoint(parts[0]); err != nil {
				return err
			}
			return validateHostPort(parts[1] + ":" + parts[2])
		}
		if isUnixSocketPath(parts[2]) {
			if err := validateBindPort(parts[0]+":"+parts[1], isRemote); err != nil {
				return err
			}
			return validateSocketEndpoint(parts[2])
		}
		if err := validateForwardPort(parts[0], isRemote); err != nil {
			return err
		}
		return validateHostPort(parts[1] + ":" + parts[2])
	case 4:
		if err := validateBindPort(parts[0]+":"+parts[1], isRemote); err != nil {
			return err
		}
		return validateHostPort(parts[2] + ":" + parts[3])
	}

	if isRemote {
		return fmt.Errorf("invalid format, expected [bind_address:]port[:host:hostport] or Unix socket forward")
	}
	return fmt.Errorf("invalid format, expected [bind_address:]port:host:hostport or Unix socket forward")
}

func validateForwardList(forward string, isRemote bool) error {
	if forward == "" {
		return nil
	}
	for _, fwd := range strings.Split(forward, ",") {
		fwd = strings.TrimSpace(fwd)
		if fwd == "" {
			continue
		}
		if err := validateForwardSpec(fwd, isRemote); err != nil {
			return err
		}
	}
	return nil
}

// ValidateLocalForward validates a comma-separated list of LocalForward specifications.
func ValidateLocalForward(forward string) error {
	return validateForwardList(forward, false)
}

// ValidateLocalForwardSpec validates a single LocalForward specification without comma splitting.
func ValidateLocalForwardSpec(forward string) error {
	fwd := strings.TrimSpace(forward)
	if fwd == "" {
		return fmt.Errorf("forward specification cannot be empty")
	}
	return validateForwardSpec(fwd, false)
}

// ValidateRemoteForward validates a comma-separated list of RemoteForward specifications.
func ValidateRemoteForward(forward string) error {
	return validateForwardList(forward, true)
}

// ValidateRemoteForwardSpec validates a single RemoteForward specification without comma splitting.
func ValidateRemoteForwardSpec(forward string) error {
	fwd := strings.TrimSpace(forward)
	if fwd == "" {
		return fmt.Errorf("forward specification cannot be empty")
	}
	return validateForwardSpec(fwd, true)
}

// ValidateDynamicForward validates a comma-separated list of DynamicForward specifications.
func ValidateDynamicForward(forward string) error {
	if forward == "" {
		return nil
	}
	for _, fwd := range strings.Split(forward, ",") {
		fwd = strings.TrimSpace(fwd)
		if fwd == "" {
			continue
		}
		if err := validateBindPort(fwd, false); err != nil {
			return err
		}
	}
	return nil
}

// ValidateDynamicForwardSpec validates a single DynamicForward specification without comma splitting.
func ValidateDynamicForwardSpec(forward string) error {
	fwd := strings.TrimSpace(forward)
	if fwd == "" {
		return fmt.Errorf("forward specification cannot be empty")
	}
	return validateBindPort(fwd, false)
}

// ValidateBindAddress validates a bind address (IP, hostname, or '*').
func ValidateBindAddress(address string) error {
	if address == "" || address == "*" {
		return nil
	}
	return ValidateForwardHost(address)
}

func isNumericDottedFormat(address string) bool {
	for _, ch := range address {
		if ch != '.' && (ch < '0' || ch > '9') {
			return false
		}
	}
	return strings.Contains(address, ".")
}
