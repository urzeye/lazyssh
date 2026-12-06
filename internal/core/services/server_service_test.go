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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"go.uber.org/zap"
)

type mockServerRepository struct {
	servers  []domain.Server
	recorded *[]string
}

func (m mockServerRepository) ListServers() ([]domain.Server, error) {
	cloned := make([]domain.Server, len(m.servers))
	copy(cloned, m.servers)
	return cloned, nil
}

func (m mockServerRepository) GetHostConfig(server domain.Server) (domain.Server, error) {
	return server, nil
}

func (m mockServerRepository) UpdateServer(server domain.Server, newServer domain.Server) error {
	return nil
}

func (m mockServerRepository) AddServer(server domain.Server) error {
	return nil
}

func (m mockServerRepository) DeleteServer(server domain.Server) error {
	return nil
}

func (m mockServerRepository) SetPinned(alias string, pinned bool) error {
	return nil
}

func (m mockServerRepository) UpdateTags(server domain.Server, tags []string) error {
	return nil
}

func (m mockServerRepository) RecordSSH(alias string) error {
	if m.recorded != nil {
		*m.recorded = append(*m.recorded, alias)
	}
	return nil
}

func (m mockServerRepository) GetConfigFile() string {
	return "/tmp/test-config"
}

func (m mockServerRepository) IsReadOnly() bool {
	return false
}

func TestListServersRanksFuzzyMatches(t *testing.T) {
	service := NewServerService(zap.NewNop().Sugar(), mockServerRepository{
		servers: []domain.Server{
			{Alias: "prod-api", Host: "10.0.0.1"},
			{Alias: "pa", Host: "10.0.0.2"},
			{Alias: "staging", Host: "10.0.0.3"},
			{Alias: "db-admin", Host: "10.0.0.4", Tags: []string{"postgres", "primary"}},
		},
	})

	servers, err := service.ListServers("pa")
	if err != nil {
		t.Fatalf("ListServers() error = %v", err)
	}

	if len(servers) < 2 {
		t.Fatalf("ListServers() returned %d matches, want at least 2", len(servers))
	}
	if servers[0].Alias != "pa" {
		t.Fatalf("top ranked alias = %q, want %q", servers[0].Alias, "pa")
	}
	if servers[1].Alias != "prod-api" {
		t.Fatalf("second ranked alias = %q, want %q", servers[1].Alias, "prod-api")
	}

	tagMatches, err := service.ListServers("pst")
	if err != nil {
		t.Fatalf("ListServers() error = %v", err)
	}
	if len(tagMatches) == 0 || tagMatches[0].Alias != "db-admin" {
		t.Fatalf("tag-based fuzzy search should match db-admin first, got %#v", tagMatches)
	}
}

func TestListServersKeepsPinnedFirstWithoutQuery(t *testing.T) {
	now := time.Now()
	service := NewServerService(zap.NewNop().Sugar(), mockServerRepository{
		servers: []domain.Server{
			{Alias: "beta"},
			{Alias: "alpha", PinnedAt: now},
			{Alias: "gamma", PinnedAt: now.Add(-time.Hour)},
		},
	})

	servers, err := service.ListServers("")
	if err != nil {
		t.Fatalf("ListServers() error = %v", err)
	}

	if len(servers) != 3 {
		t.Fatalf("ListServers() returned %d servers, want 3", len(servers))
	}
	if servers[0].Alias != "alpha" || servers[1].Alias != "gamma" || servers[2].Alias != "beta" {
		t.Fatalf("unexpected order: %#v", servers)
	}
}

func TestFuzzyScoreRejectsNonSubsequence(t *testing.T) {
	if score := fuzzyScore("xyz", "prod-api"); score != 0 {
		t.Fatalf("fuzzyScore() = %d, want 0", score)
	}
}

