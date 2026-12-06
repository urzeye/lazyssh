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
	"fmt"
	"slices"
	"strings"

	"github.com/kevinburke/ssh_config"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"go.uber.org/zap"
)

// Repository implements ServerRepository interface for SSH config file operations.
type Repository struct {
	readConfigPath  string
	writeConfigPath string
	readOnly        bool
	metadataManager *metadataManager
	logger          *zap.SugaredLogger
}

// NewRepository creates a new SSH config repository.
func NewRepository(logger *zap.SugaredLogger, configPath, metaDataPath string) ports.ServerRepository {
	return NewRepositoryWithWritePath(logger, configPath, configPath, metaDataPath)
}

// NewRepositoryWithWritePath creates a repository that reads from a root SSH
// config and writes mutations to a managed SSH config file.
func NewRepositoryWithWritePath(logger *zap.SugaredLogger, readConfigPath, writeConfigPath, metaDataPath string) ports.ServerRepository {
	return newRepository(logger, readConfigPath, writeConfigPath, metaDataPath, false)
}

// NewReadOnlyRepository creates a repository that can read SSH config data but
// rejects all SSH config mutations.
func NewReadOnlyRepository(logger *zap.SugaredLogger, configPath, metaDataPath string) ports.ServerRepository {
	return newRepository(logger, configPath, configPath, metaDataPath, true)
}

func newRepository(
	logger *zap.SugaredLogger,
	readConfigPath, writeConfigPath string,
	metaDataPath string,
	readOnly bool,
) ports.ServerRepository {
	if writeConfigPath == "" {
		writeConfigPath = readConfigPath
	}

	return &Repository{
		logger:          logger,
		readConfigPath:  readConfigPath,
		writeConfigPath: writeConfigPath,
		readOnly:        readOnly,
		metadataManager: newMetadataManager(metaDataPath, logger),
	}
}

// ListServers returns all servers from the SSH config and included files.
func (r *Repository) ListServers() ([]domain.Server, error) {
	servers, err := r.loadAllServers()
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	metadata, err := r.metadataManager.loadAll()
	if err != nil {
		r.logger.Warnf("Failed to load metadata: %v", err)
		metadata = make(map[string]ServerMetadata)
	}
	servers = r.mergeMetadata(servers, metadata)
	if r.readOnly {
		r.markServersReadOnly(servers)
	}
	return servers, nil
}

// GetHostConfig returns the directives declared directly in the host's explicit
// block(s) within SourceFile without merging inherited Host * or Include defaults.
func (r *Repository) GetHostConfig(server domain.Server) (domain.Server, error) {
	sourceFile := server.SourceFile
	if sourceFile == "" {
		sourceFile = r.writeConfigPath
	}

	cfg, err := r.loadConfigAt(sourceFile)
	if err != nil {
		return domain.Server{}, fmt.Errorf("failed to load config: %w", err)
	}

	hosts := r.findHostsByAlias(cfg, server.Alias)
	if len(hosts) == 0 {
		return domain.Server{}, fmt.Errorf("server with alias '%s' not found", server.Alias)
	}

	aliases := slices.Clone(server.Aliases)
	if len(aliases) == 0 {
		aliases = []string{server.Alias}
	}

	declared := domain.Server{
		Alias:          server.Alias,
		Aliases:        aliases,
		IdentityFiles:  []string{},
		SourceFile:     sourceFile,
		Readonly:       server.Readonly || r.readOnly,
		ReadonlyReason: server.ReadonlyReason,
	}
	r.applyHostsNodes(&declared, hosts)

	metadata, err := r.metadataManager.loadAll()
	if err != nil {
		r.logger.Warnf("Failed to load metadata: %v", err)
		return declared, nil
	}
	return r.mergeMetadata([]domain.Server{declared}, metadata)[0], nil
}

// ValidateAddTarget verifies that adding a server to the configured write target
// is permitted (respecting read-only mode and managed-mode Include guards)
// without modifying any files on disk.
func (r *Repository) ValidateAddTarget() error {
	if err := r.ensureWritable("add servers"); err != nil {
		return err
	}
	if err := r.ensureMetadataConfigured(); err != nil {
		return err
	}

	_, writeTargetIncluded, err := r.loadAllServersWithState()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	if !sameConfigFile(r.readConfigPath, r.writeConfigPath) && !writeTargetIncluded {
		return r.managedConfigNotIncludedError()
	}

	return nil
}

