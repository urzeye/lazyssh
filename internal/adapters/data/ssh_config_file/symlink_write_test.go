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

package ssh_config_file

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"go.uber.org/zap"
)

func TestAddServerPreservesSymlinkedConfigPath(t *testing.T) {
	tempDir := t.TempDir()
	realConfigDir := filepath.Join(tempDir, "real")
	linkDir := filepath.Join(tempDir, "linked")
	metadataPath := filepath.Join(tempDir, "metadata.json")

	for _, dir := range []string{realConfigDir, linkDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	realConfigPath := filepath.Join(realConfigDir, "config")
	linkConfigPath := filepath.Join(linkDir, "config")
	configContent := "Host existing\n    HostName 10.0.0.1\n    User root\n"
	if err := os.WriteFile(realConfigPath, []byte(configContent), 0o600); err != nil {
		t.Fatalf("write real config: %v", err)
	}

	if err := os.Symlink(realConfigPath, linkConfigPath); err != nil {
		t.Fatalf("symlink %s -> %s: %v", linkConfigPath, realConfigPath, err)
	}

	repo := NewRepository(zap.NewNop().Sugar(), linkConfigPath, metadataPath)
	err := repo.AddServer(domain.Server{
		Alias: "new-server",
		Host:  "10.0.0.2",
		User:  "deploy",
		Port:  22,
	})
	if err != nil {
		t.Fatalf("AddServer() error = %v", err)
	}

	info, err := os.Lstat(linkConfigPath)
	if err != nil {
		t.Fatalf("lstat symlinked config: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("config path should remain a symlink, mode = %v", info.Mode())
	}

	realConfigAfter, err := os.ReadFile(realConfigPath)
	if err != nil {
		t.Fatalf("read real config after add: %v", err)
	}
	if !strings.Contains(string(realConfigAfter), "Host new-server") {
		t.Fatalf("real config should contain new server entry\n%s", string(realConfigAfter))
	}

	linkTarget, err := os.Readlink(linkConfigPath)
	if err != nil {
		t.Fatalf("readlink config path: %v", err)
	}
	if linkTarget != realConfigPath {
		t.Fatalf("symlink target = %q, want %q", linkTarget, realConfigPath)
	}
}

func TestAddServerPreservesDanglingSymlinkAbsoluteAndRelative(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	tests := []struct {
		name          string
		symlinkTarget func(tempDir, linkDir string) (rawTarget, expectedResolved string)
	}{
		{
			name: "absolute dangling symlink target",
			symlinkTarget: func(tempDir, _ string) (string, string) {
				target := filepath.Join(tempDir, "dotfiles", "ssh", "config")
				return target, target
			},
		},
		{
			name: "relative dangling symlink target",
			symlinkTarget: func(tempDir, _ string) (string, string) {
				return filepath.Join("..", "dotfiles", "config"), filepath.Join(tempDir, "dotfiles", "config")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			linkDir := filepath.Join(tempDir, "ssh")
			if err := os.MkdirAll(linkDir, 0o700); err != nil {
				t.Fatal(err)
			}

			linkPath := filepath.Join(linkDir, "config")
			rawTarget, expectedResolved := tc.symlinkTarget(tempDir, linkDir)
			if err := os.Symlink(rawTarget, linkPath); err != nil {
				t.Fatalf("symlink %s -> %s: %v", linkPath, rawTarget, err)
			}

			if got := resolvedWriteConfigPath(linkPath); got != expectedResolved {
				t.Fatalf("resolvedWriteConfigPath(%q) = %q, want %q", linkPath, got, expectedResolved)
			}

			repo := NewRepository(zap.NewNop().Sugar(), linkPath, filepath.Join(tempDir, "metadata.json"))
			if err := repo.AddServer(domain.Server{
				Alias: "dangling-host",
				Host:  "10.30.0.1",
				User:  "ops",
				Port:  22,
			}); err != nil {
				t.Fatalf("AddServer() on dangling symlink error = %v", err)
			}

			info, err := os.Lstat(linkPath)
			if err != nil {
				t.Fatalf("lstat linkPath: %v", err)
			}
			if info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("dangling symlink was replaced with regular file, mode = %v", info.Mode())
			}

			gotTarget, err := os.Readlink(linkPath)
			if err != nil {
				t.Fatalf("readlink: %v", err)
			}
			if gotTarget != rawTarget {
				t.Fatalf("symlink target = %q, want %q", gotTarget, rawTarget)
			}

			written, err := os.ReadFile(expectedResolved)
			if err != nil {
				t.Fatalf("read resolved target %s: %v", expectedResolved, err)
			}
			if !strings.Contains(string(written), "Host dangling-host") {
				t.Fatalf("resolved target missing new server:\n%s", string(written))
			}

			servers, err := repo.ListServers()
			if err != nil {
				t.Fatalf("ListServers() after dangling symlink write error = %v", err)
			}
			if len(servers) != 1 || servers[0].Alias != "dangling-host" || servers[0].Host != "10.30.0.1" {
				t.Fatalf("ListServers() = %+v, want dangling-host", servers)
			}
		})
	}
}
