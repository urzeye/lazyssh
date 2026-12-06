---
name: lazyssh
description: Discover, inspect, probe, and safely update OpenSSH hosts via the lazyssh headless CLI (--json, --dry-run, --managed-mode). Use when listing or editing SSH config entries, checking TCP reachability, or managing tags and pins before running native ssh or scp.
---

# lazyssh Headless CLI

Use `lazyssh` subcommands to inspect and safely modify OpenSSH configurations without hand-editing `~/.ssh/config`.

## Rules

1. **Always pass `--json`**: Subcommands emit one compact JSON line to `stdout` (empty arrays are `[]`). On errors, `stdout` is empty and details go to `stderr`—except `ping` on an existing unreachable host, which still writes valid JSON (`"reachable":false`) to `stdout` and exits `1`.
2. **Dry-run before every config write**: Run `import`, `add`, `edit`, or `remove` with `--dry-run --json` first to verify parsed directives and guardrails before applying.
3. **Respect safety flags and read-only hosts**:
   - Pass `--managed-mode` (or `--managed-sshconfig <path>`) when the user keeps `~/.ssh/config` in dotfiles.
   - Honor `--ssh-config-readonly` / `LAZYSSH_SSH_CONFIG_READONLY`.
   - Never force edits on entries where `"readonly":true` (external includes, read-only mode, or split across multiple `Host` blocks).
4. **Stay within scope**: `lazyssh` manages host inventory and config only—it stores no credentials and does not wrap remote execution. Run native `ssh -F <config> -- <alias>` or `scp -F <config>` directly for remote commands and file transfers.
5. **No short subcommand aliases**: Always use full subcommand names (`list`, `show`, `ping`, `sessions`, `import`, `add`, `edit`, `remove`, `tag`, `pin`).

## Global Persistent Flags

Place before or after any subcommand:

- `--sshconfig <path>` (default `~/.ssh/config`)
- `--managed-mode` / `--managed-sshconfig <path>` (default `~/.ssh/config.local`)
- `--ssh-config-readonly` (env `LAZYSSH_SSH_CONFIG_READONLY`)
- `--json` (subcommands only)

## Read-Only Discovery

```bash
# Search hosts (optional fuzzy query; --tag is repeatable or comma-separated, case-insensitive AND)
lazyssh list [query] [--tag <t>]... [--writable-only] [--pinned] --json

# Inspect one exact alias (effective inherited config by default; --declared for host-local only)
lazyssh show <alias> [--declared] --json

# Resolve via ssh -G and test TCP reachability (exit 0 = reachable, exit 1 = unreachable/error)
lazyssh ping <alias> --json

# List active local SSH client sessions
lazyssh sessions [--alias <alias>] --json
```

## Safe Mutations

```bash
# Import an ssh command or ssh:// URI via stdin (or '-' / single arg; never executes shell; --tag accepts repeatable/comma-separated values)
echo 'ssh -i ~/.ssh/id_ed25519 -p 2222 deploy@10.0.1.20' | \
  lazyssh [--managed-mode] import --stdin [--alias <name>] [--tag <t>]... --dry-run --json

# Add a host (also --proxy-command, --local-forward, --remote-forward, --dynamic-forward; --tag accepts repeatable/comma-separated values)
lazyssh [--managed-mode] add <alias> --host <addr> [--user <u>] [--port <p>] \
  [--identity <path>]... [--proxy-jump <jump>] [-o Key=Value]... [--tag <t>]... --dry-run --json

# Patch host-local directives only (primary alias required; never mix a named flag with -o/--unset for the same key)
lazyssh [--managed-mode] edit <alias> [--rename <new>] [--host <addr>] [--port <p>] \
  [-o Key=Value]... [--unset <Key>]... --dry-run --json

# Remove a writable host block (requires primary alias; add --yes for multi-alias blocks)
lazyssh [--managed-mode] remove <alias> [--yes] --dry-run --json

# Manage tags/pins in ~/.lazyssh/metadata.json only (never modifies SSH config files)
lazyssh [--managed-mode] tag <alias> [--add <t>] [--remove <t>] --json    # or --set <t> | --clear
lazyssh pin <alias> [--unpin] --json
```

## Standard Workflow

1. **Discover**: `lazyssh list <query> --json`, then `lazyssh show <alias> --json` to inspect `readonly`, `source_file`, and effective settings.
2. **Probe (optional)**: `lazyssh ping <alias> --json` to verify TCP reachability.
3. **Mutate safely**: Preview with `--dry-run --json`, confirm no guardrail errors, then re-run without `--dry-run`.
4. **Execute natively**: Run `ssh -F <sshconfig> -- <alias> <command>` or `scp -F <sshconfig> -- <src> <dst>`.
