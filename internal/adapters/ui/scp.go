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
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/rivo/tview"
)

func quoteWindowsDouble(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for _, ch := range value {
		switch ch {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat("\\", 2*slashes+1))
			b.WriteByte('"')
			slashes = 0
		default:
			if slashes > 0 {
				b.WriteString(strings.Repeat("\\", slashes))
				slashes = 0
			}
			b.WriteRune(ch)
		}
	}
	if slashes > 0 {
		b.WriteString(strings.Repeat("\\", 2*slashes))
	}
	b.WriteByte('"')
	return b.String()
}

func quoteSCPArg(value string, windows bool) string {
	if !needsShellQuoting(value) {
		return value
	}
	if windows {
		return quoteWindowsDouble(value)
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func formatSCPCommand(args []string, windows bool) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "scp")
	for _, arg := range args {
		parts = append(parts, quoteSCPArg(arg, windows))
	}
	return strings.Join(parts, " ")
}

func expandLocalHome(localPath string) (string, error) {
	if localPath != "~" && !strings.HasPrefix(localPath, "~/") && !strings.HasPrefix(localPath, `~\`) {
		return localPath, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if localPath == "~" {
		return home, nil
	}
	trailingSep := localPath[len(localPath)-1]
	hasTrailingSep := trailingSep == '/' || trailingSep == '\\'
	expanded := filepath.Join(home, localPath[2:])
	if hasTrailingSep && !strings.HasSuffix(expanded, "/") && !strings.HasSuffix(expanded, `\`) {
		expanded += string(trailingSep)
	}
	return expanded, nil
}

// escapeLegacySCPRemotePath escapes remote shell whitespace and metacharacters
// for legacy SCP (-O) while keeping a leading "~" or "~/" expandable on the server.
func escapeLegacySCPRemotePath(remotePath string) string {
	if remotePath == "~" {
		return remotePath
	}
	prefix := ""
	rest := remotePath
	if strings.HasPrefix(rest, "~/") {
		prefix = "~/"
		rest = rest[2:]
	}
	var b strings.Builder
	b.Grow(len(remotePath))
	b.WriteString(prefix)
	for _, r := range rest {
		if strings.ContainsRune(" \t\"'`$&;|<>()*?[]{}!#\\", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func formatSCPPreview(command string, windows bool) string {
	if windows && strings.ContainsAny(command, "$`") {
		return command + "\nNote: In PowerShell, quote or escape $ and ` characters."
	}
	return command
}

func BuildSCPCommand(alias, configPath, localPath, remotePath string, upload, recursive, legacy bool) (string, error) {
	return buildSCPCommandForPlatform(alias, configPath, localPath, remotePath, upload, recursive, legacy, runtime.GOOS == windowsOS)
}

func buildSCPCommandForPlatform(alias, configPath, localPath, remotePath string, upload, recursive, legacy, windows bool) (string, error) {
	for _, field := range []struct{ name, value string }{{"alias", alias}, {"SSH config", configPath}, {"local path", localPath}, {"remote path", remotePath}} {
		if strings.TrimSpace(field.value) == "" || strings.ContainsAny(field.value, "\x00\r\n") {
			return "", fmt.Errorf("%s must be nonempty and contain no line breaks", field.name)
		}
	}
	alias = strings.TrimSpace(alias)
	configPath = strings.TrimSpace(configPath)
	localPath = strings.TrimSpace(localPath)
	remotePath = strings.TrimSpace(remotePath)

	if strings.HasPrefix(alias, "-") || strings.ContainsAny(alias, ":@") {
		return "", fmt.Errorf("SCP requires a configured host alias")
	}
	expandedLocal, err := expandLocalHome(localPath)
	if err != nil {
		return "", err
	}
	localPath = expandedLocal
	// A relative local filename containing ':' otherwise looks like a remote target.
	if !windows &&
		!strings.HasPrefix(localPath, "/") &&
		!strings.HasPrefix(localPath, "./") &&
		!strings.HasPrefix(localPath, "../") &&
		strings.Contains(localPath, ":") {
		localPath = "./" + localPath
	}
	if windows {
		configPath = strings.ReplaceAll(configPath, `\`, "/")
		localPath = strings.ReplaceAll(localPath, `\`, "/")
	}
	if legacy {
		remotePath = escapeLegacySCPRemotePath(remotePath)
	}
	args := make([]string, 0, 7)
	if legacy {
		args = append(args, "-O")
	}
	args = append(args, "-F", configPath)
	if recursive {
		args = append(args, "-r")
	}
	args = append(args, "--")
	local, remote := localPath, alias+":"+remotePath
	if upload {
		args = append(args, local, remote)
	} else {
		args = append(args, remote, local)
	}
	return formatSCPCommand(args, windows), nil
}

func (t *tui) handleSCP() {
	server, ok := t.serverList.GetSelectedServer()
	if !ok {
		return
	}
	form := tview.NewForm()
	form.SetBorder(true).SetTitle(" SCP command ")
	local := tview.NewInputField().SetLabel("Local path:").SetFieldWidth(50)
	remote := tview.NewInputField().SetLabel("Remote path:").SetText(".").SetFieldWidth(50)
	upload, recursive, legacy := true, false, false
	preview := tview.NewTextView().SetWrap(true)
	build := func() (string, error) {
		return BuildSCPCommand(server.Alias, t.serverService.GetConfigFile(), local.GetText(), remote.GetText(), upload, recursive, legacy)
	}
	update := func() {
		command, err := build()
		if err != nil {
			preview.SetText(err.Error())
		} else {
			preview.SetText(formatSCPPreview(command, runtime.GOOS == windowsOS))
		}
	}
	local.SetChangedFunc(func(string) { update() })
	remote.SetChangedFunc(func(string) { update() })
	form.AddDropDown("Direction:", []string{"Upload", "Download"}, 0, func(_ string, index int) { upload = index == 0; update() })
	form.AddFormItem(local).AddFormItem(remote)
	form.AddCheckbox("Directory (recursive):", false, func(checked bool) { recursive = checked; update() })
	form.AddCheckbox("Legacy SCP (-O):", false, func(checked bool) { legacy = checked; update() })
	layout := layoutForSCP(form, preview)
	form.AddButton("Copy command", func() {
		command, err := build()
		if err == nil {
			err = clipboard.WriteAll(command)
		}
		if err != nil {
			t.showErrorModal(err.Error(), layout)
			return
		}
		t.returnToMain()
		t.showStatusTemp("SCP command copied")
	})
	form.AddButton("Cancel", t.returnToMain).SetCancelFunc(t.returnToMain)
	update()
	t.app.SetRoot(layout, true)
}

func layoutForSCP(form *tview.Form, preview *tview.TextView) *tview.Flex {
	return tview.NewFlex().SetDirection(tview.FlexRow).AddItem(form, 0, 1, true).AddItem(preview, 4, 0, false)
}
