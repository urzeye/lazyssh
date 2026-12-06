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
	"reflect"
	"slices"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

func TestOptionTableCoversAllDomainServerFields(t *testing.T) {
	nonOptionFields := map[string]bool{
		"Alias":          true,
		"Aliases":        true,
		"SourceFile":     true,
		"Readonly":       true,
		"ReadonlyReason": true,
		"Tags":           true,
		"LastSeen":       true,
		"PinnedAt":       true,
		"SSHCount":       true,
	}

	serverType := reflect.TypeOf(domain.Server{})
	expectedOptionFieldCount := 0
	for i := range serverType.NumField() {
		fieldName := serverType.Field(i).Name
		if !nonOptionFields[fieldName] {
			expectedOptionFieldCount++
		}
	}

	if got := len(singleOptions) + len(multiOptions); got != expectedOptionFieldCount {
		t.Fatalf("option specs count = %d (single=%d, multi=%d), want %d matching domain.Server option fields",
			got, len(singleOptions), len(multiOptions), expectedOptionFieldCount)
	}

	if len(singleOptions) != 59 {
		t.Fatalf("len(singleOptions) = %d, want 59", len(singleOptions))
	}
	if len(multiOptions) != 6 {
		t.Fatalf("len(multiOptions) = %d, want 6", len(multiOptions))
	}

	// Verify every single-value and multi-value option writes and clears a distinct domain.Server field.
	var probe domain.Server
	basePtr := reflect.ValueOf(&probe).Pointer()
	seenOffsets := make(map[uintptr]string, expectedOptionFieldCount)

	for _, spec := range singleOptions {
		var fieldPtr uintptr
		if spec.canonical == "Port" {
			fieldPtr = reflect.ValueOf(&probe.Port).Pointer()
		} else {
			fieldPtr = reflect.ValueOf(spec.field(&probe)).Pointer()
		}
		offset := fieldPtr - basePtr
		if prev, dup := seenOffsets[offset]; dup {
			t.Fatalf("single option %q aliases same field offset as %q", spec.canonical, prev)
		}
		seenOffsets[offset] = spec.canonical

		sample := "value"
		if spec.canonical == "Port" {
			sample = "2222"
		}
		if err := SetSSHOption(&probe, spec.canonical, sample); err != nil {
			t.Fatalf("SetSSHOption(%q) error = %v", spec.canonical, err)
		}
		if spec.read(&probe) != sample {
			t.Fatalf("spec %q read = %q, want %q", spec.canonical, spec.read(&probe), sample)
		}
		if err := UnsetSSHOption(&probe, spec.canonical); err != nil {
			t.Fatalf("UnsetSSHOption(%q) error = %v", spec.canonical, err)
		}
		if spec.read(&probe) != "" {
			t.Fatalf("spec %q not cleared after unset: %q", spec.canonical, spec.read(&probe))
		}
	}

	for _, spec := range multiOptions {
		offset := reflect.ValueOf(spec.field(&probe)).Pointer() - basePtr
		if prev, dup := seenOffsets[offset]; dup {
			t.Fatalf("multi option %q aliases same field offset as %q", spec.canonical, prev)
		}
		seenOffsets[offset] = spec.canonical

		sample := "entry"
		switch spec.canonical {
		case "LocalForward", "RemoteForward":
			sample = "8080:localhost:80"
		case "DynamicForward":
			sample = "1080"
		case "SetEnv":
			sample = "FOO=bar"
		}
		if err := SetSSHOption(&probe, spec.canonical, sample); err != nil {
			t.Fatalf("SetSSHOption(%q) error = %v", spec.canonical, err)
		}
		if len(*spec.field(&probe)) == 0 {
			t.Fatalf("multi option %q empty after set", spec.canonical)
		}
		if err := UnsetSSHOption(&probe, spec.canonical); err != nil {
			t.Fatalf("UnsetSSHOption(%q) error = %v", spec.canonical, err)
		}
		if len(*spec.field(&probe)) != 0 {
			t.Fatalf("multi option %q not cleared after unset", spec.canonical)
		}
	}

	if len(seenOffsets) != expectedOptionFieldCount {
		t.Fatalf("covered distinct field offsets = %d, want %d", len(seenOffsets), expectedOptionFieldCount)
	}
}

