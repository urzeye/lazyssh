# AGENTS.md

Guidance for coding agents working in `github.com/urzeye/lazyssh`.

## Project Overview

`lazyssh` is a keyboard-driven terminal UI (TUI) and headless CLI for managing OpenSSH configuration files and connections. It is an independently maintained fork of `Adembc/lazyssh` supporting recursive `Include` trees, dotfiles-friendly managed writes, read-only guards, script/agent JSON workflows, and SSH/SFTP/SCP operations.

- **Language & Go version**: Go `1.24.6` (defined in `go.mod`).
- **Core dependencies**: `github.com/rivo/tview` + `github.com/gdamore/tcell/v2` (TUI), `github.com/spf13/cobra` (CLI), `go.uber.org/zap` (logging), `github.com/atotto/clipboard` (clipboard).
- **Important `go.mod` replace**: `github.com/kevinburke/ssh_config` is replaced with `github.com/adembc/ssh_config v1.4.2`. Keep imports as `github.com/kevinburke/ssh_config`.
- **Makefile filename**: lowercase `makefile` at the repository root.

## Build, Lint & Test Commands

CI (`.github/workflows/go.yml`) runs `make build` and `make test` on `ubuntu-latest` using the Go version in `go.mod`.

```bash
# Run full test suite with race detector and coverage output (coverage.out)
make test

# Run tests without caching or in short mode
go test -race -count=1 ./...
make test-short

# Code quality checks (all run automatically before `make build`)
make fmt        # runs ./bin/gofumpt -l -w . and go fmt ./...
make vet        # runs go vet ./...
make lint       # runs fmt + ./bin/golangci-lint run
make lint-fix   # runs ./bin/golangci-lint run --fix
make quality    # fmt + vet + lint

# Build binary to ./bin/lazyssh (depends on `quality`)
make build

# Cross-platform compile verification (fast check without writing artifacts)
GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd
GOOS=darwin GOARCH=arm64 go build -o /dev/null ./cmd
GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd
```

**Local toolchain note**: `makefile` downloads pinned tools (`golangci-lint v1.64.2`, `gofumpt v0.7.0`, `staticcheck 2024.1.1`) into `./bin/`. If your local Go version does not match the toolchain that built the cached `./bin/golangci-lint-v1.64.2` (or is newer than what `golangci-lint v1.64.2` supports), `make lint` may fail with `cannot decode ... export data version`. Run with the `go.mod` toolchain (e.g. `GOTOOLCHAIN=go1.24.6`) or remove `./bin/golangci-lint*` and rebuild with a compatible Go version.

## Architecture & Layout

The codebase follows Hexagonal Architecture (Ports & Adapters). Dependencies must point inward toward `internal/core`.

