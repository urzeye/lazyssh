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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

func TestBuildSSHCommand_PortForwarding(t *testing.T) {
	tests := []struct {
		name     string
		server   domain.Server
		expected []string // expected parts in the command
	}{
		{
			name: "local forward",
			server: domain.Server{
				Alias:        "test",
				Host:         "example.com",
				User:         "user",
				LocalForward: []string{"8080:localhost:80", "3306:db.internal:3306"},
			},
			expected: []string{"ssh", "-L", "8080:localhost:80", "-L", "3306:db.internal:3306", "user@example.com"},
		},
		{
			name: "remote forward",
			server: domain.Server{
				Alias:         "test",
				Host:          "example.com",
				User:          "user",
				RemoteForward: []string{"8080:localhost:3000", "*:80:localhost:8080"},
			},
			expected: []string{"ssh", "-R", "8080:localhost:3000", "-R", "*:80:localhost:8080", "user@example.com"},
		},
		{
			name: "dynamic forward",
			server: domain.Server{
				Alias:          "test",
				Host:           "example.com",
				User:           "user",
				DynamicForward: []string{"1080", "localhost:1081"},
			},
			expected: []string{"ssh", "-D", "1080", "-D", "localhost:1081", "user@example.com"},
		},
		{
			name: "all forward types",
			server: domain.Server{
				Alias:          "test",
				Host:           "example.com",
				User:           "user",
				LocalForward:   []string{"8080:localhost:80"},
				RemoteForward:  []string{"9090:localhost:9090"},
				DynamicForward: []string{"1080"},
			},
			expected: []string{"ssh", "-L", "8080:localhost:80", "-R", "9090:localhost:9090", "-D", "1080", "user@example.com"},
		},
		{
			name: "forward with bind address",
			server: domain.Server{
				Alias:        "test",
				Host:         "example.com",
				User:         "user",
				LocalForward: []string{"127.0.0.1:8080:localhost:80", "*:3000:localhost:3000"},
			},
			expected: []string{"ssh", "-L", "127.0.0.1:8080:localhost:80", "-L", "*:3000:localhost:3000", "user@example.com"},
		},
		{
			name: "forward with additional options",
			server: domain.Server{
				Alias:                "test",
				Host:                 "example.com",
				User:                 "user",
				LocalForward:         []string{"8080:localhost:80"},
				ExitOnForwardFailure: "yes",
				GatewayPorts:         "clientspecified",
			},
			expected: []string{"ssh", "-L", "8080:localhost:80", "-o", "ExitOnForwardFailure=yes", "-o", "GatewayPorts=clientspecified", "user@example.com"},
		},
		{
			name: "clear all forwardings",
			server: domain.Server{
				Alias:               "test",
				Host:                "example.com",
				User:                "user",
				LocalForward:        []string{"8080:localhost:80"},
				ClearAllForwardings: "yes",
			},
			expected: []string{"ssh", "-L", "8080:localhost:80", "-o", "ClearAllForwardings=yes", "user@example.com"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := BuildSSHCommand(tt.server)

			// Check that all expected parts are in the result
			for _, part := range tt.expected {
				if !strings.Contains(result, part) {
					t.Errorf("BuildSSHCommand() missing expected part %q in result: %q", part, result)
				}
			}

			// Additional check: ensure the command starts with "ssh"
			if !strings.HasPrefix(result, "ssh ") {
				t.Errorf("BuildSSHCommand() should start with 'ssh ', got: %q", result)
			}
		})
	}
}

func TestBuildSSHCommand_CompleteCommand(t *testing.T) {
	server := domain.Server{
		Alias:          "myserver",
		Host:           "example.com",
		User:           "admin",
		Port:           2222,
		LocalForward:   []string{"8080:localhost:80", "3306:db.internal:3306"},
		RemoteForward:  []string{"9090:localhost:9090"},
		DynamicForward: []string{"1080"},
		IdentityFiles:  []string{"~/.ssh/id_rsa"},
	}

	result := BuildSSHCommand(server)

	// Check command structure
	if !strings.HasPrefix(result, "ssh ") {
		t.Errorf("Command should start with 'ssh ', got: %q", result)
	}

	// Check port
	if !strings.Contains(result, "-p 2222") {
		t.Errorf("Command should contain port flag '-p 2222', got: %q", result)
	}

	// Check identity file
	if !strings.Contains(result, "-i ~/.ssh/id_rsa") {
		t.Errorf("Command should contain identity file flag, got: %q", result)
	}

	// Check all forwards
	expectedForwards := []string{
		"-L 8080:localhost:80",
		"-L 3306:db.internal:3306",
		"-R 9090:localhost:9090",
		"-D 1080",
	}

	for _, forward := range expectedForwards {
		if !strings.Contains(result, forward) {
			t.Errorf("Command should contain forward %q, got: %q", forward, result)
		}
	}

	// Check user@host
	if !strings.Contains(result, "admin@example.com") {
		t.Errorf("Command should contain 'admin@example.com', got: %q", result)
	}
}

