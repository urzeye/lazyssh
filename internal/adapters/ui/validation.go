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

package ui

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// fieldValidator contains validation rules for SSH configuration fields
type fieldValidator struct {
	Required bool
	Pattern  *regexp.Regexp
	Validate func(string) error
	Message  string
}

// ValidationState tracks validation errors for each field
type ValidationState struct {
	errors map[string]string
	mu     sync.RWMutex
}

// NewValidationState creates a new validation state
func NewValidationState() *ValidationState {
	return &ValidationState{
		errors: make(map[string]string),
	}
}

// SetError sets or clears an error for a field
func (v *ValidationState) SetError(field, errMsg string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if errMsg == "" {
		delete(v.errors, field)
	} else {
		v.errors[field] = errMsg
	}
}

// GetError gets the error for a specific field
func (v *ValidationState) GetError(field string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.errors[field]
}

// HasErrors checks if there are any validation errors
func (v *ValidationState) HasErrors() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.errors) > 0
}

// GetErrorCount returns the number of validation errors
func (v *ValidationState) GetErrorCount() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.errors)
}

// GetAllErrors returns all validation errors in field order
func (v *ValidationState) GetAllErrors() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()

	// Define field order for consistent error display
	fieldOrder := []string{
		"Alias", "Host", "Port", "User", "Keys", "Tags",
		"ConnectTimeout", "ConnectionAttempts", "ServerAliveInterval", "ServerAliveCountMax",
		"IPQoS", "BindAddress", "LocalForward", "RemoteForward", "DynamicForward",
		"NumberOfPasswordPrompts", "CanonicalizeMaxDots", "EscapeChar",
	}

	// Create a set for O(1) lookups
	fieldOrderSet := make(map[string]bool, len(fieldOrder))
	for _, field := range fieldOrder {
		fieldOrderSet[field] = true
	}

	errors := make([]string, 0, len(v.errors))

	// Add errors in defined order
	for _, field := range fieldOrder {
		if err, exists := v.errors[field]; exists {
			errors = append(errors, fmt.Sprintf("%s: %s", field, err))
		}
	}

	// Add any other errors not in the defined order
	for field, err := range v.errors {
		if !fieldOrderSet[field] {
			errors = append(errors, fmt.Sprintf("%s: %s", field, err))
		}
	}

	return errors
}

// Clear removes all validation errors
func (v *ValidationState) Clear() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.errors = make(map[string]string)
}