```text
cmd/
  main.go                                   # Cobra CLI wiring, root/persistent flags & env parsing, headless subcommand registration, direct `-c` connect, exit-code preservation
internal/
  core/
    domain/server.go                        # Pure domain models: Server, ActiveSession
    ports/                                  # Interfaces: ServerRepository, ServerService
    services/
      server_service.go                     # Fuzzy ranking, core validation, native ssh/sftp execution, port-forward lifecycle, Ping
      active_sessions.go                    # SSH client process parsing & formatting
      active_sessions_{linux,darwin,unix,windows}.go # OS-specific process listing (/proc, macOS sysctl, ps, Toolhelp32 + PowerShell CIM)
      sysprocattr_{unix,windows}.go         # OS-specific background process detachment (Setsid on Unix, CREATE_NEW_PROCESS_GROUP on Windows)
    sshutil/                                # Pure OpenSSH helpers (stdlib + core/domain only; shared by UI & headless CLI)
      options.go                            # Canonical 59 single-value + 6 multi-value directive registry (ApplySSHOptionFirstWins, SetSSHOption, UnsetSSHOption, ExtraOptionsMap)
      parser.go                             # Pure lexical, non-executing parser for pasted/imported `ssh` commands & ssh:// URIs (`ParseSSHCommand`)
      command.go                            # `BuildSSHCommand`, `QuoteIfNeeded`, `UniqueAlias`, `FormatSetEnvList` / `ParseSetEnvList`
      validate.go                           # Pure field validators and unified `ValidateServer`
  adapters/
    cli/                                    # Headless CLI adapter (depends only on cobra + core/domain + core/ports + core/sshutil)
      root.go                               # GlobalOptions, Runtime dependency injection, subcommand registration, silent `ExitCodeError`
      dto.go / output.go / lookup.go        # Compact JSON DTOs, stream/tabwriter formatting, exact alias lookup
      cmd_{list,show,ping,sessions,import,add,edit,remove,tag,pin}.go # 10 headless subcommands (`--json`, `--dry-run`)
    data/ssh_config_file/
      ssh_config_file_repo.go               # Repository CRUD, host-local GetHostConfig, ValidateAddTarget (for dry-run), read-only, split-host & managed-mode guards
      include.go                            # Recursive Include flattening (relative paths under ~/.ssh), OpenSSH evaluation order, cycle/depth limits
      config_io.go                          # CRLF normalization, deferred Include decode, negated pattern restoration, atomic symlink-safe save
      crud.go                               # Host insertion/repositioning before wildcards, Match-safe node updates, TCP/Unix socket forward conversion
      mapper.go                             # Unified sshSingleOptions table, effective single/multi-value resolution & proxy precedence
      metadata_manager.go                   # ~/.lazyssh/metadata.json (tags, pins, ssh_count, last_seen)
      backup.go                             # ~/.lazyssh/backups/ path-hashed .original.backup + rolling 10 timestamped backups
    ui/
      tui.go                                # App lifecycle, layout, theme/sort init, 10s active-sessions ticker, UI state save/restore
      handlers.go                           # Global keybindings, modals, async ping/refresh/forwarding, interactive session suspend
      server_form.go                        # 5-tab host editor (Basic, Connection, Forwarding, Authentication, Advanced); delegates SetEnv parsing to sshutil
      defaults.go / field_help.go / validation.go # Centralized SSH defaults, placeholders, help panel docs; validation wraps sshutil validators
      ssh_command_parser.go                 # Thin wrapper forwarding to `sshutil.ParseSSHCommand`
      scp.go                                # Cross-platform SCP command builder (optional -O legacy flag) with live preview & clipboard copy
      server_list.go / server_details.go / active_sessions.go / search_bar.go / header.go / hint_bar.go / status_bar.go
      clone.go / sort.go / theme.go / settings.go / utils.go / network_interfaces.go / const.go # `utils.go`/`clone.go` forward `BuildSSHCommand`/`uniqueAlias` to sshutil
  logger/logger.go                          # Zap SugaredLogger writing to ~/.lazyssh/lazyssh.log
```

**Runtime local state files** (all under `~/.lazyssh/`):
- `metadata.json`: tags, pin timestamps, SSH counts, last-seen timestamps (mode `0600`).
- `settings.json`: persisted UI sort mode and dark/light theme (mode `0600`).
- `backups/`: path-hashed SSH config backups (`<name>-<hash>.original.backup` and up to 10 rolling `<name>-<hash>-<unix-ms>-lazyssh.backup`; dir `0700`, files `0600`).
- `lazyssh.log`: structured debug logs.

## Core Invariants & Gotchas

