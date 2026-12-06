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

	"github.com/spf13/cobra"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

func newListCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var tags []string
	var writableOnly bool
	var pinnedOnly bool

	cmd := &cobra.Command{
		Use:   "list [query]",
		Short: "List configured SSH hosts",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var requiredTags []string
			if cmd.Flags().Changed("tag") {
				var err error
				requiredTags, err = parseTagValues(tags)
				if err != nil {
					return err
				}
				if len(requiredTags) == 0 {
					return fmt.Errorf("--tag requires a non-empty tag")
				}
			}

			query := ""
			if len(args) == 1 {
				query = args[0]
			}

			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				servers, err := rt.Service.ListServers(query)
				if err != nil {
					return err
				}

				filtered := make([]domain.Server, 0, len(servers))
				for _, s := range servers {
					if writableOnly && s.Readonly {
						continue
					}
					if pinnedOnly && s.PinnedAt.IsZero() {
						continue
					}
					if !serverHasAllTags(s, requiredTags) {
						continue
					}
					filtered = append(filtered, s)
				}

				if opts.JSON {
					summaries := make([]ServerSummary, 0, len(filtered))
					for _, s := range filtered {
						summaries = append(summaries, toServerSummary(s))
					}
					return writeJSON(rt.Out, summaries)
				}

				if len(filtered) == 0 {
					_, _ = fmt.Fprintln(rt.Err, "No matching hosts.")
					return nil
				}
				return writeServerTable(rt.Out, filtered)
			})
		},
	}

	cmd.Flags().StringArrayVar(&tags, "tag", nil, "filter hosts by tag (repeatable or comma-separated, case-insensitive AND)")
	cmd.Flags().BoolVar(&writableOnly, "writable-only", false, "only include writable hosts")
	cmd.Flags().BoolVar(&pinnedOnly, "pinned", false, "only include pinned hosts")

	return cmd
}
