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
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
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
		{
			name:     "remote forward single-arg SOCKS port",
			input:    "1080",
			expected: "1080",
		},
		{
			name:     "remote forward single-arg SOCKS dynamic port 0",
			input:    "0",
			expected: "0",
		},
		{
			name:     "remote forward single-arg SOCKS bind and port",
			input:    "127.0.0.1:1080",
			expected: "127.0.0.1:1080",
		},
		{
			name:     "remote forward single-arg SOCKS ipv6 bind and port",
			input:    "[::1]:1080",
			expected: "[::1]:1080",
		},
		{
			name:     "TCP to Unix socket without bind",
			input:    "8080:/var/run/app.sock",
			expected: "8080 /var/run/app.sock",
		},
		{
			name:     "TCP to Unix socket with bind",
			input:    "127.0.0.1:8080:/var/run/app.sock",
			expected: "127.0.0.1:8080 /var/run/app.sock",
		},
		{
			name:     "IPv6 bind TCP to Unix socket",
			input:    "[::1]:8080:/var/run/app.sock",
			expected: "[::1]:8080 /var/run/app.sock",
		},
		{
			name:     "Unix socket to TCP",
			input:    "/tmp/local.sock:localhost:80",
			expected: "/tmp/local.sock localhost:80",
		},
		{
			name:     "Unix socket to IPv6 TCP",
			input:    "/tmp/local.sock:[2001:db8::1]:80",
			expected: "/tmp/local.sock [2001:db8::1]:80",
		},
		{
			name:     "Unix socket to Unix socket",
			input:    "/tmp/local.sock:/var/run/remote.sock",
			expected: "/tmp/local.sock /var/run/remote.sock",
		},
		{
			name:     "quoted socket path with spaces TCP to socket",
			input:    "127.0.0.1:8080:/tmp/my app/remote.sock",
			expected: `127.0.0.1:8080 "/tmp/my app/remote.sock"`,
		},
		{
			name:     "quoted socket path with spaces socket to TCP",
			input:    "/tmp/my app/local.sock:localhost:80",
			expected: `"/tmp/my app/local.sock" localhost:80`,
		},
		{
			name:     "quoted socket paths with spaces on both sides",
			input:    "/tmp/a b/l.sock:/tmp/c d/r.sock",
			expected: `"/tmp/a b/l.sock" "/tmp/c d/r.sock"`,
		},
		{
			name:     "already in config format with spaces",
			input:    `127.0.0.1:8080 "/tmp/my app/remote.sock"`,
			expected: `127.0.0.1:8080 "/tmp/my app/remote.sock"`,
		},
		{
			name:     "empty bind address leading colon",
			input:    ":8080:localhost:80",
			expected: ":8080 localhost:80",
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
		{
			name:     "TCP to Unix socket",
			input:    "127.0.0.1:8080 /var/run/app.sock",
			expected: "127.0.0.1:8080:/var/run/app.sock",
		},
		{
			name:     "Unix socket to TCP",
			input:    "/tmp/local.sock localhost:80",
			expected: "/tmp/local.sock:localhost:80",
		},
		{
			name:     "Unix socket to Unix socket",
			input:    "/tmp/local.sock /var/run/remote.sock",
			expected: "/tmp/local.sock:/var/run/remote.sock",
		},
		{
			name:     "quoted socket path with spaces TCP to socket",
			input:    `127.0.0.1:8080 "/tmp/my app/remote.sock"`,
			expected: "127.0.0.1:8080:/tmp/my app/remote.sock",
		},
		{
			name:     "quoted socket path with spaces socket to TCP",
			input:    `"/tmp/my app/local.sock" localhost:80`,
			expected: "/tmp/my app/local.sock:localhost:80",
		},
		{
			name:     "quoted socket paths with spaces on both sides",
			input:    `"/tmp/a b/l.sock" "/tmp/c d/r.sock"`,
			expected: "/tmp/a b/l.sock:/tmp/c d/r.sock",
		},
		{
			name:     "remote forward single-arg SOCKS bind and port",
			input:    "127.0.0.1:1080",
			expected: "127.0.0.1:1080",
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

func TestSocketForwardsAndQuotedIdentityFileRoundTripWithOpenSSH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(sshDir, "config")
	metaPath := filepath.Join(home, "metadata.json")
	if err := os.WriteFile(configPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	homeSpacedKey := filepath.Join(sshDir, "my keys", "id_ed25519")
	outsideSpacedKey := filepath.Join(t.TempDir(), "shared keys", "id_rsa")
	srv := domain.Server{
		Alias: "sock-host",
		Host:  "10.10.0.1",
		IdentityFiles: []string{
			homeSpacedKey,
			outsideSpacedKey,
		},
		LocalForward: []string{
			"8080:localhost:80",
			"127.0.0.1:8081:/var/run/app.sock",
			"/tmp/local.sock:localhost:8082",
			"/tmp/l1.sock:/var/run/r1.sock",
			"127.0.0.1:8083:/tmp/my app/remote.sock",
			"/tmp/my app/local.sock:localhost:8084",
			"/tmp/a b/l.sock:/tmp/c d/r.sock",
		},
		RemoteForward: []string{
			"1080",
			"127.0.0.1:1081",
			"[::1]:1082",
			"0",
			"9090:/tmp/my app/r.sock",
		},
	}

	repo := NewRepository(zap.NewNop().Sugar(), configPath, metaPath)
	if err := repo.AddServer(srv); err != nil {
		t.Fatalf("AddServer() error = %v", err)
	}

	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, wantLine := range []string{
		`IdentityFile "~/.ssh/my keys/id_ed25519"`,
		`IdentityFile "` + filepath.ToSlash(outsideSpacedKey) + `"`,
		`LocalForward 8080 localhost:80`,
		`LocalForward 127.0.0.1:8081 /var/run/app.sock`,
		`LocalForward /tmp/local.sock localhost:8082`,
		`LocalForward /tmp/l1.sock /var/run/r1.sock`,
		`LocalForward 127.0.0.1:8083 "/tmp/my app/remote.sock"`,
		`LocalForward "/tmp/my app/local.sock" localhost:8084`,
		`LocalForward "/tmp/a b/l.sock" "/tmp/c d/r.sock"`,
		`RemoteForward 1080`,
		`RemoteForward 127.0.0.1:1081`,
		`RemoteForward [::1]:1082`,
		`RemoteForward 0`,
		`RemoteForward 9090 "/tmp/my app/r.sock"`,
	} {
		if !strings.Contains(text, wantLine) {
			t.Fatalf("saved config missing %q:\n%s", wantLine, text)
		}
	}

	servers, err := repo.ListServers()
	if err != nil || len(servers) != 1 {
		t.Fatalf("ListServers() = %+v, %v", servers, err)
	}
	got := servers[0]
	wantKeys := []string{"~/.ssh/my keys/id_ed25519", filepath.ToSlash(outsideSpacedKey)}
	if !slices.Equal(got.IdentityFiles, wantKeys) {
		t.Fatalf("IdentityFiles = %#v, want %#v", got.IdentityFiles, wantKeys)
	}
	if !slices.Equal(got.LocalForward, srv.LocalForward) {
		t.Fatalf("LocalForward = %#v, want %#v", got.LocalForward, srv.LocalForward)
	}
	if !slices.Equal(got.RemoteForward, srv.RemoteForward) {
		t.Fatalf("RemoteForward = %#v, want %#v", got.RemoteForward, srv.RemoteForward)
	}

	// Verify real OpenSSH parses the written config without error.
	if sshPath, err := exec.LookPath("ssh"); err == nil {
		cmd := exec.Command(sshPath, "-G", "-F", configPath, "sock-host")
		cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("ssh -G failed on written socket/quoted config: %v\n%s", err, out)
		}
		outText := string(out)
		for _, want := range []string{
			"identityfile ~/.ssh/my keys/id_ed25519",
			"localforward [127.0.0.1]:8083 /tmp/my app/remote.sock",
			"localforward /tmp/a b/l.sock /tmp/c d/r.sock",
			"remoteforward [127.0.0.1]:1081 [socks]:0",
			"remoteforward 9090 /tmp/my app/r.sock",
		} {
			if !strings.Contains(outText, want) {
				t.Fatalf("ssh -G output missing %q:\n%s", want, outText)
			}
		}
	}
}

func TestSplitMultiBlockHostProtectionAndClone(t *testing.T) {
	t.Run("split multi-block hosts expand per alias, are read-only, and merge local KV for Clone", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config")
		metaPath := filepath.Join(dir, "metadata.json")
		initial := `Host prod staging
    User deploy
    IdentityFile ~/.ssh/team_key

Host prod
    HostName 10.1.0.1
    Port 2201

Host staging
    HostName 10.1.0.2
    Port 2202

Host web web-alt
    HostName 10.2.0.1
    User webuser

Host *
    ServerAliveInterval 60
    IdentityFile ~/.ssh/global_key
`
		if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}

		repo := NewRepository(zap.NewNop().Sugar(), configPath, metaPath)
		servers, err := repo.ListServers()
		if err != nil {
			t.Fatalf("ListServers() error = %v", err)
		}
		if len(servers) != 3 {
			t.Fatalf("len(servers) = %d, want 3 (prod, staging, web): %+v", len(servers), servers)
		}

		byAlias := make(map[string]domain.Server, len(servers))
		for _, s := range servers {
			byAlias[s.Alias] = s
		}

		prod := byAlias["prod"]
		if prod.Host != "10.1.0.1" || prod.User != "deploy" || prod.Port != 2201 || prod.ServerAliveInterval != "60" {
			t.Fatalf("prod effective = %+v", prod)
		}
		if !prod.Readonly || prod.ReadonlyReason != splitHostReadonlyReason {
			t.Fatalf("prod readonly = %v (%q), want true (%q)", prod.Readonly, prod.ReadonlyReason, splitHostReadonlyReason)
		}
		if !slices.Equal(prod.Aliases, []string{"prod"}) {
			t.Fatalf("prod.Aliases = %#v, want [prod]", prod.Aliases)
		}

		staging := byAlias["staging"]
		if staging.Host != "10.1.0.2" || staging.User != "deploy" || staging.Port != 2202 {
			t.Fatalf("staging effective = %+v", staging)
		}
		if !staging.Readonly || staging.ReadonlyReason != splitHostReadonlyReason {
			t.Fatalf("staging readonly = %v (%q), want true (%q)", staging.Readonly, staging.ReadonlyReason, splitHostReadonlyReason)
		}

		// Pure single-block synonym stays grouped and writable.
		web := byAlias["web"]
		if web.Readonly || web.ReadonlyReason != "" || !slices.Equal(web.Aliases, []string{"web", "web-alt"}) {
			t.Fatalf("pure single-block synonym web = %+v, want grouped and writable", web)
		}

		// GetHostConfig merges all exact Host blocks for prod in sourceFile (without Host * defaults).
		declaredProd, err := repo.GetHostConfig(prod)
		if err != nil {
			t.Fatalf("GetHostConfig(prod) error = %v", err)
		}
		if declaredProd.Host != "10.1.0.1" || declaredProd.User != "deploy" || declaredProd.Port != 2201 || declaredProd.ServerAliveInterval != "" {
			t.Fatalf("GetHostConfig(prod) = %+v, want merged local KV without wildcard defaults", declaredProd)
		}
		if !slices.Equal(declaredProd.IdentityFiles, []string{"~/.ssh/team_key"}) {
			t.Fatalf("GetHostConfig(prod).IdentityFiles = %#v, want [~/.ssh/team_key]", declaredProd.IdentityFiles)
		}

		// UpdateServer/DeleteServer reject split hosts even if Readonly is bypassed by caller.
		forcedWritable := prod
		forcedWritable.Readonly = false
		if err := repo.UpdateServer(forcedWritable, forcedWritable); err == nil || !strings.Contains(err.Error(), splitHostReadonlyReason) {
			t.Fatalf("UpdateServer() on split host error = %v, want split guard error", err)
		}
		if err := repo.DeleteServer(forcedWritable); err == nil || !strings.Contains(err.Error(), splitHostReadonlyReason) {
			t.Fatalf("DeleteServer() on split host error = %v, want split guard error", err)
		}
	})

	t.Run("partial shared block protects sibling alias from mutation", func(t *testing.T) {
		dir := t.TempDir()
		configPath := filepath.Join(dir, "config")
		initial := `Host prod staging
    User deploy

Host prod
    HostName 10.1.0.1
`
		if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}
		repo := NewRepository(zap.NewNop().Sugar(), configPath, filepath.Join(dir, "meta.json"))
		servers, err := repo.ListServers()
		if err != nil {
			t.Fatal(err)
		}
		var staging domain.Server
		for _, s := range servers {
			if s.Alias == "staging" {
				staging = s
			}
		}
		if !staging.Readonly || staging.ReadonlyReason != splitHostReadonlyReason {
			t.Fatalf("staging = %+v, want readonly split guard", staging)
		}
		staging.Readonly = false
		if err := repo.DeleteServer(staging); err == nil || !strings.Contains(err.Error(), splitHostReadonlyReason) {
			t.Fatalf("DeleteServer(staging) error = %v, want split guard error", err)
		}
	})
}

