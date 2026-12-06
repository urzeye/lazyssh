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
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"go.uber.org/zap"
)

func TestBackupsStoredOutsideSSHDirAndDoNotPolluteIncludeGlobs(t *testing.T) {
	t.Run("Include config.* does not load backup ghost hosts", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)

		sshDir := filepath.Join(home, ".ssh")
		if err := os.MkdirAll(sshDir, 0o700); err != nil {
			t.Fatal(err)
		}

		rootConfig := filepath.Join(sshDir, "config")
		metaPath := filepath.Join(home, ".lazyssh", "metadata.json")
		initial := "Include config.*\n\nHost ghost-target\n    HostName 10.1.0.1\n\nHost keeper\n    HostName 10.1.0.2\n"
		if err := os.WriteFile(rootConfig, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}

		repo := NewRepository(zap.NewNop().Sugar(), rootConfig, metaPath)
		if err := repo.DeleteServer(domain.Server{Alias: "ghost-target"}); err != nil {
			t.Fatalf("DeleteServer() error = %v", err)
		}

		// SSH config directory must not contain any backup files.
		sshEntries, err := os.ReadDir(sshDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range sshEntries {
			if strings.Contains(entry.Name(), "backup") {
				t.Fatalf("unexpected backup file in SSH dir: %s", entry.Name())
			}
		}

		// ListServers must not load deleted host from backup files via `Include config.*`.
		servers, err := repo.ListServers()
		if err != nil {
			t.Fatalf("ListServers() error = %v", err)
		}
		if len(servers) != 1 || servers[0].Alias != "keeper" {
			t.Fatalf("ListServers() = %+v, want only keeper without backup ghosts", servers)
		}

		// Verify backup directory location, naming convention, and permissions.
		backupDir := filepath.Join(filepath.Dir(metaPath), "backups")
		dirInfo, err := os.Stat(backupDir)
		if err != nil {
			t.Fatalf("stat backup dir: %v", err)
		}
		if runtime.GOOS != "windows" && dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("backup dir mode = %o, want 0700", dirInfo.Mode().Perm())
		}

		sum := sha256.Sum256([]byte(canonicalConfigPath(rootConfig)))
		expectedKey := "config-" + hex.EncodeToString(sum[:6])
		expectedOriginal := expectedKey + ".original.backup"

		entries, err := os.ReadDir(backupDir)
		if err != nil {
			t.Fatal(err)
		}
		var foundOriginal, foundRolling bool
		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != SSHConfigPerms {
				t.Fatalf("backup file %s mode = %o, want 0600", entry.Name(), info.Mode().Perm())
			}
			switch {
			case entry.Name() == expectedOriginal:
				foundOriginal = true
			case strings.HasPrefix(entry.Name(), expectedKey+"-") && strings.HasSuffix(entry.Name(), BackupSuffix):
				foundRolling = true
			default:
				t.Fatalf("unexpected backup filename: %s", entry.Name())
			}
		}
		if !foundOriginal || !foundRolling {
			t.Fatalf("missing backups in %s: original=%v rolling=%v entries=%v", backupDir, foundOriginal, foundRolling, entries)
		}
	})

	t.Run("Include config.d/* with managed target does not load backup ghost hosts", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)

		sshDir := filepath.Join(home, ".ssh")
		confDir := filepath.Join(sshDir, "config.d")
		if err := os.MkdirAll(confDir, 0o700); err != nil {
			t.Fatal(err)
		}

		rootConfig := filepath.Join(sshDir, "config")
		managedConfig := filepath.Join(confDir, "local")
		metaPath := filepath.Join(home, ".lazyssh", "metadata.json")

		if err := os.WriteFile(rootConfig, []byte("Include config.d/*\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(managedConfig, []byte("Host temp-host\n    HostName 10.2.0.1\n\nHost live-host\n    HostName 10.2.0.2\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		repo := NewRepositoryWithWritePath(zap.NewNop().Sugar(), rootConfig, managedConfig, metaPath)
		if err := repo.DeleteServer(domain.Server{Alias: "temp-host"}); err != nil {
			t.Fatalf("DeleteServer() error = %v", err)
		}

		confEntries, err := os.ReadDir(confDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(confEntries) != 1 || confEntries[0].Name() != "local" {
			t.Fatalf("config.d polluted with extra files: %v", confEntries)
		}

		servers, err := repo.ListServers()
		if err != nil {
			t.Fatalf("ListServers() error = %v", err)
		}
		if len(servers) != 1 || servers[0].Alias != "live-host" {
			t.Fatalf("ListServers() = %+v, want only live-host", servers)
		}
	})
}

