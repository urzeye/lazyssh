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
	"path/filepath"
	"strings"
	"testing"

	"github.com/rivo/tview"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
)

type scpHelperService struct{ ports.ServerService }

func (s scpHelperService) GetConfigFile() string { return "config" }

func TestSCPHelperOpensWithoutProbingClient(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	app := tview.NewApplication()
	defer app.Stop()
	list := NewServerList()
	list.UpdateServers([]domain.Server{{Alias: "prod"}})
	view := &tui{app: app, serverList: list, serverService: scpHelperService{}}
	view.handleSCP()
	if _, ok := app.GetFocus().(*tview.DropDown); !ok {
		t.Fatalf("SCP helper did not open its form without scp in PATH: focus %T", app.GetFocus())
	}
}

func TestSCPCommandPreservesAliasAndConfig(t *testing.T) {
	for _, upload := range []bool{true, false} {
		unixCmd, err := buildSCPCommandForPlatform("prod", "/config dir/custom ssh", "/local dir/file's name", "/remote dir/file", upload, true, false, false)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(unixCmd, " -s ") || strings.Contains(unixCmd, " -O ") {
			t.Fatalf("default SCP command should not force -s or -O: %s", unixCmd)
		}
		wantLocal := `'/local dir/file'"'"'s name'`
		wantRemote := `'prod:/remote dir/file'`
		if !strings.Contains(unixCmd, "scp -F '/config dir/custom ssh' -r -- ") || !strings.Contains(unixCmd, wantLocal) || !strings.Contains(unixCmd, wantRemote) {
			t.Fatalf("unexpected Unix command: %s", unixCmd)
		}
		if (strings.Index(unixCmd, wantLocal) < strings.Index(unixCmd, wantRemote)) != upload {
			t.Fatalf("wrong direction in Unix command: %s", unixCmd)
		}

		winCmd, err := buildSCPCommandForPlatform("prod", `C:\config dir\custom ssh`, `C:\local dir\file's name`, `/remote dir/file`, upload, true, false, true)
		if err != nil {
			t.Fatal(err)
		}
		wantWinConfig := `"C:/config dir/custom ssh"`
		wantWinLocal := `"C:/local dir/file's name"`
		wantWinRemote := `"prod:/remote dir/file"`
		if !strings.Contains(winCmd, "scp -F "+wantWinConfig+" -r -- ") || !strings.Contains(winCmd, wantWinLocal) || !strings.Contains(winCmd, wantWinRemote) {
			t.Fatalf("unexpected Windows command: %s", winCmd)
		}
		if (strings.Index(winCmd, wantWinLocal) < strings.Index(winCmd, wantWinRemote)) != upload {
			t.Fatalf("wrong direction in Windows command: %s", winCmd)
		}
	}
}

func TestSCPCommandLegacyOption(t *testing.T) {
	plain, err := buildSCPCommandForPlatform("prod", "/etc/ssh/config", "/tmp/file", "/var/tmp", true, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "scp -F /etc/ssh/config -- /tmp/file prod:/var/tmp" {
		t.Fatalf("unexpected default command: %s", plain)
	}

	legacy, err := buildSCPCommandForPlatform("prod", "/etc/ssh/config", "/tmp/file", "/var/tmp", true, false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if legacy != "scp -O -F /etc/ssh/config -- /tmp/file prod:/var/tmp" {
		t.Fatalf("unexpected legacy command: %s", legacy)
	}

	// Legacy -O escapes remote whitespace/metacharacters while keeping leading ~/ expandable.
	legacySpace, err := buildSCPCommandForPlatform("prod", "/etc/ssh/config", "/tmp/file", "~/my docs/a b.txt", true, false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if legacySpace != `scp -O -F /etc/ssh/config -- /tmp/file 'prod:~/my\ docs/a\ b.txt'` {
		t.Fatalf("unexpected legacy spaced remote command: %s", legacySpace)
	}
}

func TestSCPTrimsInputsAndWarnsWindowsPowerShellChars(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cmd, err := buildSCPCommandForPlatform(" prod ", " config ", " ~/file.txt ", " ~/remote ", true, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	wantLocal := quoteSCPArg(filepath.Join(home, "file.txt"), false)
	if !strings.Contains(cmd, wantLocal) || !strings.Contains(cmd, "prod:~/remote") {
		t.Fatalf("trimmed SCP command unexpected: %s", cmd)
	}

	winPreview := formatSCPPreview(`scp -F config -- C:/file "prod:/tmp/$HOME"`, true)
	if !strings.Contains(winPreview, "PowerShell") {
		t.Fatalf("expected PowerShell hint for Windows $ path, got: %s", winPreview)
	}
	unixPreview := formatSCPPreview(`scp -F config -- /file 'prod:/tmp/$HOME'`, false)
	if strings.Contains(unixPreview, "PowerShell") {
		t.Fatalf("unexpected PowerShell hint on Unix: %s", unixPreview)
	}
}

func TestSCPExpandsLocalHomePreservesTrailingSlashAndKeepsRemoteHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, tc := range []struct {
		name      string
		localPath string
		windows   bool
		wantLocal string
	}{
		{
			name:      "unix file",
			localPath: "~/file",
			windows:   false,
			wantLocal: filepath.Join(home, "file"),
		},
		{
			name:      "unix dir trailing slash",
			localPath: "~/dir/",
			windows:   false,
			wantLocal: filepath.Join(home, "dir") + "/",
		},
		{
			name:      "unix home trailing slash",
			localPath: "~/",
			windows:   false,
			wantLocal: strings.TrimRight(home, "/") + "/",
		},
		{
			name:      "unix bare home",
			localPath: "~",
			windows:   false,
			wantLocal: home,
		},
		{
			name:      "windows dir trailing backslash",
			localPath: `~\dir\`,
			windows:   true,
			wantLocal: strings.ReplaceAll(filepath.ToSlash(filepath.Join(home, "dir")), `\`, "/") + "/",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command, err := buildSCPCommandForPlatform("prod", "config", tc.localPath, "~/remote", true, false, false, tc.windows)
			if err != nil {
				t.Fatal(err)
			}
			wantLocal := quoteSCPArg(tc.wantLocal, tc.windows)
			if !strings.Contains(command, wantLocal) || !strings.Contains(command, "prod:~/remote") {
				t.Fatalf("command = %s, want local %s and unexpanded remote prod:~/remote", command, wantLocal)
			}
		})
	}
}

func TestSCPGuardsRelativeLocalPathWithColon(t *testing.T) {
	unixCmd, err := buildSCPCommandForPlatform("prod", "config", "foo:bar", ".", true, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unixCmd, "-- ./foo:bar prod:.") {
		t.Fatalf("expected ./ prefix for relative colon path on Unix: %s", unixCmd)
	}

	winCmd, err := buildSCPCommandForPlatform("prod", `C:\Users\me\.ssh\config`, `C:\Users\me\file.txt`, ".", true, false, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if winCmd != "scp -F C:/Users/me/.ssh/config -- C:/Users/me/file.txt prod:." {
		t.Fatalf("unexpected Windows drive path command: %s", winCmd)
	}
}

func TestSCPRejectsMissingPaths(t *testing.T) {
	for _, args := range [][4]string{
		{"prod", "config", "", "."},
		{"prod", "config", "file", "\n"},
		{"-bad", "config", "file", "."},
		{"user@prod", "config", "file", "."},
		{"prod:22", "config", "file", "."},
	} {
		if _, err := BuildSCPCommand(args[0], args[1], args[2], args[3], true, false, false); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
}
