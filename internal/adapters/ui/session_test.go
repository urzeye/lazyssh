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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"go.uber.org/zap"
)

func TestSessionExitCodeHelper(t *testing.T) {
	codeStr := os.Getenv("LAZYSSH_TEST_SESSION_EXIT_CODE")
	if codeStr == "" {
		return
	}
	code, err := strconv.Atoi(codeStr)
	if err != nil {
		os.Exit(2)
	}
	os.Exit(code)
}

func exitErrorWithCode(t *testing.T, code int) error {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSessionExitCodeHelper$")
	cmd.Env = append(os.Environ(), fmt.Sprintf("LAZYSSH_TEST_SESSION_EXIT_CODE=%d", code))
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != code {
		t.Fatalf("expected *exec.ExitError with code %d, got %v", code, err)
	}
	return err
}

type sessionService struct {
	ports.ServerService
	err                error
	sftpErr            error
	servers            []domain.Server
	called             bool
	activeSessionCalls atomic.Int32
}

func (s *sessionService) SSH(string) error                   { s.called = true; return s.err }
func (s *sessionService) SSHWithArgs(string, []string) error { s.called = true; return s.err }
func (s *sessionService) SFTP(string) error                  { s.called = true; return s.sftpErr }
func (s *sessionService) IsForwarding(string) bool           { return false }
func (s *sessionService) AddServer(server domain.Server) error {
	s.servers = append(s.servers, server)
	return nil
}

func (s *sessionService) ListServers(query string) ([]domain.Server, error) {
	if query == "" {
		return append([]domain.Server(nil), s.servers...), nil
	}
	var filtered []domain.Server
	for _, srv := range s.servers {
		if strings.Contains(srv.Alias, query) {
			filtered = append(filtered, srv)
		}
	}
	return filtered, nil
}

func (s *sessionService) ListActiveSessions() ([]domain.ActiveSession, error) {
	s.activeSessionCalls.Add(1)
	return nil, nil
}

func newTestTUI(svc ports.ServerService) *tui {
	screen := tcell.NewSimulationScreen("")
	view := NewTUI(zap.NewNop().Sugar(), svc, "test", "test").(*tui)
	view.app.SetScreen(screen)
	view.initializeTheme().buildComponents().buildLayout().bindEvents()
	return view
}

func TestExitAfterSessionPreservesSuccessAndFailure(t *testing.T) {
	for _, err := range []error{nil, exitErrorWithCode(t, 1), exitErrorWithCode(t, 255), errors.New("permission denied")} {
		svc := &sessionService{err: err}
		screen := tcell.NewSimulationScreen("")
		app := tview.NewApplication().SetScreen(screen)
		paused := false
		view := &tui{
			app:                   app,
			serverService:         svc,
			options:               Options{ExitAfterSession: true},
			waitAfterSessionError: func(string, error) { paused = true },
		}
		view.runSSHSession("prod", nil)
		if !svc.called || !errors.Is(view.sessionErr, err) {
			t.Fatalf("session result lost: got %v, want %v", view.sessionErr, err)
		}
		if paused {
			t.Fatalf("--exit-after-session should not pause on error %v", err)
		}
	}
}

func TestRunInteractiveSessionPauseBehavior(t *testing.T) {
	tests := []struct {
		name       string
		sftp       bool
		err        error
		wantPaused bool
	}{
		{name: "ssh success", err: nil, wantPaused: false},
		{name: "ssh remote exit 1 returns directly", err: exitErrorWithCode(t, 1), wantPaused: false},
		{name: "ssh connection exit 255 pauses", err: exitErrorWithCode(t, 255), wantPaused: true},
		{name: "ssh launch error pauses", err: errors.New("executable file not found"), wantPaused: true},
		{name: "sftp exit 1 pauses", sftp: true, err: exitErrorWithCode(t, 1), wantPaused: true},
		{name: "sftp generic error pauses", sftp: true, err: errors.New("sftp failed"), wantPaused: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &sessionService{servers: []domain.Server{{Alias: "prod", Host: "10.0.0.1"}}}
			if tc.sftp {
				svc.sftpErr = tc.err
			} else {
				svc.err = tc.err
			}
			view := newTestTUI(svc)
			view.shutdown()
			view.serverList.UpdateServers(svc.servers)

			paused := false
			var pausedLabel string
			var pausedErr error
			view.waitAfterSessionError = func(label string, err error) {
				paused = true
				pausedLabel = label
				pausedErr = err
			}

			if tc.sftp {
				view.handleSFTP()
			} else {
				view.runSSHSession("prod", nil)
			}

			if paused != tc.wantPaused {
				t.Fatalf("paused = %v, want %v (err=%v)", paused, tc.wantPaused, tc.err)
			}
			if tc.wantPaused && (!errors.Is(pausedErr, tc.err) || pausedLabel == "") {
				t.Fatalf("pause callback got label=%q err=%v, want non-empty label and err=%v", pausedLabel, pausedErr, tc.err)
			}
			// Never pop a modal over the main view for session exit errors.
			if _, isModal := view.app.GetFocus().(*tview.Modal); isModal {
				t.Fatal("interactive session failure unexpectedly opened a modal")
			}
		})
	}
}

