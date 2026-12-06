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
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupDirPerms = 0o700

// createBackup creates a timestamped backup of the current config file.
func (r *Repository) createBackup() error {
	if _, err := os.Stat(r.writeConfigPath); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("failed to check if config file exists: %w", err)
	}

	dir, err := r.ensureBackupDir()
	if err != nil {
		return err
	}

	timestamp := time.Now().UnixMilli()
	backupPath := filepath.Join(dir, fmt.Sprintf("%s-%d-%s", r.backupKey(), timestamp, BackupSuffix))

	if err := r.copyFile(r.writeConfigPath, backupPath); err != nil {
		return fmt.Errorf("failed to copy config to backup: %w", err)
	}

	r.logger.Infof("Created backup: %s", backupPath)

	backupFiles, err := r.findBackupFiles(dir)
	if err != nil {
		return err
	}

	if len(backupFiles) <= MaxBackups {
		return nil
	}

	sort.Slice(backupFiles, func(i, j int) bool {
		if !backupFiles[i].ModTime().Equal(backupFiles[j].ModTime()) {
			return backupFiles[i].ModTime().After(backupFiles[j].ModTime())
		}
		return backupFiles[i].Name() > backupFiles[j].Name()
	})

	for i := MaxBackups; i < len(backupFiles); i++ {
		oldBackupPath := filepath.Join(dir, backupFiles[i].Name())
		if err := os.Remove(oldBackupPath); err != nil {
			r.logger.Warnf("failed to remove old backup %s: %v", oldBackupPath, err)
			continue
		}
		r.logger.Infof("Removed old backup: %s", oldBackupPath)
	}
	return nil
}

// copyFile copies a file from src to dst with 0600 permissions.
func (r *Repository) copyFile(src, dst string) error {
	// #nosec G304 -- the SSH config path is controlled internally, not arbitrary user input.
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := srcFile.Close(); cerr != nil {
			r.logger.Warnf("failed to close source file %s: %v", src, cerr)
		}
	}()

	// #nosec G304 -- the backup destination path is constructed internally under the lazyssh backup directory.
	destFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, SSHConfigPerms)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := destFile.Close(); cerr != nil {
			r.logger.Warnf("failed to close destination file %s: %v", dst, cerr)
		}
	}()

	if _, err := io.Copy(destFile, srcFile); err != nil {
		return err
	}

	return destFile.Sync()
}

// findBackupFiles finds all rolling backup files for the configured write target.
func (r *Repository) findBackupFiles(dir string) ([]os.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var backupFiles []os.FileInfo
	backupPrefix := r.backupKey() + "-"

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, backupPrefix) && strings.HasSuffix(name, BackupSuffix) {
			info, err := entry.Info()
			if err != nil {
				r.logger.Warnf("failed to get info for backup file %s: %v", name, err)
				continue
			}
			backupFiles = append(backupFiles, info)
		}
	}

	return backupFiles, nil
}

// createOriginalBackupIfNeeded creates a one-time original backup of the current SSH config.
func (r *Repository) createOriginalBackupIfNeeded() error {
	// If no SSH config file, nothing to do.
	if _, err := os.Stat(r.writeConfigPath); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("failed to check if config file exists: %w", err)
	}

	dir, err := r.ensureBackupDir()
	if err != nil {
		return err
	}

	originalBackupPath := filepath.Join(dir, r.originalBackupName())

	if _, err := os.Stat(originalBackupPath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to check if original backup exists: %w", err)
	}

	if err := r.copyFile(r.writeConfigPath, originalBackupPath); err != nil {
		return fmt.Errorf("failed to create original backup: %w", err)
	}

	r.logger.Infof("Created original backup: %s", originalBackupPath)
	return nil
}

func (r *Repository) backupDir() (string, error) {
	if r.metadataManager != nil && strings.TrimSpace(r.metadataManager.filePath) != "" {
		return filepath.Join(filepath.Dir(r.metadataManager.filePath), "backups"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve home directory for backups: %w", err)
	}
	return filepath.Join(home, ".lazyssh", "backups"), nil
}

func (r *Repository) ensureBackupDir() (string, error) {
	dir, err := r.backupDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, backupDirPerms); err != nil {
		return "", fmt.Errorf("failed to create backup directory: %w", err)
	}
	return dir, nil
}

func (r *Repository) backupKey() string {
	canonical := canonicalConfigPath(r.writeConfigPath)
	sum := sha256.Sum256([]byte(canonical))
	return fmt.Sprintf("%s-%s", filepath.Base(r.writeConfigPath), hex.EncodeToString(sum[:6]))
}

func (r *Repository) originalBackupName() string {
	return r.backupKey() + ".original.backup"
}
