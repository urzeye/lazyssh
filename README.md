<div align="center">
  <img src="./docs/logo.svg" alt="lazyssh logo" width="108" />
  <h1>lazyssh</h1>
  <p><strong>A keyboard-driven OpenSSH terminal UI &amp; headless CLI for multi-file configs, dotfiles, and daily tunnels.</strong></p>
  <p>
    English · <a href="README.zh-CN.md">简体中文</a>
  </p>
  <p>
    <a href="https://github.com/urzeye/lazyssh/releases"><img src="https://img.shields.io/github/v/release/urzeye/lazyssh?style=flat-square&color=10b981" alt="GitHub release" /></a>
    <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/urzeye/lazyssh?style=flat-square&color=0284c7" alt="Go Version" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/github/license/urzeye/lazyssh?style=flat-square&color=334155" alt="License" /></a>
    <a href="https://github.com/urzeye/lazyssh/actions/workflows/go.yml"><img src="https://img.shields.io/github/actions/workflow/status/urzeye/lazyssh/go.yml?branch=main&style=flat-square" alt="Build Status" /></a>
    <a href="https://github.com/urzeye/lazyssh/releases"><img src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-475569?style=flat-square" alt="Platform" /></a>
  </p>
  <p>
    <a href="#features">Features</a> ·
    <a href="#interface">Interface</a> ·
    <a href="#installation">Install</a> ·
    <a href="#cli-usage">CLI</a> ·
    <a href="#headless-cli-scripting--ai-agents">Headless CLI</a> ·
    <a href="#managed-mode-dotfiles-workflow">Managed Mode</a> ·
    <a href="#keyboard-shortcuts">Shortcuts</a> ·
    <a href="#security">Security</a>
  </p>
  <br />
  <img src="./docs/preview-main.png" alt="lazyssh main view in managed mode showing multi-file hosts, tags, details, and active sessions" width="920" />
</div>