// AddServer adds a new server to the SSH config.
func (r *Repository) AddServer(server domain.Server) error {
	if err := r.ensureWritable("add servers"); err != nil {
		return err
	}
	if err := r.ensureMetadataConfigured(); err != nil {
		return err
	}

	servers, writeTargetIncluded, err := r.loadAllServersWithState()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	if !sameConfigFile(r.readConfigPath, r.writeConfigPath) && !writeTargetIncluded {
		return r.managedConfigNotIncludedError()
	}

	if existing, found := findServerByAliasInSlice(servers, server.Alias, nil); found {
		return r.duplicateAliasError(server.Alias, existing)
	}

	cfg, err := r.loadConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	if r.findHostByAlias(cfg, server.Alias) != nil {
		return fmt.Errorf("server with alias '%s' already exists in %s", server.Alias, r.writeConfigPath)
	}

	host := r.createHostFromServer(server)
	cfg.Hosts = insertHost(cfg.Hosts, host, server.Alias)

	if err := r.saveConfig(cfg); err != nil {
		r.logger.Warnf("Failed to save config while adding new server: %v", err)
		return fmt.Errorf("failed to save config: %w", err)
	}
	return r.metadataManager.updateServer(server, server.Alias)
}

// UpdateServer updates an existing server in the SSH config.
func (r *Repository) UpdateServer(server domain.Server, newServer domain.Server) error {
	if err := r.ensureWritable("edit servers"); err != nil {
		return err
	}
	if err := r.ensureMetadataConfigured(); err != nil {
		return err
	}

	if server.Readonly {
		return r.readOnlyServerError(server, "edited")
	}

	if server.Alias != newServer.Alias {
		excludedAliases := make(map[string]struct{}, len(server.Aliases))
		for _, alias := range server.Aliases {
			excludedAliases[alias] = struct{}{}
		}

		if existing, found, err := r.findLoadedServerByAlias(newServer.Alias, excludedAliases); err != nil {
			return fmt.Errorf("failed to load config: %w", err)
		} else if found {
			return r.duplicateAliasError(newServer.Alias, existing)
		}
	}

	cfg, err := r.loadConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	hosts := r.findHostsByAlias(cfg, server.Alias)
	if len(hosts) == 0 {
		return fmt.Errorf("server with alias '%s' not found", server.Alias)
	}
	if len(hosts) != 1 || r.hostSharesSplitAlias(cfg, hosts[0]) {
		return fmt.Errorf("server '%s' cannot be edited here: %s", server.Alias, splitHostReadonlyReason)
	}
	host := hosts[0]

	if server.Alias != newServer.Alias {
		for _, existingHost := range r.findHostsByAlias(cfg, newServer.Alias) {
			if existingHost != host {
				return fmt.Errorf("server with alias '%s' already exists in %s", newServer.Alias, r.writeConfigPath)
			}
		}

		newPatterns := make([]*ssh_config.Pattern, 0, len(host.Patterns))
		seenNewAlias := false
		for _, pattern := range host.Patterns {
			normalized := normalizeHostAlias(pattern.String())
			if normalized == server.Alias {
				if !seenNewAlias {
					newPatterns = append(newPatterns, &ssh_config.Pattern{Str: newServer.Alias})
					seenNewAlias = true
				}
				continue
			}
			if normalized == newServer.Alias {
				if seenNewAlias {
					continue
				}
				seenNewAlias = true
			}
			newPatterns = append(newPatterns, pattern)
		}

		host.Patterns = newPatterns
	}

	r.updateHostNodes(host, newServer)
	if server.Alias != newServer.Alias {
		cfg.Hosts = repositionHostIfShadowed(cfg.Hosts, host, newServer.Alias)
	}

	if err := r.saveConfig(cfg); err != nil {
		r.logger.Warnf("Failed to save config while updating server: %v", err)
		return fmt.Errorf("failed to save config: %w", err)
	}
	// Update metadata; pass old alias to allow inline migration
	return r.metadataManager.updateServer(newServer, server.Alias)
}

