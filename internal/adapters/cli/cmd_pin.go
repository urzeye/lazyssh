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

func newPinCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var unpin bool

	cmd := &cobra.Command{
		Use:   "pin <alias>",
		Short: "Pin or unpin an exact host alias in metadata",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				target, err := lookupServerForReadOrMeta(rt.Service, alias)
				if err != nil {
					return err
				}

				pinned := !unpin
				if err := rt.Service.SetPinned(target.Alias, pinned); err != nil {
					return err
				}

				pinnedAt := ""
				if pinned {
					reloaded, err := reloadServer(rt.Service, target.Alias, target)
					if err != nil {
						return err
					}
					pinnedAt = formatRFC3339(reloaded.PinnedAt)
				}

				if opts.JSON {
					return writeJSON(rt.Out, PinResult{
						Alias:    target.Alias,
						Pinned:   pinned,
						PinnedAt: pinnedAt,
					})
				}

				if pinned {
					_, err = fmt.Fprintf(rt.Out, "Pinned %s\n", target.Alias)
					return err
				}
				_, err = fmt.Fprintf(rt.Out, "Unpinned %s\n", target.Alias)
				return err
			})
		},
	}

	cmd.Flags().BoolVar(&unpin, "unpin", false, "clear pin state for the host")

	return cmd
}
