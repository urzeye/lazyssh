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

package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/urzeye/lazyssh/internal/adapters/cli"
	"github.com/urzeye/lazyssh/internal/adapters/data/ssh_config_file"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"github.com/urzeye/lazyssh/internal/core/services"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

type testEnv struct {
	home       string
	configPath string
	metaPath   string
	backupDir  string
}

func newTestEnv(t *testing.T, configContent string) *testEnv {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(sshDir, "config")
	if err := os.WriteFile(cfgPath, []byte(configContent), 0o600); err != nil {
		t.Fatal(err)
	}
	return &testEnv{
		home:       home,
		configPath: cfgPath,
		metaPath:   filepath.Join(home, ".lazyssh", "metadata.json"),
		backupDir:  filepath.Join(home, ".lazyssh", "backups"),
	}
}

func (e *testEnv) run(t *testing.T, args []string, stdin string, readOnly bool, writePath string) (stdout, stderr string, err error) {
	t.Helper()
	log := zap.NewNop().Sugar()
	var repo ports.ServerRepository
	if readOnly {
		repo = ssh_config_file.NewReadOnlyRepository(log, e.configPath, e.metaPath)
	} else {
		repo = ssh_config_file.NewRepositoryWithWritePath(log, e.configPath, writePath, e.metaPath)
	}
	svc := services.NewServerService(log, repo)
	var validateAdd func() error
	if v, ok := repo.(interface{ ValidateAddTarget() error }); ok {
		validateAdd = v.ValidateAddTarget
	}
	return runWithService(svc, validateAdd, args, stdin)
}

func runWithService(svc ports.ServerService, validateAdd func() error, args []string, stdin string) (stdout, stderr string, err error) {
	opts := &cli.GlobalOptions{}
	root := &cobra.Command{Use: "lazyssh", SilenceErrors: true, SilenceUsage: true}
	root.PersistentFlags().BoolVar(&opts.JSON, "json", false, "")

	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetIn(strings.NewReader(stdin))

	cli.RegisterSubcommands(root, opts, func(cmd *cobra.Command, _ cli.GlobalOptions) (*cli.Runtime, error) {
		return &cli.Runtime{
			Service:           svc,
			ValidateAddTarget: validateAdd,
			ConfigFile:        svc.GetConfigFile(),
			Out:               cmd.OutOrStdout(),
			Err:               cmd.ErrOrStderr(),
			In:                cmd.InOrStdin(),
		}, nil
	})
	root.SetArgs(args)
	err = root.Execute()
	return outBuf.String(), errBuf.String(), err
}

func assertSingleLineJSON(t *testing.T, out string) {
	t.Helper()
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("JSON output missing trailing newline: %q", out)
	}
	trimmed := strings.TrimSuffix(out, "\n")
	if strings.Contains(trimmed, "\n") {
		t.Fatalf("JSON output must be single-line compact JSON, got:\n%s", out)
	}
	if !json.Valid([]byte(trimmed)) {
		t.Fatalf("invalid JSON output: %q", out)
	}
}

func TestSubcommandsHaveNoShortAliases(t *testing.T) {
	opts := &cli.GlobalOptions{}
	root := &cobra.Command{Use: "lazyssh"}
	cli.RegisterSubcommands(root, opts, func(_ *cobra.Command, _ cli.GlobalOptions) (*cli.Runtime, error) {
		return nil, errors.New("unused")
	})

	want := []string{"add", "edit", "import", "list", "pin", "ping", "remove", "sessions", "show", "tag"}
	got := make([]string, 0, len(root.Commands()))
	for _, sub := range root.Commands() {
		if len(sub.Aliases) > 0 {
			t.Fatalf("subcommand %q must not define aliases, got %v", sub.Name(), sub.Aliases)
		}
		got = append(got, sub.Name())
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("subcommands = %v, want %v", got, want)
	}
}

