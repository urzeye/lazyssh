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
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

type editInputs struct {
	rename          string
	host            string
	user            string
	port            int
	proxyJump       string
	proxyCommand    string
	identities      []string
	localForwards   []string
	remoteForwards  []string
	dynamicForwards []string
	options         []string
	unsets          []string
	dryRun          bool
}

type validatedEditPatch struct {
	unsetKeys      []string
	parsedOpts     []parsedOption
	localForwards  []string
	remoteForwards []string
}

func newEditCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var in editInputs

	cmd := &cobra.Command{
		Use:   "edit <alias>",
		Short: "Patch explicitly declared SSH directives on an existing host block",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			patch, err := validateEditFlags(cmd, in, alias)
			if err != nil {
				return err
			}

			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				target, allServers, err := lookupServerForConfigMutation(rt.Service, alias)
				if err != nil {
					return err
				}
				if rt.Service.IsReadOnly() {
					return fmt.Errorf("read-only mode is enabled; cannot edit servers")
				}
				if target.Readonly {
					return readonlyServerError(target, "edited")
				}

				declared, err := rt.Service.GetHostConfig(target)
				if err != nil {
					return err
				}

				updated, err := applyEditPatch(cmd, in, patch, declared, target, allServers)
				if err != nil {
					return err
				}
				if err := sshutil.ValidateServer(updated); err != nil {
					return err
				}

				if in.dryRun {
					if opts.JSON {
						return writeJSON(rt.Out, MutationResult{
							Action: "updated",
							DryRun: true,
							Server: toServerDetail(updated, scopeDeclared),
						})
					}
					_, err := fmt.Fprintf(rt.Out, "Dry run: would update host %s\n", updated.Alias)
					return err
				}

				if err := rt.Service.UpdateServer(declared, updated); err != nil {
					return err
				}

				saved, err := reloadServer(rt.Service, updated.Alias, updated)
				if err != nil {
					return err
				}

				if opts.JSON {
					return writeJSON(rt.Out, MutationResult{
						Action: "updated",
						Server: toServerDetail(saved, scopeEffective),
					})
				}
				_, err = fmt.Fprintf(rt.Out, "Updated host %s\n", saved.Alias)
				return err
			})
		},
	}

	cmd.Flags().StringVar(&in.rename, "rename", "", "rename the host's primary alias")
	cmd.Flags().StringVar(&in.host, "host", "", "set HostName")
	cmd.Flags().StringVar(&in.user, "user", "", "set User")
	cmd.Flags().IntVar(&in.port, flagPort, 0, "set Port (1-65535; use --unset Port to clear)")
	cmd.Flags().StringArrayVar(&in.identities, "identity", nil, "replace IdentityFile list (repeatable)")
	cmd.Flags().StringVar(&in.proxyJump, "proxy-jump", "", "set ProxyJump")
	cmd.Flags().StringVar(&in.proxyCommand, "proxy-command", "", "set ProxyCommand")
	cmd.Flags().StringArrayVar(&in.localForwards, "local-forward", nil, "replace LocalForward list (repeatable)")
	cmd.Flags().StringArrayVar(&in.remoteForwards, "remote-forward", nil, "replace RemoteForward list (repeatable)")
	cmd.Flags().StringArrayVar(&in.dynamicForwards, "dynamic-forward", nil, "replace DynamicForward list (repeatable)")
	cmd.Flags().StringArrayVarP(&in.options, "option", "o", nil, "set single-value or append multi-value OpenSSH directive Key=Value (repeatable)")
	cmd.Flags().StringArrayVar(&in.unsets, "unset", nil, "remove an OpenSSH directive from the host block (repeatable)")
	cmd.Flags().BoolVar(&in.dryRun, "dry-run", false, "validate and preview changes without modifying any files")

	return cmd
}

