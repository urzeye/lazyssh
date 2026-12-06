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

package ssh_config_file

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kevinburke/ssh_config"
	"github.com/urzeye/lazyssh/internal/core/domain"
	"go.uber.org/zap"
)

func TestAddServerRetainsAdvancedOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(zap.NewNop().Sugar(), path, filepath.Join(dir, "meta.json"))
	server := domain.Server{Alias: "clone", Host: "192.0.2.1", Port: 2222, SessionType: "none", AddressFamily: "inet", BindAddress: "127.0.0.1", ExitOnForwardFailure: "yes", IPQoS: "lowdelay", CanonicalizeHostname: "no", CanonicalDomains: "example.com", GatewayPorts: "yes", CheckHostIP: "yes", FingerprintHash: "sha256"}
	if err := repo.AddServer(server); err != nil {
		t.Fatal(err)
	}
	servers, err := repo.ListServers()
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 {
		t.Fatalf("wrong hosts: %+v", servers)
	}
	got := servers[0]
	if got.IPQoS != server.IPQoS || got.SessionType != server.SessionType || got.BindAddress != server.BindAddress || got.AddressFamily != server.AddressFamily || got.ExitOnForwardFailure != server.ExitOnForwardFailure || got.CanonicalizeHostname != server.CanonicalizeHostname || got.CanonicalDomains != server.CanonicalDomains || got.GatewayPorts != server.GatewayPorts || got.CheckHostIP != server.CheckHostIP || got.FingerprintHash != server.FingerprintHash {
		t.Fatalf("new host lost advanced options: %+v", got)
	}
}

func TestProxyUpdatesPreserveExistingOrder(t *testing.T) {
	repo := &Repository{}
	for _, config := range []string{"Host host\n    HostName 192.0.2.1\n", "Host host\n    ProxyCommand original\n    ProxyJump original\n"} {
		cfg, err := ssh_config.Decode(strings.NewReader(config))
		if err != nil {
			t.Fatal(err)
		}
		host := cfg.Hosts[len(cfg.Hosts)-1]
		repo.updateHostNodes(host, domain.Server{Alias: "host", Host: "192.0.2.1", ProxyJump: "bastion", ProxyCommand: "netcat"})
		text := host.String()
		jump, command := strings.Index(text, "ProxyJump "), strings.Index(text, "ProxyCommand ")
		commandWasFirst := strings.Contains(config, "ProxyCommand")
		if (command < jump) != commandWasFirst {
			t.Fatalf("proxy priority changed:\n%s", text)
		}
	}
}

func TestNewHostProxyPrecedenceIsDeterministic(t *testing.T) {
	repo := &Repository{}
	server := domain.Server{Alias: "example.invalid", Host: "192.0.2.1", ProxyJump: "bastion", ProxyCommand: "nc %h %p"}
	var config string
	for i := 0; i < 20; i++ {
		config = repo.createHostFromServer(server).String()
		jump, command := strings.Index(config, "ProxyJump "), strings.Index(config, "ProxyCommand ")
		if jump < 0 || command < 0 || jump > command {
			t.Fatalf("new-host proxy priority changed:\n%s", config)
		}
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("OpenSSH unavailable for effective-config assertion")
	}
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(ssh, "-G", "-F", path, server.Alias).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh -G: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "proxyjump bastion") {
		t.Fatalf("OpenSSH did not retain jump priority:\n%s", output)
	}
}