func TestFirstWinsVsSetAndUnsetSemantics(t *testing.T) {
	var firstWins domain.Server
	if err := ApplySSHOptionFirstWins(&firstWins, "User", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := ApplySSHOptionFirstWins(&firstWins, "user", "bob"); err != nil {
		t.Fatal(err)
	}
	if firstWins.User != "alice" {
		t.Fatalf("ApplySSHOptionFirstWins User = %q, want alice", firstWins.User)
	}
	if err := ApplySSHOptionFirstWins(&firstWins, "SetEnv", "A=1"); err != nil {
		t.Fatal(err)
	}
	if err := ApplySSHOptionFirstWins(&firstWins, "SetEnv", "B=2"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(firstWins.SetEnv, []string{"A=1"}) {
		t.Fatalf("ApplySSHOptionFirstWins SetEnv = %#v, want [A=1]", firstWins.SetEnv)
	}

	// SetSSHOption overwrites single-value options and appends multi-value options (including SetEnv).
	var explicit domain.Server
	if err := SetSSHOption(&explicit, "User", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := SetSSHOption(&explicit, "USER", "bob"); err != nil {
		t.Fatal(err)
	}
	if explicit.User != "bob" {
		t.Fatalf("SetSSHOption User = %q, want bob", explicit.User)
	}
	if err := SetSSHOption(&explicit, "Port", "2222"); err != nil {
		t.Fatal(err)
	}
	if err := SetSSHOption(&explicit, "Port", "2200"); err != nil {
		t.Fatal(err)
	}
	if explicit.Port != 2200 {
		t.Fatalf("SetSSHOption Port = %d, want 2200", explicit.Port)
	}
	if err := SetSSHOption(&explicit, "SetEnv", "A=1"); err != nil {
		t.Fatal(err)
	}
	if err := SetSSHOption(&explicit, "SetEnv", `B="hello world"`); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(explicit.SetEnv, []string{"A=1", "B=hello world"}) {
		t.Fatalf("SetSSHOption SetEnv = %#v, want [A=1 B=hello world]", explicit.SetEnv)
	}

	// Deprecated aliases resolve cleanly across CanonicalOptionKey, SetSSHOption, and UnsetSSHOption.
	aliasChecks := []struct {
		alias     string
		canonical string
	}{
		{"PubkeyAcceptedKeyTypes", "PubkeyAcceptedAlgorithms"},
		{"HostbasedKeyTypes", "HostbasedAcceptedAlgorithms"},
		{"HostbasedAcceptedKeyTypes", "HostbasedAcceptedAlgorithms"},
		{"ChallengeResponseAuthentication", "KbdInteractiveAuthentication"},
	}
	for _, tc := range aliasChecks {
		got, isMulti, ok := CanonicalOptionKey(tc.alias)
		if !ok || isMulti || got != tc.canonical {
			t.Fatalf("CanonicalOptionKey(%q) = (%q, %v, %v), want (%q, false, true)", tc.alias, got, isMulti, ok, tc.canonical)
		}
		if err := SetSSHOption(&explicit, tc.alias, "yes"); err != nil {
			t.Fatalf("SetSSHOption(%q) error = %v", tc.alias, err)
		}
		if err := UnsetSSHOption(&explicit, tc.alias); err != nil {
			t.Fatalf("UnsetSSHOption(%q) error = %v", tc.alias, err)
		}
	}

	// Forward options in SetSSHOption accept both config space format and CLI colon format.
	if err := SetSSHOption(&explicit, "LocalForward", "8080 localhost:80"); err != nil {
		t.Fatalf("SetSSHOption LocalForward space syntax failed: %v", err)
	}
	if err := SetSSHOption(&explicit, "LocalForward", "8443:/tmp/my app.sock"); err != nil {
		t.Fatalf("SetSSHOption LocalForward CLI spaced socket failed: %v", err)
	}
	if !slices.Equal(explicit.LocalForward, []string{"8080:localhost:80", "8443:/tmp/my app.sock"}) {
		t.Fatalf("LocalForward = %#v", explicit.LocalForward)
	}

	if err := SetSSHOption(&explicit, "Port", "0"); err == nil {
		t.Fatal("expected Port=0 to be rejected")
	}
	if err := SetSSHOption(&explicit, "UnknownDirective", "1"); err == nil {
		t.Fatal("expected unknown option to be rejected")
	}
	if err := UnsetSSHOption(&explicit, "UnknownDirective"); err == nil {
		t.Fatal("expected unknown unset option to be rejected")
	}
}

func TestExtraOptionsMapExcludesFirstClassAndOmitsEmpty(t *testing.T) {
	base := domain.Server{
		Alias:          "prod",
		Host:           "10.0.0.1",
		User:           "deploy",
		Port:           2222,
		IdentityFiles:  []string{"~/.ssh/id_ed25519"},
		ProxyJump:      "bastion",
		ProxyCommand:   "nc %h %p",
		LocalForward:   []string{"8080:localhost:80"},
		RemoteForward:  []string{"9090:localhost:9090"},
		DynamicForward: []string{"1080"},
	}
	if got := ExtraOptionsMap(base); got != nil {
		t.Fatalf("ExtraOptionsMap with only first-class fields = %#v, want nil", got)
	}

	base.ServerAliveInterval = "60"
	base.SendEnv = []string{"LANG"}
	base.SetEnv = []string{"FOO=bar"}

	got := ExtraOptionsMap(base)
	if len(got) != 3 {
		t.Fatalf("ExtraOptionsMap len = %d, want 3 (%#v)", len(got), got)
	}
	if got["ServerAliveInterval"] != "60" {
		t.Fatalf("ServerAliveInterval = %#v", got["ServerAliveInterval"])
	}
	if !slices.Equal(got["SendEnv"].([]string), []string{"LANG"}) {
		t.Fatalf("SendEnv = %#v", got["SendEnv"])
	}
	if !slices.Equal(got["SetEnv"].([]string), []string{"FOO=bar"}) {
		t.Fatalf("SetEnv = %#v", got["SetEnv"])
	}
}

func TestValidateServerBoundaries(t *testing.T) {
	valid := domain.Server{
		Alias:               "prod-01",
		Host:                "10.0.0.1",
		User:                "deploy",
		Port:                2222,
		IdentityFiles:       []string{"~/.ssh/id_ed25519"},
		LocalForward:        []string{"8080:/tmp/a,b.sock"},
		RemoteForward:       []string{"0:localhost:3000"},
		DynamicForward:      []string{"127.0.0.1:1080"},
		ConnectTimeout:      "10",
		ConnectionAttempts:  "3",
		ServerAliveInterval: "60",
		ServerAliveCountMax: "3",
		IPQoS:               "lowdelay",
		BindAddress:         "*",
		EscapeChar:          "^A",
		UserKnownHostsFile:  "~/.ssh/known_hosts",
	}
	if err := ValidateServer(valid); err != nil {
		t.Fatalf("ValidateServer(valid) failed: %v", err)
	}

	invalidCases := []struct {
		name   string
		mutate func(*domain.Server)
	}{
		{"empty alias", func(s *domain.Server) { s.Alias = "" }},
		{"leading hyphen alias", func(s *domain.Server) { s.Alias = "-prod" }},
		{"bad alias chars", func(s *domain.Server) { s.Alias = "prod@1" }},
		{"bad host", func(s *domain.Server) { s.Host = "bad host" }},
		{"negative port", func(s *domain.Server) { s.Port = -1 }},
		{"port over 65535", func(s *domain.Server) { s.Port = 70000 }},
		{"bad user", func(s *domain.Server) { s.User = "-root" }},
		{"bad local forward", func(s *domain.Server) { s.LocalForward = []string{"0:localhost:80"} }},
		{"bad timeout", func(s *domain.Server) { s.ConnectTimeout = "0" }},
		{"whitespace-only ProxyJump", func(s *domain.Server) { s.ProxyJump = "   " }},
		{"whitespace-only ForwardAgent", func(s *domain.Server) { s.ForwardAgent = "\t " }},
		{"whitespace-only SendEnv", func(s *domain.Server) { s.SendEnv = []string{"   "} }},
		{"newline injection in ProxyCommand", func(s *domain.Server) { s.ProxyCommand = "nc %h %p\nHost evil" }},
		{"newline injection in SendEnv", func(s *domain.Server) { s.SendEnv = []string{"LANG\nHost evil"} }},
	}

	// Whitespace-only values, '#', and '"' in EscapeChar must all be rejected because
	// they serialize unquoted in ssh_config and fail OpenSSH parsing.
	for _, badEscape := range []string{" ", "#", `"`} {
		esc := valid
		esc.EscapeChar = badEscape
		if err := ValidateServer(esc); err == nil {
			t.Fatalf("ValidateServer accepted invalid EscapeChar %q", badEscape)
		}
	}
	probe := valid
	if err := SetSSHOption(&probe, "EscapeChar", " "); err == nil {
		t.Fatal("SetSSHOption accepted whitespace-only EscapeChar")
	}
	if err := ApplySSHOptionFirstWins(&probe, "EscapeChar", " "); err == nil {
		t.Fatal("ApplySSHOptionFirstWins accepted whitespace-only EscapeChar")
	}
	if err := SetSSHOption(&probe, "ForwardAgent", "   "); err == nil {
		t.Fatal("SetSSHOption accepted whitespace-only ForwardAgent")
	}
	if err := SetSSHOption(&probe, "ForwardAgent", `"   "`); err == nil {
		t.Fatal("SetSSHOption accepted quoted whitespace-only ForwardAgent")
	}
	if err := SetSSHOption(&probe, "SendEnv", "   "); err == nil {
		t.Fatal("SetSSHOption accepted whitespace-only SendEnv")
	}
	if err := ApplySSHOptionFirstWins(&probe, "ForwardAgent", "   "); err == nil {
		t.Fatal("ApplySSHOptionFirstWins accepted whitespace-only ForwardAgent")
	}

	// NormalizeForwardValue normalizes colon-containing Unix socket paths to OpenSSH bracket syntax.
	for _, tc := range []struct {
		in   string
		want string
	}{
		{`"/tmp/a:b.sock" 127.0.0.1:8080`, `[/tmp/a:b.sock]:127.0.0.1:8080`},
		{`[/tmp/a:b.sock] 127.0.0.1:8080`, `[/tmp/a:b.sock]:127.0.0.1:8080`},
		{`[/tmp/a:b.sock]:127.0.0.1:8080`, `[/tmp/a:b.sock]:127.0.0.1:8080`},
		{`"[/tmp/my a:b.sock]" 127.0.0.1:8081`, `[/tmp/my a:b.sock]:127.0.0.1:8081`},
		{`[/tmp/my a:b.sock]:127.0.0.1:8081`, `[/tmp/my a:b.sock]:127.0.0.1:8081`},
		{`8082 [/tmp/c:d.sock]`, `8082:[/tmp/c:d.sock]`},
		{`8082:[/tmp/c:d.sock]`, `8082:[/tmp/c:d.sock]`},
		{`8080 localhost:80`, `8080:localhost:80`},
	} {
		gotNorm, err := NormalizeForwardValue(tc.in, false)
		if err != nil {
			t.Fatalf("NormalizeForwardValue(%q) error = %v", tc.in, err)
		}
		if gotNorm != tc.want {
			t.Fatalf("NormalizeForwardValue(%q) = %q, want %q", tc.in, gotNorm, tc.want)
		}
		if err := ValidateLocalForwardSpec(gotNorm); err != nil {
			t.Fatalf("ValidateLocalForwardSpec(%q) error = %v", gotNorm, err)
		}
	}

	// Spaced single-token path options and bracketed forwards round-trip cleanly through Build -> Parse.
	spacedPathSrv := domain.Server{
		Alias:         "agentbox",
		Host:          "10.0.0.5",
		ControlPath:   "/tmp/my sockets/%r@%h:%p",
		IdentityAgent: "~/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock",
		ForwardAgent:  "/tmp/my agent/agent.sock",
		LocalForward:  []string{"[/tmp/my a:b.sock]:127.0.0.1:8081"},
	}
	built := BuildSSHCommand(spacedPathSrv)
	reparsed, err := ParseSSHCommand(built)
	if err != nil {
		t.Fatalf("ParseSSHCommand(%q) error = %v", built, err)
	}
	if reparsed.ControlPath != spacedPathSrv.ControlPath ||
		reparsed.IdentityAgent != spacedPathSrv.IdentityAgent ||
		reparsed.ForwardAgent != spacedPathSrv.ForwardAgent ||
		!slices.Equal(reparsed.LocalForward, spacedPathSrv.LocalForward) {
		t.Fatalf("spaced path/bracketed forward round-trip mismatch:\ncmd=%s\ngot=%+v", built, reparsed)
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			s := valid
			tc.mutate(&s)
			if err := ValidateServer(s); err == nil {
				t.Fatalf("ValidateServer accepted invalid case %q: %+v", tc.name, s)
			}
		})
	}
}

func TestParseAndBuildSSHCommandRoundTrip(t *testing.T) {
	original := domain.Server{
		Alias:               "app",
		Host:                "10.0.0.5",
		User:                "ubuntu",
		Port:                2222,
		IdentityFiles:       []string{"~/.ssh/id_ed25519"},
		ProxyJump:           "bastion",
		LocalForward:        []string{"8080:localhost:80"},
		ServerAliveInterval: "30",
		RemoteCommand:       "date +%%Y",
		SetEnv:              []string{"FOO=bar", "MSG=hello world"},
	}
	cmd := BuildSSHCommand(original)
	parsed, err := ParseSSHCommand(cmd)
	if err != nil {
		t.Fatalf("ParseSSHCommand(%q) error = %v", cmd, err)
	}
	if parsed.Host != original.Host ||
		parsed.User != original.User ||
		parsed.Port != original.Port ||
		parsed.ProxyJump != original.ProxyJump ||
		parsed.ServerAliveInterval != original.ServerAliveInterval ||
		parsed.RemoteCommand != original.RemoteCommand ||
		!slices.Equal(parsed.IdentityFiles, original.IdentityFiles) ||
		!slices.Equal(parsed.LocalForward, original.LocalForward) ||
		!slices.Equal(parsed.SetEnv, original.SetEnv) {
		t.Fatalf("round-trip mismatch:\ncmd=%s\ngot=%+v", cmd, parsed)
	}
}

func TestValidateServerEnumeratedAndCompositeOptions(t *testing.T) {
	base := domain.Server{Alias: "enum-test", Host: "example.com"}

	// All 15 pure yes/no boolean directives accept case-insensitive yes/no and reject true/invalid.
	boolDirectives := []string{
		"ClearAllForwardings", "ExitOnForwardFailure", "CanonicalizeFallbackLocal",
		"IdentitiesOnly", "PasswordAuthentication", "KbdInteractiveAuthentication",
		"ForwardX11", "ForwardX11Trusted", "Compression", "TCPKeepAlive",
		"BatchMode", "CheckHostIP", "HashKnownHosts", "VisualHostKey", "PermitLocalCommand",
	}
	for _, key := range boolDirectives {
		for _, okVal := range []string{"yes", "no", "YES", "No"} {
			s := base
			if err := SetSSHOption(&s, key, okVal); err != nil {
				t.Fatalf("SetSSHOption(%s=%s) error = %v", key, okVal, err)
			}
			if err := ValidateServer(s); err != nil {
				t.Fatalf("ValidateServer rejected valid %s=%s: %v", key, okVal, err)
			}
		}
		for _, badVal := range []string{"true", "false", "1", "definitely-invalid"} {
			s := base
			if err := SetSSHOption(&s, key, badVal); err != nil {
				t.Fatalf("SetSSHOption(%s=%s) error = %v", key, badVal, err)
			}
			if err := ValidateServer(s); err == nil {
				t.Fatalf("ValidateServer accepted invalid boolean %s=%s", key, badVal)
			}
		}
	}

	// Specific enumerated directives accept all valid OpenSSH values (case-insensitively) and reject invalid ones.
	enumCases := []struct {
		key     string
		valid   []string
		invalid []string
	}{
		{"PubkeyAuthentication", []string{"yes", "no", "unbound", "host-bound", "UNBOUND"}, []string{"true", "ask", "invalid"}},
		{"StrictHostKeyChecking", []string{"yes", "no", "ask", "accept-new", "off", "ACCEPT-NEW"}, []string{"true", "always", "invalid"}},
		{"AddressFamily", []string{"any", "inet", "inet6", "INET6"}, []string{"ipv4", "ipv6"}},
		{"RequestTTY", []string{"yes", "no", "force", "auto", "FORCE"}, []string{"true", "always"}},
		{"SessionType", []string{"none", "subsystem", "default", "DEFAULT"}, []string{"shell", "yes"}},
		{"GatewayPorts", []string{"yes", "no", "clientspecified", "ClientSpecified"}, []string{"all", "true"}},
		{"CanonicalizeHostname", []string{"yes", "no", "always", "ALWAYS"}, []string{"auto", "true"}},
		{"ControlMaster", []string{"yes", "no", "ask", "auto", "autoask", "AutoAsk"}, []string{"always", "true"}},
		{"VerifyHostKeyDNS", []string{"yes", "no", "ask", "ASK"}, []string{"always", "true"}},
		{"UpdateHostKeys", []string{"yes", "no", "ask", "ASK"}, []string{"auto", "true"}},
		{"FingerprintHash", []string{"md5", "sha256", "SHA256"}, []string{"sha1", "sha512"}},
		{"LogLevel", []string{"quiet", "fatal", "error", "info", "verbose", "debug", "debug1", "debug2", "debug3", "VERBOSE"}, []string{"warn", "trace", "debug4"}},
		{"AddKeysToAgent", []string{"yes", "no", "ask", "confirm", "600", "1h", "10m30s", "1w2d3h4m5s", "confirm 10m", "CONFIRM 1h30m"}, []string{"ask 1h", "confirm invalid", "definitely-invalid", "-5m", "10x"}},
		{"ControlPersist", []string{"yes", "no", "YES", "0", "600", "10m", "1h30m", "1w2d3h4m5s"}, []string{"true", "definitely-invalid", "-10", "10x"}},
	}
	for _, tc := range enumCases {
		for _, okVal := range tc.valid {
			s := base
			if err := SetSSHOption(&s, tc.key, okVal); err != nil {
				t.Fatalf("SetSSHOption(%s=%s) error = %v", tc.key, okVal, err)
			}
			if err := ValidateServer(s); err != nil {
				t.Fatalf("ValidateServer rejected valid %s=%q: %v", tc.key, okVal, err)
			}
		}
		for _, badVal := range tc.invalid {
			s := base
			if err := SetSSHOption(&s, tc.key, badVal); err != nil {
				t.Fatalf("SetSSHOption(%s=%s) error = %v", tc.key, badVal, err)
			}
			if err := ValidateServer(s); err == nil {
				t.Fatalf("ValidateServer accepted invalid %s=%q", tc.key, badVal)
			}
		}
	}
	// Verify "ask 1h" is rejected for AddKeysToAgent.
	sAskTime := base
	sAskTime.AddKeysToAgent = "ask 1h"
	if err := ValidateServer(sAskTime); err == nil {
		t.Fatal("ValidateServer accepted invalid AddKeysToAgent='ask 1h'")
	}

	// ForwardAgent allows yes/no, $ENV, and arbitrary socket paths without false positives.
	for _, faVal := range []string{"yes", "no", "$SSH_AUTH_SOCK", "~/.ssh/agent.sock", "/tmp/my agent/agent.sock"} {
		s := base
		s.ForwardAgent = faVal
		if err := ValidateServer(s); err != nil {
			t.Fatalf("ValidateServer rejected valid ForwardAgent=%q: %v", faVal, err)
		}
	}

	// AddKeysToAgent with space ("confirm 1h") quotes cleanly in BuildSSHCommand -> ParseSSHCommand.
	confirmSrv := base
	confirmSrv.AddKeysToAgent = "confirm 1h"
	built := BuildSSHCommand(confirmSrv)
	parsed, err := ParseSSHCommand(built)
	if err != nil || parsed.AddKeysToAgent != "confirm 1h" {
		t.Fatalf("AddKeysToAgent round-trip failed: cmd=%q parsed=%q err=%v", built, parsed.AddKeysToAgent, err)
	}

	// OpenSSH double-quoted single tokens are accepted; single-quoted, empty, padded, or malformed quotes are rejected.
	quotedValid := []struct {
		key, val string
	}{
		{"PasswordAuthentication", `"yes"`},
		{"PasswordAuthentication", `"NO"`},
		{"StrictHostKeyChecking", `"accept-new"`},
		{"ControlPersist", `"10m"`},
		{"AddKeysToAgent", `"yes"`},
		{"AddKeysToAgent", `"confirm"`},
		{"AddKeysToAgent", `"1h"`},
		{"AddKeysToAgent", `confirm "1h"`},
		{"AddKeysToAgent", `"confirm" "1h"`},
	}
	for _, tc := range quotedValid {
		s := base
		if err := SetSSHOption(&s, tc.key, tc.val); err != nil {
			t.Fatalf("SetSSHOption(%s=%s) error = %v", tc.key, tc.val, err)
		}
		if err := ValidateServer(s); err != nil {
			t.Fatalf("ValidateServer rejected valid double-quoted %s=%s: %v", tc.key, tc.val, err)
		}
	}

	quotedInvalid := []struct {
		key, val string
	}{
		{"PasswordAuthentication", `'yes'`},
		{"PasswordAuthentication", `""`},
		{"PasswordAuthentication", `"   "`},
		{"PasswordAuthentication", `" yes "`},
		{"PasswordAuthentication", `"yes" extra`},
		{"PasswordAuthentication", `"\"yes\""`},
		{"StrictHostKeyChecking", `'accept-new'`},
		{"ControlPersist", `'10m'`},
		{"ControlPersist", `""`},
		{"ControlPersist", `" 10m "`},
		{"AddKeysToAgent", `'yes'`},
		{"AddKeysToAgent", `""`},
		{"AddKeysToAgent", `"   "`},
		{"AddKeysToAgent", `"confirm 1h"`},
	}
	for _, tc := range quotedInvalid {
		s := base
		if err := SetSSHOption(&s, tc.key, tc.val); err != nil {
			continue
		}
		if err := ValidateServer(s); err == nil {
			t.Fatalf("ValidateServer accepted invalid quoted %s=%s", tc.key, tc.val)
		}
	}
}