func TestRenameHostShadowedByWildcardRepositionsAndPreservesMatch(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config")
	metaPath := filepath.Join(dir, "meta.json")
	initial := `Host web-*
    User wildcard-web

Host other
    HostName 10.0.0.2
    User specific-user

Match host *.internal
    Port 2299
`
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(zap.NewNop().Sugar(), configPath, metaPath)
	servers, err := repo.ListServers()
	if err != nil || len(servers) != 1 {
		t.Fatalf("ListServers() = %+v, %v", servers, err)
	}

	declared, err := repo.GetHostConfig(servers[0])
	if err != nil {
		t.Fatal(err)
	}
	renamed := declared
	renamed.Alias = "web-1"
	if err := repo.UpdateServer(declared, renamed); err != nil {
		t.Fatalf("UpdateServer() error = %v", err)
	}

	saved, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	web1Idx := strings.Index(text, "Host web-1")
	wildcardIdx := strings.Index(text, "Host web-*")
	matchIdx := strings.Index(text, "Match host *.internal")
	if web1Idx < 0 || wildcardIdx < 0 || matchIdx < 0 {
		t.Fatalf("expected all sections present:\n%s", text)
	}
	if !(web1Idx < wildcardIdx && wildcardIdx < matchIdx) {
		t.Fatalf("expected Host web-1 before Host web-* and Match kept at end:\n%s", text)
	}

	after, err := repo.ListServers()
	if err != nil || len(after) != 1 {
		t.Fatalf("ListServers() after rename = %+v, %v", after, err)
	}
	if after[0].Alias != "web-1" || after[0].User != "specific-user" {
		t.Fatalf("renamed host was shadowed by wildcard: %+v", after[0])
	}
}

