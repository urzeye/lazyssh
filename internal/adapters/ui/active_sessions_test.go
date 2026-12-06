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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
)

func TestActiveSessionsSetSessionsShowsCountAndLimit(t *testing.T) {
	view := NewActiveSessions()
	view.SetSessions([]domain.ActiveSession{
		{PID: 1, Alias: "alpha"},
		{PID: 2, Alias: "beta"},
		{PID: 3, Alias: "gamma"},
		{PID: 4, Alias: "delta"},
		{PID: 5, Alias: "epsilon"},
	})

	if got := view.GetTitle(); got != " Active Sessions: 5 " {
		t.Fatalf("title = %q, want count title", got)
	}
	text := view.GetText(true)
	for _, want := range []string{"alpha", "beta", "gamma", "+2 more"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text = %q, want %q", text, want)
		}
	}
	for _, hidden := range []string{"delta", "epsilon"} {
		if strings.Contains(text, hidden) {
			t.Fatalf("text = %q, should not include hidden overflow session %q", text, hidden)
		}
	}

	// Verify "+2 more" fits cleanly inside the height-6 panel (4 inner rows).
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 6)
	view.SetRect(0, 0, 60, 6)
	view.Draw(screen)
	screen.Show()
	cells, _, _ := screen.GetContents()
	var rendered strings.Builder
	for _, cell := range cells {
		if len(cell.Runes) > 0 {
			rendered.WriteRune(cell.Runes[0])
		}
	}
	if !strings.Contains(rendered.String(), "+2 more") {
		t.Fatalf("rendered height-6 panel clipped overflow indicator:\n%s", rendered.String())
	}

	// Exactly 4 sessions should all render with no overflow line.
	view.SetSessions([]domain.ActiveSession{
		{PID: 1, Alias: "alpha"},
		{PID: 2, Alias: "beta"},
		{PID: 3, Alias: "gamma"},
		{PID: 4, Alias: "delta"},
	})
	exactText := view.GetText(true)
	for _, want := range []string{"alpha", "beta", "gamma", "delta"} {
		if !strings.Contains(exactText, want) {
			t.Fatalf("exact-4 text = %q, want %q", exactText, want)
		}
	}
	if strings.Contains(exactText, "more") {
		t.Fatalf("exact-4 text unexpectedly showed overflow: %q", exactText)
	}
}

func TestActiveSessionsSetSessionsShowsEmptyState(t *testing.T) {
	view := NewActiveSessions()
	view.SetSessions(nil)

	if text := view.GetText(false); !strings.Contains(text, "No active SSH sessions") {
		t.Fatalf("text = %q, want empty state", text)
	}
}

func TestFormatActiveSessionLineShowsDestinationAndForwards(t *testing.T) {
	line := formatActiveSessionLine(domain.ActiveSession{
		PID:         12345,
		Alias:       "example.com",
		Destination: "ops@example.com",
		Forwards:    []string{"8080:localhost:80"},
	})

	for _, want := range []string{"12345", "example.com", "ops@example.com", "fwd 8080:localhost:80"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line = %q, want it to contain %q", line, want)
		}
	}
}

type blockingSessionsService struct {
	ports.ServerService
	mu      sync.Mutex
	calls   int
	started chan int
	release chan struct{}
	results [][]domain.ActiveSession
	fwd     atomic.Bool
}

func (s *blockingSessionsService) ListActiveSessions() ([]domain.ActiveSession, error) {
	s.mu.Lock()
	idx := s.calls
	s.calls++
	var res []domain.ActiveSession
	if idx < len(s.results) {
		res = s.results[idx]
	}
	s.mu.Unlock()

	s.started <- idx
	if idx == 0 {
		<-s.release
	}
	return res, nil
}

func (s *blockingSessionsService) IsForwarding(string) bool { return s.fwd.Load() }

func TestActiveSessionsRefreshRetriesPendingAndReleasesLockBeforeQueueUI(t *testing.T) {
	svc := &blockingSessionsService{
		started: make(chan int, 4),
		release: make(chan struct{}),
		results: [][]domain.ActiveSession{
			{{PID: 101, Alias: "stale-host"}},
			{{PID: 202, Alias: "fresh-host"}},
		},
	}
	view := newTestTUI(svc)
	view.app.SetRoot(view.root, true)
	svc.fwd.Store(true)
	view.serverList.UpdateServers([]domain.Server{{Alias: "fresh-host", Host: "10.0.0.1"}})
	doneFirst := make(chan struct{})
	go func() {
		defer close(doneFirst)
		view.refreshActiveSessionsFromBackground()
	}()

	select {
	case idx := <-svc.started:
		if idx != 0 {
			t.Fatalf("first call index = %d, want 0", idx)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first ListActiveSessions call")
	}

	// Trigger a second refresh while the first is in flight: it should mark pending, not drop.
	view.refreshActiveSessionsFromBackground()
	if !view.activeSessionsPending.Load() {
		t.Fatal("concurrent refresh did not set activeSessionsPending")
	}

	// Simulate tunnel exit before the pending retry runs.
	svc.fwd.Store(false)

	runErr := make(chan error, 1)
	go func() {
		runErr <- view.app.Run()
	}()
	time.Sleep(20 * time.Millisecond)
	close(svc.release)

	select {
	case idx := <-svc.started:
		if idx != 1 {
			t.Fatalf("second call index = %d, want 1", idx)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending active sessions refresh was not retried after first completed")
	}

	// Wait until UI reflects the fresh snapshot and cleared forwarding indicator.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		done := make(chan bool, 1)
		view.app.QueueUpdate(func() {
			text := view.sessions.GetText(true)
			itemText, _ := view.serverList.GetItemText(0)
			done <- strings.Contains(text, "fresh-host") && !strings.Contains(text, "stale-host") && !strings.Contains(itemText, "Ⓕ")
		})
		if <-done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	view.shutdown()
	view.app.Stop()
	<-runErr
	<-doneFirst

	if text := view.sessions.GetText(true); !strings.Contains(text, "fresh-host") || strings.Contains(text, "stale-host") {
		t.Fatalf("active sessions text = %q, want fresh-host only", text)
	}
	if itemText, _ := view.serverList.GetItemText(0); strings.Contains(itemText, "Ⓕ") {
		t.Fatalf("dead forwarding indicator not cleared after active sessions refresh: %q", itemText)
	}
	if view.activeSessionsInProgress.Load() {
		t.Fatal("activeSessionsInProgress remained true after refresh completed")
	}
}
