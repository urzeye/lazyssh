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

package sshutil

import (
	"fmt"
	"net/url"
	"path"
	"runtime"
	"strings"
	"unicode"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

// ParseSSHCommand parses ssh command text purely lexically without evaluating
// shell expansions or executing external commands.
func ParseSSHCommand(text string) (domain.Server, error) {
	args, err := SplitSSHCommand(text)
	if err != nil {
		return domain.Server{}, err
	}
	if len(args) < 2 || !strings.EqualFold(strings.TrimSuffix(path.Base(strings.ReplaceAll(args[0], "\\", "/")), ".exe"), "ssh") {
		return domain.Server{}, fmt.Errorf("paste a command beginning with ssh")
	}
	server := domain.Server{}
	target := ""
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			i++
			if target == "" {
				if i >= len(args) {
					return domain.Server{}, fmt.Errorf("missing SSH destination")
				}
				target, err = applySSHDestination(&server, args[i])
				if err != nil {
					return domain.Server{}, err
				}
				i++
			}
			if err := setPositionalRemoteCommand(&server, args[i:]); err != nil {
				return domain.Server{}, err
			}
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if target == "" {
				target, err = applySSHDestination(&server, arg)
				if err != nil {
					return domain.Server{}, err
				}
				continue
			}
			if err := setPositionalRemoteCommand(&server, args[i:]); err != nil {
				return domain.Server{}, err
			}
			break
		}
		for j := 1; j < len(arg); j++ {
			flag := arg[j]
			if strings.ContainsRune("pilJLRDobecmBS", rune(flag)) {
				value := arg[j+1:]
				if value == "" {
					i++
					if i >= len(args) {
						return domain.Server{}, fmt.Errorf("-%c requires a value", flag)
					}
					value = args[i]
				}
				key := map[byte]string{
					'p': "Port",
					'i': "IdentityFile",
					'l': "User",
					'J': "ProxyJump",
					'L': "LocalForward",
					'R': "RemoteForward",
					'D': "DynamicForward",
					'b': "BindAddress",
					'B': "BindInterface",
					'e': "EscapeChar",
					'c': "Ciphers",
					'm': "MACs",
					'S': "ControlPath",
				}[flag]
				if flag == 'o' {
					pos := strings.IndexAny(value, "= \t")
					if pos < 1 {
						return domain.Server{}, fmt.Errorf("-o requires Key=Value")
					}
					key, value = value[:pos], strings.TrimSpace(strings.TrimLeft(value[pos:], "= \t"))
					if strings.EqualFold(key, "localforward") || strings.EqualFold(key, "remoteforward") {
						value, err = NormalizeForwardValue(value, strings.EqualFold(key, "remoteforward"))
						if err != nil {
							return domain.Server{}, err
						}
					}
				}
				if err := ApplySSHOptionFirstWins(&server, key, value); err != nil {
					return domain.Server{}, err
				}
				break
			}
			if err := applyPastedSSHFlag(&server, flag); err != nil {
				return domain.Server{}, err
			}
		}
	}
	if target == "" || strings.HasPrefix(target, "-") {
		return domain.Server{}, fmt.Errorf("missing or invalid SSH destination")
	}
	if server.Host == "" {
		server.Host = target
	}
	server.Alias = UniqueAlias(server.Host, nil)
	return server, nil
}

func setPositionalRemoteCommand(server *domain.Server, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if server.RemoteCommand != "" && server.RemoteCommand != sessionTypeNone {
		return fmt.Errorf("cannot combine a command-line command with -o RemoteCommand")
	}
	// Command-line commands bypass OpenSSH's config token expansion. Escaping
	// here retains their literal percent signs after saving as RemoteCommand.
	server.RemoteCommand = strings.ReplaceAll(strings.Join(args, " "), "%", "%%")
	return nil
}

func applySSHDestination(server *domain.Server, target string) (string, error) {
	if strings.HasPrefix(target, "ssh://") {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return "", fmt.Errorf("invalid SSH URI")
		}
		if u.User != nil {
			if _, hasPassword := u.User.Password(); hasPassword {
				return "", fmt.Errorf("SSH URI passwords cannot be imported")
			}
			if err := ApplySSHOptionFirstWins(server, "User", u.User.Username()); err != nil {
				return "", err
			}
		}
		if u.Port() != "" {
			if err := ApplySSHOptionFirstWins(server, "Port", u.Port()); err != nil {
				return "", err
			}
		}
		target = u.Hostname()
	} else if index := strings.LastIndex(target, "@"); index >= 0 {
		if index == 0 {
			return "", fmt.Errorf("SSH destination has an empty user")
		}
		if err := ApplySSHOptionFirstWins(server, "User", target[:index]); err != nil {
			return "", err
		}
		target = target[index+1:]
	}
	target = strings.TrimPrefix(strings.TrimSuffix(target, "]"), "[")
	if target == "" {
		return "", fmt.Errorf("SSH destination has an empty host")
	}
	return target, nil
}

