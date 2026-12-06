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
	"github.com/spf13/cobra"
)

func newShowCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var declaredOnly bool

	cmd := &cobra.Command{
		Use:   "show <alias>",
		Short: "Show effective or host-declared SSH configuration for an exact alias",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				server, err := lookupServerForReadOrMeta(rt.Service, alias)
				if err != nil {
					return err
				}

				scope := scopeEffective
				if declaredOnly {
					server, err = rt.Service.GetHostConfig(server)
					if err != nil {
						return err
					}
					scope = scopeDeclared
				}

				if opts.JSON {
					return writeJSON(rt.Out, toServerDetail(server, scope))
				}
				return writeServerDetailText(rt.Out, server, scope)
			})
		},
	}

	cmd.Flags().BoolVar(&declaredOnly, "declared", false, "show only directives declared directly in the host block")

	return cmd
}
