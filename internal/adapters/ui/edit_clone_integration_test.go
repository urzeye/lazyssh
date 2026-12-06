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
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/urzeye/lazyssh/internal/adapters/data/ssh_config_file"
	"github.com/urzeye/lazyssh/internal/core/services"
	"go.uber.org/zap"
)

var testColorTagRe = regexp.MustCompile(`\[[^\]]*\]`)

// advanceFormToField tabs through the currently focused Basic tab form until it
// finds the InputField with the given label, verifying the widget is focused.
func advanceFormToField(t *testing.T, app *tview.Application, wantLabel string) *tview.InputField {
	t.Helper()
	setFocus := func(p tview.Primitive) { app.SetFocus(p) }
	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)

	for range 12 {
		if field, ok := app.GetFocus().(*tview.InputField); ok {
			if testColorTagRe.ReplaceAllString(strings.TrimSpace(field.GetLabel()), "") == wantLabel {
				return field
			}
		}
		app.GetFocus().InputHandler()(tab, setFocus)
	}
	t.Fatalf("did not reach form field %q (last focus: %T)", wantLabel, app.GetFocus())
	return nil
}

// clickFormSaveButton tabs to the Save button on the current form and presses Enter.
func clickFormSaveButton(t *testing.T, app *tview.Application) {
	t.Helper()
	setFocus := func(p tview.Primitive) { app.SetFocus(p) }
	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)
	enter := tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)

	for range 12 {
		if btn, ok := app.GetFocus().(*tview.Button); ok && btn.GetLabel() == "Save" {
			btn.InputHandler()(enter, setFocus)
			return
		}
		app.GetFocus().InputHandler()(tab, setFocus)
	}
	t.Fatalf("did not reach Save button (last focus: %T)", app.GetFocus())
}

// extractHostBlock returns the slice of an SSH config file belonging to the exact
// "Host <alias>" block, stopping before the next top-level Host directive.
func extractHostBlock(t *testing.T, configText, alias string) string {
	t.Helper()
	lines := strings.Split(configText, "\n")
	start := -1
	header := "Host " + alias
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == header || strings.HasPrefix(trimmed, header+" ") {
			start = i
			continue
		}
		if start >= 0 && strings.HasPrefix(trimmed, "Host ") {
			return strings.Join(lines[start:i], "\n")
		}
	}
	if start >= 0 {
		return strings.Join(lines[start:], "\n")
	}
	t.Fatalf("Host block %q not found in config:\n%s", alias, configText)
	return ""
}

func setupRealEditCloneTUI(t *testing.T, configContent string) (*tui, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(sshDir, "config")
	metaPath := filepath.Join(home, "metadata.json")
	if err := os.WriteFile(configPath, []byte(configContent), 0o600); err != nil {
		t.Fatal(err)
	}

	logger := zap.NewNop().Sugar()
	repo := ssh_config_file.NewRepository(logger, configPath, metaPath)
	svc := services.NewServerService(logger, repo)

	view := newTestTUI(svc)
	view.shutdown()
	view.loadServerList()
	view.app.SetRoot(view.root, true)
	return view, configPath
}

