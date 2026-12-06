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
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kevinburke/ssh_config"
)

const deferredIncludeKeyPrefix = "__lazyssh_include_"

// loadConfig reads and parses the SSH config file.
// If the file does not exist, it returns an empty config without error to support first-run behavior.
func (r *Repository) loadConfig() (*ssh_config.Config, error) {
	return r.loadConfigAt(r.writeConfigPath)
}

func (r *Repository) loadConfigAt(path string) (*ssh_config.Config, error) {
	// #nosec G304 -- the SSH config path is controlled internally, not arbitrary user input.
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &ssh_config.Config{Hosts: []*ssh_config.Host{}}, nil
		}
		return nil, fmt.Errorf("failed to open config file: %w", err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			r.logger.Warnf("failed to close config file: %v", cerr)
		}
	}()

	cfg, err := decodeConfig(file)
	if err != nil {
		return nil, fmt.Errorf("failed to decode config: %w", err)
	}

	return cfg, nil
}

func decodeConfig(reader io.Reader) (*ssh_config.Config, error) {
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	// Normalize CRLF to LF before lexing: upstream ssh_config emits an extra
	// empty line token on each '\r' in CRLF line endings.
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))

	// Defer Include directive parsing so ssh_config.Decode does not eagerly glob
	// and read files on disk (which fails on matched subdirectories, recursion
	// cycles >5 levels, or broken conditional Match includes). flattenConfig
	// expands Include directives safely in OpenSSH evaluation order instead.
	sanitized, deferred := deferIncludeDirectives(raw)
	cfg, err := ssh_config.Decode(bytes.NewReader(sanitized))
	if err != nil {
		return nil, err
	}
	if deferred {
		restoreDeferredIncludeKeys(cfg)
	}

	// The parser retains negation in its matcher but drops it from Pattern.Str.
	// Restore the spelling for listing and serialization without changing matching.
	for _, host := range cfg.Hosts {
		for _, pattern := range host.Patterns {
			single := &ssh_config.Host{Patterns: []*ssh_config.Pattern{pattern}}
			if !strings.HasPrefix(pattern.Str, "!") && !single.Matches(pattern.Str) {
				pattern.Str = "!" + pattern.Str
			}
		}
	}
	return cfg, nil
}

func deferIncludeDirectives(raw []byte) ([]byte, bool) {
	const kwLen = len("include")

	var out bytes.Buffer
	deferred := false
	offset := 0

	for _, line := range bytes.SplitAfter(raw, []byte("\n")) {
		trimmed := bytes.TrimLeft(line, " \t")
		indent := len(line) - len(trimmed)
		isInclude := len(trimmed) >= kwLen &&
			strings.EqualFold(string(trimmed[:kwLen]), "include") &&
			(len(trimmed) == kwLen || trimmed[kwLen] == ' ' || trimmed[kwLen] == '\t' || trimmed[kwLen] == '=' || trimmed[kwLen] == '\n' || trimmed[kwLen] == '\r')

		if isInclude {
			if !deferred {
				out.Grow(len(raw) + 64)
				out.Write(raw[:offset])
				deferred = true
			}
			out.Write(line[:indent])
			out.WriteString(deferredIncludeKeyPrefix)
			out.Write(trimmed)
		} else if deferred {
			out.Write(line)
		}
		offset += len(line)
	}

	if !deferred {
		return raw, false
	}
	return out.Bytes(), true
}

func restoreDeferredIncludeKeys(cfg *ssh_config.Config) {
	for _, host := range cfg.Hosts {
		for _, node := range host.Nodes {
			if kv, ok := node.(*ssh_config.KV); ok && strings.HasPrefix(kv.Key, deferredIncludeKeyPrefix) {
				kv.Key = strings.TrimPrefix(kv.Key, deferredIncludeKeyPrefix)
			}
		}
	}
}

// saveConfig writes the SSH config back to the file with atomic operations and backup management.
func (r *Repository) saveConfig(cfg *ssh_config.Config) error {
	writePath := resolvedWriteConfigPath(r.writeConfigPath)
	configDir := filepath.Dir(writePath)
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	tempFile, err := r.writeTempConfig(configDir, cfg)
	if err != nil {
		return fmt.Errorf("failed to write temporary config file: %w", err)
	}

	renamed := false
	defer func() {
		if renamed {
			return
		}
		if removeErr := os.Remove(tempFile); removeErr != nil && !os.IsNotExist(removeErr) {
			r.logger.Warnf("failed to remove temporary file %s: %v", tempFile, removeErr)
		}
	}()

	// Ensure a one-time original backup exists before any modifications managed by lazyssh.
	if err := r.createOriginalBackupIfNeeded(); err != nil {
		return fmt.Errorf("failed to create original backup: %w", err)
	}

	if err := r.createBackup(); err != nil {
		return fmt.Errorf("failed to create backup: %w", err)
	}

	if err := os.Rename(tempFile, writePath); err != nil {
		return fmt.Errorf("failed to atomically replace config file: %w", err)
	}
	renamed = true

	r.logger.Infof("SSH config successfully updated: %s", r.writeConfigPath)
	return nil
}

// writeTempConfig creates a 0600 temporary file in dir, writes cfg, syncs, and closes it.
func (r *Repository) writeTempConfig(dir string, cfg *ssh_config.Config) (string, error) {
	file, err := os.CreateTemp(dir, filepath.Base(r.writeConfigPath)+".*"+TempSuffix)
	if err != nil {
		return "", fmt.Errorf("create temporary file: %w", err)
	}
	tempPath := file.Name()

	if _, err := file.WriteString(cfg.String()); err != nil {
		_ = file.Close()
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("write config content: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("sync config file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("close temporary file: %w", err)
	}

	return tempPath, nil
}

func resolvedWriteConfigPath(path string) string {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return path
	}

	if resolvedPath, err := filepath.EvalSymlinks(path); err == nil && resolvedPath != "" {
		return resolvedPath
	}

	// Preserve dangling symlinks (e.g., dotfiles symlink whose target file is not created yet).
	target, err := os.Readlink(path)
	if err != nil || target == "" {
		return path
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target)
}