func TestListFilteringAndJSONContract(t *testing.T) {
	env := newTestEnv(t, `
Host prod web-prod
    HostName 10.0.0.1
    User deploy
    Port 2222
    IdentityFile ~/.ssh/id_prod

Host staging
    HostName 10.0.0.2
    User ops

Host *
    ServerAliveInterval 60
`)

	// Empty tag / filter returns empty JSON array [] (not null) and stderr notice in text mode.
	out, errOut, err := env.run(t, []string{"list", "nonexistent", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("list --json error = %v", err)
	}
	if out != "[]\n" || errOut != "" {
		t.Fatalf("empty list --json got out=%q err=%q, want []\\n", out, errOut)
	}

	out, errOut, err = env.run(t, []string{"list", "nonexistent"}, "", false, "")
	if err != nil {
		t.Fatalf("list text empty error = %v", err)
	}
	if out != "" || !strings.Contains(errOut, "No matching hosts.") {
		t.Fatalf("empty list text got out=%q err=%q", out, errOut)
	}

	// Tag and pin prod, then test combined filters.
	if _, _, err := env.run(t, []string{"tag", "prod", "--add", "Prod,Web"}, "", false, ""); err != nil {
		t.Fatalf("tag --add error = %v", err)
	}
	if _, _, err := env.run(t, []string{"pin", "prod"}, "", false, ""); err != nil {
		t.Fatalf("pin error = %v", err)
	}

	out, errOut, err = env.run(t, []string{"list", "--tag", "prod", "--tag", "web", "--pinned", "--writable-only", "--json"}, "", false, "")
	if err != nil || errOut != "" {
		t.Fatalf("filtered list --json error=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)

	var summaries []cli.ServerSummary
	if err := json.Unmarshal([]byte(out), &summaries); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(summaries) != 1 || summaries[0].Alias != "prod" {
		t.Fatalf("filtered list = %+v, want [prod]", summaries)
	}
	if !slices.Equal(summaries[0].Aliases, []string{"prod", "web-prod"}) {
		t.Fatalf("Aliases = %#v, want [prod web-prod]", summaries[0].Aliases)
	}
	if !summaries[0].Pinned || summaries[0].Readonly || summaries[0].LastSeen != "" {
		t.Fatalf("unexpected summary fields: %+v", summaries[0])
	}
	if strings.Contains(out, "last_seen") {
		t.Fatalf("zero LastSeen should be omitted from JSON: %s", out)
	}

	// Single-alias host omits aliases field; readonly and pinned booleans are always explicit.
	out, _, err = env.run(t, []string{"list", "staging", "--json"}, "", true, "")
	if err != nil {
		t.Fatalf("readonly list --json error = %v", err)
	}
	if strings.Contains(out, `"aliases"`) {
		t.Fatalf("single-alias host should omit aliases: %s", out)
	}
	if !strings.Contains(out, `"readonly":true`) || !strings.Contains(out, `"pinned":false`) {
		t.Fatalf("expected explicit readonly/pinned booleans: %s", out)
	}

	// Plain text table has headers and no ANSI escapes.
	out, errOut, err = env.run(t, []string{"list"}, "", false, "")
	if err != nil || errOut != "" {
		t.Fatalf("list text error=%v stderr=%q", err, errOut)
	}
	if !strings.Contains(out, "ALIAS") || !strings.Contains(out, "prod") || strings.Contains(out, "\x1b[") {
		t.Fatalf("unexpected list table:\n%s", out)
	}
}

func TestShowEffectiveVsDeclaredAndOptionsMap(t *testing.T) {
	env := newTestEnv(t, `
Host app app-alt
    HostName 10.0.1.5
    User appuser
    ProxyCommand ssh -W %h:%p gateway && true
    SendEnv LANG
    SetEnv FOO=bar

Host minimal
    HostName 10.0.1.6

Host *
    User defaultuser
    ServerAliveInterval 45
`)

	// Effective view via secondary alias includes inherited ServerAliveInterval and ssh_command.
	out, errOut, err := env.run(t, []string{"show", "app-alt", "--json"}, "", false, "")
	if err != nil || errOut != "" {
		t.Fatalf("show effective error=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)
	// Verify HTML chars like && are not escaped to \u0026.
	if strings.Contains(out, `\u0026`) {
		t.Fatalf("JSON unexpectedly HTML-escaped &&: %s", out)
	}

	var detail cli.ServerDetail
	if err := json.Unmarshal([]byte(out), &detail); err != nil {
		t.Fatalf("unmarshal detail: %v", err)
	}
	if detail.Alias != "app" || detail.Scope != "effective" || detail.SSHCommand == "" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if detail.Options["ServerAliveInterval"] != "45" {
		t.Fatalf("expected inherited ServerAliveInterval=45 in options, got %#v", detail.Options)
	}
	if _, hasHost := detail.Options["HostName"]; hasHost {
		t.Fatalf("first-class field HostName must not be duplicated in options: %#v", detail.Options)
	}

	// Declared view omits inherited ServerAliveInterval and ssh_command.
	out, _, err = env.run(t, []string{"show", "app", "--declared", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("show declared error = %v", err)
	}
	var declared cli.ServerDetail
	if err := json.Unmarshal([]byte(out), &declared); err != nil {
		t.Fatalf("unmarshal declared: %v", err)
	}
	if declared.Scope != "declared" || declared.SSHCommand != "" {
		t.Fatalf("declared detail mismatch: %+v", declared)
	}
	if _, inherited := declared.Options["ServerAliveInterval"]; inherited {
		t.Fatalf("declared view must not include inherited ServerAliveInterval: %#v", declared.Options)
	}

	// Minimal declared host has no extra options -> options key omitted completely.
	out, _, err = env.run(t, []string{"show", "minimal", "--declared", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("show minimal --declared error = %v", err)
	}
	if strings.Contains(out, `"options"`) {
		t.Fatalf("expected options key to be omitted when empty: %s", out)
	}

	// Text output shows Scope clearly.
	out, _, err = env.run(t, []string{"show", "app", "--declared"}, "", false, "")
	if err != nil {
		t.Fatalf("show text error = %v", err)
	}
	if !strings.Contains(out, "Scope: declared") || !strings.Contains(out, "Options:") {
		t.Fatalf("unexpected show text:\n%s", out)
	}

	// Fuzzy match is rejected; stdout must stay empty on error.
	out, _, err = env.run(t, []string{"show", "ap", "--json"}, "", false, "")
	if err == nil || out != "" {
		t.Fatalf("expected exact-match error with empty stdout, got err=%v out=%q", err, out)
	}
}

type fakeService struct {
	ports.ServerService
	servers       []domain.Server
	sessions      []domain.ActiveSession
	lastPingAlias string
	pingUp        bool
	pingDur       time.Duration
	pingErr       error
	sessionsE     error
}

func (f *fakeService) ListServers(string) ([]domain.Server, error) { return f.servers, nil }
func (f *fakeService) ListActiveSessions() ([]domain.ActiveSession, error) {
	return f.sessions, f.sessionsE
}

func (f *fakeService) Ping(s domain.Server) (bool, time.Duration, error) {
	f.lastPingAlias = s.Alias
	return f.pingUp, f.pingDur, f.pingErr
}
func (f *fakeService) GetConfigFile() string { return "/tmp/config" }

func TestPingAndSessionsContracts(t *testing.T) {
	svc := &fakeService{
		servers: []domain.Server{
			{Alias: "prod", Aliases: []string{"prod", "p1"}, Host: "10.0.0.1", Port: 2222},
		},
		sessions: []domain.ActiveSession{
			{PID: 101, Alias: "prod", Destination: "prod", Command: "ssh prod", Forwards: []string{"8080:localhost:80"}},
			{PID: 202, Alias: "dev", Destination: "dev", Command: "ssh dev"},
		},
	}

	// Reachable ping via secondary alias probes the requested alias and omits primary-derived host/port.
	svc.pingUp = true
	svc.pingDur = 12 * time.Millisecond
	svc.pingErr = nil

	out, errOut, err := runWithService(svc, nil, []string{"ping", "p1", "--json"}, "")
	if err != nil || errOut != "" {
		t.Fatalf("ping secondary --json err=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)
	var prSecondary cli.PingResult
	if err := json.Unmarshal([]byte(out), &prSecondary); err != nil {
		t.Fatal(err)
	}
	if svc.lastPingAlias != "p1" || !prSecondary.Reachable || prSecondary.Alias != "p1" || prSecondary.Host != "" || prSecondary.Port != 0 || prSecondary.LatencyMS != 12 {
		t.Fatalf("unexpected secondary PingResult: %+v (lastPingAlias=%q)", prSecondary, svc.lastPingAlias)
	}

	// Reachable ping via primary alias populates host and port.
	out, errOut, err = runWithService(svc, nil, []string{"ping", "prod", "--json"}, "")
	if err != nil || errOut != "" {
		t.Fatalf("ping primary --json err=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)
	var pr cli.PingResult
	if err := json.Unmarshal([]byte(out), &pr); err != nil {
		t.Fatal(err)
	}
	if svc.lastPingAlias != "prod" || !pr.Reachable || pr.Alias != "prod" || pr.Host != "10.0.0.1" || pr.Port != 2222 || pr.LatencyMS != 12 {
		t.Fatalf("unexpected primary PingResult: %+v (lastPingAlias=%q)", pr, svc.lastPingAlias)
	}

	out, errOut, err = runWithService(svc, nil, []string{"ping", "prod"}, "")
	if err != nil || errOut != "" || !strings.Contains(out, "prod: UP (12ms)") {
		t.Fatalf("ping reachable text out=%q err=%q errVal=%v", out, errOut, err)
	}

	// Unreachable ping: --json outputs valid JSON to stdout, empty stderr, ExitCodeError{Code:1}.
	svc.pingUp = false
	svc.pingDur = 5 * time.Millisecond
	svc.pingErr = errors.New("connection refused")

	out, errOut, err = runWithService(svc, nil, []string{"ping", "prod", "--json"}, "")
	var exitCodeErr *cli.ExitCodeError
	if !errors.As(err, &exitCodeErr) || exitCodeErr.Code != 1 {
		t.Fatalf("unreachable ping --json err = %v, want ExitCodeError{Code:1}", err)
	}
	if errOut != "" {
		t.Fatalf("unreachable ping --json stderr must be empty, got %q", errOut)
	}
	assertSingleLineJSON(t, out)
	var prDown cli.PingResult
	if err := json.Unmarshal([]byte(out), &prDown); err != nil {
		t.Fatal(err)
	}
	if prDown.Reachable || prDown.Error != "connection refused" {
		t.Fatalf("unexpected unreachable PingResult: %+v", prDown)
	}

	// Unreachable ping text: writes DOWN line to stderr, stdout empty, ExitCodeError{Code:1}.
	out, errOut, err = runWithService(svc, nil, []string{"ping", "prod"}, "")
	if !errors.As(err, &exitCodeErr) || exitCodeErr.Code != 1 || out != "" || !strings.Contains(errOut, "prod: DOWN (connection refused)") {
		t.Fatalf("unreachable ping text out=%q err=%q errVal=%v", out, errOut, err)
	}

	// Unknown alias ping: stdout empty, non-ExitCodeError error.
	out, _, err = runWithService(svc, nil, []string{"ping", "missing", "--json"}, "")
	if err == nil || errors.As(err, &exitCodeErr) || out != "" {
		t.Fatalf("missing alias ping out=%q err=%v", out, err)
	}

	// Sessions filtering and empty JSON array.
	out, errOut, err = runWithService(svc, nil, []string{"sessions", "--alias", "prod", "--json"}, "")
	if err != nil || errOut != "" {
		t.Fatalf("sessions --alias --json err=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)
	var sess []cli.ActiveSessionDTO
	if err := json.Unmarshal([]byte(out), &sess); err != nil {
		t.Fatal(err)
	}
	if len(sess) != 1 || sess[0].PID != 101 || sess[0].Alias != "prod" {
		t.Fatalf("sessions filtered = %+v", sess)
	}

	out, errOut, err = runWithService(svc, nil, []string{"sessions", "--alias", "none", "--json"}, "")
	if err != nil || errOut != "" || out != "[]\n" {
		t.Fatalf("empty sessions --json out=%q err=%q errVal=%v", out, errOut, err)
	}

	out, errOut, err = runWithService(svc, nil, []string{"sessions", "--alias", "none"}, "")
	if err != nil || out != "" || !strings.Contains(errOut, "No active SSH sessions.") {
		t.Fatalf("empty sessions text out=%q err=%q errVal=%v", out, errOut, err)
	}
}

func TestRealPingReachableWithLocalTCPListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	_, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	env := newTestEnv(t, fmt.Sprintf("Host local-probe\n    HostName 127.0.0.1\n    Port %s\n", portStr))
	out, errOut, err := env.run(t, []string{"ping", "local-probe", "--json"}, "", true, "")
	if err != nil || errOut != "" {
		t.Fatalf("real local ping error=%v stderr=%q", err, errOut)
	}
	var pr cli.PingResult
	if err := json.Unmarshal([]byte(out), &pr); err != nil {
		t.Fatal(err)
	}
	if !pr.Reachable {
		t.Fatalf("expected local TCP listener to be reachable: %+v", pr)
	}
}

func TestAddImportEditRemoveLifecycleAndGuards(t *testing.T) {
	env := newTestEnv(t, `
Host existing
    HostName 10.0.0.1

Host *
    User globaluser
    ServerAliveInterval 90
`)

	// 1. Add --dry-run must write nothing (no config edit, no metadata, no backups).
	origBytes, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, err := env.run(t, []string{
		"add", "api",
		"--host", "10.0.2.10",
		"--user", "deploy",
		"--port", "2222",
		"--identity", "~/.ssh/id_api",
		"--local-forward", "8080:localhost:80",
		"--tag", "prod,api",
		"-o", "Ciphers=aes256-gcm@openssh.com,chacha20-poly1305@openssh.com",
		"-o", "PubkeyAcceptedKeyTypes=ssh-ed25519",
		"--dry-run", "--json",
	}, "", false, "")
	if err != nil || errOut != "" {
		t.Fatalf("add --dry-run error=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)
	var addDry cli.MutationResult
	if err := json.Unmarshal([]byte(out), &addDry); err != nil {
		t.Fatal(err)
	}
	if !addDry.DryRun || addDry.Action != "added" || addDry.Server.Alias != "api" || addDry.Server.Scope != "declared" {
		t.Fatalf("unexpected add --dry-run result: %+v", addDry)
	}
	if addDry.Server.Options["Ciphers"] != "aes256-gcm@openssh.com,chacha20-poly1305@openssh.com" {
		t.Fatalf("Ciphers comma-separated value was mangled: %#v", addDry.Server.Options["Ciphers"])
	}
	afterDryBytes, _ := os.ReadFile(env.configPath)
	if !bytes.Equal(origBytes, afterDryBytes) {
		t.Fatal("add --dry-run modified ssh config")
	}
	if _, err := os.Stat(env.metaPath); !os.IsNotExist(err) {
		t.Fatal("add --dry-run created metadata.json")
	}
	if _, err := os.Stat(env.backupDir); !os.IsNotExist(err) {
		t.Fatal("add --dry-run created backup dir")
	}

	// 2. Real add persists tags, preserves commas in Ciphers, inserts before Host *.
	out, _, err = env.run(t, []string{
		"add", "api",
		"--host", "10.0.2.10",
		"--user", "deploy",
		"--port", "2222",
		"--tag", "prod",
		"--tag", "api",
		"-o", "Ciphers=aes256-gcm@openssh.com,chacha20-poly1305@openssh.com",
		"--json",
	}, "", false, "")
	if err != nil {
		t.Fatalf("add error = %v", err)
	}
	var addRes cli.MutationResult
	if err := json.Unmarshal([]byte(out), &addRes); err != nil {
		t.Fatal(err)
	}
	if addRes.DryRun || addRes.Server.Scope != "effective" || !slices.Equal(addRes.Server.Tags, []string{"prod", "api"}) {
		t.Fatalf("unexpected add result: %+v", addRes)
	}
	cfgText, _ := os.ReadFile(env.configPath)
	if bytes.Index(cfgText, []byte("Host api")) > bytes.Index(cfgText, []byte("Host *")) {
		t.Fatalf("expected Host api to be inserted before Host *:\n%s", cfgText)
	}

	// 3. Add conflict and validation checks.
	for _, badArgs := range [][]string{
		{"add", "dup", "--host", "10.0.0.1", "-o", "HostName=10.0.0.2"},
		{"add", "dup", "--port", "2222", "-o", "port=2200"},
		{"add", "dup", "-o", "ServerAliveInterval=30", "-o", "serveraliveinterval=60"},
		{"add", "dup", "-o", "PubkeyAcceptedAlgorithms=a", "-o", "PubkeyAcceptedKeyTypes=b"},
		{"add", "dup", "--port", "0"},
		{"add", "api", "--host", "10.0.0.9"},
	} {
		out, _, err := env.run(t, append(badArgs, "--json"), "", false, "")
		if err == nil || out != "" {
			t.Fatalf("expected failure and empty stdout for %v, got err=%v out=%q", badArgs, err, out)
		}
	}

	// 4. Import via --stdin and via "-" argument, plus --alias conflict refusal.
	out, _, err = env.run(t, []string{"import", "--stdin", "--alias", "imported-box", "--tag", "edge", "--json"}, "ssh -p 2200 -o IdentitiesOnly=yes ubuntu@10.0.9.9 'date +%Y'\n", false, "")
	if err != nil {
		t.Fatalf("import --stdin error = %v", err)
	}
	var impRes cli.MutationResult
	if err := json.Unmarshal([]byte(out), &impRes); err != nil {
		t.Fatal(err)
	}
	if impRes.Action != "imported" || impRes.Server.Alias != "imported-box" || impRes.Server.Port != 2200 || !slices.Equal(impRes.Server.Tags, []string{"edge"}) {
		t.Fatalf("unexpected import result: %+v", impRes)
	}
	if impRes.Server.Options["RemoteCommand"] != "date +%%Y" {
		t.Fatalf("RemoteCommand percent escaping lost: %#v", impRes.Server.Options)
	}

	// Explicit duplicate --alias must fail instead of auto-suffixing.
	if _, _, err := env.run(t, []string{"import", "-", "--alias", "imported-box"}, "ssh root@10.0.9.10", false, ""); err == nil {
		t.Fatal("expected duplicate --alias to fail")
	}

	// Auto uniqueAlias when --alias is omitted (first creates 10.0.9.10, second creates 10.0.9.10_2).
	if _, _, err := env.run(t, []string{"import", "-"}, "ssh root@10.0.9.10", false, ""); err != nil {
		t.Fatalf("first import via '-' error = %v", err)
	}
	out, _, err = env.run(t, []string{"import", "ssh root@10.0.9.10", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("second import error = %v", err)
	}
	var impRes2 cli.MutationResult
	if err := json.Unmarshal([]byte(out), &impRes2); err != nil {
		t.Fatal(err)
	}
	if impRes2.Server.Alias != "10.0.9.10_2" {
		t.Fatalf("expected uniqueAlias 10.0.9.10_2, got %q", impRes2.Server.Alias)
	}

	// 5. Edit patches only host-local directives (does not bake Host * defaults) and preserves tags.
	if _, _, err := env.run(t, []string{"edit", "api"}, "", false, ""); err == nil || !strings.Contains(err.Error(), "no changes specified") {
		t.Fatalf("expected no changes specified, got %v", err)
	}
	for _, badEdit := range [][]string{
		{"edit", "api", "--port", "0"},
		{"edit", "api", "--host", "10.0.2.11", "-o", "HostName=10.0.2.12"},
		{"edit", "api", "--unset", "User", "--user", "root"},
		{"edit", "api", "--unset", "Ciphers", "-o", "Ciphers=aes256-gcm@openssh.com"},
		{"edit", "api", "--user", ""},
		{"edit", "api", "--rename", "existing"},
	} {
		if _, _, err := env.run(t, badEdit, "", false, ""); err == nil {
			t.Fatalf("expected edit error for %v", badEdit)
		}
	}

	out, _, err = env.run(t, []string{
		"edit", "api",
		"--rename", "api-v2",
		"--unset", "Port",
		"-o", "ConnectTimeout=15",
		"--json",
	}, "", false, "")
	if err != nil {
		t.Fatalf("edit error = %v", err)
	}
	var editRes cli.MutationResult
	if err := json.Unmarshal([]byte(out), &editRes); err != nil {
		t.Fatal(err)
	}
	if editRes.Action != "updated" || editRes.Server.Alias != "api-v2" || !slices.Equal(editRes.Server.Tags, []string{"prod", "api"}) {
		t.Fatalf("unexpected edit result: %+v", editRes)
	}
	// Verify Host * ServerAliveInterval=90 was NOT baked into Host api-v2 block!
	declOut, _, err := env.run(t, []string{"show", "api-v2", "--declared", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("show api-v2 --declared error = %v", err)
	}
	var declDetail cli.ServerDetail
	if err := json.Unmarshal([]byte(declOut), &declDetail); err != nil {
		t.Fatal(err)
	}
	if declDetail.Port != 0 {
		t.Fatalf("expected Port to be cleared by --unset Port, got %d", declDetail.Port)
	}
	if _, baked := declDetail.Options["ServerAliveInterval"]; baked {
		t.Fatalf("edit baked Host * ServerAliveInterval into host block: %#v", declDetail.Options)
	}
	if declDetail.Options["ConnectTimeout"] != "15" {
		t.Fatalf("expected ConnectTimeout=15, got %#v", declDetail.Options)
	}

	// 6. Remove host.
	out, _, err = env.run(t, []string{"remove", "api-v2", "--dry-run", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("remove --dry-run error = %v", err)
	}
	var remRes cli.RemoveResult
	if err := json.Unmarshal([]byte(out), &remRes); err != nil {
		t.Fatal(err)
	}
	if !remRes.DryRun || remRes.Action != "removed" || remRes.Alias != "api-v2" {
		t.Fatalf("unexpected remove --dry-run: %+v", remRes)
	}
	// Host still exists after dry-run.
	if _, _, err := env.run(t, []string{"show", "api-v2"}, "", false, ""); err != nil {
		t.Fatalf("host missing after remove --dry-run: %v", err)
	}

	out, _, err = env.run(t, []string{"remove", "api-v2", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("remove error = %v", err)
	}
	assertSingleLineJSON(t, out)
	var remReal cli.RemoveResult
	if err := json.Unmarshal([]byte(out), &remReal); err != nil || remReal.DryRun || remReal.Action != "removed" || strings.Contains(out, `"dry_run"`) {
		t.Fatalf("unexpected remove result: %+v out=%q err=%v", remReal, out, err)
	}
	if _, _, err := env.run(t, []string{"show", "api-v2"}, "", false, ""); err == nil {
		t.Fatal("expected api-v2 to be gone after remove")
	}
}

func TestMultiAliasSplitHostMatchAndManagedModeGuards(t *testing.T) {
	// 1. Multi-alias block protection + Match preservation + split-host guard.
	env := newTestEnv(t, `
Host multi alias2
    HostName 10.1.0.1
    User admin

Match host multi exec "true"
    ForwardAgent yes

Host split
    HostName 10.1.0.2

Host split
    User secondblock
`)

	// Secondary alias cannot be edited or removed; error must point to primary alias.
	if _, _, err := env.run(t, []string{"edit", "alias2", "--user", "ops"}, "", false, ""); err == nil || !strings.Contains(err.Error(), `"multi"`) {
		t.Fatalf("expected secondary alias edit error mentioning multi, got %v", err)
	}
	if _, _, err := env.run(t, []string{"remove", "alias2", "--yes"}, "", false, ""); err == nil || !strings.Contains(err.Error(), `"multi"`) {
		t.Fatalf("expected secondary alias remove error mentioning multi, got %v", err)
	}

	// Multi-alias remove without --yes must fail and list aliases (even under --dry-run).
	if _, _, err := env.run(t, []string{"remove", "multi", "--dry-run"}, "", false, ""); err == nil || !strings.Contains(err.Error(), "alias2") {
		t.Fatalf("expected multi-alias guard listing alias2, got %v", err)
	}

	// Split-host must be rejected on edit and remove (including --dry-run).
	if _, _, err := env.run(t, []string{"edit", "split", "--user", "ops", "--dry-run"}, "", false, ""); err == nil || !strings.Contains(err.Error(), "split across multiple Host blocks") {
		t.Fatalf("expected split-host edit error, got %v", err)
	}
	if _, _, err := env.run(t, []string{"remove", "split", "--dry-run"}, "", false, ""); err == nil || !strings.Contains(err.Error(), "split across multiple Host blocks") {
		t.Fatalf("expected split-host remove error, got %v", err)
	}

	// Removing multi with --yes preserves trailing Match block!
	out, _, err := env.run(t, []string{"remove", "multi", "--yes", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("remove multi --yes error = %v", err)
	}
	var rem cli.RemoveResult
	if err := json.Unmarshal([]byte(out), &rem); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rem.Aliases, []string{"multi", "alias2"}) {
		t.Fatalf("expected Aliases=[multi alias2], got %#v", rem.Aliases)
	}
	cfgAfter, _ := os.ReadFile(env.configPath)
	if !strings.Contains(string(cfgAfter), `Match host multi exec "true"`) {
		t.Fatalf("remove dropped trailing Match section:\n%s", cfgAfter)
	}

	// 2. Managed-mode Include guard (including --dry-run).
	managedEnv := newTestEnv(t, "Host external\n    HostName 10.2.0.1\n")
	managedPath := filepath.Join(managedEnv.home, ".ssh", "config.local")

	// Not included yet -> add --dry-run and import --dry-run both fail with Include guidance and create nothing.
	if _, _, err := managedEnv.run(t, []string{"add", "localbox", "--host", "10.2.0.2", "--dry-run"}, "", false, managedPath); err == nil || !strings.Contains(err.Error(), "Include") {
		t.Fatalf("expected Include guard error on add --dry-run, got %v", err)
	}
	if _, _, err := managedEnv.run(t, []string{"import", "ssh 10.2.0.2", "--dry-run"}, "", false, managedPath); err == nil || !strings.Contains(err.Error(), "Include") {
		t.Fatalf("expected Include guard error on import --dry-run, got %v", err)
	}
	if _, err := os.Stat(managedPath); !os.IsNotExist(err) {
		t.Fatal("dry-run created managed config file")
	}

	// Once included, add writes only to managedPath and external host stays read-only.
	if err := os.WriteFile(managedEnv.configPath, []byte("Include config.local\nHost external\n    HostName 10.2.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := managedEnv.run(t, []string{"add", "localbox", "--host", "10.2.0.2"}, "", false, managedPath); err != nil {
		t.Fatalf("managed add error = %v", err)
	}
	if _, _, err := managedEnv.run(t, []string{"edit", "external", "--user", "root"}, "", false, managedPath); err == nil {
		t.Fatal("expected external host edit to be rejected in managed mode")
	}
	if _, _, err := managedEnv.run(t, []string{"edit", "localbox", "--user", "ubuntu"}, "", false, managedPath); err != nil {
		t.Fatalf("managed localbox edit error = %v", err)
	}
}

func TestTagAndPinMetadataOnlyAndReadOnlyRules(t *testing.T) {
	env := newTestEnv(t, "Host box box-alt\n    HostName 10.3.0.1\n")
	origCfg, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatal(err)
	}

	// Tag inspect on empty tags returns [] in JSON.
	out, _, err := env.run(t, []string{"tag", "box-alt", "--json"}, "", true, "")
	if err != nil {
		t.Fatalf("readonly tag inspect error = %v", err)
	}
	if out != `{"alias":"box","tags":[]}`+"\n" {
		t.Fatalf("unexpected empty tag JSON: %q", out)
	}

	// Tag mutation in read-only mode is rejected.
	if _, _, err := env.run(t, []string{"tag", "box", "--add", "prod"}, "", true, ""); err == nil {
		t.Fatal("expected tag mutation in read-only mode to fail")
	}

	// Pin and unpin remain allowed in read-only mode and target canonical alias.
	out, _, err = env.run(t, []string{"pin", "box-alt", "--json"}, "", true, "")
	if err != nil {
		t.Fatalf("readonly pin error = %v", err)
	}
	var pinRes cli.PinResult
	if err := json.Unmarshal([]byte(out), &pinRes); err != nil {
		t.Fatal(err)
	}
	if pinRes.Alias != "box" || !pinRes.Pinned || pinRes.PinnedAt == "" {
		t.Fatalf("unexpected pin result: %+v", pinRes)
	}

	out, _, err = env.run(t, []string{"pin", "box", "--unpin", "--json"}, "", true, "")
	if err != nil {
		t.Fatalf("readonly unpin error = %v", err)
	}
	var unpinRes cli.PinResult
	if err := json.Unmarshal([]byte(out), &unpinRes); err != nil {
		t.Fatal(err)
	}
	if unpinRes.Pinned || unpinRes.PinnedAt != "" || strings.Contains(out, `"pinned_at"`) {
		t.Fatalf("unexpected unpin result: %+v out=%q", unpinRes, out)
	}

	// Tag mutations in writable mode: add, combine add+remove, set, clear, and mutex rejections.
	if _, _, err := env.run(t, []string{"tag", "box", "--set", "a", "--add", "b"}, "", false, ""); err == nil {
		t.Fatal("expected --set + --add conflict error")
	}
	if _, _, err := env.run(t, []string{"tag", "box", "--clear", "--remove", "a"}, "", false, ""); err == nil {
		t.Fatal("expected --clear + --remove conflict error")
	}
	if _, _, err := env.run(t, []string{"tag", "box", "--add", "dup", "--remove", "DUP"}, "", false, ""); err == nil {
		t.Fatal("expected --add + --remove same tag conflict error")
	}

	out, _, err = env.run(t, []string{"tag", "box-alt", "--add", "prod, db", "--add", "PROD", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("tag --add error = %v", err)
	}
	if out != `{"alias":"box","tags":["prod","db"]}`+"\n" {
		t.Fatalf("tag --add JSON = %q", out)
	}

	out, _, err = env.run(t, []string{"tag", "box", "--remove", "DB", "--add", "web", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("tag delta error = %v", err)
	}
	if out != `{"alias":"box","tags":["prod","web"]}`+"\n" {
		t.Fatalf("tag delta JSON = %q", out)
	}

	out, _, err = env.run(t, []string{"tag", "box", "--clear", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("tag --clear error = %v", err)
	}
	if out != `{"alias":"box","tags":[]}`+"\n" {
		t.Fatalf("tag --clear JSON = %q", out)
	}

	// Verify SSH config file was never touched by any tag/pin operation.
	afterCfg, _ := os.ReadFile(env.configPath)
	if !bytes.Equal(origCfg, afterCfg) {
		t.Fatal("tag/pin modified SSH config file")
	}
}

func TestPingSecondaryAliasProbesRequestedAliasPort(t *testing.T) {
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upLn.Close() }()
	_, upPort, err := net.SplitHostPort(upLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	downLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, downPort, err := net.SplitHostPort(downLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = downLn.Close()

	env := newTestEnv(t, fmt.Sprintf(`
Host box-down box-up
    HostName 127.0.0.1

Host box-down*
    Port %s

Host box-up*
    Port %s
`, downPort, upPort))

	out, errOut, err := env.run(t, []string{"ping", "box-up", "--json"}, "", true, "")
	if err != nil || errOut != "" {
		t.Fatalf("ping box-up --json error=%v stderr=%q stdout=%q", err, errOut, out)
	}
	assertSingleLineJSON(t, out)
	var pr cli.PingResult
	if err := json.Unmarshal([]byte(out), &pr); err != nil {
		t.Fatal(err)
	}
	if !pr.Reachable || pr.Alias != "box-up" || pr.Port != 0 {
		t.Fatalf("unexpected secondary ping result: %+v (raw=%s)", pr, out)
	}
}

func TestWhitespaceControlCharsForwardsAndEditEdgeCases(t *testing.T) {
	env := newTestEnv(t, `
Host web-*
    User wildcard-user

Host z-app
    HostName 10.5.0.1
    User app-user

Match host z-app exec "true"
    ForwardAgent yes

Host multi sec
    HostName 10.5.0.2
`)

	// 1. Whitespace-only values and unsafe EscapeChar (' ', '#', '"') must be rejected on add and edit.
	for _, badArgs := range [][]string{
		{"add", "badspace", "--host", "10.0.0.1", "--proxy-jump", "   "},
		{"add", "badopt", "--host", "10.0.0.1", "-o", "ForwardAgent=   "},
		{"add", "badsend", "--host", "10.0.0.1", "-o", "SendEnv=   "},
		{"add", "badesc1", "--host", "10.0.0.1", "-o", "EscapeChar= "},
		{"add", "badesc2", "--host", "10.0.0.1", "-o", "EscapeChar=#"},
		{"add", "badesc3", "--host", "10.0.0.1", "-o", `EscapeChar="`},
		{"edit", "z-app", "--proxy-jump", "   "},
		{"edit", "z-app", "-o", "ForwardAgent=   "},
		{"edit", "z-app", "-o", "SendEnv=   "},
		{"edit", "z-app", "-o", "EscapeChar= "},
		{"edit", "z-app", "-o", "EscapeChar=#"},
		{"edit", "z-app", "-o", `EscapeChar="`},
	} {
		if _, _, err := env.run(t, badArgs, "", false, ""); err == nil {
			t.Fatalf("expected rejection for %v", badArgs)
		}
	}

	// 2. Forward normalization consistency and OpenSSH bracketed colon-socket round-trip.
	wantForwards := []string{
		"8080:localhost:80",
		"[/tmp/a:b.sock]:127.0.0.1:8080",
		"[/tmp/my a:b.sock]:127.0.0.1:8081",
		"8082:[/tmp/c:d.sock]",
	}
	dryOut, _, err := env.run(t, []string{
		"add", "fwd-box",
		"--host", "10.5.0.10",
		"-o", "LocalForward=8080 localhost:80",
		"-o", "LocalForward=[/tmp/a:b.sock] 127.0.0.1:8080",
		"-o", `LocalForward="[/tmp/my a:b.sock]" 127.0.0.1:8081`,
		"-o", "LocalForward=8082 [/tmp/c:d.sock]",
		"--dry-run", "--json",
	}, "", false, "")
	if err != nil {
		t.Fatalf("add fwd-box --dry-run error = %v", err)
	}
	var dryMut cli.MutationResult
	if err := json.Unmarshal([]byte(dryOut), &dryMut); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dryMut.Server.LocalForward, wantForwards) {
		t.Fatalf("dry-run LocalForward = %#v, want %#v", dryMut.Server.LocalForward, wantForwards)
	}

	realOut, _, err := env.run(t, []string{
		"add", "fwd-box",
		"--host", "10.5.0.10",
		"--local-forward", "8080 localhost:80",
		"--local-forward", "[/tmp/a:b.sock]:127.0.0.1:8080",
		"--local-forward", "[/tmp/my a:b.sock]:127.0.0.1:8081",
		"--local-forward", "8082:[/tmp/c:d.sock]",
		"-o", "ControlPath=/tmp/my sockets/%r@%h:%p",
		"-o", "IdentityAgent=~/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock",
		"-o", "ForwardAgent=/tmp/my agent/agent.sock",
		"--json",
	}, "", false, "")
	if err != nil {
		t.Fatalf("add fwd-box error = %v", err)
	}
	var realMut cli.MutationResult
	if err := json.Unmarshal([]byte(realOut), &realMut); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(realMut.Server.LocalForward, wantForwards) {
		t.Fatalf("saved LocalForward = %#v, want %#v", realMut.Server.LocalForward, wantForwards)
	}
	if realMut.Server.Options["ControlPath"] != "/tmp/my sockets/%r@%h:%p" ||
		realMut.Server.Options["IdentityAgent"] != "~/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock" ||
		realMut.Server.Options["ForwardAgent"] != "/tmp/my agent/agent.sock" {
		t.Fatalf("spaced path options corrupted after save: %#v", realMut.Server.Options)
	}
	// Editing an unrelated option preserves bracketed colon sockets and spaced path options losslessly.
	if _, _, err := env.run(t, []string{"edit", "fwd-box", "--user", "fwduser"}, "", false, ""); err != nil {
		t.Fatalf("edit fwd-box after bracketed socket and spaced paths save failed: %v", err)
	}

	// Verify real OpenSSH parses both the generated ssh_config and BuildSSHCommand cleanly (rc=0).
	if sshBin, lookErr := exec.LookPath("ssh"); lookErr == nil {
		cfgOut, cfgErr := exec.Command(sshBin, "-G", "-F", env.configPath, "--", "fwd-box").CombinedOutput()
		if cfgErr != nil {
			t.Fatalf("ssh -G -F config failed: %v\n%s", cfgErr, cfgOut)
		}
		tokens, splitErr := sshutil.SplitSSHCommand(realMut.Server.SSHCommand)
		if splitErr != nil {
			t.Fatalf("SplitSSHCommand(%q) error = %v", realMut.Server.SSHCommand, splitErr)
		}
		emptyCfg := filepath.Join(env.home, "empty_ssh_config")
		if err := os.WriteFile(emptyCfg, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		cliArgs := append([]string{"-G", "-F", emptyCfg}, tokens[1:]...)
		cliOut, cliErr := exec.Command(sshBin, cliArgs...).CombinedOutput()
		if cliErr != nil {
			t.Fatalf("ssh -G on BuildSSHCommand %q failed: %v\n%s", realMut.Server.SSHCommand, cliErr, cliOut)
		}

		// Re-importing BuildSSHCommand via `import` must also succeed cleanly.
		if _, _, err := env.run(t, []string{"import", realMut.Server.SSHCommand, "--alias", "fwd-reimported"}, "", false, ""); err != nil {
			t.Fatalf("import of BuildSSHCommand %q failed: %v", realMut.Server.SSHCommand, err)
		}
		reOut, reErr := exec.Command(sshBin, "-G", "-F", env.configPath, "--", "fwd-reimported").CombinedOutput()
		if reErr != nil {
			t.Fatalf("ssh -G on reimported host failed: %v\n%s", reErr, reOut)
		}
	}

	// 3. Both add and edit reject mixing multi-value named flag with matching -o option.
	for _, badMix := range [][]string{
		{"add", "mix-box", "--host", "10.5.0.13", "--identity", "~/.ssh/a", "-o", "IdentityFile=~/.ssh/b"},
		{"add", "mix-box", "--host", "10.5.0.13", "--local-forward", "8080:localhost:80", "-o", "LocalForward=9090:localhost:90"},
		{"edit", "z-app", "--identity", "~/.ssh/a", "-o", "IdentityFile=~/.ssh/b"},
		{"edit", "z-app", "--local-forward", "8080:localhost:80", "-o", "LocalForward=9090:localhost:90"},
	} {
		if _, _, err := env.run(t, badMix, "", false, ""); err == nil {
			t.Fatalf("expected conflict error for %v", badMix)
		}
	}

	// 4. No-op --rename to current alias is rejected without touching config.
	beforeNoOp, _ := os.ReadFile(env.configPath)
	if _, _, err := env.run(t, []string{"edit", "z-app", "--rename", "z-app"}, "", false, ""); err == nil || !strings.Contains(err.Error(), "no changes specified") {
		t.Fatalf("expected no-op rename rejection, got %v", err)
	}
	afterNoOp, _ := os.ReadFile(env.configPath)
	if !bytes.Equal(beforeNoOp, afterNoOp) {
		t.Fatal("no-op --rename modified ssh config")
	}

	// 5. Rename across wildcard block repositions ahead of Host web-* and preserves trailing Match block.
	if _, _, err := env.run(t, []string{"edit", "z-app", "--rename", "web-01"}, "", false, ""); err != nil {
		t.Fatalf("rename z-app -> web-01 failed: %v", err)
	}
	cfgAfterRename, _ := os.ReadFile(env.configPath)
	idxHost := bytes.Index(cfgAfterRename, []byte("Host web-01"))
	idxWild := bytes.Index(cfgAfterRename, []byte("Host web-*"))
	if idxHost < 0 || idxWild < 0 || idxHost > idxWild {
		t.Fatalf("expected Host web-01 to be repositioned before Host web-*:\n%s", cfgAfterRename)
	}
	if !bytes.Contains(cfgAfterRename, []byte(`Match host z-app exec "true"`)) {
		t.Fatalf("rename lost trailing Match section:\n%s", cfgAfterRename)
	}

	// 6. Multi-alias block can rename primary alias to its own secondary alias (deduplicated).
	out, _, err := env.run(t, []string{"edit", "multi", "--rename", "sec", "--json"}, "", false, "")
	if err != nil {
		t.Fatalf("rename multi -> sec failed: %v", err)
	}
	var secMut cli.MutationResult
	if err := json.Unmarshal([]byte(out), &secMut); err != nil {
		t.Fatal(err)
	}
	if secMut.Server.Alias != "sec" || len(secMut.Server.Aliases) != 0 {
		t.Fatalf("expected deduplicated single alias 'sec', got %+v", secMut.Server)
	}

	// 7. Tags containing tabs or newlines are rejected everywhere.
	for _, badTagCmd := range [][]string{
		{"list", "--tag", "ok\tbad"},
		{"add", "tagbox", "--host", "10.5.0.11", "--tag", "ok\nbad"},
		{"import", "ssh 10.5.0.12", "--tag", "ok\tbad"},
		{"tag", "sec", "--add", "ok\tbad\nline"},
	} {
		if _, _, err := env.run(t, badTagCmd, "", false, ""); err == nil || !strings.Contains(err.Error(), "control characters") {
			t.Fatalf("expected control-char tag error for %v, got %v", badTagCmd, err)
		}
	}
}

func TestEnumeratedOptionValidationInCLI(t *testing.T) {
	env := newTestEnv(t, "Host existing\n    HostName example.com\n")
	origCfg, err := os.ReadFile(env.configPath)
	if err != nil {
		t.Fatal(err)
	}

	// Invalid boolean/enumerated/duration options must fail across add, edit, import, and --dry-run.
	for _, badArgs := range [][]string{
		{"add", "broken", "--host", "example.com", "-o", "PasswordAuthentication=definitely-invalid"},
		{"add", "broken", "--host", "example.com", "-o", "PasswordAuthentication=definitely-invalid", "--dry-run"},
		{"add", "broken", "--host", "example.com", "-o", "BatchMode=true"},
		{"add", "broken", "--host", "example.com", "-o", "BatchMode=true", "--dry-run"},
		{"add", "broken", "--host", "example.com", "-o", "StrictHostKeyChecking=invalid"},
		{"add", "broken", "--host", "example.com", "-o", "ControlPersist=definitely-invalid"},
		{"add", "broken", "--host", "example.com", "-o", "AddKeysToAgent=definitely-invalid"},
		{"edit", "existing", "-o", "PasswordAuthentication=definitely-invalid"},
		{"edit", "existing", "-o", "BatchMode=true", "--dry-run"},
		{"edit", "existing", "-o", "LogLevel=notalevel"},
		{"import", "ssh -o PasswordAuthentication=definitely-invalid example.com"},
		{"import", "ssh -o BatchMode=true example.com", "--dry-run"},
	} {
		out, _, err := env.run(t, append(badArgs, "--json"), "", false, "")
		if err == nil || out != "" {
			t.Fatalf("expected error with empty stdout for %v, got err=%v out=%q", badArgs, err, out)
		}
	}

	// Config file must remain untouched after all rejected mutations.
	afterBadCfg, _ := os.ReadFile(env.configPath)
	if !bytes.Equal(origCfg, afterBadCfg) {
		t.Fatal("rejected enumerated option mutations modified ssh config")
	}

	// Valid case-insensitive booleans, advanced enums, OpenSSH durations, and ForwardAgent $ENV succeed.
	validAddArgs := []string{
		"add", "hardened",
		"--host", "example.com",
		"-o", "PasswordAuthentication=NO",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "PubkeyAuthentication=unbound",
		"-o", "ControlMaster=autoask",
		"-o", "ControlPersist=10m",
		"-o", "AddKeysToAgent=confirm 1h",
		"-o", "LogLevel=VERBOSE",
		"-o", "ForwardAgent=$SSH_AUTH_SOCK",
		"--json",
	}
	if _, _, err := env.run(t, append(slices.Clone(validAddArgs), "--dry-run"), "", false, ""); err != nil {
		t.Fatalf("valid enumerated add --dry-run failed: %v", err)
	}
	out, errOut, err := env.run(t, validAddArgs, "", false, "")
	if err != nil || errOut != "" {
		t.Fatalf("valid enumerated add failed: err=%v stderr=%q", err, errOut)
	}
	assertSingleLineJSON(t, out)

	if sshBin, lookErr := exec.LookPath("ssh"); lookErr == nil {
		cfgOut, cfgErr := exec.Command(sshBin, "-G", "-F", env.configPath, "--", "hardened").CombinedOutput()
		if cfgErr != nil {
			t.Fatalf("ssh -G -F on hardened host failed: %v\n%s", cfgErr, cfgOut)
		}
	}

	// Double-quoted OpenSSH enum/boolean/duration tokens work on add and on unrelated edits to existing blocks.
	quotedEnv := newTestEnv(t, `
Host legacy-quoted
    HostName example.com
    PasswordAuthentication "yes"
    StrictHostKeyChecking "accept-new"
    ControlPersist "10m"
    AddKeysToAgent "confirm" "1h"
`)
	if _, _, err := quotedEnv.run(t, []string{"edit", "legacy-quoted", "--user", "deploy", "--json"}, "", false, ""); err != nil {
		t.Fatalf("unrelated edit on host with double-quoted enum options failed: %v", err)
	}
	if _, _, err := quotedEnv.run(t, []string{"add", "quoted-new", "--host", "example.com", "-o", `PasswordAuthentication="yes"`, "--json"}, "", false, ""); err != nil {
		t.Fatalf("add with double-quoted PasswordAuthentication failed: %v", err)
	}
	if sshBin, lookErr := exec.LookPath("ssh"); lookErr == nil {
		for _, hostAlias := range []string{"legacy-quoted", "quoted-new"} {
			cfgOut, cfgErr := exec.Command(sshBin, "-G", "-F", quotedEnv.configPath, "--", hostAlias).CombinedOutput()
			if cfgErr != nil {
				t.Fatalf("ssh -G -F on %s failed: %v\n%s", hostAlias, cfgErr, cfgOut)
			}
		}
	}

	// Single-quoted or empty/whitespace double-quoted enum tokens remain rejected.
	for _, badQuoted := range [][]string{
		{"add", "badq1", "--host", "example.com", "-o", "PasswordAuthentication='yes'"},
		{"add", "badq2", "--host", "example.com", "-o", `PasswordAuthentication=""`},
		{"add", "badq3", "--host", "example.com", "-o", `PasswordAuthentication="   "`},
		{"add", "badq4", "--host", "example.com", "-o", `AddKeysToAgent="confirm 1h"`},
	} {
		out, _, err := quotedEnv.run(t, append(badQuoted, "--json"), "", false, "")
		if err == nil || out != "" {
			t.Fatalf("expected error with empty stdout for %v, got err=%v out=%q", badQuoted, err, out)
		}
	}
}
