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
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestConvertCLIForwardToConfigFormat(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "basic local forward",
			input:    "8080:localhost:80",
			expected: "8080 localhost:80",
		},
		{
			name:     "local forward with bind address",
			input:    "127.0.0.1:8080:localhost:80",
			expected: "127.0.0.1:8080 localhost:80",
		},
		{
			name:     "local forward with wildcard bind",
			input:    "*:8080:localhost:80",
			expected: "*:8080 localhost:80",
		},
		{
			name:     "remote forward",
			input:    "8080:localhost:3000",
			expected: "8080 localhost:3000",
		},
		{
			name:     "remote forward with bind address",
			input:    "0.0.0.0:80:localhost:8080",
			expected: "0.0.0.0:80 localhost:8080",
		},
		{
			name:     "forward with IPv6 address",
			input:    "8080:[2001:db8::1]:80",
			expected: "8080 [2001:db8::1]:80",
		},
		{
			name:     "forward with domain",
			input:    "3306:db.example.com:3306",
			expected: "3306 db.example.com:3306",
		},
		{
			name:     "invalid format - only one colon",
			input:    "8080:localhost",
			expected: "8080:localhost", // returned as-is
		},
		{
			name:     "invalid format - no colons",
			input:    "8080",
			expected: "8080", // returned as-is
		},
	}

	r := &Repository{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := r.convertCLIForwardToConfigFormat(tt.input)
			if result != tt.expected {
				t.Errorf("convertCLIForwardToConfigFormat(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestConvertConfigForwardToCLIFormat(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "basic local forward",
			input:    "8080 localhost:80",
			expected: "8080:localhost:80",
		},
		{
			name:     "local forward with bind address",
			input:    "127.0.0.1:8080 localhost:80",
			expected: "127.0.0.1:8080:localhost:80",
		},
		{
			name:     "local forward with wildcard bind",
			input:    "*:8080 localhost:80",
			expected: "*:8080:localhost:80",
		},
		{
			name:     "remote forward",
			input:    "8080 localhost:3000",
			expected: "8080:localhost:3000",
		},
		{
			name:     "remote forward with bind address",
			input:    "0.0.0.0:80 localhost:8080",
			expected: "0.0.0.0:80:localhost:8080",
		},
		{
			name:     "forward with IPv6 address",
			input:    "8080 [2001:db8::1]:80",
			expected: "8080:[2001:db8::1]:80",
		},
		{
			name:     "forward with domain",
			input:    "3306 db.example.com:3306",
			expected: "3306:db.example.com:3306",
		},
		{
			name:     "already in CLI format",
			input:    "8080:localhost:80",
			expected: "8080:localhost:80", // returned as-is
		},
		{
			name:     "no space separator",
			input:    "8080",
			expected: "8080", // returned as-is
		},
		{
			name:     "multiple spaces between local and remote",
			input:    "8080    localhost:80",
			expected: "8080:localhost:80",
		},
		{
			name:     "tab separator",
			input:    "8080\tlocalhost:80",
			expected: "8080:localhost:80",
		},
		{
			name:     "mixed spaces and tabs with bind and ipv6",
			input:    "  127.0.0.1:8080 \t [2001:db8::1]:80  ",
			expected: "127.0.0.1:8080:[2001:db8::1]:80",
		},
	}

	r := &Repository{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := r.convertConfigForwardToCLIFormat(tt.input)
			if result != tt.expected {
				t.Errorf("convertConfigForwardToCLIFormat(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestUpdateServerDoesNotInsertExtraBlankLines(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config")
	metadataPath := filepath.Join(tempDir, "metadata.json")

	config := `Host example-host
    HostName example-ip
    Port 22
    User root
`
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	repo := NewRepository(zap.NewNop().Sugar(), configPath, metadataPath)
	servers, err := repo.ListServers()
	if err != nil {
		t.Fatalf("ListServers() error = %v", err)
	}
	if len(servers) != 1 {
		t.Fatalf("ListServers() returned %d servers, want 1", len(servers))
	}

	current := servers[0]
	updated := current
	updated.User = "admin"

	if err := repo.UpdateServer(current, updated); err != nil {
		t.Fatalf("UpdateServer() error = %v", err)
	}

	configAfterUpdate, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config after update: %v", err)
	}

	if strings.Contains(string(configAfterUpdate), "\n\n    HostName") ||
		strings.Contains(string(configAfterUpdate), "\n\n    Port") ||
		strings.Contains(string(configAfterUpdate), "\n\n    User") {
		t.Fatalf("config should not contain blank lines between directives\n%s", string(configAfterUpdate))
	}

	expected := `Host example-host
    HostName example-ip
    Port 22
    User admin
`
	if string(configAfterUpdate) != expected {
		t.Fatalf("updated config = %q, want %q", string(configAfterUpdate), expected)
	}
}

func TestCRLFConfigRoundTripDoesNotInsertBlankLines(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config")
	metadataPath := filepath.Join(tempDir, "metadata.json")

	crlfConfig := "Include conf.d/*.conf # keep comment\r\n\r\n" +
		"Host win-box\r\n" +
		"    HostName 10.0.0.50\r\n" +
		"    Port 2222\r\n" +
		"    User alice\r\n"
	if err := os.WriteFile(configPath, []byte(crlfConfig), 0o600); err != nil {
		t.Fatalf("write CRLF config: %v", err)
	}

	repo := NewRepository(zap.NewNop().Sugar(), configPath, metadataPath)
	servers, err := repo.ListServers()
	if err != nil {
		t.Fatalf("ListServers() error = %v", err)
	}
	if len(servers) != 1 || servers[0].Alias != "win-box" || servers[0].Host != "10.0.0.50" || servers[0].Port != 2222 || servers[0].User != "alice" {
		t.Fatalf("unexpected server parsed from CRLF config: %+v", servers)
	}

	for _, user := range []string{"bob", "charlie"} {
		current, err := repo.GetHostConfig(servers[0])
		if err != nil {
			t.Fatalf("GetHostConfig() error = %v", err)
		}
		updated := current
		updated.User = user
		if err := repo.UpdateServer(current, updated); err != nil {
			t.Fatalf("UpdateServer(%s) error = %v", user, err)
		}
	}

	saved, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read saved config: %v", err)
	}
	text := string(saved)
	if strings.Contains(text, "\r") {
		t.Fatalf("saved config still contains CR bytes:\n%q", text)
	}
	if strings.Contains(text, "\n\n    HostName") ||
		strings.Contains(text, "\n\n    Port") ||
		strings.Contains(text, "\n\n    User") {
		t.Fatalf("CRLF round-trip exploded directives with blank lines:\n%q", text)
	}

	expected := "Include conf.d/*.conf # keep comment\n\n" +
		"Host win-box\n" +
		"    HostName 10.0.0.50\n" +
		"    Port 2222\n" +
		"    User charlie\n"
	if text != expected {
		t.Fatalf("saved config = %q, want %q", text, expected)
	}
}

