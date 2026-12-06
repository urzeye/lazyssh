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

package services

import (
	"bytes"
	"encoding/binary"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestParseSSHProcess(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		wantAlias   string
		wantDest    string
		wantForward []string
	}{
		{
			name:      "simple alias",
			args:      []string{"ssh", "prod"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:      "config file option with spaces in path",
			args:      []string{"ssh", "-F", "/tmp/ssh configs/config", "prod"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:      "option value containing spaces",
			args:      []string{"ssh", "-o", "ServerAliveInterval 60", "prod"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:        "local forward",
			args:        []string{"ssh", "-L", "8080:localhost:80", "prod"},
			wantAlias:   "prod",
			wantDest:    "prod",
			wantForward: []string{"8080:localhost:80"},
		},
		{
			name:        "compact forward and user destination",
			args:        []string{"/usr/bin/ssh", "-N", "-D1080", "ops@example.com"},
			wantAlias:   "example.com",
			wantDest:    "ops@example.com",
			wantForward: []string{"1080"},
		},
		{
			name:      "destination with space",
			args:      []string{"ssh", "-o", "StrictHostKeyChecking=no", "prod web"},
			wantAlias: "prod web",
			wantDest:  "prod web",
		},
		{
			name:      "bind interface option",
			args:      []string{"ssh", "-B", "en0", "prod"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:      "escape char option",
			args:      []string{"ssh", "-e", "none", "prod"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:      "unbracketed ipv6 destination",
			args:      []string{"ssh", "user@2001:db8::1"},
			wantAlias: "2001:db8::1",
			wantDest:  "user@2001:db8::1",
		},
		{
			name:        "combined short flags with local forward",
			args:        []string{"ssh", "-NfL", "8080:localhost:80", "prod"},
			wantAlias:   "prod",
			wantDest:    "prod",
			wantForward: []string{"8080:localhost:80"},
		},
		{
			name:        "combined short flags with attached dynamic forward",
			args:        []string{"ssh", "-fND1080", "prod"},
			wantAlias:   "prod",
			wantDest:    "prod",
			wantForward: []string{"1080"},
		},
		{
			name:      "combined short flags with port option",
			args:      []string{"ssh", "-4p", "2222", "prod"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:      "ssh uri without user",
			args:      []string{"ssh", "ssh://example.com:2222"},
			wantAlias: "example.com",
			wantDest:  "ssh://example.com:2222",
		},
		{
			name:        "post-host local forward",
			args:        []string{"ssh", "prod", "-L", "8080:localhost:80"},
			wantAlias:   "prod",
			wantDest:    "prod",
			wantForward: []string{"8080:localhost:80"},
		},
		{
			name:        "post-host dynamic forward with no-command flag",
			args:        []string{"ssh", "prod", "-D", "1080", "-N"},
			wantAlias:   "prod",
			wantDest:    "prod",
			wantForward: []string{"1080"},
		},
		{
			name:        "pre and post host forwards",
			args:        []string{"ssh", "-L", "8080:localhost:80", "prod", "-R", "9000:localhost:9000"},
			wantAlias:   "prod",
			wantDest:    "prod",
			wantForward: []string{"8080:localhost:80", "9000:localhost:9000"},
		},
		{
			name:      "remote command flags after host are not parsed as ssh forwards",
			args:      []string{"ssh", "prod", "ls", "-L", "/tmp"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
		{
			name:      "double dash after host stops ssh option parsing",
			args:      []string{"ssh", "prod", "--", "-L", "8080:localhost:80"},
			wantAlias: "prod",
			wantDest:  "prod",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseSSHProcess(processInfo{
				PID:     12345,
				Args:    tt.args,
				Command: strings.Join(tt.args, " "),
			})
			if !ok {
				t.Fatalf("parseSSHProcess() ok = false, want true")
			}
			if got.Alias != tt.wantAlias {
				t.Fatalf("Alias = %q, want %q", got.Alias, tt.wantAlias)
			}
			if got.Destination != tt.wantDest {
				t.Fatalf("Destination = %q, want %q", got.Destination, tt.wantDest)
			}
			if !slices.Equal(got.Forwards, tt.wantForward) {
				t.Fatalf("Forwards = %#v, want %#v", got.Forwards, tt.wantForward)
			}
		})
	}
}

func TestParseSSHProcessRejectsNonSessions(t *testing.T) {
	tests := [][]string{
		nil,
		{"ssh-agent"},
		{"scp", "file", "prod:/tmp"},
		{"ssh"},
		{"ssh", "-G", "prod"},
		{"ssh", "-V"},
		{"ssh", "prod", "-G"},
	}

	for _, args := range tests {
		if got, ok := parseSSHProcess(processInfo{PID: 12345, Args: args}); ok {
			t.Fatalf("parseSSHProcess(%#v) = %#v, true; want false", args, got)
		}
	}
}

func TestParseProcessLine(t *testing.T) {
	proc, ok := parseProcessLine("  4321   /usr/bin/ssh -F /tmp/config -L 8080:localhost:80 prod  ")
	if !ok {
		t.Fatal("parseProcessLine() ok = false, want true")
	}
	wantArgs := []string{"/usr/bin/ssh", "-F", "/tmp/config", "-L", "8080:localhost:80", "prod"}
	if proc.PID != 4321 || !slices.Equal(proc.Args, wantArgs) {
		t.Fatalf("parseProcessLine() = %+v, want PID=4321 Args=%#v", proc, wantArgs)
	}

	for _, invalid := range []string{"", "12345", "not-a-pid ssh prod"} {
		if got, ok := parseProcessLine(invalid); ok {
			t.Fatalf("parseProcessLine(%q) = %+v, true; want false", invalid, got)
		}
	}
}

func TestParseDarwinProcArgs2(t *testing.T) {
	buildProcArgs2 := func(argc uint32, execPath string, padding int, argv []string, envp []string) []byte {
		var buf bytes.Buffer
		var count [4]byte
		binary.NativeEndian.PutUint32(count[:], argc)
		buf.Write(count[:])
		buf.WriteString(execPath)
		buf.WriteByte(0)
		for i := 0; i < padding; i++ {
			buf.WriteByte(0)
		}
		for _, arg := range argv {
			buf.WriteString(arg)
			buf.WriteByte(0)
		}
		for _, env := range envp {
			buf.WriteString(env)
			buf.WriteByte(0)
		}
		return buf.Bytes()
	}

	wantArgs := []string{
		"/usr/bin/ssh",
		"-F",
		"/Users/alice smith/.ssh/config",
		"-o",
		"ServerAliveInterval 60",
		"-L",
		"8080:localhost:80",
		"prod",
	}
	raw := buildProcArgs2(uint32(len(wantArgs)), "/usr/bin/ssh", 3, wantArgs, []string{"HOME=/Users/alice smith", "TERM=xterm"})
	gotArgs, ok := parseDarwinProcArgs2(raw)
	if !ok {
		t.Fatal("parseDarwinProcArgs2() ok = false, want true")
	}
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("parseDarwinProcArgs2() = %#v, want %#v", gotArgs, wantArgs)
	}

	session, ok := parseSSHProcess(processInfo{PID: 7777, Args: gotArgs, Command: strings.Join(gotArgs, " ")})
	if !ok || session.Alias != "prod" || session.Destination != "prod" || !slices.Equal(session.Forwards, []string{"8080:localhost:80"}) {
		t.Fatalf("parseSSHProcess(darwin procargs2) = %+v, %v", session, ok)
	}

	// Reject truncated, zero-argc, or malformed buffers.
	for _, bad := range [][]byte{
		nil,
		{1, 0},
		{0, 0, 0, 0, 's', 's', 'h', 0},
		{1, 0, 0, 0, 's', 's', 'h'},
		{1, 0, 0, 0, 's', 's', 'h', 0, 0, 0},
	} {
		if args, ok := parseDarwinProcArgs2(bad); ok {
			t.Fatalf("parseDarwinProcArgs2(%v) = %#v, true; want false", bad, args)
		}
	}

	if runtime.GOOS == "darwin" {
		if _, err := listProcesses(); err != nil {
			t.Fatalf("darwin listProcesses() error = %v", err)
		}
	}
}

func TestParseWindowsSSHCommandLine(t *testing.T) {
	cmdLine := `"C:\Windows\System32\OpenSSH\ssh.exe" -F "C:\Users\Alice Smith\.ssh\config" -L 8080:localhost:80 prod`
	args := splitWindowsCommandLine(cmdLine)
	session, ok := parseSSHProcess(processInfo{
		PID:     4242,
		Args:    args,
		Command: cmdLine,
	})
	if !ok {
		t.Fatalf("parseSSHProcess() ok = false for Windows ssh.exe; args=%q", args)
	}
	if session.Alias != "prod" || session.Destination != "prod" || !slices.Equal(session.Forwards, []string{"8080:localhost:80"}) {
		t.Fatalf("unexpected Windows session: %+v", session)
	}
}