func TestSetEnvQuotingMultiVarAndFirstMatchRoundTrip(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config")
	metaPath := filepath.Join(dir, "metadata.json")
	initial := `Host app
    HostName 10.30.0.1
    SetEnv FOO=bar NO_PROXY=localhost,127.0.0.1 "MSG=hello world" INLINE="two words" "Q=say \"hi\""
    SetEnv IGNORED=later

Host inherit
    HostName 10.30.0.2

Host *
    SetEnv GLOBAL="from wildcard"
`
	if err := os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(zap.NewNop().Sugar(), configPath, metaPath)
	servers, err := repo.ListServers()
	if err != nil || len(servers) != 2 {
		t.Fatalf("ListServers() = %+v, %v", servers, err)
	}
	byAlias := map[string]domain.Server{servers[0].Alias: servers[0], servers[1].Alias: servers[1]}

	wantApp := []string{"FOO=bar", "NO_PROXY=localhost,127.0.0.1", "MSG=hello world", "INLINE=two words", `Q=say "hi"`}
	if !slices.Equal(byAlias["app"].SetEnv, wantApp) {
		t.Fatalf("app.SetEnv = %#v, want %#v", byAlias["app"].SetEnv, wantApp)
	}
	if !slices.Equal(byAlias["inherit"].SetEnv, []string{"GLOBAL=from wildcard"}) {
		t.Fatalf("inherit.SetEnv = %#v, want [GLOBAL=from wildcard]", byAlias["inherit"].SetEnv)
	}

	declared, err := repo.GetHostConfig(byAlias["app"])
	if err != nil {
		t.Fatal(err)
	}
	updated := declared
	updated.SetEnv = []string{"NO_PROXY=a,b", "MSG=hello world", `Q=it's "ok"`, `SHARE=\\server\share`}
	if err := repo.UpdateServer(declared, updated); err != nil {
		t.Fatalf("UpdateServer() error = %v", err)
	}

	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	wantLine := `    SetEnv NO_PROXY=a,b "MSG=hello world" "Q=it's \"ok\"" "SHARE=\\\\server\\share"`
	if !strings.Contains(string(raw), wantLine) {
		t.Fatalf("saved config missing %q:\n%s", wantLine, raw)
	}
	if strings.Contains(string(raw), "IGNORED=later") {
		t.Fatalf("stale duplicate SetEnv line was not cleaned up:\n%s", raw)
	}

	reloaded, err := repo.GetHostConfig(updated)
	if err != nil {
		t.Fatalf("GetHostConfig() after update error = %v", err)
	}
	if !slices.Equal(reloaded.SetEnv, updated.SetEnv) {
		t.Fatalf("reloaded app.SetEnv = %#v, want %#v", reloaded.SetEnv, updated.SetEnv)
	}

	if sshPath, err := exec.LookPath("ssh"); err == nil {
		out, err := exec.Command(sshPath, "-G", "-F", configPath, "app").CombinedOutput()
		if err != nil {
			t.Fatalf("ssh -G app failed: %v\n%s", err, out)
		}
		outText := string(out)
		for _, want := range []string{"setenv NO_PROXY=a,b", "setenv MSG=hello world", `setenv Q=it's "ok"`, `setenv SHARE=\\server\share`} {
			if !strings.Contains(outText, want) {
				t.Fatalf("ssh -G missing %q:\n%s", want, outText)
			}
		}
		if strings.Contains(outText, "GLOBAL=") {
			t.Fatalf("Host * SetEnv unexpectedly leaked into app:\n%s", outText)
		}
	}
}
