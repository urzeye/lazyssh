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
	"regexp"
	"sync"

	"github.com/urzeye/lazyssh/internal/core/sshutil"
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

var cachedFieldValidators = buildFieldValidators()

// GetFieldValidators returns validation rules for SSH configuration fields
func GetFieldValidators() map[string]fieldValidator {
	return cachedFieldValidators
}

func buildFieldValidators() map[string]fieldValidator {
	validators := make(map[string]fieldValidator)

	// Basic fields
	validators["Alias"] = fieldValidator{
		Required: true,
		Pattern:  sshutil.AliasFieldPattern,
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
		Pattern: sshutil.UserFieldPattern,
		Message: "User must start with a letter, digit, or underscore and contain only valid SSH username characters",
	}
	validators["Keys"] = fieldValidator{
		Validate: validateKeyPaths,
		Message:  "Key path contains invalid control characters",
	}

	// Connection fields
	validators["ConnectTimeout"] = fieldValidator{
		Validate: sshutil.ValidateConnectTimeout,
		Message:  "ConnectTimeout must be a positive number or 'none'",
	}
	validators["ConnectionAttempts"] = fieldValidator{
		Pattern: sshutil.PositiveIntPattern,
		Message: "ConnectionAttempts must be a positive number",
	}
	validators["ServerAliveInterval"] = fieldValidator{
		Validate: sshutil.ValidateNonNegativeNumber,
		Message:  "ServerAliveInterval must be a non-negative number",
	}
	validators["ServerAliveCountMax"] = fieldValidator{
		Validate: sshutil.ValidateNonNegativeNumber,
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
		Validate: sshutil.ValidatePasswordPrompts,
		Message:  "NumberOfPasswordPrompts must be between 0 and 10",
	}

	// Advanced fields
	validators["CanonicalizeMaxDots"] = fieldValidator{
		Validate: sshutil.ValidateNonNegativeNumber,
		Message:  "CanonicalizeMaxDots must be a non-negative number",
	}
	validators["EscapeChar"] = fieldValidator{
		Validate: sshutil.ValidateEscapeChar,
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
	return sshutil.ValidateAliasPrefix(value)
}

func validateIPQoS(value string) error {
	return sshutil.ValidateIPQoS(value)
}

func validatePort(value string) error {
	return sshutil.ValidatePort(value)
}

func validateKeyPaths(keys string) error {
	return sshutil.ValidateKeyPaths(keys)
}

func validateKnownHostsFiles(files string) error {
	return sshutil.ValidateKnownHostsFiles(files)
}

func validateHostName(host string) error {
	return sshutil.ValidateHostName(host)
}

func validateForwardHost(host string) error {
	return sshutil.ValidateForwardHost(host)
}

func validateLocalForward(forward string) error {
	return sshutil.ValidateLocalForward(forward)
}

func validateRemoteForward(forward string) error {
	return sshutil.ValidateRemoteForward(forward)
}

func validateDynamicForward(forward string) error {
	return sshutil.ValidateDynamicForward(forward)
}

func validateBindAddress(address string) error {
	return sshutil.ValidateBindAddress(address)
}
