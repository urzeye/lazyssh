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

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/urzeye/lazyssh/internal/adapters/cli"
	"github.com/urzeye/lazyssh/internal/adapters/ui"
	"github.com/urzeye/lazyssh/internal/core/ports"
)

func TestRootCommandRoutingAndDisambiguation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(sshDir, "config")
	cfgData := "Host list\n    HostName 10.0.0.1\nHost prod\n    HostName 10.0.0.2\n"
	if err := os.WriteFile(cfgPath, []byte(cfgData), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("positional filter routes to TUI", func(t *testing.T) {
		var gotFilter string
		cmd := newRootCommandWithRunners(func(_ *zap.SugaredLogger, _ ports.ServerService, opts ui.Options) error {
			gotFilter = opts.InitialFilter
			return nil
		}, nil)
		cmd.SetArgs([]string{"prod"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute(prod) error = %v", err)
		}
		if gotFilter != "prod" {
			t.Fatalf("InitialFilter = %q, want prod", gotFilter)
		}
	})

	t.Run("-f list disambiguates subcommand name into TUI filter", func(t *testing.T) {
		var gotFilter string
		cmd := newRootCommandWithRunners(func(_ *zap.SugaredLogger, _ ports.ServerService, opts ui.Options) error {
			gotFilter = opts.InitialFilter
			return nil
		}, nil)
		cmd.SetArgs([]string{"-f", "list"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute(-f list) error = %v", err)
		}
		if gotFilter != "list" {
			t.Fatalf("InitialFilter = %q, want list", gotFilter)
		}
	})

	t.Run("-- list disambiguates subcommand name into TUI filter", func(t *testing.T) {
		var gotFilter string
		cmd := newRootCommandWithRunners(func(_ *zap.SugaredLogger, _ ports.ServerService, opts ui.Options) error {
			gotFilter = opts.InitialFilter
			return nil
		}, nil)
		cmd.SetArgs([]string{"--", "list"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute(-- list) error = %v", err)
		}
		if gotFilter != "list" {
			t.Fatalf("InitialFilter = %q, want list", gotFilter)
		}
	})

	t.Run("-c list connects directly to host named list", func(t *testing.T) {
		var gotAlias string
		cmd := newRootCommandWithRunners(nil, func(_ ports.ServerService, alias string) error {
			gotAlias = alias
			return nil
		})
		cmd.SetArgs([]string{"-c", "list"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("Execute(-c list) error = %v", err)
		}
		if gotAlias != "list" {
			t.Fatalf("connect alias = %q, want list", gotAlias)
		}
	})

	t.Run("--json rejected on root TUI and -c paths", func(t *testing.T) {
		for _, args := range [][]string{
			{"--json"},
			{"--json", "prod"},
			{"-c", "prod", "--json"},
		} {
			cmd := newRootCommandWithRunners(func(_ *zap.SugaredLogger, _ ports.ServerService, _ ui.Options) error {
				t.Fatalf("TUI should not run for %v", args)
				return nil
			}, func(_ ports.ServerService, _ string) error {
				t.Fatalf("connect should not run for %v", args)
				return nil
			})
			cmd.SetArgs(args)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "--json is only supported on subcommands") {
				t.Fatalf("args %v: got err=%v, want --json error", args, err)
			}
		}
	})

	t.Run("persistent flags work before and after subcommand", func(t *testing.T) {
		for _, args := range [][]string{
			{"--json", "--sshconfig", cfgPath, "list"},
			{"list", "--json", "--sshconfig", cfgPath},
		} {
			cmd := newRootCommand()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("args %v failed: %v", args, err)
			}
			var items []cli.ServerSummary
			if err := json.Unmarshal(out.Bytes(), &items); err != nil {
				t.Fatalf("args %v invalid JSON %q: %v", args, out.String(), err)
			}
			if len(items) != 2 {
				t.Fatalf("args %v len = %d, want 2", args, len(items))
			}
		}
	})

	t.Run("completion command is hidden from help", func(t *testing.T) {
		cmd := newRootCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"--help"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "\n  completion ") {
			t.Fatalf("help should hide completion command:\n%s", out.String())
		}
	})
}

func TestHeadlessSubcommandsWorkWithUnwritableHome(t *testing.T) {
	tmp := t.TempDir()
	blockingFile := filepath.Join(tmp, "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", blockingFile)
	t.Setenv("USERPROFILE", blockingFile)

	cfgPath := filepath.Join(tmp, "ssh_config")
	if err := os.WriteFile(cfgPath, []byte("Host sandbox\n    HostName 10.9.0.1\n    User agent\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := newRootCommand()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--sshconfig", cfgPath, "--ssh-config-readonly", "list", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("readonly list with unwritable HOME failed: %v", err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("expected empty stderr, got %q", errBuf.String())
	}
	var items []cli.ServerSummary
	if err := json.Unmarshal(out.Bytes(), &items); err != nil {
		t.Fatalf("invalid JSON %q: %v", out.String(), err)
	}
	if len(items) != 1 || items[0].Alias != "sandbox" || !items[0].Readonly {
		t.Fatalf("unexpected items: %+v", items)
	}

	// Also verify chmod 0000 (EACCES) HOME directory on non-root Unix.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		noPermHome := filepath.Join(tmp, "chmod0000-home")
		if err := os.MkdirAll(noPermHome, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(noPermHome, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(noPermHome, 0o700) })

		t.Setenv("HOME", noPermHome)
		t.Setenv("USERPROFILE", noPermHome)

		cmd2 := newRootCommand()
		var out2, errBuf2 bytes.Buffer
		cmd2.SetOut(&out2)
		cmd2.SetErr(&errBuf2)
		cmd2.SetArgs([]string{"--sshconfig", cfgPath, "--ssh-config-readonly", "list", "--json"})
		if err := cmd2.Execute(); err != nil {
			t.Fatalf("readonly list with chmod 0000 HOME failed: %v", err)
		}
		if errBuf2.Len() != 0 {
			t.Fatalf("expected empty stderr with chmod 0000 HOME, got %q", errBuf2.String())
		}
	}
}

func TestHandleCommandErrorSilentExitCode(t *testing.T) {
	var stderr bytes.Buffer
	if code := handleCommandError(&cli.ExitCodeError{Code: 1}, &stderr); code != 1 {
		t.Fatalf("handleCommandError(ExitCodeError) = %d, want 1", code)
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr for ExitCodeError, got %q", stderr.String())
	}
}

func TestHeadlessE2EHelper(_ *testing.T) {
	if os.Getenv("LAZYSSH_E2E_RUN") != "1" {
		return
	}
	rawArgs := os.Getenv("LAZYSSH_E2E_ARGS")
	var args []string
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cmd := newRootCommand()
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		os.Exit(handleCommandError(err, os.Stderr))
	}
	os.Exit(0)
}

func runE2EProcess(
	t *testing.T,
	home string,
	extraEnv []string,
	stdin string,
	args ...string,
) (stdout, stderr string, exitCode int) {
	t.Helper()
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHeadlessE2EHelper$")
	env := append(os.Environ(),
		"LAZYSSH_E2E_RUN=1",
		"LAZYSSH_E2E_ARGS="+string(encoded),
		"HOME="+home,
		"USERPROFILE="+home,
	)
	env = append(env, extraEnv...)
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	exitCode = 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to run subprocess: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func TestHeadlessSubprocessE2E(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Open a local TCP listener for reachable ping, and grab+close another port for fast unreachable ping.
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upLn.Close() }()
	_, upPort, _ := net.SplitHostPort(upLn.Addr().String())

	downLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, downPort, _ := net.SplitHostPort(downLn.Addr().String())
	_ = downLn.Close()

	cfgPath := filepath.Join(sshDir, "config")
	cfgContent := fmt.Sprintf(
		"Host up-box\n    HostName 127.0.0.1\n    Port %s\n\nHost down-box\n    HostName 127.0.0.1\n    Port %s\n",
		upPort, downPort,
	)
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. list --json succeeds with clean JSON stdout and zero stderr.
	stdout, stderr, code := runE2EProcess(t, home, nil, "", "--sshconfig", cfgPath, "list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --json code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	var listItems []cli.ServerSummary
	if err := json.Unmarshal([]byte(stdout), &listItems); err != nil || len(listItems) != 2 {
		t.Fatalf("list --json stdout=%q err=%v", stdout, err)
	}

	// 2. show missing --json fails with exit 1, strictly 0-byte stdout, error on stderr.
	stdout, stderr, code = runE2EProcess(t, home, nil, "", "--sshconfig", cfgPath, "show", "missing", "--json")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "missing") {
		t.Fatalf("show missing code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// 3. ping reachable --json -> exit 0, valid JSON, empty stderr.
	stdout, stderr, code = runE2EProcess(t, home, nil, "", "--sshconfig", cfgPath, "ping", "up-box", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ping up --json code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	var pr cli.PingResult
	if err := json.Unmarshal([]byte(stdout), &pr); err != nil || !pr.Reachable {
		t.Fatalf("ping up result=%+v err=%v stdout=%q", pr, err, stdout)
	}

	// 4. ping unreachable --json -> exit 1, valid single-line JSON on stdout, strictly empty stderr.
	stdout, stderr, code = runE2EProcess(t, home, nil, "", "--sshconfig", cfgPath, "ping", "down-box", "--json")
	if code != 1 || stderr != "" {
		t.Fatalf("ping down --json code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	var prDown cli.PingResult
	if err := json.Unmarshal([]byte(stdout), &prDown); err != nil || prDown.Reachable || prDown.Error == "" {
		t.Fatalf("ping down result=%+v err=%v stdout=%q", prDown, err, stdout)
	}

	// 5. LAZYSSH_SSH_CONFIG_READONLY=1 blocks add with exit 1 and 0-byte stdout.
	stdout, stderr, code = runE2EProcess(
		t, home, []string{"LAZYSSH_SSH_CONFIG_READONLY=1"}, "",
		"--sshconfig", cfgPath, "add", "blocked", "--host", "10.0.0.1", "--json",
	)
	if code != 1 || stdout != "" || !strings.Contains(stderr, "read-only") {
		t.Fatalf("readonly env add code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// 6. Full write flow: import --stdin -> edit -> remove.
	stdout, stderr, code = runE2EProcess(
		t, home, nil, "ssh -p 2222 deploy@10.0.8.8",
		"--sshconfig", cfgPath, "import", "--stdin", "--alias", "e2e-box", "--tag", "ci", "--json",
	)
	if code != 0 || stderr != "" {
		t.Fatalf("e2e import code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	stdout, stderr, code = runE2EProcess(
		t, home, nil, "",
		"--sshconfig", cfgPath, "edit", "e2e-box", "--user", "ops", "--json",
	)
	if code != 0 || stderr != "" {
		t.Fatalf("e2e edit code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	var mut cli.MutationResult
	if err := json.Unmarshal([]byte(stdout), &mut); err != nil || mut.Server.User != "ops" || len(mut.Server.Tags) != 1 {
		t.Fatalf("e2e edit result=%+v err=%v", mut, err)
	}
	stdout, stderr, code = runE2EProcess(t, home, nil, "", "--sshconfig", cfgPath, "remove", "e2e-box", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("e2e remove code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}

	// 7. Missing HOME allows readonly list on explicit --sshconfig, but blocks add before writing new config.
	noHomeDir := t.TempDir()
	newCfgPath := filepath.Join(noHomeDir, "should-not-exist-config")
	filteredEnv := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "USERPROFILE=") ||
			strings.HasPrefix(kv, "HOMEDRIVE=") || strings.HasPrefix(kv, "HOMEPATH=") {
			continue
		}
		filteredEnv = append(filteredEnv, kv)
	}
	runNoHome := func(args ...string) (string, string, int) {
		encoded, encErr := json.Marshal(args)
		if encErr != nil {
			t.Fatal(encErr)
		}
		sub := exec.Command(os.Args[0], "-test.run=^TestHeadlessE2EHelper$")
		sub.Env = append(append([]string(nil), filteredEnv...), "LAZYSSH_E2E_RUN=1", "LAZYSSH_E2E_ARGS="+string(encoded))
		var o, e bytes.Buffer
		sub.Stdout = &o
		sub.Stderr = &e
		runErr := sub.Run()
		c := 0
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) {
				c = exitErr.ExitCode()
			} else {
				t.Fatalf("no-home subprocess error: %v", runErr)
			}
		}
		return o.String(), e.String(), c
	}

	stdout, stderr, code = runNoHome("--sshconfig", cfgPath, "--ssh-config-readonly", "list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("no-home readonly list code=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	stdout, stderr, code = runNoHome("--sshconfig", newCfgPath, "add", "nohome", "--host", "10.0.0.9", "--json")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "home directory") {
		t.Fatalf("no-home add code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if _, statErr := os.Stat(newCfgPath); !os.IsNotExist(statErr) {
		t.Fatalf("no-home add created partial config file %s", newCfgPath)
	}
}
