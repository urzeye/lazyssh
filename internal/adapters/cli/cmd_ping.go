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
)

func newPingCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ping <alias>",
		Short: "Check TCP reachability of an exact SSH host alias",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				server, isPrimary, err := lookupServerWithMatch(rt.Service, alias)
				if err != nil {
					return err
				}

				probe := server
				probe.Alias = alias
				up, dur, pingErr := rt.Service.Ping(probe)
				reachable := up && pingErr == nil
				result := PingResult{
					Alias:     alias,
					Reachable: reachable,
					LatencyMS: dur.Milliseconds(),
				}
				if isPrimary {
					result.Host = server.Host
					result.Port = server.Port
				}
				if !reachable && pingErr != nil {
					result.Error = pingErr.Error()
				}

				if opts.JSON {
					if err := writeJSON(rt.Out, result); err != nil {
						return err
					}
					if !reachable {
						return &ExitCodeError{Code: 1}
					}
					return nil
				}

				if reachable {
					_, err = fmt.Fprintf(rt.Out, "%s: UP (%dms)\n", result.Alias, result.LatencyMS)
					return err
				}
				if result.Error != "" {
					_, _ = fmt.Fprintf(rt.Err, "%s: DOWN (%s)\n", result.Alias, result.Error)
				} else {
					_, _ = fmt.Fprintf(rt.Err, "%s: DOWN\n", result.Alias)
				}
				return &ExitCodeError{Code: 1}
			})
		},
	}

	return cmd
}
