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

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/urzeye/lazyssh/internal/adapters/cli"
	"github.com/urzeye/lazyssh/internal/adapters/data/ssh_config_file"
	"github.com/urzeye/lazyssh/internal/adapters/ui"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"github.com/urzeye/lazyssh/internal/core/services"
	"github.com/urzeye/lazyssh/internal/logger"
)

var (
	version   = "develop"
	gitCommit = "unknown"
)

func newRootCommand() *cobra.Command {
	return newRootCommandWithRunners(nil, nil)
}

func newRootCommandWithRunners(
	runTUI func(log *zap.SugaredLogger, svc ports.ServerService, options ui.Options) error,
	runConnect func(svc ports.ServerService, alias string) error,
) *cobra.Command {
	globalOpts := &cli.GlobalOptions{}
	var filter, connect string
	var exitAfterSession bool
	const (
		sshConfigHelp        = "path to ssh config file (default: ~/.ssh/config)"
		managedModeHelp      = "read from the root ssh config but write changes to a managed ssh config file"
		managedSSHConfigHelp = "path to the writable managed ssh config file " +
			"(default: ~/.ssh/config.local when managed mode is enabled)"
		sshConfigReadOnlyHelp = "read hosts from the ssh config without writing changes back " +
			"(can also be set with LAZYSSH_SSH_CONFIG_READONLY=1)"
		jsonHelp = "output structured single-line JSON (subcommands only)"
	)

	rootCmd := &cobra.Command{
		Use:     ui.AppName + " [filter]",
		Short:   "Lazy SSH server picker TUI",
		Version: formatVersion(version, gitCommit),
		Args:    cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if globalOpts.JSON {
				return fmt.Errorf("--json is only supported on subcommands")
			}
			if len(args) > 0 {
				if cmd.Flags().Changed("filter") {
					return fmt.Errorf("use either [filter] or --filter")
				}
				filter = args[0]
			}
			if connect != "" && filter != "" {
				return fmt.Errorf("--connect cannot be combined with a filter")
			}
			if cmd.Flags().Changed("connect") && connect == "" {
				return fmt.Errorf("--connect requires a nonempty alias")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			log, serverService, _, closeFn, err := buildService(*globalOpts, false)
			if err != nil {
				return err
			}
			defer closeFn()

			if connect != "" {
				if runConnect != nil {
					return runConnect(serverService, connect)
				}
				return connectAlias(serverService, connect)
			}
			options := ui.Options{InitialFilter: filter, ExitAfterSession: exitAfterSession}
			if runTUI != nil {
				return runTUI(log, serverService, options)
			}
			tui := ui.NewTUI(log, serverService, version, gitCommit, options)
			return tui.Run()
		},
	}

	rootCmd.CompletionOptions.HiddenDefaultCmd = true
	rootCmd.SilenceUsage = true
	rootCmd.SilenceErrors = true

	rootCmd.PersistentFlags().StringVar(&globalOpts.SSHConfig, "sshconfig", "", sshConfigHelp)
	rootCmd.PersistentFlags().BoolVar(&globalOpts.ManagedMode, "managed-mode", false, managedModeHelp)
	rootCmd.PersistentFlags().StringVar(&globalOpts.ManagedSSHConfig, "managed-sshconfig", "", managedSSHConfigHelp)
	rootCmd.PersistentFlags().BoolVar(
		&globalOpts.SSHConfigReadOnly,
		"ssh-config-readonly",
		envBool("LAZYSSH_SSH_CONFIG_READONLY"),
		sshConfigReadOnlyHelp,
	)
	rootCmd.PersistentFlags().BoolVar(&globalOpts.JSON, "json", false, jsonHelp)

	rootCmd.Flags().StringVarP(&filter, "filter", "f", "", "initial host filter")
	rootCmd.Flags().StringVarP(&connect, "connect", "c", "", "connect to an exact alias without opening the TUI")
	rootCmd.Flags().BoolVar(&exitAfterSession, "exit-after-session", false, "exit after the selected SSH session finishes")

	cli.RegisterSubcommands(rootCmd, globalOpts, newCLIRuntimeFactory())
	return rootCmd
}