func validateEditFlags(cmd *cobra.Command, in editInputs, alias string) (validatedEditPatch, error) {
	otherChangeFlags := []string{
		"host", "user", flagPort, "identity",
		"proxy-jump", "proxy-command",
		"local-forward", "remote-forward", "dynamic-forward",
		"option", "unset",
	}
	hasOtherChanges := false
	for _, f := range otherChangeFlags {
		if cmd.Flags().Changed(f) {
			hasOtherChanges = true
			break
		}
	}
	renameChanged := cmd.Flags().Changed("rename")
	if !hasOtherChanges && !renameChanged {
		return validatedEditPatch{}, fmt.Errorf("no changes specified")
	}
	if renameChanged {
		if strings.TrimSpace(in.rename) == "" {
			return validatedEditPatch{}, fmt.Errorf("--rename requires a non-empty alias")
		}
		if !hasOtherChanges && in.rename == alias {
			return validatedEditPatch{}, fmt.Errorf("no changes specified: --rename matches current alias %q", alias)
		}
	}
	if cmd.Flags().Changed(flagPort) {
		if err := sshutil.ValidatePortNumber(in.port); err != nil {
			return validatedEditPatch{}, fmt.Errorf("%w (use --unset Port to clear)", err)
		}
	}

	setNamedAll, err := collectEditNamedFlags(cmd, in)
	if err != nil {
		return validatedEditPatch{}, err
	}

	var normLocalForwards, normRemoteForwards []string
	if cmd.Flags().Changed("local-forward") {
		normLocalForwards, err = normalizeForwardFlags(in.localForwards, false)
		if err != nil {
			return validatedEditPatch{}, fmt.Errorf("LocalForward: %w", err)
		}
	}
	if cmd.Flags().Changed("remote-forward") {
		normRemoteForwards, err = normalizeForwardFlags(in.remoteForwards, true)
		if err != nil {
			return validatedEditPatch{}, fmt.Errorf("RemoteForward: %w", err)
		}
	}

	unsetKeys, unsetSet, err := parseUnsetFlags(in.unsets)
	if err != nil {
		return validatedEditPatch{}, err
	}

	parsedOpts, err := parseOptionFlags(in.options)
	if err != nil {
		return validatedEditPatch{}, err
	}

	if err := checkEditFlagConflicts(setNamedAll, unsetSet, parsedOpts); err != nil {
		return validatedEditPatch{}, err
	}

	return validatedEditPatch{
		unsetKeys:      unsetKeys,
		parsedOpts:     parsedOpts,
		localForwards:  normLocalForwards,
		remoteForwards: normRemoteForwards,
	}, nil
}

func collectEditNamedFlags(cmd *cobra.Command, in editInputs) (map[string]string, error) {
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
			return nil, fmt.Errorf("--%s cannot be empty; use --unset %s to clear it", nf.flag, nf.canonical)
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
				return nil, fmt.Errorf("--%s cannot be empty; use --unset %s to clear it", mf.flag, mf.canonical)
			}
		}
		setNamedAll[mf.canonical] = mf.flag
	}

	return setNamedAll, nil
}

func parseUnsetFlags(rawUnsets []string) ([]string, map[string]struct{}, error) {
	unsetKeys := make([]string, 0, len(rawUnsets))
	unsetSet := make(map[string]struct{}, len(rawUnsets))
	for _, rawKey := range rawUnsets {
		canonical, _, supported := sshutil.CanonicalOptionKey(rawKey)
		if !supported {
			return nil, nil, fmt.Errorf("unsupported SSH configuration option %q", rawKey)
		}
		if _, dup := unsetSet[canonical]; !dup {
			unsetSet[canonical] = struct{}{}
			unsetKeys = append(unsetKeys, canonical)
		}
	}
	return unsetKeys, unsetSet, nil
}

func checkEditFlagConflicts(
	setNamedAll map[string]string,
	unsetSet map[string]struct{},
	parsedOpts []parsedOption,
) error {
	for canonical, flagName := range setNamedAll {
		if _, conflict := unsetSet[canonical]; conflict {
			return fmt.Errorf("option %s cannot be both unset and set via --%s", canonical, flagName)
		}
	}
	for _, po := range parsedOpts {
		if _, conflict := unsetSet[po.canonical]; conflict {
			return fmt.Errorf("option %s cannot be both unset and set via --option", po.canonical)
		}
		if flagName, conflict := setNamedAll[po.canonical]; conflict {
			return fmt.Errorf("option %s cannot be set by both --%s and --option", po.canonical, flagName)
		}
	}
	return nil
}

