# Security Policy

## Supported Versions

Security fixes are released on the latest `main` branch and published as new versioned releases (`vYYYY.M.D`).

| Version | Supported |
|---|---|
| Latest release | Yes |
| Older releases | No |

## Security Boundaries

`lazyssh` is designed to manage OpenSSH configuration files with minimal privilege and zero credential handling:

- **No credential storage**: `lazyssh` never reads, stores, or transmits private keys, passphrases, or passwords.
- **Native OpenSSH delegation**: SSH, SFTP, and port forwarding invoke your system `ssh` / `sftp` directly without shell evaluation.
- **No command execution on import**: Pasted `ssh` commands and `ssh://` URIs (`v` / `lazyssh import`) are parsed purely lexically and reject shell operators and unsupported flags.
- **Safe file handling**: Config writes use `0600` atomic symlink-preserving replacements with backups isolated under `~/.lazyssh/backups/` (`0700`).

## Reporting a Vulnerability

Please **do not** open a public GitHub Issue for security vulnerabilities.

Instead, report vulnerabilities privately via GitHub Security Advisories:

- https://github.com/urzeye/lazyssh/security/advisories/new

Include reproduction steps, affected version/OS, and potential impact. You can expect an initial response within a few days, and fixes will be coordinated before public disclosure.
