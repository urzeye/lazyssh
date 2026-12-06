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
	"os"
	"path/filepath"
	"strings"

	"github.com/kevinburke/ssh_config"
	"github.com/urzeye/lazyssh/internal/core/domain"
)

const (
	maxIncludeDepth         = 16
	splitHostReadonlyReason = "split across multiple Host blocks"
)

type effectiveBlock struct {
	guards []*ssh_config.Host
	host   *ssh_config.Host
	nodes  []*ssh_config.KV
}

type discoveredHost struct {
	guards     []*ssh_config.Host
	host       *ssh_config.Host
	sourceFile string
}

type flattenState struct {
	rootDir             string
	writablePath        string
	ancestors           map[string]struct{}
	effective           []effectiveBlock
	discovered          []discoveredHost
	writeTargetIncluded bool
}

// loadAllServers loads servers from the main SSH config and all recursively
// included config files in OpenSSH evaluation order. Mutability is determined
// by whether a host is defined in the configured write target.
func (r *Repository) loadAllServers() ([]domain.Server, error) {
	servers, _, err := r.loadAllServersWithState()
	return servers, err
}

func (r *Repository) loadAllServersWithState() ([]domain.Server, bool, error) {
	mainPath := normalizeConfigPath(r.readConfigPath)
	writablePath := normalizeConfigPath(r.writeConfigPath)
	writeTargetIncluded := sameConfigFile(mainPath, writablePath)

	if _, err := os.Stat(mainPath); err != nil {
		if os.IsNotExist(err) {
			return []domain.Server{}, writeTargetIncluded, nil
		}
		return nil, false, fmt.Errorf("failed to stat config file: %w", err)
	}

	rootCfg, err := r.decodeConfigAt(mainPath)
	if err != nil {
		return nil, false, fmt.Errorf("failed to decode main config: %w", err)
	}

	state := &flattenState{
		rootDir:             includeBaseDir(mainPath),
		writablePath:        writablePath,
		ancestors:           map[string]struct{}{canonicalConfigPath(mainPath): {}},
		effective:           make([]effectiveBlock, 0, len(rootCfg.Hosts)*2),
		discovered:          make([]discoveredHost, 0, len(rootCfg.Hosts)*2),
		writeTargetIncluded: writeTargetIncluded,
	}
	r.flattenConfig(mainPath, rootCfg, nil, 0, state)

	// Count how many concrete Host blocks declare each alias across the full
	// Include tree and within the writable target. Pure single-block synonyms
	// stay grouped; aliases spanning multiple blocks (or sharing a block with
	// a split alias) are expanded per alias and protected as read-only when
	// mutating a single block would be partial or affect sibling aliases.
	aliasBlockCount := make(map[string]int, len(state.discovered))
	writableAliasBlockCount := make(map[string]int, len(state.discovered))
	for _, entry := range state.discovered {
		inWritable := sameConfigFile(entry.sourceFile, writablePath)
		for _, alias := range discoverHostAliases(entry) {
			aliasBlockCount[alias]++
			if inWritable {
				writableAliasBlockCount[alias]++
			}
		}
	}

	servers := make([]domain.Server, 0, len(state.discovered))
	seenAliases := make(map[string]struct{}, len(state.discovered))
	for _, entry := range state.discovered {
		entryAliases := discoverHostAliases(entry)
		if len(entryAliases) == 0 {
			continue
		}

		inWritable := sameConfigFile(entry.sourceFile, writablePath)
		blockHasSplit := false
		for _, alias := range entryAliases {
			if aliasBlockCount[alias] > 1 {
				blockHasSplit = true
				break
			}
		}

		if !blockHasSplit {
			aliases := filterUnseenAliases(entryAliases, seenAliases)
			server, ok := r.toDomainServerFromAliases(entry, aliases, state.effective, !inWritable, "")
			if !ok {
				continue
			}
			markAliasesSeen(seenAliases, server.Aliases)
			servers = append(servers, server)
			continue
		}

		for _, alias := range entryAliases {
			if _, exists := seenAliases[alias]; exists {
				continue
			}
			readonly := !inWritable
			readonlyReason := ""
			if inWritable {
				if len(entryAliases) > 1 || writableAliasBlockCount[alias] > 1 {
					readonly = true
					readonlyReason = splitHostReadonlyReason
				}
			} else if aliasBlockCount[alias] > 1 {
				readonlyReason = splitHostReadonlyReason
			}

			server, ok := r.toDomainServerFromAliases(entry, []string{alias}, state.effective, readonly, readonlyReason)
			if !ok {
				continue
			}
			seenAliases[alias] = struct{}{}
			servers = append(servers, server)
		}
	}

	return servers, state.writeTargetIncluded, nil
}

