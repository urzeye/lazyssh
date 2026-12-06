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
	"slices"
	"strings"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
	"go.uber.org/zap"
)

func TestSingleOptionsStayInSyncWithSSHUtil(t *testing.T) {
	want := sshutil.SingleOptionDescriptors()
	if len(sshSingleOptions) != len(want) {
		t.Fatalf("len(sshSingleOptions) = %d, want %d", len(sshSingleOptions), len(want))
	}

	for i, spec := range sshSingleOptions {
		if spec.canonical != want[i].Canonical {
			t.Fatalf("option[%d] canonical = %q, want %q", i, spec.canonical, want[i].Canonical)
		}
		if !slices.Equal(spec.aliases, want[i].Aliases) {
			t.Fatalf("option[%d] (%s) aliases = %#v, want %#v", i, spec.canonical, spec.aliases, want[i].Aliases)
		}
	}
}

func TestValidateAddTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rootCfg := filepath.Join(sshDir, "config")
	managedCfg := filepath.Join(sshDir, "config.local")
	metaPath := filepath.Join(home, ".lazyssh", "metadata.json")

	if err := os.WriteFile(rootCfg, []byte("Host existing\n    HostName 10.0.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Read-only repository rejects ValidateAddTarget without writing.
	roRepo := NewReadOnlyRepository(zap.NewNop().Sugar(), rootCfg, metaPath).(*Repository)
	if err := roRepo.ValidateAddTarget(); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("read-only ValidateAddTarget() = %v, want read-only error", err)
	}

	// Managed mode without Include rejects ValidateAddTarget and does not create managedCfg.
	managedRepo := NewRepositoryWithWritePath(zap.NewNop().Sugar(), rootCfg, managedCfg, metaPath).(*Repository)
	if err := managedRepo.ValidateAddTarget(); err == nil || !strings.Contains(err.Error(), "Include") {
		t.Fatalf("unincluded managed ValidateAddTarget() = %v, want Include error", err)
	}
	if _, err := os.Stat(managedCfg); !os.IsNotExist(err) {
		t.Fatalf("ValidateAddTarget created %s", managedCfg)
	}
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("ValidateAddTarget created %s", metaPath)
	}

	// Managed mode with Include passes even before managedCfg exists on disk.
	if err := os.WriteFile(rootCfg, []byte("Include config.local\nHost existing\n    HostName 10.0.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := managedRepo.ValidateAddTarget(); err != nil {
		t.Fatalf("included managed ValidateAddTarget() error = %v", err)
	}
	if _, err := os.Stat(managedCfg); !os.IsNotExist(err) {
		t.Fatalf("ValidateAddTarget unexpectedly created %s", managedCfg)
	}
}

func TestEmptyMetadataPathRejectsWritesWithoutCreatingConfig(t *testing.T) {
	dir := t.TempDir()
	newCfg := filepath.Join(dir, "brand-new-config")

	repo := NewRepository(zap.NewNop().Sugar(), newCfg, "").(*Repository)
	if err := repo.ValidateAddTarget(); err == nil || !strings.Contains(err.Error(), "home directory") {
		t.Fatalf("ValidateAddTarget() = %v, want home directory error", err)
	}
	if err := repo.AddServer(domain.Server{Alias: "box", Host: "10.0.0.1"}); err == nil {
		t.Fatal("AddServer with empty metadata path should fail")
	}
	if _, err := os.Stat(newCfg); !os.IsNotExist(err) {
		t.Fatalf("AddServer partially created %s despite empty metadata path", newCfg)
	}
	if err := repo.SetPinned("box", true); err == nil {
		t.Fatal("SetPinned with empty metadata path should fail")
	}
	if err := repo.UpdateTags(domain.Server{Alias: "box"}, []string{"prod"}); err == nil {
		t.Fatal("UpdateTags with empty metadata path should fail")
	}

	// Read-only listing still succeeds when config exists even with empty metadata path.
	if err := os.WriteFile(newCfg, []byte("Host robox\n    HostName 10.0.0.2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	servers, err := repo.ListServers()
	if err != nil || len(servers) != 1 || servers[0].Alias != "robox" {
		t.Fatalf("ListServers() with empty metadata path = (%+v, %v)", servers, err)
	}
}
