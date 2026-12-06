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
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/urzeye/lazyssh/internal/core/ports"
)

// GlobalOptions holds persistent CLI flags shared across all headless subcommands.
type GlobalOptions struct {
	SSHConfig         string
	ManagedMode       bool
	ManagedSSHConfig  string
	SSHConfigReadOnly bool
	JSON              bool
}

// Runtime bundles the injected service and I/O streams for a headless subcommand.
type Runtime struct {
	Service           ports.ServerService
	ValidateAddTarget func() error
	ConfigFile        string
	Out               io.Writer
	Err               io.Writer
	In                io.Reader
	Close             func()
}

// RuntimeFactory creates a Runtime lazily when a headless subcommand executes.
type RuntimeFactory func(cmd *cobra.Command, opts GlobalOptions) (*Runtime, error)

// ExitCodeError signals a non-zero exit code without asking the top-level error
// handler to print an additional error message to stderr.
type ExitCodeError struct {
	Code int
}

func (e *ExitCodeError) Error() string {
	return fmt.Sprintf("exit status %d", e.Code)
}

// RegisterSubcommands attaches all headless CLI subcommands to rootCmd.
// Subcommands intentionally have no short aliases to avoid colliding with TUI
// initial filter terms.
func RegisterSubcommands(rootCmd *cobra.Command, opts *GlobalOptions, factory RuntimeFactory) {
	rootCmd.AddCommand(
		newListCommand(opts, factory),
		newShowCommand(opts, factory),
		newPingCommand(opts, factory),
		newSessionsCommand(opts, factory),
		newImportCommand(opts, factory),
		newAddCommand(opts, factory),
		newEditCommand(opts, factory),
		newRemoveCommand(opts, factory),
		newTagCommand(opts, factory),
		newPinCommand(opts, factory),
	)
}

func withRuntime(cmd *cobra.Command, opts GlobalOptions, factory RuntimeFactory, fn func(*Runtime) error) error {
	rt, err := factory(cmd, opts)
	if err != nil {
		return err
	}
	if rt.Close != nil {
		defer rt.Close()
	}
	if rt.Out == nil {
		rt.Out = cmd.OutOrStdout()
	}
	if rt.Err == nil {
		rt.Err = cmd.ErrOrStderr()
	}
	if rt.In == nil {
		rt.In = cmd.InOrStdin()
	}
	return fn(rt)
}