### 1. OpenSSH Config Parsing, Resolution & Safe Writes (`internal/adapters/data/ssh_config_file`)
- **Always decode through `decodeConfig` (`config_io.go`)**: It normalizes CRLF to LF (preventing spurious blank lines in upstream `ssh_config`) and temporarily rewrites `Include` keys (`__lazyssh_include_` prefix) before calling `ssh_config.Decode` so the upstream library does not eagerly glob/read files (which breaks on directories, deep cycles, or conditional `Match` includes), then restores keys and lets `flattenConfig` (`include.go`) expand includes in OpenSSH evaluation order (up to `maxIncludeDepth = 16`, with cycle detection). Relative `Include` paths resolve against `~/.ssh` (or `/etc/ssh` for `/etc/ssh/ssh_config`, matching OpenSSH `ssh -F`), falling back to the main config directory only if `os.UserHomeDir()` fails.
- **Preserve negated host patterns**: `ssh_config.Decode` strips `!` from `Pattern.Str`; `decodeConfig` restores leading `!` so round-trip saves do not corrupt `Host !foo` blocks.
- **Respect `Match` boundaries on every write**: `ssh_config` attaches `Match` directives to the preceding `Host`'s `Nodes` slice. All host node edits, insertions, removals, host renames/repositioning, and host deletions (`crud.go`) must respect `matchBoundaryIndex` and preserve trailing `Match` sections. On reads (`include.go`), unconditional `Match all` resumes global scope while conditional `Match` blocks are safely skipped.
- **Preserve OpenSSH first-match precedence**:
  - `insertHost` places newly added hosts before matching wildcard/default blocks (e.g., `Host *`); renaming a host via `UpdateServer` calls `repositionHostIfShadowed` to move it ahead of any earlier matching wildcard block while leaving trailing `Match` sections in place.
  - `sshSingleOptions` (`mapper.go`) is the single ordered source of truth for all 59 single-value directives, driving both reads (`applyNodes`) and writes (`updateHostNodes` / `setHostOptionGroup`), updating canonical or deprecated aliases (`PubkeyAcceptedKeyTypes`, `HostbasedKeyTypes`, `HostbasedAcceptedKeyTypes`, `ChallengeResponseAuthentication`) in place and pruning redundant duplicates.
  - Maintain explicit `ProxyJump` vs `ProxyCommand` ordering, including explicit `ProxyJump none` alongside `ProxyCommand`; effective display resolves OpenSSH first-match proxy precedence via `resolveEffectiveProxyPrecedence`.
  - Forward converters (`convertCLIForwardToConfigFormat` / `convertConfigForwardToCLIFormat`) preserve TCP, Unix domain socket, and single-argument `RemoteForward` SOCKS specs (including quoted paths with spaces).
- **Atomic, symlink-safe writes and isolated backups**: `saveConfig` resolves symlinks via `resolvedWriteConfigPath` (including dangling symlinks, so dotfiles symlinks are never replaced with regular files), writes to a same-directory temp file with `0600` permissions, calls `Sync()`, writes backups into `~/.lazyssh/backups/` (or `<dir(metadataPath)>/backups/`) keyed by `<basename>-<12-hex-sha256>` (`<key>.original.backup` plus up to 10 rolling `<key>-<unix-ms>-lazyssh.backup` files, keeping backups out of `~/.ssh` so `Include` globs never load them), and replaces via `os.Rename`.
- **Read/write separation, Managed & Split-Host Read-Only Guards**:
  - `GetConfigFile()` always returns `readConfigPath` (the root config passed to `ssh`/`sftp`/`scp` via `-F`).
  - Ownership follows OpenSSH first-match order: in managed mode, only single-block hosts whose first definition is in `writeConfigPath` are writable (`Readonly == false`); hosts first defined in read-only files stay read-only (`Readonly == true`), while effective values still resolve in full OpenSSH order.
  - `AddServer` in managed mode checks that `writeConfigPath` is included by `readConfigPath` (by direct path or matching glob, even before the file exists on disk) and returns an actionable `Include` error otherwise.
  - **Split-host protection (`ReadonlyReason`)**: Pure single-block synonym groups remain combined, whereas aliases declared across multiple `Host` blocks (or sharing a block with a split alias) are expanded per alias and marked `Readonly = true` with `ReadonlyReason = "split across multiple Host blocks"`. Both `UpdateServer` and `DeleteServer` re-verify `len(hosts) == 1 && !hostSharesSplitAlias` before writing. UI views (`ServerDetails` `Editable:` line and `readonlyNotice` status messages) surface `ReadonlyReason`; `Clone` (`C`) clears `Readonly`/`ReadonlyReason` to create an editable standalone copy.
  - `UpdateTags` and `SetPinned` write **only** to `metadata.json` and must never rewrite SSH config files. `UpdateTags` enforces read-only restrictions; `SetPinned` remains allowed in read-only mode.
- **Separate effective display from host-local edits**: `ListServers` resolves the full inherited OpenSSH effective view for display, while Edit/Clone reads only the host block's own explicit directives (via `GetHostConfig`) so inherited `Host *` defaults and multi-value options are never baked into individual host blocks.