func TestFormatServerLine_ShowsOriginIcon(t *testing.T) {
	mainLine, _ := formatServerLine(domain.Server{
		Alias: "main",
		Host:  "main.example.com",
	}, 4, false)
	if !strings.Contains(mainLine, "🏠") {
		t.Fatalf("main config server line should contain house icon, got %q", mainLine)
	}
	if strings.Contains(mainLine, "Ⓕ") {
		t.Fatalf("non-forwarding server line should not contain forwarding icon, got %q", mainLine)
	}

	includedLine, _ := formatServerLine(domain.Server{
		Alias:    "included",
		Host:     "10.0.0.1",
		Readonly: true,
	}, 8, true)
	if !strings.Contains(includedLine, "🔗") {
		t.Fatalf("included config server line should contain link icon, got %q", includedLine)
	}
	if !strings.Contains(includedLine, "Ⓕ") {
		t.Fatalf("forwarding server line should contain forwarding icon, got %q", includedLine)
	}
}

func TestBuildSSHCommand_UserWithoutHostUsesAlias(t *testing.T) {
	cmd := BuildSSHCommand(domain.Server{
		Alias: "prod.example.com",
		User:  "deploy",
	})
	if cmd != "ssh deploy@prod.example.com" {
		t.Fatalf("BuildSSHCommand() = %q, want %q", cmd, "ssh deploy@prod.example.com")
	}
}

func TestBuildSSHCommand_QuotesAlgorithmWildcardsAndPrefixes(t *testing.T) {
	cmd := BuildSSHCommand(domain.Server{
		Alias:                       "algo",
		Host:                        "10.0.0.1",
		PubkeyAcceptedAlgorithms:    "^ssh-ed25519",
		HostbasedAcceptedAlgorithms: "-*sha1*",
		HostKeyAlgorithms:           "+ssh-rsa,*ecdsa*",
		MACs:                        "-*md5*",
		Ciphers:                     "-*cbc*",
		KexAlgorithms:               "^sntrup761x25519-sha512",
	})

	for _, want := range []string{
		"-o 'PubkeyAcceptedAlgorithms=^ssh-ed25519'",
		"-o 'HostbasedAcceptedAlgorithms=-*sha1*'",
		"-o 'HostKeyAlgorithms=+ssh-rsa,*ecdsa*'",
		"-m '-*md5*'",
		"-c '-*cbc*'",
		"-o 'KexAlgorithms=^sntrup761x25519-sha512'",
	} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("BuildSSHCommand() missing %q in %q", want, cmd)
		}
	}
}

func TestBuildSSHCommand_PreservesForwardX11TrustedNo(t *testing.T) {
	cmd := BuildSSHCommand(domain.Server{
		Alias:             "x11",
		Host:              "10.0.0.1",
		ForwardX11:        "yes",
		ForwardX11Trusted: "no",
	})
	if !strings.Contains(cmd, " -X ") || !strings.Contains(cmd, "-o ForwardX11Trusted=no") {
		t.Fatalf("BuildSSHCommand() = %q, want -X and -o ForwardX11Trusted=no", cmd)
	}
	if strings.Contains(cmd, " -Y ") {
		t.Fatalf("BuildSSHCommand() should not emit -Y when ForwardX11Trusted=no: %q", cmd)
	}
}

func TestBuildSSHCommand_ForwardAgentSocketUserHostAndRemoteCommand(t *testing.T) {
	cmd := BuildSSHCommand(domain.Server{
		Alias:         "corp",
		Host:          "10.0.0.10",
		User:          `DOMAIN\alice`,
		ForwardAgent:  "/tmp/my agent.sock",
		RemoteCommand: "htop",
	})

	wantAgent := "-o " + shellQuote(`ForwardAgent="/tmp/my agent.sock"`)
	if !strings.Contains(cmd, wantAgent) {
		t.Fatalf("ForwardAgent socket path lost or unquoted: %s", cmd)
	}
	if !strings.Contains(cmd, "-o RemoteCommand=htop") || strings.Contains(cmd, "'RemoteCommand=htop'") {
		t.Fatalf("simple RemoteCommand should not be over-quoted: %s", cmd)
	}
	wantTarget := shellQuote(`DOMAIN\alice@10.0.0.10`)
	if !strings.Contains(cmd, wantTarget) {
		t.Fatalf("userHost with backslash not quoted: %s", cmd)
	}

	plainAgent := BuildSSHCommand(domain.Server{
		Alias:        "agent",
		Host:         "10.0.0.11",
		ForwardAgent: "~/.ssh/agent.sock",
	})
	if !strings.Contains(plainAgent, "-o ForwardAgent=~/.ssh/agent.sock") {
		t.Fatalf("ForwardAgent unquoted path lost: %s", plainAgent)
	}
}

func TestGetAvailableKnownHostsFiles_NoDuplicates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"known_hosts", "known_hosts_work"} {
		if err := os.WriteFile(filepath.Join(sshDir, name), []byte("# test\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	files := GetAvailableKnownHostsFiles()
	seen := make(map[string]int)
	for _, f := range files {
		seen[f]++
		if seen[f] > 1 {
			t.Fatalf("duplicate known_hosts entry %q in %v", f, files)
		}
	}
	if seen["~/.ssh/known_hosts"] != 1 || seen["~/.ssh/known_hosts_work"] != 1 {
		t.Fatalf("missing expected known_hosts entries in %v", files)
	}
}