func TestFormatDeleteServerPrompt(t *testing.T) {
	tests := []struct {
		name   string
		server domain.Server
		want   string
	}{
		{
			name:   "full target",
			server: domain.Server{Alias: "prod", User: "ops", Host: "10.0.0.1", Port: 2222},
			want:   "Delete server prod (ops@10.0.0.1:2222)?\n\nThis action cannot be undone.",
		},
		{
			name:   "no user and zero port",
			server: domain.Server{Alias: "prod", Host: "10.0.0.1", Port: 0},
			want:   "Delete server prod (10.0.0.1)?\n\nThis action cannot be undone.",
		},
		{
			name:   "user without host or port",
			server: domain.Server{Alias: "prod.example.com", User: "ops"},
			want:   "Delete server prod.example.com (ops@prod.example.com)?\n\nThis action cannot be undone.",
		},
		{
			name:   "alias only",
			server: domain.Server{Alias: "prod"},
			want:   "Delete server prod?\n\nThis action cannot be undone.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatDeleteServerPrompt(tc.server); got != tc.want {
				t.Fatalf("formatDeleteServerPrompt(%+v) = %q, want %q", tc.server, got, tc.want)
			}
		})
	}
}

func TestHandleServerSaveFeedbackWithActiveSearchFilter(t *testing.T) {
	svc := &sessionService{
		servers: []domain.Server{{Alias: "prod-web", Host: "10.0.0.1"}},
	}
	view := newTestTUI(svc)
	view.shutdown()
	view.showSearchBar()
	view.searchBar.SetText("prod")

	form := NewServerForm(ServerFormAdd, nil).SetVersionInfo("test", "test")
	view.handleServerSave(domain.Server{Alias: "staging-db", Host: "10.0.0.2"}, nil, form)
	if got := view.statusBar.GetText(true); !strings.Contains(got, "Saved staging-db (hidden by search filter)") {
		t.Fatalf("status = %q, want hidden-by-filter feedback", got)
	}

	view.handleServerSave(domain.Server{Alias: "prod-api", Host: "10.0.0.3"}, nil, form)
	if got := view.statusBar.GetText(true); !strings.Contains(got, "Saved prod-api") || strings.Contains(got, "hidden by search filter") {
		t.Fatalf("status = %q, want normal saved feedback", got)
	}

	// With an empty search query, an absent newly saved host warns that it is not included.
	unlistedSvc := &unlistedSaveService{}
	unlistedView := newTestTUI(unlistedSvc)
	unlistedView.shutdown()
	unlistedView.handleServerSave(domain.Server{Alias: "unlisted", Host: "10.0.0.9"}, nil, form)
	if got := unlistedView.statusBar.GetText(true); !strings.Contains(got, "Saved unlisted (not included in active SSH config)") {
		t.Fatalf("status = %q, want not-included feedback", got)
	}
}

type unlistedSaveService struct {
	sessionService
}

func (s *unlistedSaveService) AddServer(domain.Server) error { return nil }

func TestRefreshAndThemeToggleDoNotSynchronouslyQueryActiveSessions(t *testing.T) {
	svc := &sessionService{
		servers: []domain.Server{{Alias: "prod", Host: "10.0.0.1"}},
	}
	view := newTestTUI(svc)
	view.shutdown()
	view.sessions.SetSessions([]domain.ActiveSession{{PID: 42, Alias: "prod"}})

	view.refreshServerList()
	view.rebuildMainUI()

	if calls := svc.activeSessionCalls.Load(); calls != 0 {
		t.Fatalf("ListActiveSessions called synchronously %d times during refresh/theme toggle", calls)
	}
	if text := view.sessions.GetText(true); !strings.Contains(text, "42") || !strings.Contains(text, "prod") {
		t.Fatalf("rebuildMainUI lost cached active sessions display: %q", text)
	}
}

type tagFailureService struct {
	ports.ServerService
	tags []string
}

func (s *tagFailureService) UpdateTags(_ domain.Server, tags []string) error {
	s.tags = tags
	return errors.New("metadata is unwritable")
}

func TestTagFailureShowsErrorAndPreservesInput(t *testing.T) {
	svc := &tagFailureService{}
	screen := tcell.NewSimulationScreen("")
	app := tview.NewApplication().SetScreen(screen)
	defer app.Stop()
	screen.SetSize(90, 24)
	view := &tui{app: app, serverService: svc}
	view.showEditTagsForm(domain.Server{Alias: "fresh"})
	field, ok := app.GetFocus().(*tview.InputField)
	if !ok {
		t.Fatalf("unexpected form focus %T", app.GetFocus())
	}
	field.SetText("prod")
	setFocus := func(p tview.Primitive) { app.SetFocus(p) }
	field.InputHandler()(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone), setFocus)
	app.GetFocus().InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), setFocus)
	app.ForceDraw()
	cells, _, _ := screen.GetContents()
	var rendered strings.Builder
	for _, cell := range cells {
		if len(cell.Runes) > 0 {
			rendered.WriteRune(cell.Runes[0])
		}
	}
	if len(svc.tags) != 1 || svc.tags[0] != "prod" || !strings.Contains(rendered.String(), "Save tags failed") || !strings.Contains(rendered.String(), "unwritable") {
		t.Fatalf("tag error not shown: %s", rendered.String())
	}
	app.GetFocus().InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), setFocus)
	button, ok := app.GetFocus().(*tview.Button)
	if !ok || button.GetLabel() != "Save" || field.GetText() != "prod" {
		t.Fatal("tag input lost after closing the error")
	}
}
