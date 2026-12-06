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

package cli

import (
	"slices"
	"time"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

const (
	scopeEffective = "effective"
	scopeDeclared  = "declared"
)

// ServerSummary is the compact JSON representation used by `list --json`.
type ServerSummary struct {
	Alias          string   `json:"alias"`
	Aliases        []string `json:"aliases,omitempty"`
	Host           string   `json:"host,omitempty"`
	User           string   `json:"user,omitempty"`
	Port           int      `json:"port,omitempty"`
	ProxyJump      string   `json:"proxy_jump,omitempty"`
	IdentityFiles  []string `json:"identity_files,omitempty"`
	Tags           []string `json:"tags,omitempty"`
	Pinned         bool     `json:"pinned"`
	Readonly       bool     `json:"readonly"`
	ReadonlyReason string   `json:"readonly_reason,omitempty"`
	SourceFile     string   `json:"source_file,omitempty"`
	LastSeen       string   `json:"last_seen,omitempty"`
	SSHCount       int      `json:"ssh_count,omitempty"`
}

// ServerDetail is the full structured JSON representation used by `show`, `add`, `import`, and `edit`.
type ServerDetail struct {
	Alias          string         `json:"alias"`
	Aliases        []string       `json:"aliases,omitempty"`
	Host           string         `json:"host,omitempty"`
	User           string         `json:"user,omitempty"`
	Port           int            `json:"port,omitempty"`
	IdentityFiles  []string       `json:"identity_files,omitempty"`
	ProxyJump      string         `json:"proxy_jump,omitempty"`
	ProxyCommand   string         `json:"proxy_command,omitempty"`
	LocalForward   []string       `json:"local_forward,omitempty"`
	RemoteForward  []string       `json:"remote_forward,omitempty"`
	DynamicForward []string       `json:"dynamic_forward,omitempty"`
	Tags           []string       `json:"tags,omitempty"`
	Pinned         bool           `json:"pinned"`
	PinnedAt       string         `json:"pinned_at,omitempty"`
	LastSeen       string         `json:"last_seen,omitempty"`
	SSHCount       int            `json:"ssh_count,omitempty"`
	SourceFile     string         `json:"source_file,omitempty"`
	Readonly       bool           `json:"readonly"`
	ReadonlyReason string         `json:"readonly_reason,omitempty"`
	Scope          string         `json:"scope"`
	SSHCommand     string         `json:"ssh_command,omitempty"`
	Options        map[string]any `json:"options,omitempty"`
}

// PingResult is the JSON representation used by `ping --json`.
type PingResult struct {
	Alias     string `json:"alias"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	Reachable bool   `json:"reachable"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// ActiveSessionDTO is the JSON representation used by `sessions --json`.
type ActiveSessionDTO struct {
	PID         int      `json:"pid"`
	Alias       string   `json:"alias"`
	Destination string   `json:"destination"`
	Command     string   `json:"command"`
	Forwards    []string `json:"forwards,omitempty"`
}

// MutationResult is the JSON representation returned by `add`, `import`, and `edit`.
type MutationResult struct {
	Action string       `json:"action"`
	DryRun bool         `json:"dry_run,omitempty"`
	Server ServerDetail `json:"server"`
}

// RemoveResult is the JSON representation returned by `remove`.
type RemoveResult struct {
	Action     string   `json:"action"`
	DryRun     bool     `json:"dry_run,omitempty"`
	Alias      string   `json:"alias"`
	Aliases    []string `json:"aliases,omitempty"`
	SourceFile string   `json:"source_file,omitempty"`
}

// TagResult is the JSON representation returned by `tag`.
type TagResult struct {
	Alias string   `json:"alias"`
	Tags  []string `json:"tags"`
}

// PinResult is the JSON representation returned by `pin`.
type PinResult struct {
	Alias    string `json:"alias"`
	Pinned   bool   `json:"pinned"`
	PinnedAt string `json:"pinned_at,omitempty"`
}

func toServerSummary(s domain.Server) ServerSummary {
	return ServerSummary{
		Alias:          s.Alias,
		Aliases:        multiAliases(s.Aliases),
		Host:           s.Host,
		User:           s.User,
		Port:           s.Port,
		ProxyJump:      s.ProxyJump,
		IdentityFiles:  nonEmptySlice(s.IdentityFiles),
		Tags:           nonEmptySlice(s.Tags),
		Pinned:         !s.PinnedAt.IsZero(),
		Readonly:       s.Readonly,
		ReadonlyReason: s.ReadonlyReason,
		SourceFile:     s.SourceFile,
		LastSeen:       formatRFC3339(s.LastSeen),
		SSHCount:       s.SSHCount,
	}
}

func toServerDetail(s domain.Server, scope string) ServerDetail {
	detail := ServerDetail{
		Alias:          s.Alias,
		Aliases:        multiAliases(s.Aliases),
		Host:           s.Host,
		User:           s.User,
		Port:           s.Port,
		IdentityFiles:  nonEmptySlice(s.IdentityFiles),
		ProxyJump:      s.ProxyJump,
		ProxyCommand:   s.ProxyCommand,
		LocalForward:   nonEmptySlice(s.LocalForward),
		RemoteForward:  nonEmptySlice(s.RemoteForward),
		DynamicForward: nonEmptySlice(s.DynamicForward),
		Tags:           nonEmptySlice(s.Tags),
		Pinned:         !s.PinnedAt.IsZero(),
		PinnedAt:       formatRFC3339(s.PinnedAt),
		LastSeen:       formatRFC3339(s.LastSeen),
		SSHCount:       s.SSHCount,
		SourceFile:     s.SourceFile,
		Readonly:       s.Readonly,
		ReadonlyReason: s.ReadonlyReason,
		Scope:          scope,
		Options:        sshutil.ExtraOptionsMap(s),
	}
	if scope == scopeEffective {
		detail.SSHCommand = sshutil.BuildSSHCommand(s)
	}
	return detail
}

func toActiveSessionDTO(s domain.ActiveSession) ActiveSessionDTO {
	return ActiveSessionDTO{
		PID:         s.PID,
		Alias:       s.Alias,
		Destination: s.Destination,
		Command:     s.Command,
		Forwards:    nonEmptySlice(s.Forwards),
	}
}

func multiAliases(aliases []string) []string {
	if len(aliases) <= 1 {
		return nil
	}
	return slices.Clone(aliases)
}

func nonEmptySlice(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	return slices.Clone(items)
}

func nonNilSlice(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	return slices.Clone(items)
}

func formatRFC3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