func applyPastedSSHFlag(server *domain.Server, flag byte) error {
	if flag == 'Y' {
		server.ForwardX11 = sshYes
		server.ForwardX11Trusted = sshYes
		return nil
	}
	options := map[byte]struct {
		field *string
		value string
	}{
		'A': {&server.ForwardAgent, sshYes}, 'a': {&server.ForwardAgent, sshNo},
		'X': {&server.ForwardX11, sshYes}, 'x': {&server.ForwardX11, sshNo},
		'C': {&server.Compression, sshYes}, 'g': {&server.GatewayPorts, sshYes},
		'4': {&server.AddressFamily, "inet"}, '6': {&server.AddressFamily, "inet6"},
		'T': {&server.RequestTTY, sshNo}, 'N': {&server.SessionType, sessionTypeNone}, 's': {&server.SessionType, sessionTypeSubsystem}, 'q': {&server.LogLevel, "QUIET"},
	}
	if flag == 'M' {
		if server.ControlMaster == sshYes || server.ControlMaster == sshAsk {
			server.ControlMaster = sshAsk
		} else {
			server.ControlMaster = sshYes
		}
		return nil
	}
	if flag == 't' {
		if server.RequestTTY == sshYes || server.RequestTTY == sshForce {
			server.RequestTTY = sshForce
		} else {
			server.RequestTTY = sshYes
		}
		return nil
	}
	if flag == 'v' {
		switch server.LogLevel {
		case "DEBUG1":
			server.LogLevel = "DEBUG2"
		case "DEBUG2", "DEBUG3":
			server.LogLevel = "DEBUG3"
		default:
			server.LogLevel = "DEBUG1"
		}
		return nil
	}
	if option, ok := options[flag]; ok {
		*option.field = option.value
		return nil
	}
	return fmt.Errorf("unsupported SSH option -%c; remove it or enter its settings in the form", flag)
}

// NormalizeConfigForwardToCLI converts OpenSSH -o LocalForward/RemoteForward
// whitespace-separated config specs (preserving quoted Unix socket paths with
// spaces and bracketing colon-containing socket paths) into CLI colon format.
func NormalizeConfigForwardToCLI(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	tokens, err := SplitForwardTokens(value)
	if err != nil {
		return "", err
	}
	switch len(tokens) {
	case 0:
		return "", nil
	case 1:
		return tokens[0], nil
	case 2:
		return bracketSocketIfNeeded(tokens[0]) + ":" + bracketSocketIfNeeded(tokens[1]), nil
	default:
		return "", fmt.Errorf("invalid forward specification %q", value)
	}
}

// SplitSSHCommand tokenizes an ssh command string for the current OS without executing it.
func SplitSSHCommand(text string) ([]string, error) {
	return SplitSSHCommandForPlatform(text, runtime.GOOS == windowsOS)
}

// SplitSSHCommandForPlatform tokenizes an ssh command string using Unix or Windows quoting rules.
func SplitSSHCommandForPlatform(text string, windows bool) ([]string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\\\r\n", ""), "\\\n", ""))
	if strings.ContainsAny(text, "\x00\r\n") {
		return nil, fmt.Errorf("paste a single SSH command; use backslash continuation for multiple lines")
	}
	if windows {
		return SplitWindowsSSHCommand(text)
	}
	return SplitUnixSSHCommand(text)
}

// SplitUnixSSHCommand splits a single Unix-shell SSH command line safely without expansion.
func SplitUnixSSHCommand(text string) ([]string, error) {
	var args []string
	var token strings.Builder
	var quote rune
	started := false
	runes := []rune(text)
	flush := func() {
		if started {
			args = append(args, token.String())
			token.Reset()
			started = false
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\\' && quote != '\'' {
			if i+1 == len(runes) {
				return nil, fmt.Errorf("unfinished escape in SSH command")
			}
			next := runes[i+1]
			if quote == '"' && !strings.ContainsRune("$`\"\\", next) {
				token.WriteRune(r)
				started = true
				continue
			}
			i++
			token.WriteRune(next)
			started = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				token.WriteRune(r)
			}
			started = true
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			started = true
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		if r == '#' && !started {
			break
		}
		if strings.ContainsRune(";|&<>`", r) {
			return nil, fmt.Errorf("shell operators are not supported in pasted SSH commands")
		}
		token.WriteRune(r)
		started = true
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote in SSH command")
	}
	flush()
	return args, nil
}

// SplitWindowsSSHCommand splits a single Windows/PowerShell SSH command line safely without expansion.
func SplitWindowsSSHCommand(text string) ([]string, error) {
	var args []string
	var token strings.Builder
	var quote rune
	started := false
	runes := []rune(text)
	flush := func() {
		if started {
			args = append(args, token.String())
			token.Reset()
			started = false
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote != 0 {
			if quote == '"' && r == '\\' {
				slashes := 0
				for i+slashes < len(runes) && runes[i+slashes] == '\\' {
					slashes++
				}
				if i+slashes < len(runes) && runes[i+slashes] == '"' {
					for range slashes / 2 {
						token.WriteRune('\\')
					}
					if slashes%2 == 1 {
						token.WriteRune('"')
					} else {
						quote = 0
					}
					i += slashes
					started = true
					continue
				}
				for range slashes {
					token.WriteRune('\\')
				}
				i += slashes - 1
				started = true
				continue
			}
			if r == quote {
				if quote == '\'' && i+1 < len(runes) && runes[i+1] == '\'' {
					token.WriteRune(r)
					i++
					continue
				}
				quote = 0
			} else {
				token.WriteRune(r)
			}
			started = true
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			started = true
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		if r == '#' && !started {
			break
		}
		if strings.ContainsRune(";|&<>`", r) {
			return nil, fmt.Errorf("shell operators are not supported in pasted SSH commands")
		}
		token.WriteRune(r)
		started = true
	}
	if quote != 0 {
		return nil, fmt.Errorf("unclosed quote in SSH command")
	}
	flush()
	return args, nil
}
