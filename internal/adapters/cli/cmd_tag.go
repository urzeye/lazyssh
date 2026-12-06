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

type tagPlan struct {
	mutate     bool
	clear      bool
	set        bool
	addTags    []string
	removeTags []string
	setTags    []string
}

func newTagCommand(opts *GlobalOptions, factory RuntimeFactory) *cobra.Command {
	var addRaw, removeRaw, setRaw []string
	var clearTags bool

	cmd := &cobra.Command{
		Use:   "tag <alias>",
		Short: "Inspect or update metadata tags for an exact host alias",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			plan, err := buildTagPlan(cmd, addRaw, removeRaw, setRaw, clearTags)
			if err != nil {
				return err
			}

			return withRuntime(cmd, *opts, factory, func(rt *Runtime) error {
				target, err := lookupServerForReadOrMeta(rt.Service, alias)
				if err != nil {
					return err
				}

				if !plan.mutate {
					return writeTagInspect(rt, opts.JSON, target.Alias, target.Tags)
				}

				var nextTags []string
				switch {
				case plan.clear:
					nextTags = []string{}
				case plan.set:
					nextTags = plan.setTags
				default:
					nextTags = applyTagDelta(target.Tags, plan.addTags, plan.removeTags)
				}

				if err := rt.Service.UpdateTags(target, nextTags); err != nil {
					return err
				}
				return writeTagUpdated(rt, opts.JSON, target.Alias, nextTags)
			})
		},
	}

	cmd.Flags().StringArrayVar(&addRaw, "add", nil, "add tag(s) (repeatable or comma-separated)")
	cmd.Flags().StringArrayVar(&removeRaw, "remove", nil, "remove tag(s) (repeatable or comma-separated)")
	cmd.Flags().StringArrayVar(&setRaw, "set", nil, "replace all tags (repeatable or comma-separated)")
	cmd.Flags().BoolVar(&clearTags, "clear", false, "remove all tags")

	return cmd
}

func buildTagPlan(cmd *cobra.Command, addRaw, removeRaw, setRaw []string, clearTags bool) (tagPlan, error) {
	addChanged := cmd.Flags().Changed("add")
	removeChanged := cmd.Flags().Changed("remove")
	setChanged := cmd.Flags().Changed("set")
	hasAddRemove := addChanged || removeChanged

	if setChanged && (hasAddRemove || clearTags) {
		return tagPlan{}, fmt.Errorf("--set cannot be combined with --add, --remove, or --clear")
	}
	if clearTags && (hasAddRemove || setChanged) {
		return tagPlan{}, fmt.Errorf("--clear cannot be combined with --add, --remove, or --set")
	}

	plan := tagPlan{
		mutate: hasAddRemove || setChanged || clearTags,
		clear:  clearTags,
		set:    setChanged,
	}

	if addChanged {
		var err error
		plan.addTags, err = parseTagValues(addRaw)
		if err != nil {
			return tagPlan{}, err
		}
		if len(plan.addTags) == 0 {
			return tagPlan{}, fmt.Errorf("--add requires at least one non-empty tag")
		}
	}
	if removeChanged {
		var err error
		plan.removeTags, err = parseTagValues(removeRaw)
		if err != nil {
			return tagPlan{}, err
		}
		if len(plan.removeTags) == 0 {
			return tagPlan{}, fmt.Errorf("--remove requires at least one non-empty tag")
		}
	}
	if setChanged {
		var err error
		plan.setTags, err = parseTagValues(setRaw)
		if err != nil {
			return tagPlan{}, err
		}
		if len(plan.setTags) == 0 {
			return tagPlan{}, fmt.Errorf("--set requires at least one non-empty tag (use --clear to remove all tags)")
		}
	}

	if addChanged && removeChanged {
		removeSet := make(map[string]struct{}, len(plan.removeTags))
		for _, t := range plan.removeTags {
			removeSet[strings.ToLower(t)] = struct{}{}
		}
		for _, t := range plan.addTags {
			if _, conflict := removeSet[strings.ToLower(t)]; conflict {
				return tagPlan{}, fmt.Errorf("tag %q cannot be both added and removed", t)
			}
		}
	}

	return plan, nil
}

func writeTagInspect(rt *Runtime, asJSON bool, alias string, tags []string) error {
	if asJSON {
		return writeJSON(rt.Out, TagResult{
			Alias: alias,
			Tags:  nonNilSlice(tags),
		})
	}
	if len(tags) == 0 {
		_, _ = fmt.Fprintf(rt.Err, "No tags for %s.\n", alias)
		return nil
	}
	for _, t := range tags {
		if _, err := fmt.Fprintln(rt.Out, t); err != nil {
			return err
		}
	}
	return nil
}

func writeTagUpdated(rt *Runtime, asJSON bool, alias string, tags []string) error {
	if asJSON {
		return writeJSON(rt.Out, TagResult{
			Alias: alias,
			Tags:  nonNilSlice(tags),
		})
	}
	if len(tags) == 0 {
		_, err := fmt.Fprintf(rt.Out, "Cleared tags for %s\n", alias)
		return err
	}
	_, err := fmt.Fprintf(rt.Out, "Updated tags for %s: %s\n", alias, strings.Join(tags, ", "))
	return err
}

func applyTagDelta(current, addTags, removeTags []string) []string {
	removeSet := make(map[string]struct{}, len(removeTags))
	for _, t := range removeTags {
		removeSet[strings.ToLower(t)] = struct{}{}
	}

	out := make([]string, 0, len(current)+len(addTags))
	seen := make(map[string]struct{}, len(current)+len(addTags))

	for _, existing := range current {
		trimmed := strings.TrimSpace(existing)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if _, removed := removeSet[lower]; removed {
			continue
		}
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, trimmed)
	}

	for _, added := range addTags {
		lower := strings.ToLower(added)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, added)
	}

	return out
}