func TestSingleOptionSpecsAndDeprecatedAliasUpdateAndClear(t *testing.T) {
	if len(sshSingleOptions) != 59 {
		t.Fatalf("len(sshSingleOptions) = %d, want 59", len(sshSingleOptions))
	}
	seen := make(map[string]struct{}, len(sshSingleOptions))
	for _, spec := range sshSingleOptions {
		lower := strings.ToLower(spec.canonical)
		if _, dup := seen[lower]; dup {
			t.Fatalf("duplicate canonical key in sshSingleOptions: %s", spec.canonical)
		}
		seen[lower] = struct{}{}
	}

	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config")
	metadataPath := filepath.Join(tempDir, "metadata.json")
	initial := `Host legacy
    HostName 10.9.0.1
    PubkeyAcceptedKeyTypes ssh-ed25519
    PubkeyAcceptedAlgorithms ssh-rsa
    ChallengeResponseAuthentication no
    HostbasedKeyTypes ssh-ed25519

Match host *.keep
    ChallengeResponseAuthentication yes
`
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(zap.NewNop().Sugar(), configPath, metadataPath)
	servers, err := repo.ListServers()
	if err != nil || len(servers) != 1 {
		t.Fatalf("ListServers() = %+v, %v", servers, err)
	}
	got := servers[0]
	if got.PubkeyAcceptedAlgorithms != "ssh-ed25519" ||
		got.KbdInteractiveAuthentication != "no" ||
		got.HostbasedAcceptedAlgorithms != "ssh-ed25519" {
		t.Fatalf("deprecated aliases not read in first-match order: %+v", got)
	}

	// Update one alias, clear the other two; trailing Match block must stay intact.
	updated := got
	updated.PubkeyAcceptedAlgorithms = "+ssh-rsa"
	updated.KbdInteractiveAuthentication = ""
	updated.HostbasedAcceptedAlgorithms = ""
	if err := repo.UpdateServer(got, updated); err != nil {
		t.Fatalf("UpdateServer() error = %v", err)
	}

	saved, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	matchIdx := strings.Index(text, "Match host *.keep")
	if matchIdx < 0 {
		t.Fatalf("Match block missing:\n%s", text)
	}
	hostPart := text[:matchIdx]
	matchPart := text[matchIdx:]

	if strings.Count(hostPart, "PubkeyAccepted") != 1 || !strings.Contains(hostPart, "+ssh-rsa") {
		t.Fatalf("expected single updated PubkeyAccepted directive before Match:\n%s", hostPart)
	}
	if strings.Contains(hostPart, "ChallengeResponseAuthentication") || strings.Contains(hostPart, "HostbasedKeyTypes") {
		t.Fatalf("cleared deprecated aliases still present before Match:\n%s", hostPart)
	}
	if !strings.Contains(matchPart, "ChallengeResponseAuthentication yes") {
		t.Fatalf("Match block directive was unexpectedly modified:\n%s", matchPart)
	}
}