// DeleteServer removes a server from the SSH config.
func (r *Repository) DeleteServer(server domain.Server) error {
	if err := r.ensureWritable("delete servers"); err != nil {
		return err
	}
	if err := r.ensureMetadataConfigured(); err != nil {
		return err
	}

	if server.Readonly {
		return r.readOnlyServerError(server, "deleted")
	}

	cfg, err := r.loadConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	hosts := r.findHostsByAlias(cfg, server.Alias)
	if len(hosts) == 0 {
		return fmt.Errorf("server with alias '%s' not found", server.Alias)
	}
	if len(hosts) != 1 || r.hostSharesSplitAlias(cfg, hosts[0]) {
		return fmt.Errorf("server '%s' cannot be deleted here: %s", server.Alias, splitHostReadonlyReason)
	}

	var removed bool
	cfg.Hosts, removed = r.removeHostByAlias(cfg.Hosts, server.Alias)

	if !removed {
		return fmt.Errorf("server with alias '%s' not found", server.Alias)
	}

	if err := r.saveConfig(cfg); err != nil {
		r.logger.Warnf("Failed to save config while deleting server: %v", err)
		return fmt.Errorf("failed to save config: %w", err)
	}
	return r.metadataManager.deleteServer(server.Alias)
}

// SetPinned sets or unsets the pinned status of a server.
func (r *Repository) SetPinned(alias string, pinned bool) error {
	if err := r.ensureMetadataConfigured(); err != nil {
		return err
	}
	return r.metadataManager.setPinned(alias, pinned)
}

// UpdateTags writes only metadata and respects the configured edit restrictions.
func (r *Repository) UpdateTags(server domain.Server, tags []string) error {
	if err := r.ensureWritable("edit tags"); err != nil {
		return err
	}
	if err := r.ensureMetadataConfigured(); err != nil {
		return err
	}
	if server.Readonly {
		return r.readOnlyServerError(server, "edited")
	}
	return r.metadataManager.setTags(server.Alias, tags)
}

func (r *Repository) readOnlyServerError(server domain.Server, action string) error {
	if server.ReadonlyReason != "" {
		return fmt.Errorf("server '%s' cannot be %s here: %s", server.Alias, action, server.ReadonlyReason)
	}
	return fmt.Errorf("server '%s' is defined in %s and cannot be %s here", server.Alias, server.SourceFile, action)
}

// RecordSSH increments the SSH access count and updates the last seen timestamp for a server.
func (r *Repository) RecordSSH(alias string) error {
	if existing, found, err := r.findLoadedServerByAlias(alias, nil); err == nil && found {
		alias = existing.Alias
	}
	return r.metadataManager.recordSSH(alias)
}

// GetConfigFile returns the root SSH config file path used by this repository.
func (r *Repository) GetConfigFile() string {
	return r.readConfigPath
}

// IsReadOnly reports whether SSH config mutations are disabled.
func (r *Repository) IsReadOnly() bool {
	return r.readOnly
}

func (r *Repository) managedConfigNotIncludedError() error {
	return fmt.Errorf(
		"managed SSH config %s is not included by %s; add `Include %s` to %s before adding servers",
		r.writeConfigPath,
		r.readConfigPath,
		normalizeIdentityFilePath(r.writeConfigPath),
		r.readConfigPath,
	)
}

func (r *Repository) ensureMetadataConfigured() error {
	if r.metadataManager == nil || strings.TrimSpace(r.metadataManager.filePath) == "" {
		return fmt.Errorf("cannot determine home directory for lazyssh metadata storage")
	}
	return nil
}

func (r *Repository) ensureWritable(action string) error {
	if !r.readOnly {
		return nil
	}
	return fmt.Errorf("read-only mode is enabled; cannot %s", action)
}

func (r *Repository) markServersReadOnly(servers []domain.Server) {
	for i := range servers {
		servers[i].Readonly = true
		if servers[i].SourceFile == "" {
			servers[i].SourceFile = r.readConfigPath
		}
	}
}