func TestBackupsIsolateSameBasenamePathsAndKeepMaxRollingBackups(t *testing.T) {
	dir := t.TempDir()
	metaPath := filepath.Join(dir, "metadata.json")
	backupDir := filepath.Join(dir, "backups")

	dirA := filepath.Join(dir, "env-a")
	dirB := filepath.Join(dir, "env-b")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	cfgA := filepath.Join(dirA, "config")
	cfgB := filepath.Join(dirB, "config")
	if err := os.WriteFile(cfgA, []byte("Host a1\n    HostName 10.10.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgB, []byte("Host b1\n    HostName 10.20.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	repoA := NewRepository(zap.NewNop().Sugar(), cfgA, metaPath).(*Repository)
	repoB := NewRepository(zap.NewNop().Sugar(), cfgB, metaPath).(*Repository)

	if repoA.backupKey() == repoB.backupKey() {
		t.Fatalf("same basename in different directories produced identical backupKey: %s", repoA.backupKey())
	}

	// Mutate both configs so each gets an original backup and initial rolling backup.
	if err := repoA.AddServer(domain.Server{Alias: "a2", Host: "10.10.0.2"}); err != nil {
		t.Fatal(err)
	}
	if err := repoB.AddServer(domain.Server{Alias: "b2", Host: "10.20.0.2"}); err != nil {
		t.Fatal(err)
	}

	// Seed 12 older rolling backups for repoA and 2 extra rolling backups for repoB.
	baseTime := time.Now().Add(-time.Hour)
	for i := 0; i < 12; i++ {
		p := filepath.Join(backupDir, fmt.Sprintf("%s-%d-%s", repoA.backupKey(), baseTime.Add(time.Duration(i)*time.Second).UnixMilli(), BackupSuffix))
		if err := os.WriteFile(p, []byte("old-a"), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := baseTime.Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		p := filepath.Join(backupDir, fmt.Sprintf("%s-%d-%s", repoB.backupKey(), baseTime.Add(time.Duration(i)*time.Second).UnixMilli(), BackupSuffix))
		if err := os.WriteFile(p, []byte("old-b"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Trigger a backup on repoA; pruning must trim only repoA's rolling backups to MaxBackups.
	if err := repoA.AddServer(domain.Server{Alias: "a3", Host: "10.10.0.3"}); err != nil {
		t.Fatal(err)
	}

	backupsA, err := repoA.findBackupFiles(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(backupsA) != MaxBackups {
		t.Fatalf("repoA rolling backups = %d, want %d", len(backupsA), MaxBackups)
	}

	backupsB, err := repoB.findBackupFiles(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(backupsB) != 3 {
		t.Fatalf("repoB rolling backups = %d, want 3 (untouched by repoA pruning)", len(backupsB))
	}

	for _, orig := range []string{repoA.originalBackupName(), repoB.originalBackupName()} {
		if _, err := os.Stat(filepath.Join(backupDir, orig)); err != nil {
			t.Fatalf("original backup %s missing: %v", orig, err)
		}
	}
}

func TestBackupDirFallsBackToUserHomeWhenMetadataPathEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	repo := &Repository{metadataManager: newMetadataManager("", zap.NewNop().Sugar())}
	dir, err := repo.backupDir()
	if err != nil {
		t.Fatalf("backupDir() error = %v", err)
	}
	want := filepath.Join(home, ".lazyssh", "backups")
	if dir != want {
		t.Fatalf("backupDir() = %q, want %q", dir, want)
	}
}
