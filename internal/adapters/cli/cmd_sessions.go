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

func newSessionsCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var aliasFilter string

	cmd := &cobra.Command{
		Use:   "sessions",
		Short: "List active local SSH client sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				sessions, err := rt.Service.ListActiveSessions()
				if err != nil {
					return err
				}

				filtered := make([]domain.ActiveSession, 0, len(sessions))
				for _, session := range sessions {
					if aliasFilter != "" && session.Alias != aliasFilter {
						continue
					}
					filtered = append(filtered, session)
				}

				if opts.JSON {
					out := make([]ActiveSessionDTO, 0, len(filtered))
					for _, session := range filtered {
						out = append(out, toActiveSessionDTO(session))
					}
					return writeJSON(rt.Out, out)
				}

				if len(filtered) == 0 {
					_, _ = fmt.Fprintln(rt.Err, "No active SSH sessions.")
					return nil
				}
				return writeSessionsTable(rt.Out, filtered)
			})
		},
	}

	cmd.Flags().StringVar(&aliasFilter, "alias", "", "filter active sessions by exact alias")

	return cmd
}
