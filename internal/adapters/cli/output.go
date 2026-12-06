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
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

func writeJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(value)
}

func writeServerTable(w io.Writer, servers []domain.Server) error {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ALIAS\tHOST\tUSER\tPORT\tSOURCE\tWRITABLE\tTAGS"); err != nil {
		return err
	}
	for _, s := range servers {
		port := ""
		if s.Port > 0 {
			port = strconv.Itoa(s.Port)
		}
		writable := "yes"
		if s.Readonly {
			writable = "no"
		}
		if _, err := fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			s.Alias,
			s.Host,
			s.User,
			port,
			s.SourceFile,
			writable,
			strings.Join(s.Tags, ","),
		); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func writeServerDetailText(w io.Writer, s domain.Server, scope string) error {
	editable := "yes"
	if s.Readonly {
		editable = "no"
		if s.ReadonlyReason != "" {
			editable = fmt.Sprintf("no (%s)", s.ReadonlyReason)
		}
	}

	portStr := ""
	if s.Port > 0 {
		portStr = strconv.Itoa(s.Port)
	}
	aliasesStr := ""
	if len(s.Aliases) > 1 {
		aliasesStr = strings.Join(s.Aliases, ", ")
	}
	pinnedStr := ""
	if !s.PinnedAt.IsZero() {
		pinnedStr = "true"
	}
	sshCountStr := ""
	if s.SSHCount > 0 {
		sshCountStr = strconv.Itoa(s.SSHCount)
	}
	sshCmdStr := ""
	if scope == scopeEffective {
		sshCmdStr = sshutil.BuildSSHCommand(s)
	}

	rows := []struct{ key, value string }{
		{"Alias", s.Alias},
		{"Aliases", aliasesStr},
		{"Scope", scope},
		{"Host", s.Host},
		{"User", s.User},
		{"Port", portStr},
		{"IdentityFiles", strings.Join(s.IdentityFiles, ", ")},
		{"ProxyJump", s.ProxyJump},
		{"ProxyCommand", s.ProxyCommand},
		{"LocalForward", strings.Join(s.LocalForward, ", ")},
		{"RemoteForward", strings.Join(s.RemoteForward, ", ")},
		{"DynamicForward", strings.Join(s.DynamicForward, ", ")},
		{"Source", s.SourceFile},
		{"Editable", editable},
		{"Tags", strings.Join(s.Tags, ", ")},
		{"Pinned", pinnedStr},
		{"PinnedAt", formatRFC3339(s.PinnedAt)},
		{"LastSeen", formatRFC3339(s.LastSeen)},
		{"SSHCount", sshCountStr},
		{"SSHCommand", sshCmdStr},
	}
	for _, row := range rows {
		if row.value == "" {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s: %s\n", row.key, row.value); err != nil {
			return err
		}
	}

	extras := sshutil.ExtraOptionEntries(s)
	if len(extras) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w, "Options:"); err != nil {
		return err
	}
	for _, entry := range extras {
		valStr := formatExtraOptionValue(entry)
		if _, err := fmt.Fprintf(w, "  %s: %s\n", entry.Key, valStr); err != nil {
			return err
		}
	}
	return nil
}

func formatExtraOptionValue(entry sshutil.ExtraOptionEntry) string {
	switch v := entry.Value.(type) {
	case string:
		return v
	case []string:
		if entry.Key == "SetEnv" {
			return sshutil.FormatSetEnvList(v)
		}
		return strings.Join(v, ", ")
	default:
		return fmt.Sprint(v)
	}
}

func writeSessionsTable(w io.Writer, sessions []domain.ActiveSession) error {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "PID\tALIAS\tDESTINATION\tFORWARDS\tCOMMAND"); err != nil {
		return err
	}
	for _, s := range sessions {
		forwards := "-"
		if len(s.Forwards) > 0 {
			forwards = strings.Join(s.Forwards, ",")
		}
		if _, err := fmt.Fprintf(
			tw,
			"%d\t%s\t%s\t%s\t%s\n",
			s.PID,
			s.Alias,
			s.Destination,
			forwards,
			s.Command,
		); err != nil {
			return err
		}
	}
	return tw.Flush()
}