### 2. System OpenSSH Execution, Import Parser & SCP
- **No credential storage & no shell execution**: Invoke `ssh`/`sftp` directly via `exec.Command` with `--` before the host alias. Never execute clipboard or CLI import text; `sshutil.ParseSSHCommand` (`internal/core/sshutil/parser.go`) uses platform-specific pure lexical splitters (`SplitUnixSSHCommand` / `SplitWindowsSSHCommand`) that reject shell operators (`;`, `|`, `&`, `<`, `>`, `` ` ``), unsupported flags (including `-F`), and URI passwords.
- **Interactive session diagnostics, forwarding & exit codes**: `SSH`/`SFTP`/`SSHWithArgs` attach `os.Stdin`, `os.Stdout`, and `os.Stderr` directly to the child process (no stderr pipe or `WaitDelay`). Following `ssh(1)`, only launch errors or exit code `255` count as SSH connection failures (skipping `RecordSSH`); remote command exit codes `1..254` return directly to the TUI without pausing. On SSH connection failure or any SFTP error (unless `--exit-after-session` is set), the TUI prints a brief notice to stderr and waits for Enter inside `t.app.Suspend` before resuming the alternate screen. Direct CLI `-c` propagates `*exec.ExitError` exit codes directly without printing duplicate stderr. Background port forwards (`StartForward`) pass `BatchMode=yes` and `ExitOnForwardFailure=yes`, capture bounded stderr (`limitedBuffer`), and wait 200ms to surface immediate startup failures.
- **`RemoteCommand` percent-escaping boundary**:
  - Positional remote commands parsed by `sshutil.ParseSSHCommand` escape literal `%` to `%%` (because CLI commands bypass OpenSSH config token expansion).
  - Explicit `-o RemoteCommand=...` retains OpenSSH `%` templates as-is.
  - `sshutil.BuildSSHCommand` (`internal/core/sshutil/command.go`, re-exported via `ui/utils.go`) always emits `RemoteCommand` via `-o 'RemoteCommand=...'` so copy -> reimport round trips remain lossless.
- **SCP command builder (`scp.go`)**:
  - Generates clean `scp -F <cfg> [-r] -- <src> <dst>` commands with zero subprocess probing (no `scp -h` scraping), plus an optional `Legacy SCP (-O)` checkbox for older servers.
  - When `Legacy SCP (-O)` is enabled, `escapeLegacySCPRemotePath` backslash-escapes remote whitespace and shell metacharacters while keeping leading `~` / `~/` expandable on the remote server.
  - Expands local `~` locally while preserving trailing path separators; keeps remote `~` unexpanded for the remote server; prefixes relative non-Windows local paths containing `:` with `./`.
  - Quotes arguments only when needed: POSIX single quotes on Unix, clean double quotes (with `\` -> `/` on local/config paths) on Windows; `formatSCPPreview` appends a PowerShell quoting note on Windows when `$` or `` ` `` appears.

### 3. TUI Threading, Escaping & UX Contracts (`internal/adapters/ui`)
- **UI thread safety**: Any background goroutine (ping, async refresh, background port forward, async active sessions refresh) must dispatch widget updates through `t.queueUI(...)` (which guards against nil app and shutdown via `t.stopped` both before and inside `t.app.QueueUpdateDraw(...)`), while `t.shutdown()` marks `t.stopped` and closes the ticker channel on exit. Never call `ListActiveSessions()` synchronously on the UI thread: startup, session exit, forwarding changes, and the 10s ticker all use `refreshActiveSessionsFromBackground`, coalescing concurrent triggers with `activeSessionsInProgress` + `activeSessionsPending` (releasing the lock before `queueUI`) and dropping stale snapshots via monotonically increasing `activeSessionsSeq` (also advanced by manual `r` refresh).
- **Transient status messages**: Use `showStatusTemp` / `showStatusTempColor`, which guard reset timers with atomic `statusSeq` and update the UI through `t.queueUI(...)` so older timers never clear newer messages.
- **Always escape dynamic text for `tview`**: Widgets with `SetDynamicColors(true)` (`ServerDetails`, `ActiveSessions`, `ServerList`, `AppHeader` badges, status bar, `tview.Modal`) interpret `[...]` as color tags. Wrap dynamic values (aliases, hosts, errors, tags, `ReadonlyReason`, forwards like `[::1]:1080`) with `tview.Escape(...)`.
- **Preserve user state on errors, search & forms**:
  - Save failures in Add/Edit/Tags/Port-Forward/SCP forms must return to the same form instance when the error modal closes, never discarding user input.
  - Global single-key shortcuts must not fire when `t.searchBar.HasFocus()` is true (including after mouse click focus).
  - Search & focus UX: starting with `[filter]` / `--filter` keeps the search bar visible while focusing `serverList`; inside the search bar, `Enter` keeps a non-empty filter and focuses `serverList` (collapsing if empty), `Esc` (inside search or globally while visible) clears and collapses the bar, `↓` focuses `serverList` on index `0` without skipping the top match, and `↑` moves up / wraps to the last match.
  - Changing the search query selects index `0` (top fuzzy match); background refresh preserves current selection and ignores stale results if the query changed mid-flight.
  - `ServerForm` tracks fields via `inputs` / `dropdowns` maps; `addDropDownWithHelp` preserves unknown existing config values instead of silently overwriting them; `SetEnv` uses space-separated quoted tokens (`formatSetEnvList` / `parseSetEnvList`).

### 4. Headless CLI Contracts & Architecture Boundary (`internal/adapters/cli`, `internal/core/sshutil`)
- **Strict hexagonal boundary**: `internal/adapters/cli` may depend only on `cobra`, `internal/core/domain`, `internal/core/ports`, and `internal/core/sshutil` — never on `internal/adapters/ui` or `internal/adapters/data/ssh_config_file`. Managed-mode `--dry-run` Include checks are injected via `Runtime.ValidateAddTarget` (backed by `ssh_config_file_repo.ValidateAddTarget`).
- **Command tree & persistent flags**: The root command stays `lazyssh [filter]` (`MaximumNArgs(1)`) with `CompletionOptions.HiddenDefaultCmd = true` and 10 single-name subcommands (no short aliases) to minimize conflicts with `[filter]` (`-f <word>` and `-- <word>` disambiguate). Persistent flags (`--sshconfig`, `--managed-mode`, `--managed-sshconfig`, `--ssh-config-readonly`, `--json`) apply to all subcommands; `--json` is rejected on root TUI / `-c` invocations. Headless subcommands fall back to `zap.NewNop().Sugar()` if `$HOME` is unwritable.
- **Option & array flag semantics**: Repeatable value flags (`-o/--option`, `--identity`, `--local-forward`, `--remote-forward`, `--dynamic-forward`, `--unset`, `--tag`) use `StringArrayVar` (never `StringSliceVar`) so commas inside `Ciphers`, `RemoteCommand`, or file paths are preserved. `add`/`edit` reject whitespace-only option values and conflicting combinations of named flags, `-o` (both single- and multi-value), and `--unset` for the same key. `sshutil.ApplySSHOptionFirstWins` (for `ParseSSHCommand`) remains distinct from `sshutil.SetSSHOption` (explicit overwrite on `add`/`edit -o`) and `sshutil.UnsetSSHOption` (`edit --unset`).
- **Stream & exit-code contract**: `--json` outputs a single compact JSON line to stdout (`[]` for empty slices, zero timestamps omitted) and keeps stdout strictly empty on errors — except `ping` for an existing unreachable host, which emits valid `PingResult` JSON (`"reachable":false`) to stdout, keeps stderr empty, and exits `1` via silent `ExitCodeError`.

### 5. Checklist: Adding or Modifying an SSH Config Field
SSH options are wired across multiple layers. When adding or renaming a supported directive, update **all** applicable locations and add round-trip tests:
1. `internal/core/domain/server.go` (`Server` struct field)
2. `internal/adapters/data/ssh_config_file/mapper.go` (add to the unified `sshSingleOptions` ordered slice for single-value directives — driving both `applyNodes` reads and `crud.go` `updateHostNodes` writes — or add to the multi-value switch in `applyNodes` plus `crud.go` `updateHostNodes`)
3. `internal/core/sshutil/options.go` (canonical directive table driving `ApplySSHOptionFirstWins`, `SetSSHOption`, `UnsetSSHOption`, and `ExtraOptionsMap`, kept in sync with `mapper.go` and `domain.Server`)
4. `internal/core/sshutil/parser.go` & `internal/core/sshutil/command.go` (flag / `-o` option parsing in `ParseSSHCommand` and command emission in `BuildSSHCommand`)
5. `internal/core/sshutil/validate.go` & `internal/adapters/ui/validation.go` (shared field validator + `ValidateServer`, plus `buildFieldValidators` & `fieldOrder` in `GetAllErrors`; keep aligned with `internal/core/services/server_service.go` `validateServer` if core-validated)
6. `internal/adapters/cli/` (`dto.go` / `output.go` if promoted to a first-class DTO field instead of `ServerDetail.Options`, plus `cmd_add.go` / `cmd_edit.go` if exposed as a dedicated CLI flag)
7. `internal/adapters/ui/defaults.go` (`SSHFieldDefaults`, `GetFieldPlaceholder`)
8. `internal/adapters/ui/field_help.go` (`fieldHelpData`, `formatDefaultValue` if special)
9. `internal/adapters/ui/server_form.go` (`ServerFormData`, `getDefaultValues`, `create*Form` via `addInputFieldWithHelp`/`addValidatedInputField`/`addDropDownWithHelp` populating `inputs`/`dropdowns` maps, `getFormData`, `dataToServer`, and `validateAllFields` if validated)
10. `internal/adapters/ui/server_details.go` (details panel display group)
11. `internal/adapters/ui/clone.go` & `internal/adapters/cli/cmd_edit.go` (`cloneServerForPatch`) (`slices.Clone` if the field is a slice)

## Code Style, Licensing & Cross-Platform Rules

- **Mandatory license header**: `.golangci.yml` enables `goheader`. Every new `.go` file must begin with the exact Apache 2.0 `Copyright 2025.` header (before any `//go:build` tag):
  ```go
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
  ```
- **Linters (`.golangci.yml`)**: Enforces `gofmt`, `goimports`, `govet`, `staticcheck`, `gocritic` (diagnostic/experimental/opinionated/performance/style), `gosec`, `errorlint`, `exhaustive`, `prealloc`, `revive` (`comment-spacings`), `misspell` (US English), `nolintlint`, `unparam`, `unused`, etc. (`internal/*` excludes `dupl`/`lll`; `*_test.go` excludes `dupl`/`errcheck`/`goconst`/`gocyclo`/`gosec`.)
- **Linter suppression**: When suppressing `gosec` (e.g., `G204` for OpenSSH exec or `G304` for controlled paths) or `nolint`, include a brief justification comment (e.g., `// #nosec G204 -- ...` or `//nolint:exhaustive // ...`).
- **Cross-platform builds**: Keep OS-specific implementations isolated with build tags (e.g. `linux`, `darwin`, `!windows && !linux && !darwin`, `!windows`, `windows`) and verify `linux`, `darwin`, and `windows` builds when touching process/path/command handling.

## Testing Conventions

- **Never depend on real user configs or remote hosts**: Use `t.TempDir()`, injectable hooks (`sshCommand`, `sshCommandContext`, `sftpCommand`, `waitAfterSessionError`), simulated terminals (`tcell.NewSimulationScreen`), or test-binary subprocess helpers (see `TestSessionExitCodeHelper` in `internal/adapters/ui/session_test.go`).
- **Isolate home directory on both Unix and Windows**: Whenever code reads `os.UserHomeDir()`, set **both**:
  ```go
  t.Setenv("HOME", home)
  t.Setenv("USERPROFILE", home)
  ```

## PR, Docs & Release Conventions

- **Semantic PR titles** (enforced by `.github/workflows/semantic-prs.yml`):
  - Allowed types: `fix`, `feat`, `improve`, `refactor`, `revert`, `test`, `ci`, `docs`, `chore`.
  - Allowed optional scopes: `ui`, `cli`, `config`, `parser`.
  - Example: `fix(config): preserve negated host patterns on save`.
- **Bilingual documentation**: Keep both `README.md` (English) and `README.zh-CN.md` (Simplified Chinese) in sync when changing CLI flags, keybindings, or user-visible behavior.
- **Release tags** (`.github/workflows/release.yml` + `.goreleaser.yaml`): Strict CalVer without leading zeroes: `vYYYY.M.D` (e.g., `v2026.11.28`).