func (r *Repository) flattenConfig(
	filePath string,
	cfg *ssh_config.Config,
	guards []*ssh_config.Host,
	depth int,
	state *flattenState,
) {
	for _, host := range cfg.Hosts {
		if !host.Implicit {
			state.discovered = append(state.discovered, discoveredHost{
				guards:     guards,
				host:       host,
				sourceFile: filePath,
			})
		}

		activeHost := host
		currentNodes := make([]*ssh_config.KV, 0, len(host.Nodes))
		flushNodes := func() {
			if len(currentNodes) == 0 {
				return
			}
			state.effective = append(state.effective, effectiveBlock{
				guards: guards,
				host:   activeHost,
				nodes:  currentNodes,
			})
			currentNodes = nil
		}

		skipMatchBlock := false
		for _, node := range host.Nodes {
			typed, ok := node.(*ssh_config.KV)
			if !ok {
				continue
			}

			// Match directives start a new section that ssh_config attaches to
			// the preceding Host block. Treat unconditional "Match all" as
			// resuming global scope (still bounded by outer Include guards),
			// and skip conditional Match blocks we cannot evaluate statically.
			if strings.EqualFold(typed.Key, "match") {
				flushNodes()
				if isUnconditionalMatchAll(typed.Value) {
					activeHost = &ssh_config.Host{Implicit: true}
					skipMatchBlock = false
				} else {
					skipMatchBlock = true
				}
				continue
			}
			if strings.EqualFold(typed.Key, "include") {
				if skipMatchBlock || depth >= maxIncludeDepth {
					continue
				}
				flushNodes()
				r.expandIncludeLine(activeHost, guards, typed.Value, depth, state)
				continue
			}
			if skipMatchBlock {
				continue
			}
			currentNodes = append(currentNodes, typed)
		}
		flushNodes()
	}
}

func (r *Repository) expandIncludeLine(
	activeHost *ssh_config.Host,
	guards []*ssh_config.Host,
	includeValue string,
	depth int,
	state *flattenState,
) {
	childGuards := guards
	if !activeHost.Implicit {
		childGuards = append(append([]*ssh_config.Host(nil), guards...), activeHost)
	}

	for _, match := range r.resolveIncludeLine(includeValue, state) {
		if sameConfigFile(match, state.writablePath) {
			state.writeTargetIncluded = true
		}
		childCfg, err := r.decodeConfigAt(match)
		if err != nil {
			r.logger.Warnf("failed to decode included config %s: %v", match, err)
			continue
		}
		canonical := canonicalConfigPath(match)
		state.ancestors[canonical] = struct{}{}
		r.flattenConfig(match, childCfg, childGuards, depth+1, state)
		delete(state.ancestors, canonical)
	}
}

func isUnconditionalMatchAll(value string) bool {
	fields := strings.Fields(value)
	return len(fields) == 1 && strings.EqualFold(fields[0], "all")
}

func (r *Repository) resolveIncludeLine(value string, state *flattenState) []string {
	patterns := splitFieldsRespectQuotes(strings.TrimSpace(value))
	if len(patterns) == 0 {
		return nil
	}

	paths := make([]string, 0, len(patterns))
	seenInLine := make(map[string]struct{}, len(patterns))
	for _, pattern := range patterns {
		pattern = unquote(strings.TrimSpace(pattern))
		if pattern == "" {
			continue
		}

		pattern = expandTilde(pattern)
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(state.rootDir, pattern)
		}
		if !state.writeTargetIncluded && includePatternMatchesPath(pattern, state.writablePath) {
			state.writeTargetIncluded = true
		}

		matches, globErr := filepath.Glob(pattern)
		if globErr != nil || len(matches) == 0 {
			continue
		}

		for _, match := range matches {
			match = normalizeConfigPath(match)
			info, statErr := os.Stat(match)
			if statErr != nil || info.IsDir() {
				continue
			}

			canonical := canonicalConfigPath(match)
			if _, active := state.ancestors[canonical]; active {
				continue
			}
			if _, dup := seenInLine[canonical]; dup {
				continue
			}
			seenInLine[canonical] = struct{}{}
			paths = append(paths, match)
		}
	}

	return paths
}

// includePatternMatchesPath checks whether an expanded Include pattern covers
// targetPath, including when targetPath does not exist on disk yet.
func includePatternMatchesPath(pattern, targetPath string) bool {
	normPattern := normalizeConfigPath(pattern)
	normTarget := normalizeConfigPath(targetPath)
	if sameConfigFile(normPattern, normTarget) {
		return true
	}
	if matched, err := filepath.Match(normPattern, normTarget); err == nil && matched {
		return true
	}

	canonPattern := canonicalPathAllowMissing(normPattern)
	canonTarget := canonicalPathAllowMissing(normTarget)
	if canonPattern == canonTarget {
		return true
	}
	matched, err := filepath.Match(canonPattern, canonTarget)
	return err == nil && matched
}

func canonicalPathAllowMissing(path string) string {
	normalized := normalizeConfigPath(path)
	if resolved, err := filepath.EvalSymlinks(normalized); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	if resolvedDir, err := filepath.EvalSymlinks(filepath.Dir(normalized)); err == nil && resolvedDir != "" {
		return filepath.Clean(filepath.Join(resolvedDir, filepath.Base(normalized)))
	}
	return normalized
}