func TestFuzzyScoreClampsPositiveForDistantSubsequenceAndScoresItemsIndividually(t *testing.T) {
	// Subsequence far into a long value with large gaps previously yielded a negative score.
	longHost := "zzzzzzzzzzzzzzzzzzzzzzzzza01234567890123456789c"
	if score := fuzzyScore("ac", longHost); score < 1 {
		t.Fatalf("fuzzyScore(distant subsequence) = %d, want >= 1", score)
	}

	service := NewServerService(zap.NewNop().Sugar(), mockServerRepository{
		servers: []domain.Server{
			{Alias: "long-box", Host: longHost},
			{Alias: "multi-tag", Host: "10.0.0.2", Tags: []string{"alpha-long-prefix-tag", "beta-prod"}},
			{Alias: "cross-tag", Host: "10.0.0.3", Tags: []string{"foo", "bar"}},
		},
	})

	matches, err := service.ListServers("ac")
	if err != nil {
		t.Fatalf("ListServers(ac) error = %v", err)
	}
	if len(matches) != 1 || matches[0].Alias != "long-box" {
		t.Fatalf("ListServers(ac) = %+v, want long-box", matches)
	}

	// Scoring tags individually should give a high boundary score to later tags
	// without joining tags into a single string that allows false cross-tag matches.
	if score := computeServerScore(domain.Server{Alias: "x", Tags: []string{"very-long-first-tag-name", "db"}}, "db"); score != fuzzyScore("db", "db") {
		t.Fatalf("later tag score = %d, want exact item score %d", score, fuzzyScore("db", "db"))
	}
	crossMatches, err := service.ListServers("fob")
	if err != nil {
		t.Fatalf("ListServers(fob) error = %v", err)
	}
	if len(crossMatches) != 0 {
		t.Fatalf("ListServers(fob) unexpectedly matched across joined tags: %+v", crossMatches)
	}
}

func TestValidateServerRejectsLeadingHyphenAlias(t *testing.T) {
	err := validateServer(domain.Server{Alias: "-oProxyCommand=id", Host: "192.0.2.1"})
	if err == nil {
		t.Fatal("validateServer accepted alias starting with hyphen")
	}
}

func TestValidateServerHostNameRules(t *testing.T) {
	validHosts := []string{
		"",
		"192.0.2.1",
		"2001:db8::1",
		"fe80::1%en0",
		"%h.internal",
		"%n",
		"bad_host",
		"app.example.com.",
	}
	for _, host := range validHosts {
		if err := validateServer(domain.Server{Alias: "prod", Host: host, User: "ops"}); err != nil {
			t.Errorf("validateServer(Host=%q) = %v, want nil", host, err)
		}
	}

	invalidHosts := []string{
		"   ",
		"bad host",
		"host\nUser root",
		"host\tfoo",
		"host\x00",
		".",
		".example.com",
		"example..com",
		"app.example.com..",
		"-bad.example.com",
		"bad-.example.com",
		"bad$host",
	}
	for _, invalid := range invalidHosts {
		if err := validateServer(domain.Server{Alias: "prod", Host: invalid}); err == nil {
			t.Errorf("validateServer accepted invalid host %q", invalid)
		}
	}
}

func TestCommandHelper(_ *testing.T) {
	mode := os.Getenv("LAZYSSH_TEST_CMD_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "resolve":
		fmt.Println("hostname 127.0.0.1")
		fmt.Println("port " + os.Getenv("LAZYSSH_TEST_PORT"))
		os.Exit(0)
	case "exit":
		code, err := strconv.Atoi(os.Getenv("LAZYSSH_TEST_EXIT_CODE"))
		if err != nil {
			os.Exit(1)
		}
		os.Exit(code)
	case "forward-fail":
		_, _ = fmt.Fprintln(os.Stderr, "bind [127.0.0.1]:8080: Address already in use")
		os.Exit(255)
	case "forward-hold":
		time.Sleep(5 * time.Second)
		os.Exit(0)
	}
	os.Exit(0)
}

func TestSSHRecordsMetadataByExitCodeAndUsesNativeStdio(t *testing.T) {
	tests := []struct {
		name       string
		exitCode   int
		launchFail bool
		wantRecord bool
		wantErr    bool
	}{
		{name: "exit 0 records ssh", exitCode: 0, wantRecord: true, wantErr: false},
		{name: "remote exit 1 records ssh and returns exit code", exitCode: 1, wantRecord: true, wantErr: true},
		{name: "remote exit 130 records ssh and returns exit code", exitCode: 130, wantRecord: true, wantErr: true},
		{name: "ssh client exit 255 skips recording", exitCode: 255, wantRecord: false, wantErr: true},
		{name: "launch failure skips recording", launchFail: true, wantRecord: false, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var recorded []string
			svc := NewServerService(zap.NewNop().Sugar(), mockServerRepository{recorded: &recorded}).(*serverService)
			var lastCmd *exec.Cmd
			svc.sshCommand = func(args ...string) *exec.Cmd {
				if tt.launchFail {
					lastCmd = exec.Command("/nonexistent-lazyssh-ssh-binary", args...)
					return lastCmd
				}
				cmd := exec.Command(os.Args[0], "-test.run=^TestCommandHelper$")
				cmd.Env = append(os.Environ(),
					"LAZYSSH_TEST_CMD_HELPER=exit",
					"LAZYSSH_TEST_EXIT_CODE="+strconv.Itoa(tt.exitCode),
				)
				lastCmd = cmd
				return cmd
			}

			err := svc.SSH("prod")
			if (err != nil) != tt.wantErr {
				t.Fatalf("SSH() err = %v, wantErr = %v", err, tt.wantErr)
			}
			if lastCmd.Stdin != os.Stdin || lastCmd.Stdout != os.Stdout || lastCmd.Stderr != os.Stderr || lastCmd.WaitDelay != 0 {
				t.Fatalf("SSH did not attach native stdio without WaitDelay")
			}
			if tt.wantErr && !tt.launchFail {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != tt.exitCode {
					t.Fatalf("SSH() err = %v, want exit code %d", err, tt.exitCode)
				}
			}
			if gotRecorded := len(recorded) == 1 && recorded[0] == "prod"; gotRecorded != tt.wantRecord {
				t.Fatalf("recorded = %v, wantRecord = %v", recorded, tt.wantRecord)
			}

			// Verify SSHWithArgs follows the same exit-code recording policy.
			recorded = nil
			err = svc.SSHWithArgs("prod", []string{"-L", "8080:localhost:80"})
			if (err != nil) != tt.wantErr {
				t.Fatalf("SSHWithArgs() err = %v, wantErr = %v", err, tt.wantErr)
			}
			if gotRecorded := len(recorded) == 1 && recorded[0] == "prod"; gotRecorded != tt.wantRecord {
				t.Fatalf("SSHWithArgs recorded = %v, wantRecord = %v", recorded, tt.wantRecord)
			}
		})
	}
}