var (
	aliasFieldPattern     = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	hostnameFieldPattern  = regexp.MustCompile(`^[a-zA-Z0-9._%-]+$`)
	userFieldPattern      = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9.@:_\\/+=-]*$`)
	positiveIntPattern    = regexp.MustCompile(`^[1-9]\d*$`)
	cachedFieldValidators = buildFieldValidators()
)

// GetFieldValidators returns validation rules for SSH configuration fields
func GetFieldValidators() map[string]fieldValidator {
	return cachedFieldValidators
}

func buildFieldValidators() map[string]fieldValidator {
	validators := make(map[string]fieldValidator)

	// Basic fields
	validators["Alias"] = fieldValidator{
		Required: true,
		Pattern:  aliasFieldPattern,
		Validate: validateAlias,
		Message:  "Alias is required and can only contain letters, numbers, dots, hyphens, and underscores",
	}
	validators["Host"] = fieldValidator{
		Validate: validateHostName,
		Message:  "Host must be a valid hostname or IP address",
	}
	validators["Port"] = fieldValidator{
		Validate: validatePort,
		Message:  "Port must be between 1 and 65535",
	}
	validators["User"] = fieldValidator{
		Pattern: userFieldPattern,
		Message: "User must start with a letter, digit, or underscore and contain only valid SSH username characters",
	}
	validators["Keys"] = fieldValidator{
		Validate: validateKeyPaths,
		Message:  "Key path contains invalid control characters",
	}

	// Connection fields
	validators["ConnectTimeout"] = fieldValidator{
		Validate: validateConnectTimeout,
		Message:  "ConnectTimeout must be a positive number or 'none'",
	}
	validators["ConnectionAttempts"] = fieldValidator{
		Pattern: positiveIntPattern,
		Message: "ConnectionAttempts must be a positive number",
	}
	validators["ServerAliveInterval"] = fieldValidator{
		Validate: validateNonNegativeNumber,
		Message:  "ServerAliveInterval must be a non-negative number",
	}
	validators["ServerAliveCountMax"] = fieldValidator{
		Validate: validateNonNegativeNumber,
		Message:  "ServerAliveCountMax must be a non-negative number",
	}
	validators["IPQoS"] = fieldValidator{
		Validate: validateIPQoS,
		Message:  "IPQoS must be valid QoS values (e.g., 'af21 cs1', 'lowdelay', 'ef')",
	}

	// Address and forwarding fields
	validators["BindAddress"] = fieldValidator{
		Validate: validateBindAddress,
		Message:  "BindAddress must be a valid IP address, hostname, or '*'",
	}
	validators["LocalForward"] = fieldValidator{
		Validate: validateLocalForward,
		Message:  "LocalForward must be in format '[bind_address:]port:host:hostport' or a Unix socket forward",
	}
	validators["RemoteForward"] = fieldValidator{
		Validate: validateRemoteForward,
		Message:  "RemoteForward must be in format '[bind_address:]port[:host:hostport]' or a Unix socket forward",
	}
	validators["DynamicForward"] = fieldValidator{
		Validate: validateDynamicForward,
		Message:  "DynamicForward must be in format '[bind_address:]port'",
	}

	// Authentication fields
	validators["NumberOfPasswordPrompts"] = fieldValidator{
		Validate: validatePasswordPrompts,
		Message:  "NumberOfPasswordPrompts must be between 0 and 10",
	}

	// Advanced fields
	validators["CanonicalizeMaxDots"] = fieldValidator{
		Validate: validateNonNegativeNumber,
		Message:  "CanonicalizeMaxDots must be a non-negative number",
	}
	validators["EscapeChar"] = fieldValidator{
		Validate: validateEscapeChar,
		Message:  "EscapeChar must be a single character, 'none', or ^X format (e.g., ^A)",
	}

	// Security fields
	validators["UserKnownHostsFile"] = fieldValidator{
		Validate: validateKnownHostsFiles,
		Message:  "Known hosts path contains invalid control characters",
	}

	return validators
}

func validateAlias(value string) error {
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("alias cannot start with a hyphen")
	}
	return nil
}

// validatePort validates port number
func validatePort(value string) error {
	if value == "" {
		return nil // Port is optional
	}
	if strings.HasPrefix(value, "+") {
		return fmt.Errorf("invalid port number")
	}
	port, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid port number")
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	return nil
}

// validateConnectTimeout validates connection timeout
func validateConnectTimeout(value string) error {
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

// validateNonNegativeNumber validates that a value is a non-negative number
func validateNonNegativeNumber(value string) error {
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

// validatePasswordPrompts validates NumberOfPasswordPrompts
func validatePasswordPrompts(value string) error {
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

// validateEscapeChar validates escape character format
func validateEscapeChar(value string) error {
	if value == "" || value == sessionTypeNone || value == "~" {
		return nil
	}
	// Support ^X format (Ctrl+X)
	if len(value) == 2 && value[0] == '^' {
		char := value[1]
		if (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') {
			return nil
		}
	}
	// Single printable character
	if len(value) == 1 && value[0] >= 32 && value[0] <= 126 {
		return nil
	}
	return fmt.Errorf("invalid escape character format")
}

// validateIPQoS validates IPQoS values
func validateIPQoS(value string) error {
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
	// Can be single value or two space-separated values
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

// validatePathSyntax validates that file paths do not contain control characters
func validatePathSyntax(value string) error {
	if strings.ContainsAny(value, "\n\r\t\x00") {
		return fmt.Errorf("file path contains invalid control characters")
	}
	return nil
}

// validateKeyPaths validates SSH key file paths (comma-separated)
func validateKeyPaths(keys string) error {
	return validatePathSyntax(keys)
}

// validateKnownHostsFiles validates known_hosts file paths (space-separated)
func validateKnownHostsFiles(files string) error {
	return validatePathSyntax(files)
}

func isValidIPAddress(host string) bool {
	// OpenSSH configs escape '%' in IPv6 link-local zones as '%%' (e.g. fe80::1%%en0).
	_, err := netip.ParseAddr(strings.ReplaceAll(host, "%%", "%"))
	return err == nil
}

// validateHostName validates an optional SSH HostName (empty omits HostName and defaults to Alias).
func validateHostName(host string) error {
	if host == "" {
		return nil
	}
	return validateForwardHost(host)
}

// validateForwardHost validates a required hostname or IP address for port forwarding.
func validateForwardHost(host string) error {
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

// validateHostname validates a hostname (not IP), allowing OpenSSH % tokens, underscores, and an optional trailing dot.
func validateHostname(host string) error {
	trimmed := strings.TrimSuffix(host, ".")
	if trimmed == "" || len(trimmed) > 253 {
		return fmt.Errorf("invalid hostname length")
	}
	if !hostnameFieldPattern.MatchString(trimmed) {
		return fmt.Errorf("host contains invalid characters")
	}
	if strings.HasPrefix(trimmed, ".") || strings.HasSuffix(trimmed, ".") || strings.Contains(trimmed, "..") {
		return fmt.Errorf("hostname cannot start with a dot or contain consecutive dots")
	}
	return validateHostLabels(trimmed)
}

// validateHostLabels validates each label in a hostname
func validateHostLabels(host string) error {
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if err := validateHostLabel(label); err != nil {
			return err
		}
	}
	return nil
}

// validateHostLabel validates a single hostname label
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

func splitForwardTokens(fwd string) ([]string, error) {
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
		if err := validateBindAddress(bindAddr); err != nil {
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
	if err := validateForwardHost(host); err != nil {
		return fmt.Errorf("invalid host: %w", err)
	}
	return validateForwardPort(parts[1], false)
}

func validateForwardEndpoint(spec string, isTarget, isRemote bool) error {
	if isUnixSocketPath(spec) {
		return validateSocketPath(spec)
	}
	if isTarget {
		return validateHostPort(spec)
	}
	return validateBindPort(spec, isRemote)
}

func isUnquotedConfigEndpoint(spec string) bool {
	return !isUnixSocketPath(spec) || !strings.Contains(spec, ":")
}

func validateConfigForwardPair(source, target string, isRemote bool) error {
	if err := validateForwardEndpoint(source, false, isRemote); err != nil {
		return err
	}
	return validateForwardEndpoint(target, true, isRemote)
}

func validateForwardSpec(fwd string, isRemote bool) error {
	tokens, err := splitForwardTokens(fwd)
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
			if err := validateSocketPath(parts[0]); err != nil {
				return err
			}
			return validateSocketPath(parts[1])
		}
		if !isUnixSocketPath(parts[0]) && isUnixSocketPath(parts[1]) {
			if err := validateForwardPort(parts[0], isRemote); err != nil {
				return err
			}
			return validateSocketPath(parts[1])
		}
		if isRemote && !isUnixSocketPath(parts[0]) {
			return validateBindPort(fwd, true)
		}
	case 3:
		if isUnixSocketPath(parts[0]) {
			if err := validateSocketPath(parts[0]); err != nil {
				return err
			}
			return validateHostPort(parts[1] + ":" + parts[2])
		}
		if isUnixSocketPath(parts[2]) {
			if err := validateBindPort(parts[0]+":"+parts[1], isRemote); err != nil {
				return err
			}
			return validateSocketPath(parts[2])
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

// validateLocalForward validates LocalForward specifications.
func validateLocalForward(forward string) error {
	return validateForwardList(forward, false)
}

// validateRemoteForward validates RemoteForward specifications.
func validateRemoteForward(forward string) error {
	return validateForwardList(forward, true)
}

// validateDynamicForward validates dynamic port forwarding specification
func validateDynamicForward(forward string) error {
	if forward == "" {
		return nil // Dynamic forwarding is optional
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

// validateBindAddress validates a bind address (IP, hostname, or *)
func validateBindAddress(address string) error {
	if address == "" || address == "*" {
		return nil // Empty or wildcard is valid
	}
	return validateForwardHost(address)
}

// isNumericDottedFormat checks if the address looks like an IP address (contains only dots and digits)
func isNumericDottedFormat(address string) bool {
	for _, ch := range address {
		if ch != '.' && (ch < '0' || ch > '9') {
			return false
		}
	}
	return strings.Contains(address, ".")
}