func applyEditPatch(
	cmd *cobra.Command,
	in editInputs,
	patch validatedEditPatch,
	declared domain.Server,
	target domain.Server,
	allServers []domain.Server,
) (domain.Server, error) {
	updated := cloneServerForPatch(declared)
	if cmd.Flags().Changed("rename") {
		updated.Alias = in.rename
		if updated.Alias != target.Alias {
			if err := checkRenameConflict(allServers, target, updated.Alias); err != nil {
				return domain.Server{}, err
			}
			updated.Aliases = renamedAliases(target.Aliases, target.Alias, updated.Alias)
		}
	}

	for _, canonical := range patch.unsetKeys {
		if err := sshutil.UnsetSSHOption(&updated, canonical); err != nil {
			return domain.Server{}, err
		}
	}

	if cmd.Flags().Changed("host") {
		updated.Host = in.host
	}
	if cmd.Flags().Changed("user") {
		updated.User = in.user
	}
	if cmd.Flags().Changed(flagPort) {
		updated.Port = in.port
	}
	if cmd.Flags().Changed("proxy-jump") {
		updated.ProxyJump = in.proxyJump
	}
	if cmd.Flags().Changed("proxy-command") {
		updated.ProxyCommand = in.proxyCommand
	}
	if cmd.Flags().Changed("identity") {
		updated.IdentityFiles = slices.Clone(in.identities)
	}
	if cmd.Flags().Changed("local-forward") {
		updated.LocalForward = slices.Clone(patch.localForwards)
	}
	if cmd.Flags().Changed("remote-forward") {
		updated.RemoteForward = slices.Clone(patch.remoteForwards)
	}
	if cmd.Flags().Changed("dynamic-forward") {
		updated.DynamicForward = slices.Clone(in.dynamicForwards)
	}

	for _, po := range patch.parsedOpts {
		if err := sshutil.SetSSHOption(&updated, po.rawKey, po.value); err != nil {
			return domain.Server{}, err
		}
	}
	return updated, nil
}

func cloneServerForPatch(src domain.Server) domain.Server {
	cloned := src
	cloned.Aliases = slices.Clone(src.Aliases)
	cloned.IdentityFiles = slices.Clone(src.IdentityFiles)
	cloned.Tags = slices.Clone(src.Tags)
	cloned.LocalForward = slices.Clone(src.LocalForward)
	cloned.RemoteForward = slices.Clone(src.RemoteForward)
	cloned.DynamicForward = slices.Clone(src.DynamicForward)
	cloned.SendEnv = slices.Clone(src.SendEnv)
	cloned.SetEnv = slices.Clone(src.SetEnv)
	return cloned
}

func checkRenameConflict(servers []domain.Server, target domain.Server, newAlias string) error {
	excluded := make(map[string]struct{}, len(target.Aliases)+1)
	excluded[target.Alias] = struct{}{}
	for _, a := range target.Aliases {
		excluded[a] = struct{}{}
	}
	for _, s := range servers {
		isTarget := false
		if _, ok := excluded[s.Alias]; ok {
			isTarget = true
		} else {
			for _, a := range s.Aliases {
				if _, ok := excluded[a]; ok {
					isTarget = true
					break
				}
			}
		}
		if isTarget {
			continue
		}
		if s.Alias == newAlias || slices.Contains(s.Aliases, newAlias) {
			if s.SourceFile != "" {
				return fmt.Errorf("server with alias '%s' already exists in %s", newAlias, s.SourceFile)
			}
			return fmt.Errorf("server with alias '%s' already exists", newAlias)
		}
	}
	return nil
}

func renamedAliases(aliases []string, oldAlias, newAlias string) []string {
	if len(aliases) == 0 {
		return []string{newAlias}
	}
	out := make([]string, 0, len(aliases))
	seenNew := false
	for _, a := range aliases {
		switch a {
		case oldAlias:
			if !seenNew {
				out = append(out, newAlias)
				seenNew = true
			}
		case newAlias:
			if !seenNew {
				out = append(out, a)
				seenNew = true
			}
		default:
			out = append(out, a)
		}
	}
	if !seenNew {
		out = append([]string{newAlias}, out...)
	}
	return out
}