func TestStartForwardAndStopForwarding(t *testing.T) {
	t.Run("immediate failure returns stderr summary and cleans tracking", func(t *testing.T) {
		svc := NewServerService(zap.NewNop().Sugar(), mockServerRepository{}).(*serverService)
		var gotArgs []string
		svc.sshCommand = func(args ...string) *exec.Cmd {
			gotArgs = slices.Clone(args)
			cmd := exec.Command(os.Args[0], "-test.run=^TestCommandHelper$")
			cmd.Env = append(os.Environ(), "LAZYSSH_TEST_CMD_HELPER=forward-fail")
			return cmd
		}

		pid, err := svc.StartForward("prod", []string{"-L", "8080:localhost:80"})
		if err == nil {
			t.Fatalf("StartForward() succeeded with pid %d, want error", pid)
		}
		if !strings.Contains(err.Error(), "Address already in use") {
			t.Fatalf("StartForward() error = %q, want stderr summary", err.Error())
		}
		if svc.IsForwarding("prod") {
			t.Fatal("IsForwarding(prod) = true after immediate failure, want false")
		}
		wantArgs := []string{
			"-o", "BatchMode=yes",
			"-o", "ExitOnForwardFailure=yes",
			"-L", "8080:localhost:80",
			"-F", "/tmp/test-config",
			"-N", "--", "prod",
		}
		if !slices.Equal(gotArgs, wantArgs) {
			t.Fatalf("StartForward args = %#v, want %#v", gotArgs, wantArgs)
		}
	})

	t.Run("running forward stays tracked and StopForwarding tolerates already-exited process", func(t *testing.T) {
		svc := NewServerService(zap.NewNop().Sugar(), mockServerRepository{}).(*serverService)
		svc.sshCommand = func(args ...string) *exec.Cmd {
			cmd := exec.Command(os.Args[0], "-test.run=^TestCommandHelper$")
			cmd.Env = append(os.Environ(), "LAZYSSH_TEST_CMD_HELPER=forward-hold")
			return cmd
		}

		pid, err := svc.StartForward("prod", []string{"-D", "1080"})
		if err != nil || pid <= 0 {
			t.Fatalf("StartForward() = (%d, %v), want positive pid and nil err", pid, err)
		}
		if !svc.IsForwarding("prod") {
			t.Fatal("IsForwarding(prod) = false while forward is running")
		}
		if err := svc.StopForwarding("prod"); err != nil {
			t.Fatalf("StopForwarding(prod) error = %v", err)
		}
		if svc.IsForwarding("prod") {
			t.Fatal("IsForwarding(prod) = true after StopForwarding")
		}

		// Simulate race where tracked process already exited before StopForwarding runs.
		exited := exec.Command(os.Args[0], "-test.run=^TestCommandHelper$")
		exited.Env = append(os.Environ(), "LAZYSSH_TEST_CMD_HELPER=exit", "LAZYSSH_TEST_EXIT_CODE=0")
		if err := exited.Run(); err != nil {
			t.Fatalf("run exited helper: %v", err)
		}
		svc.fwMu.Lock()
		svc.forwards["raced"] = []*os.Process{exited.Process}
		svc.fwMu.Unlock()

		if err := svc.StopForwarding("raced"); err != nil {
			t.Fatalf("StopForwarding(raced) error = %v, want nil for already-finished process", err)
		}
	})
}
