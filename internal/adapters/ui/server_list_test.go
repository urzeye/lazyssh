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

package ui

import (
	"strings"
	"testing"

	"github.com/urzeye/lazyssh/internal/core/domain"
)

func TestServerListSelectServerByAlias(t *testing.T) {
	list := NewServerList()
	list.UpdateServers([]domain.Server{
		{Alias: "alpha"},
		{Alias: "beta"},
		{Alias: "gamma"},
	})

	if !list.SelectServerByAlias("beta") {
		t.Fatalf("SelectServerByAlias() = false, want true")
	}

	selected, ok := list.GetSelectedServer()
	if !ok {
		t.Fatalf("GetSelectedServer() ok = false, want true")
	}
	if selected.Alias != "beta" {
		t.Fatalf("selected alias = %q, want beta", selected.Alias)
	}
}

func TestServerListSelectIndexRejectsOutOfRange(t *testing.T) {
	list := NewServerList()
	list.UpdateServers([]domain.Server{{Alias: "alpha"}})

	if list.SelectIndex(3) {
		t.Fatalf("SelectIndex() = true, want false")
	}
}

func TestServerListPreservesSelectionAcrossRefresh(t *testing.T) {
	list := NewServerList()
	list.UpdateServers([]domain.Server{{Alias: "alpha"}, {Alias: "beta"}})
	list.SelectServerByAlias("beta")
	list.UpdateServers([]domain.Server{{Alias: "beta"}, {Alias: "alpha"}})
	selected, ok := list.GetSelectedServer()
	if !ok || selected.Alias != "beta" {
		t.Fatalf("selection lost: %+v", selected)
	}
	list.UpdateServers([]domain.Server{{Alias: "alpha"}})
	selected, ok = list.GetSelectedServer()
	if !ok || selected.Alias != "alpha" {
		t.Fatalf("removed selection not clamped: %+v", selected)
	}
	list.UpdateServers(nil)
	if _, ok := list.GetSelectedServer(); ok {
		t.Fatal("empty list retains selection")
	}
}

func TestServerListSyncForwardingIndicatorsUpdatesInPlace(t *testing.T) {
	forwarding := map[string]bool{"alpha": true, "beta": false}
	list := NewServerList().SetIsForwarding(func(alias string) bool {
		return forwarding[alias]
	})
	selectionCallbacks := 0
	list.OnSelectionChange(func(domain.Server) { selectionCallbacks++ })

	list.UpdateServers([]domain.Server{{Alias: "alpha", Host: "10.0.0.1"}, {Alias: "beta", Host: "10.0.0.2"}})
	list.SelectServerByAlias("beta")
	selectionCallbacks = 0

	alphaText, _ := list.GetItemText(0)
	if !strings.Contains(alphaText, "Ⓕ") {
		t.Fatalf("expected alpha forwarding indicator initially, got %q", alphaText)
	}

	// Dead tunnel disappears; beta starts forwarding.
	forwarding["alpha"] = false
	forwarding["beta"] = true
	list.SyncForwardingIndicators()

	alphaText, _ = list.GetItemText(0)
	betaText, _ := list.GetItemText(1)
	if strings.Contains(alphaText, "Ⓕ") {
		t.Fatalf("dead forwarding indicator not cleared on alpha: %q", alphaText)
	}
	if !strings.Contains(betaText, "Ⓕ") {
		t.Fatalf("new forwarding indicator missing on beta: %q", betaText)
	}
	if selected, ok := list.GetSelectedServer(); !ok || selected.Alias != "beta" {
		t.Fatalf("SyncForwardingIndicators changed selection: %+v", selected)
	}
	if selectionCallbacks != 0 {
		t.Fatalf("SyncForwardingIndicators triggered %d unnecessary selection callbacks", selectionCallbacks)
	}
}
