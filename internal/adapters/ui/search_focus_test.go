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
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"go.uber.org/zap"
)

func TestSearchMouseFocusPreservesPrintableCommands(t *testing.T) {
	app := tview.NewApplication()
	search := NewSearchBar()
	search.SetRect(0, 0, 60, 3)
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(80, 24)
	app.SetFocus(search)
	search.Draw(screen)
	search.MouseHandler()(tview.MouseLeftDown, tcell.NewEventMouse(15, 1, tcell.Button1, tcell.ModNone), func(p tview.Primitive) { app.SetFocus(p) })
	if !search.HasFocus() {
		t.Fatal("mouse did not focus search")
	}
	view := &tui{app: app, searchBar: search}
	if view.captureMainUIState().focus != focusSearch {
		t.Fatal("mouse search focus lost during state capture")
	}
	for _, r := range "qaedpstfgrjkcShTCvPF012/" {
		event := tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone)
		if got := view.handleGlobalKeys(event); got != event {
			t.Fatalf("search rune %q consumed by global handler", r)
		}
	}
}

func TestSearchBarEnterEscArrowAndGlobalKeys(t *testing.T) {
	svc := &sessionService{
		servers: []domain.Server{
			{Alias: "prod-1", Host: "10.0.0.1"},
			{Alias: "prod-2", Host: "10.0.0.2"},
			{Alias: "staging", Host: "10.0.0.3"},
		},
	}
	view := newTestTUI(svc)
	view.shutdown()
	view.loadServerList()
	view.app.SetRoot(view.root, true)
	setFocus := func(p tview.Primitive) { view.app.SetFocus(p) }

	// Pressing Enter on an empty search bar hides it and focuses serverList.
	view.showSearchBar()
	view.searchBar.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), setFocus)
	if view.searchVisible || !view.serverList.HasFocus() {
		t.Fatalf("empty Enter: searchVisible=%v listFocused=%v, want false/true", view.searchVisible, view.serverList.HasFocus())
	}

	// Non-empty Enter keeps filter visible and focuses serverList on match 0.
	view.showSearchBar()
	view.searchBar.SetText("prod")
	view.searchBar.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), setFocus)
	if !view.searchVisible || view.searchBar.GetText() != "prod" || !view.serverList.HasFocus() {
		t.Fatalf("non-empty Enter: visible=%v query=%q listFocused=%v", view.searchVisible, view.searchBar.GetText(), view.serverList.HasFocus())
	}
	if sel, ok := view.serverList.GetSelectedServer(); !ok || sel.Alias != "prod-1" {
		t.Fatalf("selected after Enter = %+v, want prod-1", sel)
	}

	// Down arrow from search bar focuses serverList on item 0 without skipping it.
	view.app.SetFocus(view.searchBar)
	view.searchBar.GetInputCapture()(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if !view.serverList.HasFocus() {
		t.Fatal("Down arrow did not focus serverList")
	}
	if sel, ok := view.serverList.GetSelectedServer(); !ok || sel.Alias != "prod-1" {
		t.Fatalf("Down arrow skipped top match: got %+v, want prod-1", sel)
	}

	// Up arrow from search bar selects the last match and focuses serverList.
	view.app.SetFocus(view.searchBar)
	view.searchBar.GetInputCapture()(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	if sel, ok := view.serverList.GetSelectedServer(); !ok || sel.Alias != "prod-2" {
		t.Fatalf("Up arrow from top match: got %+v, want prod-2", sel)
	}

	// Global Escape closes visible search bar and restores all servers.
	esc := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
	if got := view.handleGlobalKeys(esc); got != nil {
		t.Fatal("Escape while search visible was not consumed")
	}
	if view.searchVisible || view.searchBar.GetText() != "" || view.serverList.GetItemCount() != 3 {
		t.Fatalf("Escape did not clear and hide search: visible=%v query=%q count=%d", view.searchVisible, view.searchBar.GetText(), view.serverList.GetItemCount())
	}

	// Escape when search bar is hidden is a no-op and does not open search bar.
	if got := view.handleGlobalKeys(esc); got != esc || view.searchVisible {
		t.Fatalf("Escape while search hidden should be no-op: got=%v visible=%v", got, view.searchVisible)
	}

	// Left/Right/Backspace on serverList must not open the search bar.
	for _, key := range []tcell.Key{tcell.KeyLeft, tcell.KeyRight, tcell.KeyBackspace, tcell.KeyBackspace2} {
		view.serverList.InputHandler()(tcell.NewEventKey(key, 0, tcell.ModNone), setFocus)
		if view.searchVisible {
			t.Fatalf("key %v on serverList unexpectedly opened search bar", key)
		}
	}

	// Escape inside focused search bar clears and hides it.
	view.showSearchBar()
	view.searchBar.SetText("stag")
	view.searchBar.InputHandler()(esc, setFocus)
	if view.searchVisible || view.searchBar.GetText() != "" || !view.serverList.HasFocus() {
		t.Fatalf("Esc inside search bar failed: visible=%v query=%q listFocused=%v", view.searchVisible, view.searchBar.GetText(), view.serverList.HasFocus())
	}
}

func TestFocusReturnToMainRebuildThemeDetailsMouseAndInitialFilter(t *testing.T) {
	svc := &initialFilterService{}
	view := NewTUI(zap.NewNop().Sugar(), svc, "test", "test", Options{InitialFilter: "prod"}).(*tui)
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 30)
	view.app.SetScreen(screen)
	view.initializeTheme().buildComponents().buildLayout().bindEvents()
	view.loadInitialData()
	view.shutdown()
	view.app.SetRoot(view.root, true)

	// Startup with InitialFilter lands focus on serverList, not searchBar.
	if !view.serverList.HasFocus() || view.searchBar.HasFocus() {
		t.Fatalf("initial filter focus: list=%v search=%v, want true/false", view.serverList.HasFocus(), view.searchBar.HasFocus())
	}

	// returnToMain with visible search bar must keep focus on serverList.
	view.returnToMain()
	if !view.serverList.HasFocus() || view.searchBar.HasFocus() {
		t.Fatalf("returnToMain stole focus to searchBar: list=%v search=%v", view.serverList.HasFocus(), view.searchBar.HasFocus())
	}

	// Clicking details focuses the embedded TextView; j/k and theme rebuild must keep working.
	view.details.SetRect(60, 2, 40, 12)
	view.details.SetText(strings.Repeat("line\n", 40))
	view.details.Draw(screen)
	view.details.MouseHandler()(tview.MouseLeftDown, tcell.NewEventMouse(65, 5, tcell.Button1, tcell.ModNone), func(p tview.Primitive) {
		view.app.SetFocus(p)
	})
	if !view.details.HasFocus() {
		t.Fatal("mouse click did not focus details")
	}
	view.handleNavigateDown()
	view.details.Draw(screen)
	if row, _ := view.details.GetScrollOffset(); row != 1 {
		t.Fatalf("j after mouse click on details scrolled to row %d, want 1", row)
	}

	// Theme toggle rebuildMainUI preserves details focus and loads filtered servers only once.
	svc.queries = nil
	view.rebuildMainUI()
	if !view.details.HasFocus() {
		t.Fatal("rebuildMainUI did not preserve details focus after SetRoot")
	}
	if len(svc.queries) != 1 || svc.queries[0] != "prod" {
		t.Fatalf("rebuildMainUI loaded servers %d times (%q), want single load for \"prod\"", len(svc.queries), svc.queries)
	}
}

func TestReadonlyReasonShownInDetailsAndNotices(t *testing.T) {
	srv := domain.Server{
		Alias:          "shared",
		Host:           "10.0.0.1",
		SourceFile:     "/home/user/.ssh/config",
		Readonly:       true,
		ReadonlyReason: "split across multiple Host blocks",
	}
	details := NewServerDetails()
	details.UpdateServer(srv)
	if text := details.GetText(true); !strings.Contains(text, "no (read-only: split across multiple Host blocks)") {
		t.Fatalf("details missing ReadonlyReason:\n%s", text)
	}
	if got := readonlyNotice(srv); got != "Read-only: shared (split across multiple Host blocks)" {
		t.Fatalf("readonlyNotice() = %q", got)
	}

	included := domain.Server{Alias: "inc", SourceFile: "/etc/ssh/conf.d/a.conf", Readonly: true}
	if got := readonlyNotice(included); got != "Read-only: inc is managed in /etc/ssh/conf.d/a.conf" {
		t.Fatalf("readonlyNotice(included) = %q", got)
	}
}