func newCLIRuntimeFactory() cli.RuntimeFactory {
	return func(cmd *cobra.Command, opts cli.GlobalOptions) (*cli.Runtime, error) {
		_, serverService, validateAddTarget, closeFn, err := buildService(opts, true)
		if err != nil {
			return nil, err
		}
		return &cli.Runtime{
			Service:           serverService,
			ValidateAddTarget: validateAddTarget,
			ConfigFile:        serverService.GetConfigFile(),
			Out:               cmd.OutOrStdout(),
			Err:               cmd.ErrOrStderr(),
			In:                cmd.InOrStdin(),
			Close:             closeFn,
		}, nil
	}
}

func buildService(
	opts cli.GlobalOptions,
	allowNopLogger bool,
) (
	log *zap.SugaredLogger,
	service ports.ServerService,
	validateAddTarget func() error,
	closeFn func(),
	err error,
) {
	home, homeErr := os.UserHomeDir()

	configPath, err := resolveConfigPath(opts.SSHConfig, filepath.Join(".ssh", "config"), home, homeErr)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	managedConfigPath := ""
	useManagedMode := opts.ManagedMode || opts.ManagedSSHConfig != ""
	if useManagedMode {
		defaultManagedRel := filepath.Join(".ssh", "config.local")
		managedConfigPath, err = resolveConfigPath(opts.ManagedSSHConfig, defaultManagedRel, home, homeErr)
		if err != nil {
			return nil, nil, nil, nil, err
		}
	}

	log, err = logger.New("LAZYSSH")
	if err != nil {
		if !allowNopLogger {
			return nil, nil, nil, nil, err
		}
		log = zap.NewNop().Sugar()
	}
	closeFn = func() { _ = log.Sync() }

	metaDataFile := ""
	if homeErr == nil && home != "" {
		metaDataFile = filepath.Join(home, ".lazyssh", "metadata.json")
	}

	var serverRepo ports.ServerRepository
	if opts.SSHConfigReadOnly {
		serverRepo = ssh_config_file.NewReadOnlyRepository(log, configPath, metaDataFile)
	} else {
		serverRepo = ssh_config_file.NewRepositoryWithWritePath(log, configPath, managedConfigPath, metaDataFile)
	}

	if validator, ok := serverRepo.(interface{ ValidateAddTarget() error }); ok {
		validateAddTarget = validator.ValidateAddTarget
	}

	return log, services.NewServerService(log, serverRepo), validateAddTarget, closeFn, nil
}

func resolveConfigPath(rawPath, defaultRel, home string, homeErr error) (string, error) {
	if rawPath == "" {
		if homeErr != nil {
			return "", homeErr
		}
		return absoluteConfigPath(filepath.Join(home, defaultRel), home)
	}
	if rawPath == "~" || strings.HasPrefix(rawPath, "~/") || strings.HasPrefix(rawPath, `~\`) {
		if homeErr != nil {
			return "", homeErr
		}
	}
	return absoluteConfigPath(rawPath, home)
}

func main() {
	os.Exit(run())
}

func run() int {
	if err := newRootCommand().Execute(); err != nil {
		return handleCommandError(err, os.Stderr)
	}
	return 0
}

func handleCommandError(err error, stderr io.Writer) int {
	var exitCodeErr *cli.ExitCodeError
	if errors.As(err, &exitCodeErr) {
		if exitCodeErr.Code > 0 {
			return exitCodeErr.Code
		}
		return 1
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if code := exitErr.ExitCode(); code > 0 {
			return code
		}
		return 1
	}
	_, _ = fmt.Fprintln(stderr, err)
	return 1
}

func formatVersion(ver, commit string) string {
	commit = strings.TrimSpace(commit)
	if commit == "" || commit == "unknown" || commit == "(devel)" {
		return ver
	}
	if len(commit) > 7 {
		commit = commit[:7]
	}
	return fmt.Sprintf("%s (%s)", ver, commit)
}

func absoluteConfigPath(configPath, home string) (string, error) {
	if configPath == "~" {
		configPath = home
	}
	if strings.HasPrefix(configPath, "~/") || strings.HasPrefix(configPath, "~\\") {
		configPath = filepath.Join(home, configPath[2:])
	}
	return filepath.Abs(configPath)
}

func connectAlias(service ports.ServerService, alias string) error {
	servers, err := service.ListServers("")
	if err != nil {
		return err
	}
	for _, server := range servers {
		if server.Alias == alias || slices.Contains(server.Aliases, alias) {
			return service.SSH(alias)
		}
	}
	return fmt.Errorf("no configured host has alias %q", alias)
}

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