func TestHandleServerEditAndCloneUseDeclaredHostConfig(t *testing.T) {
	initial := `Host prod
    HostName 10.0.1.10
    User prod-user
    IdentityFile ~/.ssh/prod_key
    SendEnv APP_ENV

Host *
    ServerAliveInterval 60
    Port 2222
    IdentityFile ~/.ssh/common
    SendEnv LANG
`
	view, configPath := setupRealEditCloneTUI(t, initial)

	// Effective display view must still include inherited Host * directives.
	selected, ok := view.serverList.GetSelectedServer()
	if !ok || selected.Alias != "prod" {
		t.Fatalf("selected server = %+v (ok=%v), want prod", selected, ok)
	}
	if selected.ServerAliveInterval != "60" || selected.Port != 2222 ||
		!slices.Equal(selected.IdentityFiles, []string{"~/.ssh/prod_key", "~/.ssh/common"}) ||
		!slices.Equal(selected.SendEnv, []string{"APP_ENV", "LANG"}) {
		t.Fatalf("effective display server did not inherit Host * values: %+v", selected)
	}

	// (a) Edit and save Host prod twice via handleServerEdit.
	for _, nextUser := range []string{"deploy1", "deploy2"} {
		if !view.serverList.SelectServerByAlias("prod") {
			t.Fatal("failed to select prod")
		}
		view.handleServerEdit()

		userField := advanceFormToField(t, view.app, "User:")
		userField.SetText(nextUser)

		portField := advanceFormToField(t, view.app, "Port:")
		if portField.GetText() != "" {
			t.Fatalf("edit form baked Port = %q, want empty", portField.GetText())
		}
		keysField := advanceFormToField(t, view.app, "Keys:")
		if keysField.GetText() != "~/.ssh/prod_key" {
			t.Fatalf("edit form baked Keys = %q, want ~/.ssh/prod_key", keysField.GetText())
		}

		clickFormSaveButton(t, view.app)
		if _, isModal := view.app.GetFocus().(*tview.Modal); isModal {
			t.Fatalf("edit save for user %q opened unexpected error modal", nextUser)
		}
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	configText := string(data)
	prodBlock := extractHostBlock(t, configText, "prod")

	if !strings.Contains(prodBlock, "HostName 10.0.1.10") || !strings.Contains(prodBlock, "User deploy2") {
		t.Fatalf("Host prod missing expected updates:\n%s", prodBlock)
	}
	for _, forbidden := range []string{
		"ServerAliveInterval 60",
		"Port 2222",
		"Port 22",
		"~/.ssh/common",
		"SendEnv LANG",
	} {
		if strings.Contains(prodBlock, forbidden) {
			t.Fatalf("handleServerEdit baked inherited directive %q into Host prod:\n%s", forbidden, prodBlock)
		}
	}
	if strings.Count(prodBlock, "IdentityFile ~/.ssh/prod_key") != 1 {
		t.Fatalf("IdentityFile duplicated in Host prod:\n%s", prodBlock)
	}
	if strings.Count(prodBlock, "SendEnv APP_ENV") != 1 {
		t.Fatalf("SendEnv duplicated in Host prod:\n%s", prodBlock)
	}

	// (b) Clone Host prod via handleServerClone and save as prod_copy.
	if !view.serverList.SelectServerByAlias("prod") {
		t.Fatal("failed to select prod before clone")
	}
	view.handleServerClone()

	aliasField := advanceFormToField(t, view.app, "Alias:")
	if aliasField.GetText() != "prod_copy" {
		t.Fatalf("clone form Alias = %q, want prod_copy", aliasField.GetText())
	}
	portField := advanceFormToField(t, view.app, "Port:")
	if portField.GetText() != "" {
		t.Fatalf("clone form baked Port = %q, want empty", portField.GetText())
	}
	keysField := advanceFormToField(t, view.app, "Keys:")
	if keysField.GetText() != "~/.ssh/prod_key" {
		t.Fatalf("clone form baked Keys = %q, want ~/.ssh/prod_key", keysField.GetText())
	}

	clickFormSaveButton(t, view.app)
	if _, isModal := view.app.GetFocus().(*tview.Modal); isModal {
		t.Fatal("clone save opened unexpected error modal")
	}

	data, err = os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	configText = string(data)
	copyBlock := extractHostBlock(t, configText, "prod_copy")

	for _, want := range []string{
		"HostName 10.0.1.10",
		"User deploy2",
		"IdentityFile ~/.ssh/prod_key",
		"SendEnv APP_ENV",
	} {
		if !strings.Contains(copyBlock, want) {
			t.Fatalf("cloned Host prod_copy missing %q:\n%s", want, copyBlock)
		}
	}
	for _, forbidden := range []string{
		"ServerAliveInterval 60",
		"Port 2222",
		"Port 22",
		"~/.ssh/common",
		"SendEnv LANG",
	} {
		if strings.Contains(copyBlock, forbidden) {
			t.Fatalf("handleServerClone baked inherited directive %q into Host prod_copy:\n%s", forbidden, copyBlock)
		}
	}
}

func TestHandleServerEditAndCloneSupportOmittedHostName(t *testing.T) {
	initial := `Host app.example.com
    User ops

Host *
    ServerAliveInterval 60
`
	view, configPath := setupRealEditCloneTUI(t, initial)

	// Edit a valid OpenSSH Host block that omits HostName.
	view.handleServerEdit()
	hostField := advanceFormToField(t, view.app, "Host/IP:")
	if hostField.GetText() != "" {
		t.Fatalf("omitted HostName prefilled %q, want empty", hostField.GetText())
	}
	userField := advanceFormToField(t, view.app, "User:")
	userField.SetText("admin")
	clickFormSaveButton(t, view.app)
	if _, isModal := view.app.GetFocus().(*tview.Modal); isModal {
		t.Fatal("editing a host without HostName failed validation or save")
	}

	// Clone a host that omits HostName.
	if !view.serverList.SelectServerByAlias("app.example.com") {
		t.Fatal("failed to select app.example.com before clone")
	}
	view.handleServerClone()
	clickFormSaveButton(t, view.app)
	if _, isModal := view.app.GetFocus().(*tview.Modal); isModal {
		t.Fatal("cloning a host without HostName failed validation or save")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	configText := string(data)

	for _, alias := range []string{"app.example.com", "app.example.com_copy"} {
		block := extractHostBlock(t, configText, alias)
		if !strings.Contains(block, "User admin") {
			t.Fatalf("Host %s missing User admin:\n%s", alias, block)
		}
		if strings.Contains(block, "HostName") || strings.Contains(block, "ServerAliveInterval 60") {
			t.Fatalf("Host %s unexpectedly gained HostName or Host * options:\n%s", alias, block)
		}
	}
}

func TestHandleServerEditAndCloneSurfaceGetHostConfigErrors(t *testing.T) {
	initial := `Host prod
    HostName 10.0.1.10
`
	view, configPath := setupRealEditCloneTUI(t, initial)

	// Remove the config file behind the TUI's back so GetHostConfig fails cleanly.
	if err := os.Remove(configPath); err != nil {
		t.Fatal(err)
	}

	view.handleServerEdit()
	if got := view.statusBar.GetText(true); !strings.Contains(got, "Failed to load host config:") {
		t.Fatalf("edit error status = %q, want Failed to load host config", got)
	}
	if _, isInput := view.app.GetFocus().(*tview.InputField); isInput {
		t.Fatal("handleServerEdit opened form despite GetHostConfig failure")
	}

	view.statusBar.SetText("")
	view.handleServerClone()
	if got := view.statusBar.GetText(true); !strings.Contains(got, "Failed to load host config:") {
		t.Fatalf("clone error status = %q, want Failed to load host config", got)
	}
	if _, isInput := view.app.GetFocus().(*tview.InputField); isInput {
		t.Fatal("handleServerClone opened form despite GetHostConfig failure")
	}
}
