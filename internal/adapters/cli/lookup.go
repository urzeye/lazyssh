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

	"github.com/urzeye/lazyssh/internal/core/domain"
	"github.com/urzeye/lazyssh/internal/core/ports"
	"github.com/urzeye/lazyssh/internal/core/sshutil"
)

const (
	flagPort = "port"
)

type parsedOption struct {
	rawKey    string
	canonical string
	isMulti   bool
	value     string
}

func findExactServer(servers []domain.Server, alias string) (server domain.Server, isPrimary bool, found bool) {
	for _, s := range servers {
		if s.Alias == alias {
			return s, true, true
		}
	}
	for _, s := range servers {
		if slices.Contains(s.Aliases, alias) {
			return s, false, true
		}
	}
	return domain.Server{}, false, false
}

func lookupServerWithMatch(service ports.ServerService, alias string) (server domain.Server, isPrimary bool, err error) {
	servers, err := service.ListServers("")
	if err != nil {
		return domain.Server{}, false, err
	}
	server, isPrimary, found := findExactServer(servers, alias)
	if !found {
		return domain.Server{}, false, fmt.Errorf("no configured host has alias %q", alias)
	}
	return server, isPrimary, nil
}

func lookupServerForReadOrMeta(service ports.ServerService, alias string) (domain.Server, error) {
	server, _, err := lookupServerWithMatch(service, alias)
	return server, err
}

func lookupServerForConfigMutation(service ports.ServerService, alias string) (domain.Server, []domain.Server, error) {
	servers, err := service.ListServers("")
	if err != nil {
		return domain.Server{}, nil, err
	}
	server, isPrimary, found := findExactServer(servers, alias)
	if !found {
		return domain.Server{}, nil, fmt.Errorf("no configured host has alias %q", alias)
	}
	if !isPrimary {
		return domain.Server{}, nil, fmt.Errorf(
			"alias %q is a secondary alias of %q; use the primary alias %q instead",
			alias, server.Alias, server.Alias,
		)
	}
	return server, servers, nil
}

func readonlyServerError(server domain.Server, action string) error {
	if server.ReadonlyReason != "" {
		return fmt.Errorf("server '%s' cannot be %s here: %s", server.Alias, action, server.ReadonlyReason)
	}
	return fmt.Errorf("server '%s' is defined in %s and cannot be %s here", server.Alias, server.SourceFile, action)
}

func parseOptionFlags(rawOpts []string) ([]parsedOption, error) {
	parsed := make([]parsedOption, 0, len(rawOpts))
	seenSingle := make(map[string]struct{}, len(rawOpts))
	for _, raw := range rawOpts {
		key, val, ok := strings.Cut(raw, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --option %q: expected Key=Value", raw)
		}
		canonical, isMulti, supported := sshutil.CanonicalOptionKey(key)
		if !supported {
			return nil, fmt.Errorf("unsupported SSH configuration option %q", key)
		}
		if strings.TrimSpace(val) == "" {
			return nil, fmt.Errorf("SSH option %s has an empty value", key)
		}
		if !isMulti {
			if _, dup := seenSingle[canonical]; dup {
				return nil, fmt.Errorf("duplicate single-value option %s", canonical)
			}
			seenSingle[canonical] = struct{}{}
		}
		parsed = append(parsed, parsedOption{
			rawKey:    key,
			canonical: canonical,
			isMulti:   isMulti,
			value:     val,
		})
	}
	return parsed, nil
}

func parseTagValues(inputs []string) ([]string, error) {
	tags := make([]string, 0, len(inputs))
	seen := make(map[string]struct{}, len(inputs))
	for _, raw := range inputs {
		for _, part := range strings.Split(raw, ",") {
			trimmedSpaces := strings.Trim(part, " ")
			if strings.ContainsAny(trimmedSpaces, "\r\n\t\x00") {
				return nil, fmt.Errorf("tag %q contains invalid control characters", trimmedSpaces)
			}
			tag := strings.TrimSpace(trimmedSpaces)
			if tag == "" {
				continue
			}
			lower := strings.ToLower(tag)
			if _, dup := seen[lower]; dup {
				continue
			}
			seen[lower] = struct{}{}
			tags = append(tags, tag)
		}
	}
	return tags, nil
}

func normalizeForwardFlags(values []string, isRemote bool) ([]string, error) {
	out := make([]string, 0, len(values))
	for _, v := range values {
		normalized, err := sshutil.NormalizeForwardValue(v, isRemote)
		if err != nil {
			return nil, err
		}
		out = append(out, normalized)
	}
	return out, nil
}

func serverHasAllTags(server domain.Server, required []string) bool {
	if len(required) == 0 {
		return true
	}
	have := make(map[string]struct{}, len(server.Tags))
	for _, t := range server.Tags {
		have[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, req := range required {
		if _, ok := have[strings.ToLower(req)]; !ok {
			return false
		}
	}
	return true
}

func validateAddPermissions(rt *Runtime) error {
	if rt.Service.IsReadOnly() {
		return fmt.Errorf("read-only mode is enabled; cannot add servers")
	}
	if rt.ValidateAddTarget != nil {
		return rt.ValidateAddTarget()
	}
	return nil
}

func reloadAddedServer(service ports.ServerService, fallback domain.Server) (domain.Server, error) {
	servers, err := service.ListServers("")
	if err != nil {
		return domain.Server{}, err
	}
	saved, _, found := findExactServer(servers, fallback.Alias)
	if !found {
		return fallback, nil
	}
	if len(fallback.Tags) > 0 && !slices.Equal(saved.Tags, fallback.Tags) {
		if err := service.UpdateTags(saved, fallback.Tags); err != nil {
			return domain.Server{}, err
		}
		servers, err = service.ListServers("")
		if err != nil {
			return domain.Server{}, err
		}
		if updated, _, ok := findExactServer(servers, fallback.Alias); ok {
			return updated, nil
		}
		saved.Tags = slices.Clone(fallback.Tags)
	}
	return saved, nil
}

func reloadServer(service ports.ServerService, alias string, fallback domain.Server) (domain.Server, error) {
	servers, err := service.ListServers("")
	if err != nil {
		return domain.Server{}, err
	}
	if saved, _, found := findExactServer(servers, alias); found {
		return saved, nil
	}
	return fallback, nil
}