func (r *Repository) findLoadedServerByAlias(alias string, excludedAliases map[string]struct{}) (domain.Server, bool, error) {
	servers, err := r.loadAllServers()
	if err != nil {
		return domain.Server{}, false, err
	}

	server, found := findServerByAliasInSlice(servers, alias, excludedAliases)
	return server, found, nil
}

func findServerByAliasInSlice(servers []domain.Server, alias string, excludedAliases map[string]struct{}) (domain.Server, bool) {
	for _, server := range servers {
		if excludedAliases != nil && serverOverlapsAliases(server, excludedAliases) {
			continue
		}
		if serverHasAlias(server, alias) {
			return server, true
		}
	}
	return domain.Server{}, false
}

func (r *Repository) duplicateAliasError(alias string, server domain.Server) error {
	if server.SourceFile != "" {
		return fmt.Errorf("server with alias '%s' already exists in %s", alias, server.SourceFile)
	}
	return fmt.Errorf("server with alias '%s' already exists", alias)
}

func (r *Repository) decodeConfigAt(path string) (*ssh_config.Config, error) {
	// #nosec G304 -- the SSH config path is resolved internally from configured root and Include patterns.
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = file.Close()
	}()

	return decodeConfig(file)
}

func normalizeConfigPath(path string) string {
	path = expandTilde(path)
	path = filepath.Clean(path)
	if filepath.IsAbs(path) {
		return path
	}

	if absPath, err := filepath.Abs(path); err == nil {
		return filepath.Clean(absPath)
	}

	return path
}

func canonicalConfigPath(path string) string {
	normalized := normalizeConfigPath(path)
	if resolved, err := filepath.EvalSymlinks(normalized); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return normalized
}

// includeBaseDir returns OpenSSH's base directory for relative Include paths:
// /etc/ssh for the system config, ~/.ssh for user configs (including custom -F paths),
// falling back to the config's parent directory only if the home directory cannot be resolved.
func includeBaseDir(mainPath string) string {
	if filepath.ToSlash(normalizeConfigPath(mainPath)) == "/etc/ssh/ssh_config" ||
		filepath.ToSlash(canonicalConfigPath(mainPath)) == "/etc/ssh/ssh_config" {
		return "/etc/ssh"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".ssh")
	}
	return filepath.Dir(mainPath)
}

func sameConfigFile(pathA, pathB string) bool {
	if normalizeConfigPath(pathA) == normalizeConfigPath(pathB) {
		return true
	}
	return canonicalConfigPath(pathA) == canonicalConfigPath(pathB)
}

func expandTilde(path string) string {
	if path == "" || path[0] != '~' {
		return path
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}

	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, filepath.FromSlash(path[2:]))
	}
	if strings.HasPrefix(path, `~\`) {
		return filepath.Join(home, filepath.FromSlash(strings.ReplaceAll(path[2:], `\`, "/")))
	}

	return path
}

func splitFieldsRespectQuotes(line string) []string {
	fields := make([]string, 0, 4)
	var builder strings.Builder
	inSingleQuotes := false
	inDoubleQuotes := false

	flush := func() {
		if builder.Len() == 0 {
			return
		}
		fields = append(fields, builder.String())
		builder.Reset()
	}

	for index := 0; index < len(line); index++ {
		switch line[index] {
		case ' ', '\t':
			if inSingleQuotes || inDoubleQuotes {
				builder.WriteByte(line[index])
			} else {
				flush()
			}
		case '\'':
			if !inDoubleQuotes {
				inSingleQuotes = !inSingleQuotes
			}
			builder.WriteByte(line[index])
		case '"':
			if !inSingleQuotes {
				inDoubleQuotes = !inDoubleQuotes
			}
			builder.WriteByte(line[index])
		default:
			builder.WriteByte(line[index])
		}
	}

	flush()
	return fields
}

func unquote(value string) string {
	if len(value) < 2 {
		return value
	}

	if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
		return value[1 : len(value)-1]
	}

	return value
}

func filterUnseenAliases(aliases []string, seen map[string]struct{}) []string {
	filtered := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		if _, exists := seen[alias]; exists {
			continue
		}
		filtered = append(filtered, alias)
	}
	return filtered
}

func markAliasesSeen(seen map[string]struct{}, aliases []string) {
	for _, alias := range aliases {
		seen[alias] = struct{}{}
	}
}

func serverHasAlias(server domain.Server, alias string) bool {
	for _, existingAlias := range server.Aliases {
		if existingAlias == alias {
			return true
		}
	}
	return false
}

func serverOverlapsAliases(server domain.Server, aliases map[string]struct{}) bool {
	for _, alias := range server.Aliases {
		if _, exists := aliases[alias]; exists {
			return true
		}
	}
	return false
}
