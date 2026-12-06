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

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

type addInputs struct {
	host            string
	user            string
	port            int
	proxyJump       string
	proxyCommand    string
	identities      []string
	localForwards   []string
	remoteForwards  []string
	dynamicForwards []string
	tags            []string
	options         []string
	dryRun          bool
}

func newAddCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var in addInputs

	cmd := &cobra.Command{
		Use:   "add <alias>",
		Short: "Add a new SSH host entry",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := buildServerFromAddFlags(cmd, args[0], in)
			if err != nil {
				return err
			}

			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				if err := validateAddPermissions(rt); err != nil {
					return err
				}

				existing, err := rt.Service.ListServers("")
				if err != nil {
					return err
				}
				if conflict, _, found := findExactServer(existing, server.Alias); found {
					if conflict.SourceFile != "" {
						return fmt.Errorf("server with alias '%s' already exists in %s", server.Alias, conflict.SourceFile)
					}
					return fmt.Errorf("server with alias '%s' already exists", server.Alias)
				}

				if in.dryRun {
					if opts.JSON {
						return writeJSON(rt.Out, MutationResult{
							Action: "added",
							DryRun: true,
							Server: toServerDetail(server, scopeDeclared),
						})
					}
					_, err := fmt.Fprintf(rt.Out, "Dry run: would add host %s\n", server.Alias)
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
						Action: "added",
						Server: toServerDetail(saved, scopeEffective),
					})
				}
				_, err = fmt.Fprintf(rt.Out, "Added host %s\n", saved.Alias)
				return err
			})
		},
	}

	cmd.Flags().StringVar(&in.host, "host", "", "target HostName or IP address")
	cmd.Flags().StringVar(&in.user, "user", "", "SSH login username")
	cmd.Flags().IntVar(&in.port, flagPort, 0, "SSH port number (1-65535)")
	cmd.Flags().StringArrayVar(&in.identities, "identity", nil, "IdentityFile path (repeatable)")
	cmd.Flags().StringVar(&in.proxyJump, "proxy-jump", "", "ProxyJump destination")
	cmd.Flags().StringVar(&in.proxyCommand, "proxy-command", "", "ProxyCommand string")
	cmd.Flags().StringArrayVar(&in.localForwards, "local-forward", nil, "LocalForward specification (repeatable)")
	cmd.Flags().StringArrayVar(&in.remoteForwards, "remote-forward", nil, "RemoteForward specification (repeatable)")
	cmd.Flags().StringArrayVar(&in.dynamicForwards, "dynamic-forward", nil, "DynamicForward specification (repeatable)")
	cmd.Flags().StringArrayVar(&in.tags, "tag", nil, "attach tag(s) to the new host (repeatable or comma-separated)")
	cmd.Flags().StringArrayVarP(&in.options, "option", "o", nil, "additional OpenSSH directive in Key=Value format (repeatable)")
	cmd.Flags().BoolVar(&in.dryRun, "dry-run", false, "validate and preview changes without modifying any files")

	return cmd
}

func buildServerFromAddFlags(cmd *cobra.Command, alias string, in addInputs) (domain.Server, error) {
	if cmd.Flags().Changed(flagPort) {
		if err := sshutil.ValidatePortNumber(in.port); err != nil {
			return domain.Server{}, err
		}
	}

	setNamedAll, err := validateAddNamedFlags(cmd, in)
	if err != nil {
		return domain.Server{}, err
	}

	var parsedTags []string
	if cmd.Flags().Changed("tag") {
		parsedTags, err = parseTagValues(in.tags)
		if err != nil {
			return domain.Server{}, err
		}
		if len(parsedTags) == 0 {
			return domain.Server{}, fmt.Errorf("--tag requires at least one non-empty tag")
		}
	}

	normLocalForwards, err := normalizeForwardFlags(in.localForwards, false)
	if err != nil {
		return domain.Server{}, fmt.Errorf("LocalForward: %w", err)
	}
	normRemoteForwards, err := normalizeForwardFlags(in.remoteForwards, true)
	if err != nil {
		return domain.Server{}, fmt.Errorf("RemoteForward: %w", err)
	}

	parsedOpts, err := parseOptionFlags(in.options)
	if err != nil {
		return domain.Server{}, err
	}
	for _, po := range parsedOpts {
		if flagName, conflict := setNamedAll[po.canonical]; conflict {
			return domain.Server{}, fmt.Errorf("option %s cannot be set by both --%s and --option", po.canonical, flagName)
		}
	}

	server := domain.Server{
		Alias:          alias,
		Host:           in.host,
		User:           in.user,
		Port:           in.port,
		IdentityFiles:  in.identities,
		ProxyJump:      in.proxyJump,
		ProxyCommand:   in.proxyCommand,
		LocalForward:   normLocalForwards,
		RemoteForward:  normRemoteForwards,
		DynamicForward: in.dynamicForwards,
		Tags:           parsedTags,
	}
	for _, po := range parsedOpts {
		if err := sshutil.SetSSHOption(&server, po.rawKey, po.value); err != nil {
			return domain.Server{}, err
		}
	}
	if err := sshutil.ValidateServer(server); err != nil {
		return domain.Server{}, err
	}
	return server, nil
}

func validateAddNamedFlags(cmd *cobra.Command, in addInputs) (map[string]string, error) {
	setNamedAll := make(map[string]string)
	for _, nf := range []struct {
		flag      string
		canonical string
		value     string
	}{
		{"host", "HostName", in.host},
		{"user", "User", in.user},
		{"proxy-jump", "ProxyJump", in.proxyJump},
		{"proxy-command", "ProxyCommand", in.proxyCommand},
	} {
		if !cmd.Flags().Changed(nf.flag) {
			continue
		}
		if strings.TrimSpace(nf.value) == "" {
			return nil, fmt.Errorf("--%s cannot be empty", nf.flag)
		}
		setNamedAll[nf.canonical] = nf.flag
	}
	if cmd.Flags().Changed(flagPort) {
		setNamedAll["Port"] = flagPort
	}

	for _, mf := range []struct {
		flag      string
		canonical string
		values    []string
	}{
		{"identity", "IdentityFile", in.identities},
		{"local-forward", "LocalForward", in.localForwards},
		{"remote-forward", "RemoteForward", in.remoteForwards},
		{"dynamic-forward", "DynamicForward", in.dynamicForwards},
	} {
		if !cmd.Flags().Changed(mf.flag) {
			continue
		}
		for _, v := range mf.values {
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("--%s cannot be empty", mf.flag)
			}
		}
		setNamedAll[mf.canonical] = mf.flag
	}
	return setNamedAll, nil
}