> [!NOTE]
> Independently maintained fork of [Adembc/lazyssh](https://github.com/Adembc/lazyssh). Because the upstream repository is no longer actively maintained, this fork continues development with recursive `Include` trees, dotfiles-friendly managed writes, safer OpenSSH-compliant edits, daily SSH / SFTP / SCP workflows, and a headless JSON CLI for scripts and AI agents. Original design and codebase credit goes to [Adembc](https://github.com/Adembc).

---

## Features

### Multi-file OpenSSH & Dotfiles First
- **Recursive `Include` resolution**: Expands full OpenSSH `Include` hierarchies (`~`, relative paths resolved against `~/.ssh`, globs like `~/.ssh/config.d/*.conf`, and OrbStack/Colima configs) in OpenSSH evaluation order while safely respecting `Match` boundaries.
- **Inherited view vs. local edits**: Displays effective parameters inherited from `Host *` and wildcard patterns (`Host lab-*`) using OpenSSH first-match rules, while editing (`e`) and cloning (`C`) read only the host block's explicit directives so defaults are never baked into individual hosts.
- **Managed mode (`--managed-mode`)**: Reads the complete config tree from your root config while writing all additions, edits, and deletions strictly to a dedicated local file (default `~/.ssh/config.local`), keeping version-controlled dotfiles clean.
- **Origin badges & split-host guards**: Writable single-block hosts show `🏠`; read-only hosts (from external includes, `--ssh-config-readonly`, or aliases split across multiple `Host` blocks such as a shared `Host prod staging` plus per-host blocks) show `🔗` and block destructive edits while remaining connectable, inspectable, and cloneable (`C`).
- **Atomic, symlink-safe writes & isolated backups**:
  - Writes to a same-directory temp file and atomically swaps via `os.Rename` with `0600` permissions, preserving symlinks (including dangling targets) and CRLF-safe formatting.
  - Stores backups under `~/.lazyssh/backups/` (isolated by target-path hash so `Include config.*` / `Include config.d/*` globs never load backups): one baseline `<name>-<hash>.original.backup` plus up to 10 rolling `<name>-<hash>-<unix-ms>-lazyssh.backup` snapshots.
  - Inserts new hosts ahead of matching wildcard blocks, normalizes `$HOME` `IdentityFile` paths to portable `~/.ssh/...` (quoting paths with spaces), and preserves quoted and negated patterns (`Host !foo`).
- **Decoupled local state**: Tags, pins, SSH counts, and last-seen timestamps live in `~/.lazyssh/metadata.json`; sort/theme settings in `~/.lazyssh/settings.json`; backups in `~/.lazyssh/backups/`; logs in `~/.lazyssh/lazyssh.log`. Editing tags never touches your SSH config.

### Daily Terminal Workflow
- **Fuzzy search & instant focus**: Relevance-ranked search across alias, hostname/IP, user, and tags. Jump directly between Search (`0` / `/`), Servers (`1`), and Details (`2`) with full `j`/`k` navigation and scrolling.
- **Direct OpenSSH, SFTP & SCP**:
  - `Enter` invokes system `ssh` directly with native terminal I/O and pauses on connection errors (`exit 255`) so stderr stays readable before returning to the TUI.
  - `F` opens system `sftp` using your active `-F` root config.
  - `P` builds ready-to-copy `scp` upload/download commands with live preview and optional `Legacy SCP (-O)` escaping.
  - `c` copies a standalone `ssh` command; `h` copies the target host address.
- **Fast host creation**:
  - `a` opens a 5-tab editor (`Basic`, `Conn`, `Fwd`, `Auth`, `Adv`) with contextual field help and local key / `known_hosts` autocomplete. `Host/IP` is optional, unknown valid dropdown values are preserved untouched, and `SetEnv` accepts space-separated tokens with quotes (e.g. `NO_PROXY=localhost,127.0.0.1 ENV=production`).
  - `C` clones any host (including read-only or split-block entries) into a prefilled editable Add form.
  - `v` safely parses a pasted `ssh` command or `ssh://` URI from the clipboard without executing anything.
- **Tunnels, TCP Ping, Active Sessions & Themes**:
  - `f` / `x` starts Local (`-L`), Remote (`-R`), or Dynamic SOCKS5 (`-D`) forwards (including Unix domain sockets) with startup failure detection and one-key stop.
  - `g` resolves the effective target via `ssh -G -F <config>` and measures TCP latency.
  - **Active Sessions** auto-refreshes every 10s with low overhead (`kern.procargs2` on macOS, `/proc` on Linux, `Toolhelp32` fast-path on Windows).
  - `T` toggles between calibrated **Dark** and **Light** themes, persisted automatically.
- **Headless CLI for scripts & AI agents**: Non-interactive subcommands (`list`, `show`, `ping`, `sessions`, `import`, `add`, `edit`, `remove`, `tag`, `pin`) with compact `--json` output and `--dry-run` preflight checks, inheriting every read-only, managed-mode, split-host, `Match`-boundary, and backup guard.

---

## Interface

### Light Theme & Fuzzy Search
Press `T` to switch themes at any time, and `/` or `0` to filter by alias, host, user, or tags (`Enter` keeps the filter and focuses the list; `Esc` clears and collapses).

<p align="center">
  <img src="./docs/preview-search-light.png" alt="lazyssh light theme with collapsible fuzzy search" width="880" />
</p>

### 5-Tab Host Editor & Contextual Help
Press `a` to add or `e` to edit writable hosts across five structured tabs with live validation, path completion, and inline OpenSSH documentation.

<p align="center">
  <img src="./docs/preview-editor.png" alt="lazyssh 5-tab host editor with contextual help panel" width="880" />
</p>

### SCP Command Builder
Press `P` on any host (even in read-only mode) to generate safe, copy-ready `scp` commands with `-F` root config awareness and optional `-O` legacy mode.

<p align="center">
  <img src="./docs/preview-scp.png" alt="lazyssh interactive SCP command helper" width="760" />
</p>

---

## Installation

### Homebrew (macOS & Linux)

```bash
brew install urzeye/tap/lazyssh
lazyssh --version
```

> On Homebrew 6+, if prompted about an untrusted third-party tap, run `brew trust urzeye/tap` (or `brew trust --cask urzeye/tap/lazyssh`) once and re-run `brew install`.

Upgrade to the latest release:

```bash
brew upgrade urzeye/tap/lazyssh
```

### mise

```bash
mise use -g github:urzeye/lazyssh@latest
lazyssh --version
```

Pin a specific release:

```bash
mise use -g github:urzeye/lazyssh@v2026.12.9
```

### Pre-compiled Binaries & Linux Packages

Download an archive from [GitHub Releases](https://github.com/urzeye/lazyssh/releases) and place `lazyssh` (`lazyssh.exe` on Windows) in your `PATH`:

| OS | Architectures | Formats |
|---|---|---|
| macOS | `arm64`, `x86_64` (amd64) | `.tar.gz` |
| Linux | `x86_64` (amd64), `arm64`, `i386`, `armv6` | `.tar.gz`, `.deb`, `.rpm` |
| Windows | `x86_64` (amd64), `arm64`, `i386` | `.zip` |

### Build from Source

Requires Go 1.24.6+.

```bash
git clone https://github.com/urzeye/lazyssh.git
cd lazyssh

make build     # builds ./bin/lazyssh
make install   # installs into GOBIN
```

---

## CLI Usage

```bash
# Launch interactive TUI (default config: ~/.ssh/config)
lazyssh

# Start pre-filtered with focus on the server list
lazyssh prod
lazyssh --filter dev

# Disambiguate when a filter matches a subcommand name (e.g. list, ping)
lazyssh -f list
lazyssh -- list

# Connect directly to an exact alias (bypasses TUI, preserves SSH exit code)
lazyssh -c api-prod-01
lazyssh -c list

# Exit automatically after the SSH or SFTP session finishes
lazyssh --exit-after-session

# Use a custom root config file
lazyssh --sshconfig ~/.ssh/work_config -c bastion-eu

# Read-only mode (disables config and tag edits)
lazyssh --ssh-config-readonly
LAZYSSH_SSH_CONFIG_READONLY=1 lazyssh

# Non-interactive JSON query (see Headless CLI below)
lazyssh list prod --json
```

### Flags

Global persistent flags (`--sshconfig`, `--managed-mode`, `--managed-sshconfig`, `--ssh-config-readonly`, `--json`) apply to all subcommands and may appear before or after the subcommand name.

| Flag | Scope | Env / Default | Description |
|---|---|---|---|
| `[filter]` / `-f, --filter` | Root | `""` | Start TUI with an initial fuzzy filter (mutually exclusive with `--connect`; use `-f <word>` or `-- <word>` if the filter matches a subcommand name) |
| `-c, --connect` | Root | `""` | Connect directly to an exact host alias (including secondary aliases) without opening the TUI |
| `--exit-after-session` | Root | `false` | Exit after the selected SSH or SFTP session finishes |
| `--sshconfig` | Persistent | `~/.ssh/config` | Root SSH config file read by lazyssh and passed to `ssh`/`sftp`/`scp` via `-F` |
| `--managed-mode` | Persistent | `false` | Read from root config, write mutations only to the managed config file |
| `--managed-sshconfig` | Persistent | `~/.ssh/config.local` | Writable managed config path (setting this implicitly enables managed mode) |
| `--ssh-config-readonly` | Persistent | `LAZYSSH_SSH_CONFIG_READONLY` | Disable config and tag mutations while keeping read-only queries, connect, SFTP, SCP, forwarding, ping, and pinning |
| `--json` | Persistent *(subcommands only)* | `false` | Emit compact single-line JSON to stdout (rejected on TUI / `-c` invocations) |
| `-v, --version` | Root | — | Print version and commit hash |

---

## Headless CLI (Scripting & AI Agents)

`lazyssh` ships 10 non-interactive subcommands with canonical single names (no short aliases like `ls` or `rm`) for shell scripts and AI coding agents (Claude Code, Codex, Cursor, Antigravity, etc.).

### Compatibility with `lazyssh [filter]`

- Existing TUI workflows stay unchanged: `lazyssh prod` still opens the TUI filtered by `prod`.
- If a filter term happens to match a subcommand name (`list`, `show`, `ping`, `sessions`, `import`, `add`, `edit`, `remove`, `tag`, `pin`), pass `lazyssh -f list` or `lazyssh -- list`.
- Direct connection to a host named after a subcommand still works with `lazyssh -c list`.

### Subcommands

#### Read-Only Discovery

| Subcommand | Flags & Behavior |
|---|---|
| `list [query]` | Optional fuzzy `[query]`; `--tag <t>` (repeatable or comma-separated, case-insensitive AND), `--writable-only`, `--pinned`. |
| `show <alias>` | Exact alias lookup (primary or secondary). Shows inherited `effective` view by default; pass `--declared` for host-local directives only. |
| `ping <alias>` | Resolves target via `ssh -G -F <config>` and measures TCP reachability. Exits `0` if reachable, `1` if unreachable or on error; with `--json`, unreachable existing hosts still output valid JSON (`"reachable":false`) to stdout. |
| `sessions` | Lists active local SSH client sessions; filter with `--alias <alias>`. |

#### Safe Mutations

All config-writing subcommands inherit `--ssh-config-readonly` / `LAZYSSH_SSH_CONFIG_READONLY`, `--managed-mode` Include guards, split-host protection, `Match` boundary preservation, wildcard-preceding placement, atomic `0600` symlink-safe writes, and isolated `~/.lazyssh/backups/`.

| Subcommand | Flags & Behavior |
|---|---|
| `import [command]` | Parses a single quoted SSH command / `ssh://` URI or reads from `--stdin` / `-` (pure local parsing, never executes shell); `--alias <name>`, `--tag <t>` (repeatable or comma-separated), `--dry-run`. |
| `add <alias>` | `--host`, `--user`, `--port`, `--identity` (repeatable), `--proxy-jump`, `--proxy-command`, `--local-forward` / `--remote-forward` / `--dynamic-forward` (repeatable), `--tag` (repeatable or comma-separated), `-o, --option Key=Value` (repeatable, covers all supported OpenSSH directives), `--dry-run`. |
| `edit <alias>` | Patches host-local directives only (never bakes `Host *` defaults; requires the primary alias for multi-alias blocks). Supports `--rename <new>`, the named connection/forward flags from `add`, `-o, --option Key=Value`, `--unset <Key>` (repeatable), and `--dry-run`. |
| `remove <alias>` | Deletes a writable host block (requires the primary alias; pass `--yes` to confirm multi-alias blocks), `--dry-run`. |
| `tag <alias>` | Lists tags when called without write flags; mutates with `--add` / `--remove` (repeatable or comma-separated) or `--set` / `--clear` (mutually exclusive with `--add`/`--remove`). Writes only to `~/.lazyssh/metadata.json`. |
| `pin <alias>` | Pins a host (or removes the pin with `--unpin`). Writes only to `~/.lazyssh/metadata.json`; remains allowed in read-only mode. |

### Examples

```bash
# 1. Read-only discovery with compact JSON
lazyssh list prod --tag production --pinned --json
lazyssh show api-prod-01 --json
lazyssh show api-prod-01 --declared --json
lazyssh ping api-prod-01 --json
lazyssh sessions --alias api-prod-01 --json

# 2. Dry-run before importing into a managed dotfiles setup
echo 'ssh -i ~/.ssh/id_ed25519 -p 2222 deploy@10.0.1.20' | \
  lazyssh --managed-mode import --stdin --alias staging-api --tag staging --dry-run --json

# 3. Apply the import after verifying the dry-run output
echo 'ssh -i ~/.ssh/id_ed25519 -p 2222 deploy@10.0.1.20' | \
  lazyssh --managed-mode import --stdin --alias staging-api --tag staging --json

# 4. Add a host, then preview patching it (-o for any OpenSSH directive, --unset to remove one)
lazyssh --managed-mode add worker-01 \
  --host 10.0.1.30 --user ubuntu --proxy-jump bastion \
  -o ServerAliveInterval=60 --tag worker --json

lazyssh --managed-mode edit worker-01 \
  --port 2222 --unset ProxyJump --dry-run --json

# 5. Update metadata without touching SSH config files (pin also works without --managed-mode)
lazyssh --managed-mode tag worker-01 --add eu,batch --json
lazyssh pin worker-01 --json

# 6. Connect or run commands natively via OpenSSH
ssh -F ~/.ssh/config -- worker-01
```

### Streams, Exit Codes & Security Boundary

- **Clean stream separation**: `--json` writes one compact JSON line to `stdout` (empty arrays serialize as `[]`, zero timestamps are omitted) and keeps `stderr` empty on success. On errors, `stdout` stays strictly empty and errors go to `stderr` (except `ping` on an existing unreachable host, which outputs valid JSON with `"reachable":false` to `stdout`, keeps `stderr` empty, and exits `1`). Plain-text mode emits clean tables or `Key: Value` output without ANSI colors or emoji.
- **Read-only sandboxes**: If `$HOME` is not writable, headless subcommands gracefully fall back to a no-op logger so read-only queries still succeed cleanly.
- **No credential storage or command wrapping**: `lazyssh` strictly manages OpenSSH config files and host inventory. It never stores credentials and never wraps remote command execution—use native `ssh -F <config> -- <alias>` or `scp` directly once you have the alias.
- **Ready-to-use Agent Skill**: Copy [docs/agent-skill.md](docs/agent-skill.md) as `SKILL.md` (for example `~/.agents/skills/lazyssh/SKILL.md` or `~/.claude/skills/lazyssh/SKILL.md`) to teach local coding agents this workflow out of the box.

---

## Managed Mode (Dotfiles Workflow)

Keep your Git-tracked `~/.ssh/config` untouched by including a local writable file ahead of shared defaults:

```sshconfig
# ~/.ssh/config (tracked in dotfiles)
Include ~/.orbstack/ssh/config
Include ~/.ssh/config.d/*.conf
Include ~/.ssh/config.local

Host *
    ServerAliveInterval 60
    TCPKeepAlive yes
```

> [!TIP]
> Place `Include ~/.ssh/config.local` **before** any `Host *` defaults you want local hosts to override, and **outside** specific `Host <name>` blocks (OpenSSH treats an `Include` inside a `Host` block as conditional on that host).

```bash
lazyssh \
  --sshconfig ~/.ssh/config \
  --managed-mode \
  --managed-sshconfig ~/.ssh/config.local
```

- **Include guard**: `~/.ssh/config.local` must already be included by the root config (direct path or matching glob); otherwise adding a host returns an actionable setup hint instead of writing an invisible entry.
- **First-match ownership**: Only single-block hosts whose first definition lives in `~/.ssh/config.local` are editable (`🏠`); hosts defined in the root file, other includes, or split across multiple blocks remain read-only (`🔗`).
- **Isolated writes, identical connections**: All mutations write solely to `~/.ssh/config.local`, while connections always invoke OpenSSH with `-F ~/.ssh/config`.

---

## Import, SCP & SFTP Notes

- **Paste / import SSH command (`v` / `lazyssh import`)**: Pure local lexical parsing—never executes shell commands or expansions. Supports common flags (`-p`, `-i`, `-J`, `-L/-R/-D`, `-l`, `-b`, `-B`, `-e`, `-c`, `-m`, `-S`, `-M`, `-g`, `-A/-a`, `-X/-x/-Y`, `-C`, `-4/-6`, `-T/-t`, `-N`, `-s`, `-q/-v`, `-o Key=Value`) and `ssh://` URIs, while rejecting unsupported flags (`-F`), shell operators (`;`, `|`, `&`, `<`, `>`, `` ` ``), and URI passwords. Positional remote commands escape literal `%` automatically; `-o RemoteCommand=...` preserves OpenSSH tokens.
- **SCP command helper (`P`)**: Generates a copy-ready `scp -F <config> [-r] -- <src> <dst>` command without launching a transfer. Optional `Legacy SCP (-O)` escapes remote whitespace and shell metacharacters while keeping leading `~`/`~/` expandable on the server. Local `~` expands locally (preserving trailing slashes); on Windows, the preview notes PowerShell quoting when `$` or `` ` `` appears.
- **System SFTP (`F`)**: Runs `sftp -F <config> -- <alias>` and returns to lazyssh on exit. Both `P` and `F` work in read-only mode.

---

## Keyboard Shortcuts

### Main View

| Category | Key | Action |
|---|---|---|
| **Navigation** | `0` / `/` | Open and focus search bar |
| | `Enter` *(in search)* | Keep filter and focus server list (collapses if empty) |
| | `Esc` *(in search / active filter)* | Clear filter and collapse search bar |
| | `↓` / `↑` *(in search)* | Focus server list (`↓` lands on top match; `↑` wraps to last) |
| | `1` / `2` | Focus Server List / Details panel |
| | `↑` `↓` / `j` `k` | Navigate list or scroll Details when focused |
| | `Enter` / `q` | Connect via SSH / Quit |
| **Hosts** | `a` / `e` / `d` | Add / Edit *(writable only)* / Delete host |
| | `C` / `v` | Clone selected host / Import SSH command from clipboard |
| | `t` / `p` | Edit tags *(metadata only)* / Pin or unpin host |
| **Tools** | `c` / `h` | Copy full `ssh` command / Copy host address |
| | `F` / `P` | Open system `sftp` / Open SCP command builder |
| | `f` / `x` | Start port forward wizard / Stop background forwards |
| | `g` / `r` | TCP Ping host / Refresh list and active sessions |
| **View** | `s` / `S` / `T` | Switch sort (`Alias` ↔ `Last SSH`) / Reverse sort / Toggle Dark & Light theme |

### Inside Host Editor Forms

| Key | Action |
|---|---|
| `Ctrl+←` / `Ctrl+→` | Previous / Next tab (works everywhere in the form) |
| `Ctrl+H` / `Ctrl+L` | Previous / Next tab (`Ctrl+H` remains Backspace inside text inputs) |
| `Ctrl+S` / `Esc` | Save host configuration / Cancel and return |

---

## Security

- **No credential storage**: Never reads, stores, or transmits private keys, passphrases, or passwords.
- **Native OpenSSH delegation**: Delegates directly to system `ssh` and `sftp`, preserving full compatibility with `ssh-agent`, 1Password SSH Agent, and hardware keys.
- **Strict file permissions**: Atomic writes with `0600` permissions and isolated `0700` backup storage under `~/.lazyssh/backups/`.
- **Vulnerability reporting**: See [SECURITY.md](SECURITY.md) to report security issues privately.

---

## Contributing

```bash
git clone https://github.com/urzeye/lazyssh.git
cd lazyssh

make test
make lint
```

PR titles follow Conventional Commits (`fix`, `feat`, `improve`, `refactor`, `revert`, `test`, `ci`, `docs`, `chore`; optional scope such as `ui`, `cli`, `config`, `parser`, `release`).

---

## License & Credits

Licensed under the [Apache License 2.0](LICENSE).

- [Adembc](https://github.com/Adembc) — original author of [`lazyssh`](https://github.com/Adembc/lazyssh)
- [rivo/tview](https://github.com/rivo/tview) & [gdamore/tcell](https://github.com/gdamore/tcell) — terminal UI framework
- [derailed/k9s](https://github.com/derailed/k9s) & [jesseduffield/lazydocker](https://github.com/jesseduffield/lazydocker) — workflow inspiration
