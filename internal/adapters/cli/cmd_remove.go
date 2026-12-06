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
	"strings"

	"github.com/spf13/cobra"
)

func newRemoveCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var confirmMulti bool
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "remove <alias>",
		Short: "Remove a host block from SSH config",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				target, _, err := lookupServerForConfigMutation(rt.Service, alias)
				if err != nil {
					return err
				}
				if rt.Service.IsReadOnly() {
					return fmt.Errorf("read-only mode is enabled; cannot delete servers")
				}
				if target.Readonly {
					return readonlyServerError(target, "deleted")
				}
				if len(target.Aliases) > 1 && !confirmMulti {
					return fmt.Errorf(
						"host block %q defines multiple aliases (%s); pass --yes to remove the entire block",
						target.Alias,
						strings.Join(target.Aliases, ", "),
					)
				}

				res := RemoveResult{
					Action:     "removed",
					DryRun:     dryRun,
					Alias:      target.Alias,
					Aliases:    multiAliases(target.Aliases),
					SourceFile: target.SourceFile,
				}

				if dryRun {
					if opts.JSON {
						return writeJSON(rt.Out, res)
					}
					_, err := fmt.Fprintf(rt.Out, "Dry run: would remove host %s\n", target.Alias)
					return err
				}

				if err := rt.Service.DeleteServer(target); err != nil {
					return err
				}

				if opts.JSON {
					return writeJSON(rt.Out, res)
				}
				_, err = fmt.Fprintf(rt.Out, "Removed host %s\n", target.Alias)
				return err
			})
		},
	}

	cmd.Flags().BoolVar(&confirmMulti, "yes", false, "confirm removal of a Host block declaring multiple aliases")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "validate and preview removal without modifying any files")

	return cmd
}