func TestEffectiveProxyPrecedenceMatchesOpenSSH(t *testing.T) {
	tests := []struct {
		name            string
		config          string
		wantEffJump     string
		wantEffCmd      string
		wantLocalJump   string
		wantLocalCmd    string
		wantSSHContains string
	}{
		{
			name: "ProxyJump before ProxyCommand suppresses ProxyCommand in effective view",
			config: `Host target
    HostName 10.0.0.1
    ProxyJump bastion
    ProxyCommand nc %h %p
`,
			wantEffJump:     "bastion",
			wantEffCmd:      "",
			wantLocalJump:   "bastion",
			wantLocalCmd:    "nc %h %p",
			wantSSHContains: "proxyjump bastion",
		},
		{
			name: "ProxyCommand before ProxyJump suppresses ProxyJump in effective view",
			config: `Host target
    HostName 10.0.0.1
    ProxyCommand nc %h %p
    ProxyJump bastion
`,
			wantEffJump:     "",
			wantEffCmd:      "nc %h %p",
			wantLocalJump:   "bastion",
			wantLocalCmd:    "nc %h %p",
			wantSSHContains: "proxycommand nc %h %p",
		},
		{
			name: "explicit ProxyJump none followed by ProxyCommand preserves both",
			config: `Host target
    HostName 10.0.0.1
    ProxyJump none
    ProxyCommand nc %h %p
`,
			wantEffJump:     "none",
			wantEffCmd:      "nc %h %p",
			wantLocalJump:   "none",
			wantLocalCmd:    "nc %h %p",
			wantSSHContains: "proxycommand nc %h %p",
		},
		{
			name: "host ProxyCommand overrides wildcard ProxyJump",
			config: `Host target
    HostName 10.0.0.1
    ProxyCommand nc %h %p

Host *
    ProxyJump bastion
`,
			wantEffJump:     "",
			wantEffCmd:      "nc %h %p",
			wantLocalJump:   "",
			wantLocalCmd:    "nc %h %p",
			wantSSHContains: "proxycommand nc %h %p",
		},
		{
			name: "host ProxyJump overrides wildcard ProxyCommand",
			config: `Host target
    HostName 10.0.0.1
    ProxyJump bastion

Host *
    ProxyCommand nc %h %p
`,
			wantEffJump:     "bastion",
			wantEffCmd:      "",
			wantLocalJump:   "bastion",
			wantLocalCmd:    "",
			wantSSHContains: "proxyjump bastion",
		},
		{
			name: "host ProxyJump none allows wildcard ProxyCommand",
			config: `Host target
    HostName 10.0.0.1
    ProxyJump none

Host *
    ProxyCommand nc %h %p
`,
			wantEffJump:     "none",
			wantEffCmd:      "nc %h %p",
			wantLocalJump:   "none",
			wantLocalCmd:    "",
			wantSSHContains: "proxycommand nc %h %p",
		},
	}

	sshPath, sshErr := exec.LookPath("ssh")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "config")
			if err := os.WriteFile(cfgPath, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}

			repo := NewRepository(zap.NewNop().Sugar(), cfgPath, filepath.Join(dir, "meta.json"))
			servers, err := repo.ListServers()
			if err != nil || len(servers) != 1 {
				t.Fatalf("ListServers() = %+v, %v", servers, err)
			}
			got := servers[0]
			if got.ProxyJump != tt.wantEffJump || got.ProxyCommand != tt.wantEffCmd {
				t.Fatalf("effective proxy = (jump=%q, cmd=%q), want (jump=%q, cmd=%q)",
					got.ProxyJump, got.ProxyCommand, tt.wantEffJump, tt.wantEffCmd)
			}

			declared, err := repo.GetHostConfig(got)
			if err != nil {
				t.Fatalf("GetHostConfig() error = %v", err)
			}
			if declared.ProxyJump != tt.wantLocalJump || declared.ProxyCommand != tt.wantLocalCmd {
				t.Fatalf("declared proxy = (jump=%q, cmd=%q), want (jump=%q, cmd=%q)",
					declared.ProxyJump, declared.ProxyCommand, tt.wantLocalJump, tt.wantLocalCmd)
			}

			if sshErr == nil {
				out, err := exec.Command(sshPath, "-G", "-F", cfgPath, "target").CombinedOutput()
				if err != nil {
					t.Fatalf("ssh -G failed: %v\n%s", err, out)
				}
				if !strings.Contains(string(out), tt.wantSSHContains) {
					t.Fatalf("ssh -G output missing %q:\n%s", tt.wantSSHContains, out)
				}
			}
		})
	}
}
