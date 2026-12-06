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

	"github.com/urzeye/lazyssh/internal/core/domain"
)

func TestThemeModeToggle(t *testing.T) {
	if got := ThemeDark.Toggle(); got != ThemeLight {
		t.Fatalf("ThemeDark.Toggle() = %q, want %q", got, ThemeLight)
	}
	if got := ThemeLight.Toggle(); got != ThemeDark {
		t.Fatalf("ThemeLight.Toggle() = %q, want %q", got, ThemeDark)
	}
}

func TestSetCurrentThemeFallsBackToDark(t *testing.T) {
	SetCurrentTheme(ThemeMode("unknown"))
	if CurrentTheme.Mode != ThemeDark {
		t.Fatalf("CurrentTheme.Mode = %q, want %q", CurrentTheme.Mode, ThemeDark)
	}
}

func TestThemeTagSyntaxAndLightThemeColors(t *testing.T) {
	orig := CurrentTheme.Mode
	defer SetCurrentTheme(orig)

	SetCurrentTheme(ThemeLight)
	if CurrentTheme.BadgeText != "white" {
		t.Fatalf("light BadgeText = %q, want white", CurrentTheme.BadgeText)
	}
	tag := makeTag("v1.0.0", CurrentTheme.Success)
	if !strings.HasPrefix(tag, "[white:"+CurrentTheme.Success+":b]") || !strings.HasSuffix(tag, "[-:-:-]") {
		t.Fatalf("makeTag light = %q, want valid [fg:bg:b]...[-:-:-]", tag)
	}

	hint := NewHintBar().GetText(false)
	if strings.Contains(hint, "[-:-:b]") {
		t.Fatalf("hint bar leaks bold tag: %q", hint)
	}

	line, _ := formatServerLine(domain.Server{Alias: "prod", Host: "10.0.0.1"}, 4, false)
	if strings.Contains(line, "::b]prod[-]") || !strings.Contains(line, "::b]prod[-:-:-]") {
		t.Fatalf("formatServerLine leaks bold tag: %q", line)
	}

	details := NewServerDetails()
	details.UpdateServer(domain.Server{Alias: "prod", Host: "10.0.0.1", ProxyJump: "bastion"})
	rawDetails := details.GetText(false)
	for _, leaky := range []string{"[::b]prod[-]", "[::b]Basic Settings:[-]", "[::b]Advanced Settings:[-]", "[::b]Commands:[-]"} {
		if strings.Contains(rawDetails, leaky) {
			t.Fatalf("ServerDetails leaks bold tag %q in:\n%s", leaky, rawDetails)
		}
	}

	form := NewServerForm(ServerFormAdd, nil).SetVersionInfo("v1.0.0", "abcdef1")
	tabText := form.tabBar.GetText(false)
	helpText := form.helpPanel.GetText(false)
	for _, hardcoded := range []string{"[black:white:b]", "[gray", "[yellow", "[cyan]", "[dim]"} {
		if strings.Contains(tabText, hardcoded) || strings.Contains(helpText, hardcoded) {
			t.Fatalf("ServerForm retains hardcoded dark-only tag %q", hardcoded)
		}
	}
}
