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
	"strings"

	"github.com/spf13/cobra"

	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

const maxImportCommandBytes = 64 * 1024

func newImportCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var fromStdin bool
	var aliasOverride string
	var tags []string
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "import [command]",
		Short: "Import an ssh command string safely into SSH config without executing it",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			readStdin := fromStdin
			rawArg := ""
			if len(args) == 1 {
				if args[0] == "-" {
					readStdin = true
				} else {
					if fromStdin {
						return fmt.Errorf("cannot combine --stdin with a command argument")
					}
					rawArg = args[0]
				}
			} else if !fromStdin {
				return fmt.Errorf("provide an SSH command argument or use --stdin")
			}

			var parsedTags []string
			if cmd.Flags().Changed("tag") {
				var err error
				parsedTags, err = parseTagValues(tags)
				if err != nil {
					return err
				}
				if len(parsedTags) == 0 {
					return fmt.Errorf("--tag requires at least one non-empty tag")
				}
			}
			if cmd.Flags().Changed("alias") && strings.TrimSpace(aliasOverride) == "" {
				return fmt.Errorf("--alias requires a non-empty alias")
			}

			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				rawCommand := rawArg
				if readStdin {
					data, err := io.ReadAll(io.LimitReader(rt.In, maxImportCommandBytes+1))
					if err != nil {
						return fmt.Errorf("failed to read stdin: %w", err)
					}
					if len(data) > maxImportCommandBytes {
						return fmt.Errorf("stdin SSH command exceeds maximum length")
					}
					rawCommand = strings.TrimSpace(string(data))
					if rawCommand == "" {
						return fmt.Errorf("empty SSH command on stdin")
					}
				}

				server, err := sshutil.ParseSSHCommand(rawCommand)
				if err != nil {
					return err
				}
				server.Tags = parsedTags

				existing, err := rt.Service.ListServers("")
				if err != nil {
					return err
				}

				if cmd.Flags().Changed("alias") {
					server.Alias = aliasOverride
					if conflict, _, found := findExactServer(existing, server.Alias); found {
						if conflict.SourceFile != "" {
							return fmt.Errorf("server with alias '%s' already exists in %s", server.Alias, conflict.SourceFile)
						}
						return fmt.Errorf("server with alias '%s' already exists", server.Alias)
					}
				} else {
					server.Alias = sshutil.UniqueAlias(server.Alias, existing)
				}

				if err := sshutil.ValidateServer(server); err != nil {
					return err
				}
				if err := validateAddPermissions(rt); err != nil {
					return err
				}

				if dryRun {
					if opts.JSON {
						return writeJSON(rt.Out, MutationResult{
							Action: "imported",
							DryRun: true,
							Server: toServerDetail(server, scopeDeclared),
						})
					}
					_, err := fmt.Fprintf(rt.Out, "Dry run: would import host %s (%s)\n", server.Alias, server.Host)
					return err
				}

				if err := rt.Service.AddServer(server); err != nil {
					return err
				}

				saved, err := reloadAddedServer(rt.Service, server)
				if err != nil {
					return err
				}

				if opts.JSON {
					return writeJSON(rt.Out, MutationResult{
						Action: "imported",
						Server: toServerDetail(saved, scopeEffective),
					})
				}
				_, err = fmt.Fprintf(rt.Out, "Imported host %s (%s)\n", saved.Alias, saved.Host)
				return err
			})
		},
	}

	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "read the SSH command from standard input")
	cmd.Flags().StringVar(&aliasOverride, "alias", "", "override the generated host alias (rejects duplicates)")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "attach tag(s) to the imported host (repeatable or comma-separated)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "validate and preview import without modifying any files")

	return cmd
}
