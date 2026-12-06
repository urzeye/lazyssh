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
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"
	"github.com/urzeye/lazyssh/internal/core/domain"
)

type ServerList struct {
	*tview.List
	servers           []domain.Server
	isForwarding      func(alias string) bool
	forwardingState   map[string]bool
	onSelection       func(domain.Server)
	onSelectionChange func(domain.Server)
}

func NewServerList() *ServerList {
	list := &ServerList{
		List: tview.NewList(),
	}
	list.build()
	return list
}

func (sl *ServerList) build() {
	sl.List.ShowSecondaryText(false)
	sl.List.SetBorder(true).
		SetTitle(" 1 Servers ").
		SetTitleAlign(tview.AlignCenter).
		SetBorderColor(CurrentTheme.Border).
		SetTitleColor(CurrentTheme.Title)
	sl.List.
		SetSelectedBackgroundColor(CurrentTheme.SelectedBackground).
		SetSelectedTextColor(CurrentTheme.SelectedText).
		SetHighlightFullLine(true)

	sl.List.SetChangedFunc(func(index int, mainText string, secondaryText string, shortcut rune) {
		if index >= 0 && index < len(sl.servers) && sl.onSelectionChange != nil {
			sl.onSelectionChange(sl.servers[index])
		}
	})
}

func (sl *ServerList) maxAliasWidth() int {
	maxWidth := 0
	for _, s := range sl.servers {
		if width := runewidth.StringWidth(s.Alias); width > maxWidth {
			maxWidth = width
		}
	}
	return maxWidth
}

func (sl *ServerList) checkForwarding(alias string) bool {
	return sl.isForwarding != nil && sl.isForwarding(alias)
}

func (sl *ServerList) UpdateServers(servers []domain.Server) {
	selected, hadSelection := sl.GetSelectedServer()
	selectedIndex := sl.List.GetCurrentItem()
	sl.servers = servers
	sl.forwardingState = make(map[string]bool, len(servers))
	sl.List.Clear()

	maxAliasWidth := sl.maxAliasWidth()

	for i := range servers {
		isFwd := sl.checkForwarding(servers[i].Alias)
		sl.forwardingState[servers[i].Alias] = isFwd
		primary, secondary := formatServerLine(servers[i], maxAliasWidth, isFwd)
		idx := i
		sl.List.AddItem(primary, secondary, 0, func() {
			if sl.onSelection != nil {
				sl.onSelection(sl.servers[idx])
			}
		})
	}

	if sl.List.GetItemCount() > 0 {
		index := min(max(selectedIndex, 0), len(servers)-1)
		if hadSelection {
			for i := range servers {
				if servers[i].Alias == selected.Alias {
					index = i
					break
				}
			}
		}
		sl.List.SetCurrentItem(index)
		if sl.onSelectionChange != nil {
			sl.onSelectionChange(sl.servers[index])
		}
	}
}

func (sl *ServerList) GetSelectedServer() (domain.Server, bool) {
	idx := sl.List.GetCurrentItem()
	if idx >= 0 && idx < len(sl.servers) {
		return sl.servers[idx], true
	}
	return domain.Server{}, false
}

func (sl *ServerList) SelectServerByAlias(alias string) bool {
	for index, server := range sl.servers {
		if server.Alias == alias {
			sl.List.SetCurrentItem(index)
			return true
		}
	}
	return false
}

func (sl *ServerList) SelectIndex(index int) bool {
	if index < 0 || index >= len(sl.servers) {
		return false
	}
	sl.List.SetCurrentItem(index)
	return true
}

func (sl *ServerList) SyncForwardingIndicators() {
	if sl.isForwarding == nil || len(sl.servers) == 0 {
		return
	}
	if sl.forwardingState == nil {
		sl.forwardingState = make(map[string]bool, len(sl.servers))
	}
	maxWidth := -1
	for i, s := range sl.servers {
		isFwd := sl.isForwarding(s.Alias)
		if isFwd == sl.forwardingState[s.Alias] {
			continue
		}
		if maxWidth < 0 {
			maxWidth = sl.maxAliasWidth()
		}
		sl.forwardingState[s.Alias] = isFwd
		primary, secondary := formatServerLine(s, maxWidth, isFwd)
		sl.List.SetItemText(i, primary, secondary)
	}
}

func (sl *ServerList) SetIsForwarding(fn func(alias string) bool) *ServerList {
	sl.isForwarding = fn
	return sl
}

func (sl *ServerList) OnSelection(fn func(server domain.Server)) *ServerList {
	sl.onSelection = fn
	return sl
}

func (sl *ServerList) OnSelectionChange(fn func(server domain.Server)) *ServerList {
	sl.onSelectionChange = fn
	return sl
}
