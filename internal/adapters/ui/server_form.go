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
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"github.com/urzeye/lazyssh/internal/core/domain"
)

type ServerFormMode int

const (
	ServerFormAdd ServerFormMode = iota
	ServerFormEdit
)

const (
	// SessionType values (sessionTypeNone and sessionTypeSubsystem are in utils.go)
	sessionTypeDefault = "default"
)

type ServerForm struct {
	*tview.Flex                 // The root container (includes header, form panel and hint bar)
	header          *AppHeader  // The app header
	formPanel       *tview.Flex // The actual form panel
	pages           *tview.Pages
	tabBar          *tview.TextView
	forms           map[string]*tview.Form
	inputs          map[string]*tview.InputField
	dropdowns       map[string]*tview.DropDown
	currentTab      string
	tabs            []string
	tabAbbrev       map[string]string // Abbreviated tab names for narrow views
	mode            ServerFormMode
	original        *domain.Server
	initialData     ServerFormData
	onSave          func(domain.Server, *domain.Server)
	onCancel        func()
	app             *tview.Application // Reference to app for showing modals
	version         string             // Version for header
	commit          string             // Commit for header
	validation      *ValidationState   // Validation state for all fields
	helpPanel       *tview.TextView    // Help panel for field descriptions
	currentField    string             // Currently focused field
	mainContainer   *tview.Flex        // Container for form and help panel
	lastLayoutWidth int                // Last width used to build responsive form/help layout
	lastTabBarWidth int                // Last width used to render tab bar
	lastTabBarTab   string             // Last active tab rendered in tab bar
}

func NewServerForm(mode ServerFormMode, original *domain.Server) *ServerForm {
	// Create help panel
	helpPanel := tview.NewTextView().
		SetDynamicColors(true).
		SetWordWrap(true).
		SetScrollable(true)
	helpPanel.SetBorder(true).
		SetBorderPadding(0, 0, 1, 1).
		SetTitle(" Help ").
		SetTitleAlign(tview.AlignCenter).
		SetBorderColor(CurrentTheme.Border).
		SetTitleColor(CurrentTheme.Title)

	// Create main container for form and help
	mainContainer := tview.NewFlex().SetDirection(tview.FlexColumn)

	form := &ServerForm{
		Flex:          tview.NewFlex().SetDirection(tview.FlexRow),
		formPanel:     tview.NewFlex().SetDirection(tview.FlexRow),
		pages:         tview.NewPages(),
		tabBar:        tview.NewTextView().SetDynamicColors(true).SetTextAlign(tview.AlignCenter).SetRegions(true),
		forms:         make(map[string]*tview.Form),
		inputs:        make(map[string]*tview.InputField),
		dropdowns:     make(map[string]*tview.DropDown),
		mode:          mode,
		original:      original,
		validation:    NewValidationState(),
		helpPanel:     helpPanel,
		mainContainer: mainContainer,
		tabs: []string{
			"Basic",
			"Connection",
			"Forwarding",
			"Authentication",
			"Advanced",
		},
		tabAbbrev: map[string]string{
			"Basic":          "Basic",
			"Connection":     "Conn",
			"Forwarding":     "Fwd",
			"Authentication": "Auth",
			"Advanced":       "Adv",
		},
	}
	form.currentTab = "Basic"
	// Don't build here, wait for version info to be set
	return form
}

func (sf *ServerForm) build() {
	// Create header
	sf.header = NewAppHeader(sf.version, sf.commit, RepoURL)

	// Compute initial defaults once and build all 5 tab forms
	defaults := sf.getDefaultValues()
	sf.createBasicForm(defaults)
	sf.createConnectionForm(defaults)
	sf.createForwardingForm(defaults)
	sf.createAuthenticationForm(defaults)
	sf.createAdvancedForm(defaults)

	// Bind tab mouse click handler once
	sf.tabBar.SetHighlightedFunc(func(added, _, _ []string) {
		for _, regionID := range added {
			if len(regionID) > 4 && regionID[:4] == "tab_" {
				idx := int(regionID[4] - '0')
				if idx >= 0 && idx < len(sf.tabs) {
					sf.switchToTab(sf.tabs[idx])
				}
			}
		}
	})

	// Setup tab bar
	sf.updateTabBar()

	// Setup form panel
	sf.formPanel.SetBorder(true).
		SetTitle(" " + sf.titleForMode() + " ").
		SetTitleAlign(tview.AlignCenter).
		SetBorderColor(CurrentTheme.Border).
		SetTitleColor(CurrentTheme.Title)

	sf.formPanel.AddItem(sf.tabBar, 1, 0, false).
		AddItem(sf.pages, 0, 1, true)

	// Setup main container with form and help panel
	sf.mainContainer.Clear()

	// Responsive layout: hide help panel if window is too narrow
	sf.lastLayoutWidth = -1
	sf.mainContainer.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		if width == sf.lastLayoutWidth {
			return x, y, width, height
		}
		sf.lastLayoutWidth = width

		// Minimum width for showing help panel
		const minWidthForHelp = 120

		sf.mainContainer.Clear()
		if width < minWidthForHelp {
			sf.mainContainer.AddItem(sf.formPanel, 0, 1, true)
		} else {
			sf.mainContainer.AddItem(sf.formPanel, 0, 3, true)
			sf.mainContainer.AddItem(sf.helpPanel, 0, 2, false)
		}

		return x, y, width, height
	})

	// Initial setup
	sf.mainContainer.AddItem(sf.formPanel, 0, 3, true)
	sf.mainContainer.AddItem(sf.helpPanel, 0, 2, false)

	// Create hint bar with same background as main screen's status bar
	hintBar := tview.NewTextView().SetDynamicColors(true)
	hintBar.SetBackgroundColor(CurrentTheme.StatusBackground)
	hintBar.SetTextAlign(tview.AlignCenter)
	hintBar.SetText(
		keyText("^H/^L") + " or " + keyText("^←/^→") + " Tabs  • " +
			keyText("^S") + " Save  • " +
			keyText("Esc") + " Cancel",
	)

	// Setup main container - header at top, hint bar at bottom
	sf.Flex.AddItem(sf.header, 2, 0, false).
		AddItem(sf.mainContainer, 0, 1, true).
		AddItem(hintBar, 1, 0, false)

	// Initialize help with first field
	sf.updateHelp("Alias")

	// Setup keyboard shortcuts
	sf.setupKeyboardShortcuts()

	// Set a draw function for the tab bar to update only when resized or tab changed
	sf.lastTabBarWidth = -1
	sf.tabBar.SetDrawFunc(func(screen tcell.Screen, x int, y int, width int, height int) (int, int, int, int) {
		if width != sf.lastTabBarWidth || sf.currentTab != sf.lastTabBarTab {
			sf.lastTabBarWidth = width
			sf.lastTabBarTab = sf.currentTab
			sf.updateTabBar()
		}
		return x, y, width, height
	})

	// Snapshot initial rendered form state for exact change detection
	sf.initialData = sf.getFormData()
}

func (sf *ServerForm) titleForMode() string {
	if sf.mode == ServerFormEdit {
		return "Edit Server"
	}
	return "Add Server"
}

func (sf *ServerForm) getCurrentTabIndex() int {
	for i, tab := range sf.tabs {
		if tab == sf.currentTab {
			return i
		}
	}
	return 0
}

func (sf *ServerForm) calculateTabsWidth(useAbbrev bool) int {
	width := 0
	for i, tab := range sf.tabs {
		tabName := tab
		if useAbbrev {
			tabName = sf.tabAbbrev[tab]
		}
		width += len(tabName) + 2 // space + name + space
		if i < len(sf.tabs)-1 {
			width += 3 // " | " separator
		}
	}
	return width
}

func (sf *ServerForm) determineDisplayMode(width int) string {
	if width <= 20 { // Width unknown or too small
		return "full"
	}

	fullWidth := sf.calculateTabsWidth(false)
	if fullWidth <= width-10 {
		return "full"
	}

	abbrevWidth := sf.calculateTabsWidth(true)
	if abbrevWidth <= width-10 {
		return "abbrev"
	}

	return "scroll"
}

func tabSeparator() string {
	return colorText(CurrentTheme.DimText, "|") + " "
}

func (sf *ServerForm) renderTab(tab string, isCurrent bool, useAbbrev bool, index int) string {
	tabName := tab
	if useAbbrev {
		tabName = sf.tabAbbrev[tab]
	}
	regionID := fmt.Sprintf("tab_%d", index)
	if isCurrent {
		return fmt.Sprintf("[%q][%s:%s:b] %s [-:-:-][%q] ", regionID, CurrentTheme.TagText, CurrentTheme.TagBack, tabName, "")
	}
	return fmt.Sprintf("[%q][%s::u] %s [-:-:-][%q] ", regionID, CurrentTheme.DimText, tabName, "")
}

func (sf *ServerForm) renderScrollableTabs(currentIdx, width int) string {
	var tabText string
	availableWidth := width - 8 // Reserve space for scroll indicators

	// Calculate visible count
	visibleCount := sf.calculateVisibleTabCount(availableWidth)
	if visibleCount < 2 {
		visibleCount = 2
	}

	// Add left scroll indicator
	if currentIdx > 0 {
		tabText = colorText(CurrentTheme.DimText, "◀ ")
	}

	// Calculate range
	start, end := sf.calculateVisibleRange(currentIdx, visibleCount, len(sf.tabs))
	sep := tabSeparator()

	// Render visible tabs
	for i := start; i < end && i < len(sf.tabs); i++ {
		tabText += sf.renderTab(sf.tabs[i], sf.tabs[i] == sf.currentTab, true, i)
		if i < end-1 && i < len(sf.tabs)-1 {
			tabText += sep
		}
	}

	// Add right scroll indicator
	if currentIdx < len(sf.tabs)-1 {
		tabText += " " + colorText(CurrentTheme.DimText, "▶")
	}

	return tabText
}

func (sf *ServerForm) calculateVisibleTabCount(availableWidth int) int {
	visibleCount := 0
	currentWidth := 0

	for i := 0; i < len(sf.tabs) && currentWidth < availableWidth; i++ {
		abbrev := sf.tabAbbrev[sf.tabs[i]]
		tabWidth := len(abbrev) + 2
		if i > 0 {
			tabWidth += 3 // separator
		}
		if currentWidth+tabWidth <= availableWidth {
			visibleCount++
			currentWidth += tabWidth
		} else {
			break
		}
	}

	return visibleCount
}

func (sf *ServerForm) calculateVisibleRange(currentIdx, visibleCount, totalTabs int) (int, int) {
	halfVisible := visibleCount / 2
	start := currentIdx - halfVisible + 1
	end := start + visibleCount

	// Adjust boundaries
	if start < 0 {
		start = 0
		end = visibleCount
	}
	if end > totalTabs {
		end = totalTabs
		start = end - visibleCount
		if start < 0 {
			start = 0
		}
	}

	return start, end
}

func (sf *ServerForm) updateTabBar() {
	currentIdx := sf.getCurrentTabIndex()

	// Build tab text with scroll indicator if needed
	var tabText string

	// Check if we need to show scroll indicators
	x, y, width, height := sf.tabBar.GetInnerRect()
	_ = x
	_ = y
	_ = height

	displayMode := sf.determineDisplayMode(width)
	sep := tabSeparator()

	switch displayMode {
	case "scroll":
		tabText = sf.renderScrollableTabs(currentIdx, width)
	case "abbrev":
		// Show all tabs with abbreviated names
		for i, tab := range sf.tabs {
			tabText += sf.renderTab(tab, tab == sf.currentTab, true, i)
			if i < len(sf.tabs)-1 {
				tabText += sep
			}
		}
	default: // "full"
		// Show all tabs with full names
		for i, tab := range sf.tabs {
			tabText += sf.renderTab(tab, tab == sf.currentTab, false, i)
			if i < len(sf.tabs)-1 {
				tabText += sep
			}
		}
	}

	sf.tabBar.SetText(tabText)
}

func (sf *ServerForm) switchToTab(tabName string) {
	for _, tab := range sf.tabs {
		if tab != tabName {
			continue
		}

		sf.currentTab = tabName
		sf.pages.SwitchToPage(tabName)
		sf.updateTabBar()

		// Set focus to the form in the newly selected tab
		if form, exists := sf.forms[tabName]; exists && sf.app != nil {
			sf.app.SetFocus(form)
		}
		break
	}
}

func (sf *ServerForm) nextTab() {
	for i, tab := range sf.tabs {
		if tab == sf.currentTab {
			// Loop to first tab if at the last tab
			if i == len(sf.tabs)-1 {
				sf.switchToTab(sf.tabs[0])
			} else {
				sf.switchToTab(sf.tabs[i+1])
			}
			break
		}
	}
}

func (sf *ServerForm) prevTab() {
	for i, tab := range sf.tabs {
		if tab == sf.currentTab {
			// Loop to last tab if at the first tab
			if i == 0 {
				sf.switchToTab(sf.tabs[len(sf.tabs)-1])
			} else {
				sf.switchToTab(sf.tabs[i-1])
			}
			break
		}
	}
}

// updateHelp updates the help panel with information for the given field
func (sf *ServerForm) updateHelp(fieldName string) {
	if sf.helpPanel == nil {
		return
	}

	sf.currentField = fieldName
	help := GetFieldHelp(fieldName)
	if help == nil {
		sf.helpPanel.SetText(colorText(CurrentTheme.DimText, "No help available for this field"))
		return
	}

	sf.helpPanel.SetText(sf.formatDetailedHelp(help))
}

// formatDetailedHelp formats detailed help content for a field
func (sf *ServerForm) formatDetailedHelp(help *FieldHelp) string {
	var b strings.Builder

	// Title with field name and separator below
	b.WriteString(fmt.Sprintf("[%s::b]📖 %s[-:-:-]\n", CurrentTheme.Warning, tview.Escape(help.Field)))
	b.WriteString(colorText(CurrentTheme.Separator, strings.Repeat("─", 32)) + "\n\n")

	// Description - needs escaping as it might contain brackets
	b.WriteString(fmt.Sprintf("%s\n\n", tview.Escape(help.Description)))

	// Syntax - needs escaping as it often contains brackets like [user@]
	if help.Syntax != "" {
		b.WriteString(colorText(CurrentTheme.Accent, "Syntax:") + " ")
		b.WriteString(fmt.Sprintf("%s\n\n", tview.Escape(help.Syntax)))
	}

	// Examples - needs escaping as they might contain special characters
	if len(help.Examples) > 0 {
		b.WriteString(colorText(CurrentTheme.Accent, "Examples:") + "\n")
		for _, ex := range help.Examples {
			b.WriteString(fmt.Sprintf("  • %s\n", tview.Escape(ex)))
		}
		b.WriteString("\n")
	}

	if help.Default != "" {
		b.WriteString(colorText(CurrentTheme.DimText, "Default: "+tview.Escape(help.Default)) + "\n")
	}

	if help.Since != "" {
		b.WriteString(colorText(CurrentTheme.DimText, "Available since: "+tview.Escape(help.Since)) + "\n")
	}

	return b.String()
}

func (sf *ServerForm) setupKeyboardShortcuts() {
	sf.Flex.SetInputCapture(sf.handleFormShortcut)
}

func (sf *ServerForm) handleFormShortcut(event *tcell.EventKey) *tcell.EventKey {
	inInput := sf.isInputFieldFocused()

	// Check for Ctrl key combinations with regular keys
	if event.Key() == tcell.KeyRune && event.Modifiers()&tcell.ModCtrl != 0 {
		switch event.Rune() {
		case 'h', 'H', 8: // 8 is ASCII for Ctrl+H (also sent by Backspace in many terminals)
			if inInput {
				return event
			}
			sf.prevTab()
			return nil
		case 'l', 'L', 12: // 12 is ASCII for Ctrl+L (form feed)
			sf.nextTab()
			return nil
		case 's', 'S', 19: // 19 is ASCII for Ctrl+S
			sf.handleSave()
			return nil
		}
	}

	// Handle special keys
	//nolint:exhaustive // We only handle specific keys and pass through others
	switch event.Key() {
	case tcell.KeyCtrlS:
		sf.handleSave()
		return nil
	case tcell.KeyEscape:
		// Let the active form handle Escape so open DropDowns and InputField
		// autocompletes close first; form.SetCancelFunc triggers handleCancel
		// when no popup consumes it. Fall back when focus is outside the form.
		if activeForm, ok := sf.forms[sf.currentTab]; ok && activeForm != nil && activeForm.HasFocus() {
			return event
		}
		sf.handleCancel()
		return nil
	case tcell.KeyCtrlH:
		// Allow Backspace/Ctrl+H to delete characters inside text inputs.
		if inInput {
			return event
		}
		sf.prevTab()
		return nil
	case tcell.KeyCtrlL:
		sf.nextTab()
		return nil
	case tcell.KeyLeft:
		if event.Modifiers()&tcell.ModCtrl != 0 {
			sf.prevTab()
			return nil
		}
	case tcell.KeyRight:
		if event.Modifiers()&tcell.ModCtrl != 0 {
			sf.nextTab()
			return nil
		}
	default:
	}

	return event
}

// isInputFieldFocused checks if the current focus is on an input field
// Returns true if the user is typing in an input field, false otherwise
func (sf *ServerForm) isInputFieldFocused() bool {
	if sf.app == nil {
		return false
	}

	focused := sf.app.GetFocus()
	if focused == nil {
		return false
	}

	switch focused.(type) {
	case *tview.InputField, *tview.TextArea:
		return true
	default:
		return false
	}
}

func defaultOptionLabel(defaultValue string) string {
	return fmt.Sprintf("default [%s](%s)[-]", CurrentTheme.DimText, defaultValue)
}

func isDefaultOption(option string) bool {
	if !strings.HasPrefix(option, "default ") {
		return false
	}
	rest := option[len("default "):]
	return (strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")")) ||
		(strings.HasPrefix(rest, "[") && strings.Contains(rest, "](") && strings.HasSuffix(rest, ")[-]"))
}

// createOptionsWithDefault creates dropdown options with default value indicated
func createOptionsWithDefault(fieldName string, baseOptions []string) []string {
	defaultValue := GetSSHFieldDefault(fieldName)
	if defaultValue == "" {
		return slices.Clone(baseOptions)
	}

	options := make([]string, len(baseOptions))
	for i, opt := range baseOptions {
		if opt == "" {
			options[i] = defaultOptionLabel(defaultValue)
		} else {
			options[i] = opt
		}
	}
	return options
}

// parseOptionValue extracts the actual value from an option (handles "default [color](value)[-]" format)
func parseOptionValue(option string) string {
	if isDefaultOption(option) {
		return ""
	}
	return option
}

// findOptionIndex finds the index of a value in options slice, returning -1 if not found.
func findOptionIndex(options []string, value string) int {
	if value == "" {
		for i, opt := range options {
			if opt == "" || isDefaultOption(opt) {
				return i
			}
		}
		return 0
	}

	for i, opt := range options {
		if strings.EqualFold(opt, value) {
			return i
		}
	}

	// Match options with parenthesized descriptions (e.g., "none (-N)" matches "none")
	for i, opt := range options {
		if spaceIdx := strings.Index(opt, " "); spaceIdx > 0 && !isDefaultOption(opt) {
			if strings.EqualFold(opt[:spaceIdx], value) {
				return i
			}
		}
	}

	return -1
}

// matchesSequence checks if all characters in pattern appear in sequence within text
func matchesSequence(text, pattern string) bool {
	if pattern == "" {
		return true
	}

	textIdx := 0
	for _, ch := range pattern {
		found := false
		for textIdx < len(text) {
			if rune(text[textIdx]) == ch {
				found = true
				textIdx++
				break
			}
			textIdx++
		}
		if !found {
			return false
		}
	}
	return true
}

// createSSHKeyAutocomplete creates an autocomplete function for SSH key file paths
func (sf *ServerForm) createSSHKeyAutocomplete() func(string) []string {
	return func(currentText string) []string {
		if currentText == "" {
			// Show available keys when field is empty
			availableKeys := GetAvailableSSHKeys()
			if len(availableKeys) == 0 {
				return nil
			}
			return availableKeys
		}

		// Split by comma to handle multiple keys
		keys := strings.Split(currentText, ",")
		lastKey := strings.TrimSpace(keys[len(keys)-1])

		// If the last key is empty (after a comma and space), show all available keys
		if lastKey == "" {
			availableKeys := GetAvailableSSHKeys()
			if len(availableKeys) == 0 {
				return nil
			}
			// Build suggestions with existing keys
			var suggestions []string
			prefix := ""
			if len(keys) > 1 {
				// Join all keys except the last empty one
				existingKeys := keys[:len(keys)-1]
				for i := range existingKeys {
					existingKeys[i] = strings.TrimSpace(existingKeys[i])
				}
				prefix = strings.Join(existingKeys, ", ") + ", "
			}
			for _, key := range availableKeys {
				suggestions = append(suggestions, prefix+key)
			}
			return suggestions
		}

		// Get available keys and filter based on what's being typed
		availableKeys := GetAvailableSSHKeys()
		if len(availableKeys) == 0 {
			return nil
		}

		// Convert to lowercase for case-insensitive matching
		searchTerm := strings.ToLower(lastKey)

		// Filter available keys
		var filtered []string
		prefix := ""
		if len(keys) > 1 {
			// Join all keys except the last one being typed
			existingKeys := keys[:len(keys)-1]
			for i := range existingKeys {
				existingKeys[i] = strings.TrimSpace(existingKeys[i])
			}
			prefix = strings.Join(existingKeys, ", ") + ", "
		}

		for _, key := range availableKeys {
			lowerKey := strings.ToLower(key)
			// Check if the key matches the search term
			if strings.Contains(lowerKey, searchTerm) || matchesSequence(lowerKey, searchTerm) {
				filtered = append(filtered, prefix+key)
			}
		}

		// If no matches found, return nil to allow Tab navigation
		if len(filtered) == 0 {
			return nil
		}

		return filtered
	}
}

// createKnownHostsAutocomplete creates an autocomplete function for known_hosts file paths
func (sf *ServerForm) createKnownHostsAutocomplete() func(string) []string {
	return func(currentText string) []string {
		if currentText == "" {
			// Show available known_hosts files when field is empty
			availableFiles := GetAvailableKnownHostsFiles()
			if len(availableFiles) == 0 {
				return nil
			}
			return availableFiles
		}

		// Split by space to handle multiple files
		files := strings.Split(currentText, " ")
		lastFile := strings.TrimSpace(files[len(files)-1])

		// If the last file is empty (after a space), show all available files
		if lastFile == "" {
			availableFiles := GetAvailableKnownHostsFiles()
			if len(availableFiles) == 0 {
				return nil
			}
			// Build suggestions with existing files
			var suggestions []string
			prefix := ""
			if len(files) > 1 {
				// Join all files except the last empty one
				existingFiles := files[:len(files)-1]
				for i := range existingFiles {
					existingFiles[i] = strings.TrimSpace(existingFiles[i])
				}
				prefix = strings.Join(existingFiles, " ") + " "
			}
			for _, file := range availableFiles {
				suggestions = append(suggestions, prefix+file)
			}
			return suggestions
		}

		// Get available files and filter based on what's being typed
		availableFiles := GetAvailableKnownHostsFiles()
		if len(availableFiles) == 0 {
			return nil
		}

		// Convert to lowercase for case-insensitive matching
		searchTerm := strings.ToLower(lastFile)

		// Filter available files
		var filtered []string
		prefix := ""
		if len(files) > 1 {
			// Join all files except the last one being typed
			existingFiles := files[:len(files)-1]
			for i := range existingFiles {
				existingFiles[i] = strings.TrimSpace(existingFiles[i])
			}
			prefix = strings.Join(existingFiles, " ") + " "
		}

		for _, file := range availableFiles {
			lowerFile := strings.ToLower(file)
			// Check if the file matches the search term
			if strings.Contains(lowerFile, searchTerm) || matchesSequence(lowerFile, searchTerm) {
				filtered = append(filtered, prefix+file)
			}
		}

		// If no matches found, return nil to allow Tab navigation
		if len(filtered) == 0 {
			return nil
		}

		return filtered
	}
}

// createAlgorithmAutocomplete creates an autocomplete function for algorithm input fields
func (sf *ServerForm) createAlgorithmAutocomplete(suggestions []string) func(string) []string {
	return func(currentText string) []string {
		if currentText == "" {
			// Return nil when empty to disable autocomplete, allowing Tab to navigate
			return nil
		}

		// Find the current word being typed
		words := strings.Split(currentText, ",")
		lastWord := strings.TrimSpace(words[len(words)-1])

		// If the last word is empty (after a comma), return nil to allow Tab navigation
		if lastWord == "" {
			return nil
		}

		// Handle prefix characters
		prefix := ""
		searchTerm := lastWord
		if lastWord[0] == '+' || lastWord[0] == '-' || lastWord[0] == '^' {
			prefix = string(lastWord[0])
			if len(lastWord) > 1 {
				searchTerm = lastWord[1:]
			} else {
				// Just a prefix character, show all suggestions
				searchTerm = ""
			}
		}

		// Filter suggestions - check if all characters appear in sequence
		var filtered []string
		for _, s := range suggestions {
			if searchTerm == "" || matchesSequence(strings.ToLower(s), strings.ToLower(searchTerm)) {
				// Build the complete text with the suggestion
				newWords := make([]string, len(words)-1)
				copy(newWords, words[:len(words)-1])
				newWords = append(newWords, prefix+s)
				filtered = append(filtered, strings.Join(newWords, ","))
			}
		}

		// If no matches found, return nil to allow Tab navigation
		if len(filtered) == 0 {
			return nil
		}

		return filtered
	}
}

// validateField validates a single field and updates the validation state
func (sf *ServerForm) validateField(fieldName, value string) string {
	fieldValidators := GetFieldValidators()
	validator, exists := fieldValidators[fieldName]
	if !exists {
		// No validator for this field, it's valid
		sf.validation.SetError(fieldName, "")
		return ""
	}

	// Check required
	if validator.Required && strings.TrimSpace(value) == "" {
		err := fmt.Sprintf("%s is required", fieldName)
		sf.validation.SetError(fieldName, err)
		return err
	}

	// If field is empty and not required, it's valid
	if value == "" {
		sf.validation.SetError(fieldName, "")
		return ""
	}

	// Check custom validation function
	if validator.Validate != nil {
		if err := validator.Validate(value); err != nil {
			sf.validation.SetError(fieldName, err.Error())
			return err.Error()
		}
	}

	// Check regex pattern
	if validator.Pattern != nil && !validator.Pattern.MatchString(value) {
		sf.validation.SetError(fieldName, validator.Message)
		return validator.Message
	}

	// Field is valid
	sf.validation.SetError(fieldName, "")
	return ""
}

func addSectionHeader(form *tview.Form, title string) {
	form.AddTextView("\n"+colorText(CurrentTheme.Warning, "▶ "+title), "", 0, 1, true, false)
}

func (sf *ServerForm) finishTabForm(tabName string, form *tview.Form, visible bool) {
	form.AddButton("Save", func() { sf.handleSave() })
	form.AddButton("Cancel", sf.handleCancel)
	form.SetCancelFunc(sf.handleCancel)
	sf.forms[tabName] = form
	sf.pages.AddPage(tabName, form, true, visible)
}

// addDropDownWithHelp adds a dropdown field with help support and preserves unknown valid values.
func (sf *ServerForm) addDropDownWithHelp(form *tview.Form, label, fieldName string, baseOptions []string, currentValue string) {
	options := createOptionsWithDefault(fieldName, baseOptions)
	idx := findOptionIndex(options, currentValue)
	if currentValue != "" && idx == -1 {
		options = append(options, currentValue)
		idx = len(options) - 1
	}
	if idx < 0 {
		idx = 0
	}

	dropdown := tview.NewDropDown().
		SetLabel(label).
		SetOptions(options, nil).
		SetCurrentOption(idx)

	dropdown.SetFocusFunc(func() {
		sf.updateHelp(fieldName)
	})

	sf.dropdowns[fieldName] = dropdown
	form.AddFormItem(dropdown)
}

// addInputFieldWithHelp adds a regular input field with help support
func (sf *ServerForm) addInputFieldWithHelp(form *tview.Form, label, fieldName, defaultValue string, width int, placeholder string) *tview.InputField {
	field := tview.NewInputField().
		SetLabel(label).
		SetText(defaultValue).
		SetFieldWidth(width)

	if placeholder != "" {
		field.SetPlaceholder(placeholder)
	}

	field.SetFocusFunc(func() {
		sf.updateHelp(fieldName)
	})

	sf.inputs[fieldName] = field
	form.AddFormItem(field)
	return field
}

// addValidatedInputField adds an input field with real-time validation
func (sf *ServerForm) addValidatedInputField(form *tview.Form, label, fieldName, defaultValue string, width int, placeholder string) *tview.InputField {
	originalLabel := label

	field := tview.NewInputField().
		SetLabel(label).
		SetText(defaultValue).
		SetFieldWidth(width)

	if placeholder != "" {
		field.SetPlaceholder(placeholder)
	}

	field.SetChangedFunc(func(text string) {
		if err := sf.validateField(fieldName, text); err != "" {
			field.SetLabel(colorText(CurrentTheme.Error, originalLabel))
		} else {
			field.SetLabel(originalLabel)
		}
	})

	field.SetFocusFunc(func() {
		sf.updateHelp(fieldName)
	})

	sf.inputs[fieldName] = field
	form.AddFormItem(field)
	return field
}

// validateAllFields validates all fields in the current form
func (sf *ServerForm) validateAllFields() bool {
	// Clear all previous errors first
	sf.validation = NewValidationState()

	data := sf.getFormData()

	// Validate each field based on form data
	// Don't return early - validate all fields
	sf.validateField("Alias", data.Alias)
	sf.validateField("Host", data.Host)
	sf.validateField("Port", data.Port)
	sf.validateField("User", data.User)
	sf.validateField("Keys", data.Key)
	sf.validateField("Tags", data.Tags)

	// Connection fields
	sf.validateField("ConnectTimeout", data.ConnectTimeout)
	sf.validateField("ConnectionAttempts", data.ConnectionAttempts)
	sf.validateField("ServerAliveInterval", data.ServerAliveInterval)
	sf.validateField("ServerAliveCountMax", data.ServerAliveCountMax)
	sf.validateField("IPQoS", data.IPQoS)
	sf.validateField("BindAddress", data.BindAddress)

	// Port forwarding fields
	sf.validateField("LocalForward", data.LocalForward)
	sf.validateField("RemoteForward", data.RemoteForward)
	sf.validateField("DynamicForward", data.DynamicForward)

	// Authentication fields
	sf.validateField("NumberOfPasswordPrompts", data.NumberOfPasswordPrompts)

	// Advanced fields
	sf.validateField("CanonicalizeMaxDots", data.CanonicalizeMaxDots)
	sf.validateField("EscapeChar", data.EscapeChar)

	// Security fields
	sf.validateField("UserKnownHostsFile", data.UserKnownHostsFile)

	return !sf.validation.HasErrors()
}

// getDefaultValues returns default form values based on mode
func (sf *ServerForm) getDefaultValues() ServerFormData {
	if sf.original == nil {
		return ServerFormData{}
	}
	portText := ""
	if sf.original.Port > 0 {
		portText = fmt.Sprint(sf.original.Port)
	}
	return ServerFormData{
		Alias:                sf.original.Alias,
		Host:                 sf.original.Host,
		User:                 sf.original.User,
		Port:                 portText,
		Key:                  strings.Join(sf.original.IdentityFiles, ", "),
		Tags:                 strings.Join(sf.original.Tags, ", "),
		ProxyJump:            sf.original.ProxyJump,
		ProxyCommand:         sf.original.ProxyCommand,
		RemoteCommand:        sf.original.RemoteCommand,
		RequestTTY:           sf.original.RequestTTY,
		SessionType:          sf.original.SessionType,
		ConnectTimeout:       sf.original.ConnectTimeout,
		ConnectionAttempts:   sf.original.ConnectionAttempts,
		BindAddress:          sf.original.BindAddress,
		BindInterface:        sf.original.BindInterface,
		AddressFamily:        sf.original.AddressFamily,
		ExitOnForwardFailure: sf.original.ExitOnForwardFailure,
		IPQoS:                sf.original.IPQoS,
		// Hostname canonicalization
		CanonicalizeHostname:        sf.original.CanonicalizeHostname,
		CanonicalDomains:            sf.original.CanonicalDomains,
		CanonicalizeFallbackLocal:   sf.original.CanonicalizeFallbackLocal,
		CanonicalizeMaxDots:         sf.original.CanonicalizeMaxDots,
		CanonicalizePermittedCNAMEs: sf.original.CanonicalizePermittedCNAMEs,
		GatewayPorts:                sf.original.GatewayPorts,
		LocalForward:                strings.Join(sf.original.LocalForward, ", "),
		RemoteForward:               strings.Join(sf.original.RemoteForward, ", "),
		DynamicForward:              strings.Join(sf.original.DynamicForward, ", "),
		ClearAllForwardings:         sf.original.ClearAllForwardings,
		// Public key
		PubkeyAuthentication: sf.original.PubkeyAuthentication,
		IdentitiesOnly:       sf.original.IdentitiesOnly,
		// SSH Agent
		AddKeysToAgent: sf.original.AddKeysToAgent,
		IdentityAgent:  sf.original.IdentityAgent,
		// Password & Interactive
		PasswordAuthentication:       sf.original.PasswordAuthentication,
		KbdInteractiveAuthentication: sf.original.KbdInteractiveAuthentication,
		NumberOfPasswordPrompts:      sf.original.NumberOfPasswordPrompts,
		// Advanced
		PreferredAuthentications:    sf.original.PreferredAuthentications,
		ForwardAgent:                sf.original.ForwardAgent,
		ForwardX11:                  sf.original.ForwardX11,
		ForwardX11Trusted:           sf.original.ForwardX11Trusted,
		ControlMaster:               sf.original.ControlMaster,
		ControlPath:                 sf.original.ControlPath,
		ControlPersist:              sf.original.ControlPersist,
		ServerAliveInterval:         sf.original.ServerAliveInterval,
		ServerAliveCountMax:         sf.original.ServerAliveCountMax,
		Compression:                 sf.original.Compression,
		TCPKeepAlive:                sf.original.TCPKeepAlive,
		BatchMode:                   sf.original.BatchMode,
		StrictHostKeyChecking:       sf.original.StrictHostKeyChecking,
		CheckHostIP:                 sf.original.CheckHostIP,
		FingerprintHash:             sf.original.FingerprintHash,
		UserKnownHostsFile:          sf.original.UserKnownHostsFile,
		HostKeyAlgorithms:           sf.original.HostKeyAlgorithms,
		PubkeyAcceptedAlgorithms:    sf.original.PubkeyAcceptedAlgorithms,
		HostbasedAcceptedAlgorithms: sf.original.HostbasedAcceptedAlgorithms,
		MACs:                        sf.original.MACs,
		Ciphers:                     sf.original.Ciphers,
		KexAlgorithms:               sf.original.KexAlgorithms,
		VerifyHostKeyDNS:            sf.original.VerifyHostKeyDNS,
		UpdateHostKeys:              sf.original.UpdateHostKeys,
		HashKnownHosts:              sf.original.HashKnownHosts,
		VisualHostKey:               sf.original.VisualHostKey,
		LocalCommand:                sf.original.LocalCommand,
		PermitLocalCommand:          sf.original.PermitLocalCommand,
		EscapeChar:                  sf.original.EscapeChar,
		SendEnv:                     strings.Join(sf.original.SendEnv, ", "),
		SetEnv:                      formatSetEnvList(sf.original.SetEnv),
		LogLevel:                    sf.original.LogLevel,
	}
}

// createBasicForm creates the Basic configuration tab
func (sf *ServerForm) createBasicForm(defaultValues ServerFormData) {
	form := tview.NewForm()

	sf.addValidatedInputField(form, "Alias:", "Alias", defaultValues.Alias, 20, GetFieldPlaceholder("Alias"))
	sf.addValidatedInputField(form, "Host/IP:", "Host", defaultValues.Host, 20, GetFieldPlaceholder("Host"))
	sf.addValidatedInputField(form, "User:", "User", defaultValues.User, 20, GetFieldPlaceholder("User"))
	sf.addValidatedInputField(form, "Port:", "Port", defaultValues.Port, 20, GetFieldPlaceholder("Port"))

	keysField := sf.addValidatedInputField(form, "Keys:", "Keys", defaultValues.Key, 40, GetFieldPlaceholder("Keys"))
	keysField.SetAutocompleteFunc(sf.createSSHKeyAutocomplete())

	sf.addValidatedInputField(form, "Tags:", "Tags", defaultValues.Tags, 30, GetFieldPlaceholder("Tags"))

	sf.finishTabForm("Basic", form, true)
}

// createConnectionForm creates the Connection & Proxy tab
func (sf *ServerForm) createConnectionForm(defaultValues ServerFormData) {
	form := tview.NewForm()

	addSectionHeader(form, "Proxy & Command")
	sf.addInputFieldWithHelp(form, "ProxyJump:", "ProxyJump", defaultValues.ProxyJump, 40, GetFieldPlaceholder("ProxyJump"))
	sf.addInputFieldWithHelp(form, "ProxyCommand:", "ProxyCommand", defaultValues.ProxyCommand, 40, GetFieldPlaceholder("ProxyCommand"))
	sf.addInputFieldWithHelp(form, "RemoteCommand:", "RemoteCommand", defaultValues.RemoteCommand, 40, GetFieldPlaceholder("RemoteCommand"))
	sf.addDropDownWithHelp(form, "RequestTTY:", "RequestTTY", []string{"", "yes", "no", "force", "auto"}, defaultValues.RequestTTY)
	sf.addDropDownWithHelp(form, "SessionType:", "SessionType", []string{"", "none (-N)", "subsystem (-s)", "default"}, defaultValues.SessionType)

	addSectionHeader(form, "Connection Settings")
	sf.addValidatedInputField(form, "ConnectTimeout:", "ConnectTimeout", defaultValues.ConnectTimeout, 10, GetFieldPlaceholder("ConnectTimeout"))
	sf.addValidatedInputField(form, "ConnectionAttempts:", "ConnectionAttempts", defaultValues.ConnectionAttempts, 10, GetFieldPlaceholder("ConnectionAttempts"))
	sf.addValidatedInputField(form, "IPQoS:", "IPQoS", defaultValues.IPQoS, 20, GetFieldPlaceholder("IPQoS"))
	sf.addDropDownWithHelp(form, "BatchMode:", "BatchMode", []string{"", "yes", "no"}, defaultValues.BatchMode)

	addSectionHeader(form, "Bind Options")
	sf.addValidatedInputField(form, "BindAddress:", "BindAddress", defaultValues.BindAddress, 40, GetFieldPlaceholder("BindAddress"))
	interfaceOptions := append([]string{""}, GetNetworkInterfaces()...)
	sf.addDropDownWithHelp(form, "BindInterface:", "BindInterface", interfaceOptions, defaultValues.BindInterface)
	sf.addDropDownWithHelp(form, "AddressFamily:", "AddressFamily", []string{"", "any", "inet", "inet6"}, defaultValues.AddressFamily)

	addSectionHeader(form, "Hostname Canonicalization")
	sf.addDropDownWithHelp(form, "CanonicalizeHostname:", "CanonicalizeHostname", []string{"", "yes", "no", "always"}, defaultValues.CanonicalizeHostname)
	sf.addInputFieldWithHelp(form, "CanonicalDomains:", "CanonicalDomains", defaultValues.CanonicalDomains, 40, GetFieldPlaceholder("CanonicalDomains"))
	sf.addDropDownWithHelp(form, "CanonicalizeFallbackLocal:", "CanonicalizeFallbackLocal", []string{"", "yes", "no"}, defaultValues.CanonicalizeFallbackLocal)
	sf.addValidatedInputField(form, "CanonicalizeMaxDots:", "CanonicalizeMaxDots", defaultValues.CanonicalizeMaxDots, 10, GetFieldPlaceholder("CanonicalizeMaxDots"))
	sf.addInputFieldWithHelp(form, "CanonicalizePermittedCNAMEs:", "CanonicalizePermittedCNAMEs", defaultValues.CanonicalizePermittedCNAMEs, 40, GetFieldPlaceholder("CanonicalizePermittedCNAMEs"))

	addSectionHeader(form, "Keep-Alive")
	sf.addValidatedInputField(form, "ServerAliveInterval:", "ServerAliveInterval", defaultValues.ServerAliveInterval, 10, GetFieldPlaceholder("ServerAliveInterval"))
	sf.addValidatedInputField(form, "ServerAliveCountMax:", "ServerAliveCountMax", defaultValues.ServerAliveCountMax, 10, GetFieldPlaceholder("ServerAliveCountMax"))
	sf.addDropDownWithHelp(form, "Compression:", "Compression", []string{"", "yes", "no"}, defaultValues.Compression)
	sf.addDropDownWithHelp(form, "TCPKeepAlive:", "TCPKeepAlive", []string{"", "yes", "no"}, defaultValues.TCPKeepAlive)

	addSectionHeader(form, "Multiplexing")
	sf.addDropDownWithHelp(form, "ControlMaster:", "ControlMaster", []string{"", "yes", "no", "auto", "ask", "autoask"}, defaultValues.ControlMaster)
	sf.addInputFieldWithHelp(form, "ControlPath:", "ControlPath", defaultValues.ControlPath, 40, GetFieldPlaceholder("ControlPath"))
	sf.addInputFieldWithHelp(form, "ControlPersist:", "ControlPersist", defaultValues.ControlPersist, 20, GetFieldPlaceholder("ControlPersist"))

	sf.finishTabForm("Connection", form, false)
}

// createForwardingForm creates the Port Forwarding tab
func (sf *ServerForm) createForwardingForm(defaultValues ServerFormData) {
	form := tview.NewForm()

	addSectionHeader(form, "Port Forwarding")
	sf.addValidatedInputField(form, "LocalForward:", "LocalForward", defaultValues.LocalForward, 40, GetFieldPlaceholder("LocalForward"))
	sf.addValidatedInputField(form, "RemoteForward:", "RemoteForward", defaultValues.RemoteForward, 40, GetFieldPlaceholder("RemoteForward"))
	sf.addValidatedInputField(form, "DynamicForward:", "DynamicForward", defaultValues.DynamicForward, 40, GetFieldPlaceholder("DynamicForward"))
	sf.addDropDownWithHelp(form, "ClearAllForwardings:", "ClearAllForwardings", []string{"", "yes", "no"}, defaultValues.ClearAllForwardings)
	sf.addDropDownWithHelp(form, "ExitOnForwardFailure:", "ExitOnForwardFailure", []string{"", "yes", "no"}, defaultValues.ExitOnForwardFailure)
	sf.addDropDownWithHelp(form, "GatewayPorts:", "GatewayPorts", []string{"", "yes", "no", "clientspecified"}, defaultValues.GatewayPorts)

	addSectionHeader(form, "Agent & X11 Forwarding")
	sf.addDropDownWithHelp(form, "ForwardAgent:", "ForwardAgent", []string{"", "yes", "no"}, defaultValues.ForwardAgent)
	sf.addDropDownWithHelp(form, "ForwardX11:", "ForwardX11", []string{"", "yes", "no"}, defaultValues.ForwardX11)
	sf.addDropDownWithHelp(form, "ForwardX11Trusted:", "ForwardX11Trusted", []string{"", "yes", "no"}, defaultValues.ForwardX11Trusted)

	sf.finishTabForm("Forwarding", form, false)
}

// Algorithm suggestions for autocomplete
var (
	pubkeyAlgorithms = []string{
		"ssh-ed25519", "ssh-ed25519-cert-v01@openssh.com",
		"sk-ssh-ed25519@openssh.com", "sk-ssh-ed25519-cert-v01@openssh.com",
		"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"ecdsa-sha2-nistp256-cert-v01@openssh.com",
		"ecdsa-sha2-nistp384-cert-v01@openssh.com",
		"ecdsa-sha2-nistp521-cert-v01@openssh.com",
		"sk-ecdsa-sha2-nistp256@openssh.com",
		"sk-ecdsa-sha2-nistp256-cert-v01@openssh.com",
		"rsa-sha2-512", "rsa-sha2-256",
		"rsa-sha2-512-cert-v01@openssh.com",
		"rsa-sha2-256-cert-v01@openssh.com",
		"ssh-rsa", "ssh-rsa-cert-v01@openssh.com",
		"ssh-dss", "ssh-dss-cert-v01@openssh.com",
	}

	cipherAlgorithms = []string{
		"aes128-ctr", "aes192-ctr", "aes256-ctr",
		"aes128-gcm@openssh.com", "aes256-gcm@openssh.com",
		"chacha20-poly1305@openssh.com",
		"aes128-cbc", "aes192-cbc", "aes256-cbc", "3des-cbc",
	}

	macAlgorithms = []string{
		"hmac-sha2-256", "hmac-sha2-512",
		"hmac-sha2-256-etm@openssh.com", "hmac-sha2-512-etm@openssh.com",
		"umac-64@openssh.com", "umac-128@openssh.com",
		"umac-64-etm@openssh.com", "umac-128-etm@openssh.com",
		"hmac-sha1", "hmac-sha1-96",
		"hmac-sha1-etm@openssh.com", "hmac-sha1-96-etm@openssh.com",
		"hmac-md5", "hmac-md5-96",
		"hmac-md5-etm@openssh.com", "hmac-md5-96-etm@openssh.com",
	}

	kexAlgorithms = []string{
		"curve25519-sha256", "curve25519-sha256@libssh.org",
		"ecdh-sha2-nistp256", "ecdh-sha2-nistp384", "ecdh-sha2-nistp521",
		"diffie-hellman-group-exchange-sha256",
		"diffie-hellman-group16-sha512", "diffie-hellman-group18-sha512",
		"diffie-hellman-group14-sha256", "diffie-hellman-group14-sha1",
		"diffie-hellman-group-exchange-sha1",
		"diffie-hellman-group1-sha1",
	}

	hostKeyAlgorithms = []string{
		"ssh-ed25519", "ssh-ed25519-cert-v01@openssh.com",
		"sk-ssh-ed25519@openssh.com", "sk-ssh-ed25519-cert-v01@openssh.com",
		"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"ecdsa-sha2-nistp256-cert-v01@openssh.com",
		"ecdsa-sha2-nistp384-cert-v01@openssh.com",
		"ecdsa-sha2-nistp521-cert-v01@openssh.com",
		"rsa-sha2-512", "rsa-sha2-256",
		"rsa-sha2-512-cert-v01@openssh.com",
		"rsa-sha2-256-cert-v01@openssh.com",
		"ssh-rsa", "ssh-rsa-cert-v01@openssh.com",
		"ssh-dss", "ssh-dss-cert-v01@openssh.com",
	}
)

// createAuthenticationForm creates the Authentication tab
func (sf *ServerForm) createAuthenticationForm(defaultValues ServerFormData) {
	form := tview.NewForm()

	addSectionHeader(form, "Public Key Authentication")
	sf.addDropDownWithHelp(form, "PubkeyAuthentication:", "PubkeyAuthentication", []string{"", "yes", "no"}, defaultValues.PubkeyAuthentication)
	sf.addDropDownWithHelp(form, "IdentitiesOnly:", "IdentitiesOnly", []string{"", "yes", "no"}, defaultValues.IdentitiesOnly)

	addSectionHeader(form, "SSH Agent")
	sf.addDropDownWithHelp(form, "AddKeysToAgent:", "AddKeysToAgent", []string{"", "yes", "no", "ask", "confirm"}, defaultValues.AddKeysToAgent)
	sf.addInputFieldWithHelp(form, "IdentityAgent:", "IdentityAgent", defaultValues.IdentityAgent, 40, GetFieldPlaceholder("IdentityAgent"))

	addSectionHeader(form, "Password & Interactive")
	sf.addDropDownWithHelp(form, "PasswordAuthentication:", "PasswordAuthentication", []string{"", "yes", "no"}, defaultValues.PasswordAuthentication)
	sf.addDropDownWithHelp(form, "KbdInteractiveAuthentication:", "KbdInteractiveAuthentication", []string{"", "yes", "no"}, defaultValues.KbdInteractiveAuthentication)
	sf.addValidatedInputField(form, "NumberOfPasswordPrompts:", "NumberOfPasswordPrompts", defaultValues.NumberOfPasswordPrompts, 10, GetFieldPlaceholder("NumberOfPasswordPrompts"))

	addSectionHeader(form, "Advanced")
	sf.addInputFieldWithHelp(form, "PreferredAuthentications:", "PreferredAuthentications", defaultValues.PreferredAuthentications, 40, GetFieldPlaceholder("PreferredAuthentications"))

	pubkeyAlgField := sf.addInputFieldWithHelp(form, "PubkeyAcceptedAlgorithms:", "PubkeyAcceptedAlgorithms", defaultValues.PubkeyAcceptedAlgorithms, 40, GetFieldPlaceholder("PubkeyAcceptedAlgorithms"))
	pubkeyAlgField.SetAutocompleteFunc(sf.createAlgorithmAutocomplete(pubkeyAlgorithms))

	hostbasedAlgField := sf.addInputFieldWithHelp(form, "HostbasedAcceptedAlgorithms:", "HostbasedAcceptedAlgorithms", defaultValues.HostbasedAcceptedAlgorithms, 40, GetFieldPlaceholder("HostbasedAcceptedAlgorithms"))
	hostbasedAlgField.SetAutocompleteFunc(sf.createAlgorithmAutocomplete(pubkeyAlgorithms))

	sf.finishTabForm("Authentication", form, false)
}

// createAdvancedForm creates the Advanced settings tab
func (sf *ServerForm) createAdvancedForm(defaultValues ServerFormData) {
	form := tview.NewForm()

	addSectionHeader(form, "Security")
	sf.addDropDownWithHelp(form, "StrictHostKeyChecking:", "StrictHostKeyChecking", []string{"", "yes", "no", "ask", "accept-new"}, defaultValues.StrictHostKeyChecking)
	sf.addDropDownWithHelp(form, "CheckHostIP:", "CheckHostIP", []string{"", "yes", "no"}, defaultValues.CheckHostIP)
	sf.addDropDownWithHelp(form, "FingerprintHash:", "FingerprintHash", []string{"", "md5", "sha256"}, defaultValues.FingerprintHash)
	sf.addDropDownWithHelp(form, "VerifyHostKeyDNS:", "VerifyHostKeyDNS", []string{"", "yes", "no", "ask"}, defaultValues.VerifyHostKeyDNS)
	sf.addDropDownWithHelp(form, "UpdateHostKeys:", "UpdateHostKeys", []string{"", "yes", "no", "ask"}, defaultValues.UpdateHostKeys)
	sf.addDropDownWithHelp(form, "HashKnownHosts:", "HashKnownHosts", []string{"", "yes", "no"}, defaultValues.HashKnownHosts)
	sf.addDropDownWithHelp(form, "VisualHostKey:", "VisualHostKey", []string{"", "yes", "no"}, defaultValues.VisualHostKey)

	knownHostsField := sf.addValidatedInputField(form, "UserKnownHostsFile:", "UserKnownHostsFile", defaultValues.UserKnownHostsFile, 40, GetFieldPlaceholder("UserKnownHostsFile"))
	knownHostsField.SetAutocompleteFunc(sf.createKnownHostsAutocomplete())

	addSectionHeader(form, "Cryptography")
	ciphersField := sf.addInputFieldWithHelp(form, "Ciphers:", "Ciphers", defaultValues.Ciphers, 40, GetFieldPlaceholder("Ciphers"))
	ciphersField.SetAutocompleteFunc(sf.createAlgorithmAutocomplete(cipherAlgorithms))

	macsField := sf.addInputFieldWithHelp(form, "MACs:", "MACs", defaultValues.MACs, 40, GetFieldPlaceholder("MACs"))
	macsField.SetAutocompleteFunc(sf.createAlgorithmAutocomplete(macAlgorithms))

	kexField := sf.addInputFieldWithHelp(form, "KexAlgorithms:", "KexAlgorithms", defaultValues.KexAlgorithms, 40, GetFieldPlaceholder("KexAlgorithms"))
	kexField.SetAutocompleteFunc(sf.createAlgorithmAutocomplete(kexAlgorithms))

	hostKeyField := sf.addInputFieldWithHelp(form, "HostKeyAlgorithms:", "HostKeyAlgorithms", defaultValues.HostKeyAlgorithms, 40, GetFieldPlaceholder("HostKeyAlgorithms"))
	hostKeyField.SetAutocompleteFunc(sf.createAlgorithmAutocomplete(hostKeyAlgorithms))

	addSectionHeader(form, "Command Execution")
	sf.addInputFieldWithHelp(form, "LocalCommand:", "LocalCommand", defaultValues.LocalCommand, 40, GetFieldPlaceholder("LocalCommand"))
	sf.addDropDownWithHelp(form, "PermitLocalCommand:", "PermitLocalCommand", []string{"", "yes", "no"}, defaultValues.PermitLocalCommand)
	sf.addValidatedInputField(form, "EscapeChar:", "EscapeChar", defaultValues.EscapeChar, 10, GetFieldPlaceholder("EscapeChar"))

	addSectionHeader(form, "Environment")
	sf.addInputFieldWithHelp(form, "SendEnv:", "SendEnv", defaultValues.SendEnv, 40, GetFieldPlaceholder("SendEnv"))
	sf.addInputFieldWithHelp(form, "SetEnv:", "SetEnv", defaultValues.SetEnv, 40, GetFieldPlaceholder("SetEnv"))

	addSectionHeader(form, "Debugging")
	sf.addDropDownWithHelp(form, "LogLevel:", "LogLevel", []string{"", "QUIET", "FATAL", "ERROR", "INFO", "VERBOSE", "DEBUG", "DEBUG1", "DEBUG2", "DEBUG3"}, defaultValues.LogLevel)

	sf.finishTabForm("Advanced", form, false)
}

type ServerFormData struct {
	Alias string
	Host  string
	User  string
	Port  string
	Key   string
	Tags  string

	// Connection and proxy settings
	ProxyJump            string
	ProxyCommand         string
	RemoteCommand        string
	RequestTTY           string
	SessionType          string
	ConnectTimeout       string
	ConnectionAttempts   string
	BindAddress          string
	BindInterface        string
	AddressFamily        string
	ExitOnForwardFailure string
	IPQoS                string
	// Hostname canonicalization
	CanonicalizeHostname        string
	CanonicalDomains            string
	CanonicalizeFallbackLocal   string
	CanonicalizeMaxDots         string
	CanonicalizePermittedCNAMEs string

	// Port forwarding
	LocalForward        string
	RemoteForward       string
	DynamicForward      string
	ClearAllForwardings string
	GatewayPorts        string

	// Authentication and key management
	// Public key
	PubkeyAuthentication string
	IdentitiesOnly       string
	// SSH Agent
	AddKeysToAgent string
	IdentityAgent  string
	// Password & Interactive
	PasswordAuthentication       string
	KbdInteractiveAuthentication string
	NumberOfPasswordPrompts      string
	// Advanced
	PreferredAuthentications string

	// Agent and X11 forwarding
	ForwardAgent      string
	ForwardX11        string
	ForwardX11Trusted string

	// Connection multiplexing
	ControlMaster  string
	ControlPath    string
	ControlPersist string

	// Connection reliability
	ServerAliveInterval string
	ServerAliveCountMax string
	Compression         string
	TCPKeepAlive        string
	BatchMode           string

	// Security settings
	StrictHostKeyChecking       string
	CheckHostIP                 string
	FingerprintHash             string
	UserKnownHostsFile          string
	HostKeyAlgorithms           string
	PubkeyAcceptedAlgorithms    string
	HostbasedAcceptedAlgorithms string
	MACs                        string
	Ciphers                     string
	KexAlgorithms               string
	VerifyHostKeyDNS            string
	UpdateHostKeys              string
	HashKnownHosts              string
	VisualHostKey               string

	// Command execution
	LocalCommand       string
	PermitLocalCommand string
	EscapeChar         string

	// Environment settings
	SendEnv string
	SetEnv  string

	// Debugging settings
	LogLevel string
}

func (sf *ServerForm) getFormData() ServerFormData {
	getFieldText := func(fieldName string) string {
		if field, ok := sf.inputs[fieldName]; ok {
			return strings.TrimSpace(field.GetText())
		}
		return ""
	}

	getDropdownValue := func(fieldName string) string {
		if dropdown, ok := sf.dropdowns[fieldName]; ok {
			_, text := dropdown.GetCurrentOption()
			return parseOptionValue(text)
		}
		return ""
	}

	return ServerFormData{
		Alias: getFieldText("Alias"),
		Host:  getFieldText("Host"),
		User:  getFieldText("User"),
		Port:  getFieldText("Port"),
		Key:   getFieldText("Keys"),
		Tags:  getFieldText("Tags"),
		// Connection and proxy settings
		ProxyJump:                   getFieldText("ProxyJump"),
		ProxyCommand:                getFieldText("ProxyCommand"),
		RemoteCommand:               getFieldText("RemoteCommand"),
		RequestTTY:                  getDropdownValue("RequestTTY"),
		SessionType:                 sf.parseSessionType(getDropdownValue("SessionType")),
		ConnectTimeout:              getFieldText("ConnectTimeout"),
		ConnectionAttempts:          getFieldText("ConnectionAttempts"),
		BindAddress:                 getFieldText("BindAddress"),
		BindInterface:               getDropdownValue("BindInterface"),
		AddressFamily:               getDropdownValue("AddressFamily"),
		ExitOnForwardFailure:        getDropdownValue("ExitOnForwardFailure"),
		IPQoS:                       getFieldText("IPQoS"),
		CanonicalizeHostname:        getDropdownValue("CanonicalizeHostname"),
		CanonicalDomains:            getFieldText("CanonicalDomains"),
		CanonicalizeFallbackLocal:   getDropdownValue("CanonicalizeFallbackLocal"),
		CanonicalizeMaxDots:         getFieldText("CanonicalizeMaxDots"),
		CanonicalizePermittedCNAMEs: getFieldText("CanonicalizePermittedCNAMEs"),
		// Port forwarding
		LocalForward:        getFieldText("LocalForward"),
		RemoteForward:       getFieldText("RemoteForward"),
		DynamicForward:      getFieldText("DynamicForward"),
		ClearAllForwardings: getDropdownValue("ClearAllForwardings"),
		GatewayPorts:        getDropdownValue("GatewayPorts"),
		// Authentication and key management
		PubkeyAuthentication:         getDropdownValue("PubkeyAuthentication"),
		IdentitiesOnly:               getDropdownValue("IdentitiesOnly"),
		AddKeysToAgent:               getDropdownValue("AddKeysToAgent"),
		IdentityAgent:                getFieldText("IdentityAgent"),
		PasswordAuthentication:       getDropdownValue("PasswordAuthentication"),
		KbdInteractiveAuthentication: getDropdownValue("KbdInteractiveAuthentication"),
		NumberOfPasswordPrompts:      getFieldText("NumberOfPasswordPrompts"),
		PreferredAuthentications:     getFieldText("PreferredAuthentications"),
		// Agent and X11 forwarding
		ForwardAgent:      getDropdownValue("ForwardAgent"),
		ForwardX11:        getDropdownValue("ForwardX11"),
		ForwardX11Trusted: getDropdownValue("ForwardX11Trusted"),
		// Connection multiplexing
		ControlMaster:  getDropdownValue("ControlMaster"),
		ControlPath:    getFieldText("ControlPath"),
		ControlPersist: getFieldText("ControlPersist"),
		// Connection reliability settings
		ServerAliveInterval: getFieldText("ServerAliveInterval"),
		ServerAliveCountMax: getFieldText("ServerAliveCountMax"),
		Compression:         getDropdownValue("Compression"),
		TCPKeepAlive:        getDropdownValue("TCPKeepAlive"),
		BatchMode:           getDropdownValue("BatchMode"),
		// Security settings
		StrictHostKeyChecking:       getDropdownValue("StrictHostKeyChecking"),
		UserKnownHostsFile:          getFieldText("UserKnownHostsFile"),
		HostKeyAlgorithms:           getFieldText("HostKeyAlgorithms"),
		PubkeyAcceptedAlgorithms:    getFieldText("PubkeyAcceptedAlgorithms"),
		HostbasedAcceptedAlgorithms: getFieldText("HostbasedAcceptedAlgorithms"),
		CheckHostIP:                 getDropdownValue("CheckHostIP"),
		FingerprintHash:             getDropdownValue("FingerprintHash"),
		MACs:                        getFieldText("MACs"),
		Ciphers:                     getFieldText("Ciphers"),
		KexAlgorithms:               getFieldText("KexAlgorithms"),
		VerifyHostKeyDNS:            getDropdownValue("VerifyHostKeyDNS"),
		UpdateHostKeys:              getDropdownValue("UpdateHostKeys"),
		HashKnownHosts:              getDropdownValue("HashKnownHosts"),
		VisualHostKey:               getDropdownValue("VisualHostKey"),
		// Command execution
		LocalCommand:       getFieldText("LocalCommand"),
		PermitLocalCommand: getDropdownValue("PermitLocalCommand"),
		EscapeChar:         getFieldText("EscapeChar"),
		// Environment settings
		SendEnv: getFieldText("SendEnv"),
		SetEnv:  getFieldText("SetEnv"),
		// Debugging settings
		LogLevel: getDropdownValue("LogLevel"),
	}
}

// parseSessionType converts dropdown display value to actual value
func (sf *ServerForm) parseSessionType(value string) string {
	switch value {
	case "none (-N)":
		return sessionTypeNone
	case "subsystem (-s)":
		return sessionTypeSubsystem
	case "default":
		return sessionTypeDefault
	default:
		return value
	}
}

// handleSave validates and saves the form, returns true if successful
func (sf *ServerForm) handleSave() bool {
	// First validate all fields with the new validation system
	if !sf.validateAllFields() {
		// Show validation errors
		if sf.app != nil {
			errors := sf.validation.GetAllErrors()
			if len(errors) > 0 {
				// Limit the number of errors to display to prevent overflow
				maxErrorsToShow := 5
				truncated := false
				if len(errors) > maxErrorsToShow {
					errors = errors[:maxErrorsToShow]
					truncated = true
				}

				// Build error message
				errorMsg := fmt.Sprintf("Validation failed (%d error%s):\n\n",
					sf.validation.GetErrorCount(),
					func() string {
						if sf.validation.GetErrorCount() == 1 {
							return ""
						}
						return "s"
					}())

				for i, err := range errors {
					errorMsg += fmt.Sprintf("%d. %s\n", i+1, err)
				}

				if truncated {
					errorMsg += fmt.Sprintf("\n... and %d more error%s",
						sf.validation.GetErrorCount()-maxErrorsToShow,
						func() string {
							if sf.validation.GetErrorCount()-maxErrorsToShow == 1 {
								return ""
							}
							return "s"
						}())
				}

				showAppErrorModal(sf.app, errorMsg, "OK", func() {
					sf.app.SetRoot(sf.Flex, true)
				})
			}
		}
		return false // Validation failed
	}

	data := sf.getFormData()

	// Reset title and border (validation already done above)
	sf.formPanel.SetTitle(" " + sf.titleForMode() + " ")
	sf.formPanel.SetBorderColor(CurrentTheme.Border)

	server := sf.dataToServer(data)
	if sf.onSave != nil {
		original := sf.original
		if sf.mode == ServerFormAdd {
			original = nil // A prefilled Add form always creates a new entry.
		}
		sf.onSave(server, original)
	}
	return true // Save successful
}

func (sf *ServerForm) handleCancel() {
	// Check if there are unsaved changes
	if sf.hasUnsavedChanges() {
		// If app reference is available, show confirmation dialog
		if sf.app != nil {
			modal := tview.NewModal().
				SetText("You have unsaved changes. Are you sure you want to exit?").
				AddButtons([]string{"[::bu]S[-:-:-]ave", "[::bu]D[-:-:-]iscard", "[::bu]C[-:-:-]ancel"}).
				SetDoneFunc(func(buttonIndex int, buttonLabel string) {
					switch buttonIndex {
					case 0: // Save
						// handleSave displays its own validation error modal on failure
						// or invokes onSave on success.
						sf.handleSave()
					case 1: // Discard
						if sf.onCancel != nil {
							sf.onCancel()
						}
					default: // Cancel button (2) or Escape (-1)
						// Restore the form view
						sf.app.SetRoot(sf.Flex, true)
					}
				})

			// Set up keyboard shortcuts for the modal
			modal.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
				switch event.Rune() {
				case 's', 'S':
					sf.handleSave()
					return nil
				case 'd', 'D':
					if sf.onCancel != nil {
						sf.onCancel()
					}
					return nil
				case 'c', 'C':
					sf.app.SetRoot(sf.Flex, true)
					return nil
				}
				return event
			})

			// Show modal
			sf.app.SetRoot(modal, true)
		} else if sf.onCancel != nil {
			// No app reference, fallback to direct cancel (shouldn't happen in normal use)
			sf.onCancel()
		}
	} else {
		// No unsaved changes, just exit
		if sf.onCancel != nil {
			sf.onCancel()
		}
	}
}

// hasUnsavedChanges checks if current form data differs from the initial rendered state.
func (sf *ServerForm) hasUnsavedChanges() bool {
	return sf.getFormData() != sf.initialData
}

func formatSetEnvList(items []string) string {
	if len(items) == 0 {
		return ""
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if strings.ContainsAny(item, " \t\"'\\") {
			escaped := strings.ReplaceAll(item, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			out = append(out, `"`+escaped+`"`)
		} else {
			out = append(out, item)
		}
	}
	return strings.Join(out, " ")
}

func parseSetEnvList(input string) []string {
	var result []string
	var cur strings.Builder
	inToken := false
	var quote byte

	for i := 0; i < len(input); i++ {
		ch := input[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
				continue
			}
			if quote == '"' && ch == '\\' && i+1 < len(input) && (input[i+1] == '"' || input[i+1] == '\\') {
				i++
				cur.WriteByte(input[i])
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case ' ', '\t':
			if inToken {
				result = append(result, cur.String())
				cur.Reset()
				inToken = false
			}
		case '"', '\'':
			quote = ch
			inToken = true
		case '\\':
			if i+1 < len(input) && strings.ContainsRune(" \t\"'\\", rune(input[i+1])) {
				i++
				cur.WriteByte(input[i])
			} else {
				cur.WriteByte(ch)
			}
			inToken = true
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inToken {
		result = append(result, cur.String())
	}
	return result
}

func (sf *ServerForm) dataToServer(data ServerFormData) domain.Server {
	port := 0
	if data.Port != "" {
		if n, err := strconv.Atoi(data.Port); err == nil && n > 0 {
			port = n
		}
	}

	splitComma := func(s string) []string {
		if s == "" {
			return nil
		}
		var result []string
		for _, item := range strings.Split(s, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				result = append(result, trimmed)
			}
		}
		return result
	}

	server := domain.Server{
		Alias:                       data.Alias,
		Host:                        data.Host,
		User:                        data.User,
		Port:                        port,
		IdentityFiles:               splitComma(data.Key),
		Tags:                        splitComma(data.Tags),
		ProxyJump:                   data.ProxyJump,
		ProxyCommand:                data.ProxyCommand,
		RemoteCommand:               data.RemoteCommand,
		RequestTTY:                  data.RequestTTY,
		SessionType:                 data.SessionType,
		ConnectTimeout:              data.ConnectTimeout,
		ConnectionAttempts:          data.ConnectionAttempts,
		BindAddress:                 data.BindAddress,
		BindInterface:               data.BindInterface,
		AddressFamily:               data.AddressFamily,
		ExitOnForwardFailure:        data.ExitOnForwardFailure,
		IPQoS:                       data.IPQoS,
		CanonicalizeHostname:        data.CanonicalizeHostname,
		CanonicalDomains:            data.CanonicalDomains,
		CanonicalizeFallbackLocal:   data.CanonicalizeFallbackLocal,
		CanonicalizeMaxDots:         data.CanonicalizeMaxDots,
		CanonicalizePermittedCNAMEs: data.CanonicalizePermittedCNAMEs,
		GatewayPorts:                data.GatewayPorts,
		LocalForward:                splitComma(data.LocalForward),
		RemoteForward:               splitComma(data.RemoteForward),
		DynamicForward:              splitComma(data.DynamicForward),
		ClearAllForwardings:         data.ClearAllForwardings,
		// Public key
		PubkeyAuthentication: data.PubkeyAuthentication,
		IdentitiesOnly:       data.IdentitiesOnly,
		// SSH Agent
		AddKeysToAgent: data.AddKeysToAgent,
		IdentityAgent:  data.IdentityAgent,
		// Password & Interactive
		PasswordAuthentication:       data.PasswordAuthentication,
		KbdInteractiveAuthentication: data.KbdInteractiveAuthentication,
		NumberOfPasswordPrompts:      data.NumberOfPasswordPrompts,
		// Advanced
		PreferredAuthentications:    data.PreferredAuthentications,
		ForwardAgent:                data.ForwardAgent,
		ForwardX11:                  data.ForwardX11,
		ForwardX11Trusted:           data.ForwardX11Trusted,
		ControlMaster:               data.ControlMaster,
		ControlPath:                 data.ControlPath,
		ControlPersist:              data.ControlPersist,
		ServerAliveInterval:         data.ServerAliveInterval,
		ServerAliveCountMax:         data.ServerAliveCountMax,
		Compression:                 data.Compression,
		TCPKeepAlive:                data.TCPKeepAlive,
		BatchMode:                   data.BatchMode,
		StrictHostKeyChecking:       data.StrictHostKeyChecking,
		CheckHostIP:                 data.CheckHostIP,
		FingerprintHash:             data.FingerprintHash,
		UserKnownHostsFile:          data.UserKnownHostsFile,
		HostKeyAlgorithms:           data.HostKeyAlgorithms,
		PubkeyAcceptedAlgorithms:    data.PubkeyAcceptedAlgorithms,
		HostbasedAcceptedAlgorithms: data.HostbasedAcceptedAlgorithms,
		MACs:                        data.MACs,
		Ciphers:                     data.Ciphers,
		KexAlgorithms:               data.KexAlgorithms,
		VerifyHostKeyDNS:            data.VerifyHostKeyDNS,
		UpdateHostKeys:              data.UpdateHostKeys,
		HashKnownHosts:              data.HashKnownHosts,
		VisualHostKey:               data.VisualHostKey,
		LocalCommand:                data.LocalCommand,
		PermitLocalCommand:          data.PermitLocalCommand,
		EscapeChar:                  data.EscapeChar,
		SendEnv:                     splitComma(data.SendEnv),
		SetEnv:                      parseSetEnvList(data.SetEnv),
		LogLevel:                    data.LogLevel,
	}

	// Preserve metadata fields from original if in edit mode
	if sf.mode == ServerFormEdit && sf.original != nil {
		server.PinnedAt = sf.original.PinnedAt
		server.LastSeen = sf.original.LastSeen
		server.SSHCount = sf.original.SSHCount
		// Also preserve Aliases (computed field)
		server.Aliases = sf.original.Aliases
	}

	return server
}

func (sf *ServerForm) OnSave(fn func(domain.Server, *domain.Server)) *ServerForm {
	sf.onSave = fn
	return sf
}

func (sf *ServerForm) OnCancel(fn func()) *ServerForm {
	sf.onCancel = fn
	return sf
}

func (sf *ServerForm) SetApp(app *tview.Application) *ServerForm {
	sf.app = app
	return sf
}

func (sf *ServerForm) SetVersionInfo(version, commit string) *ServerForm {
	sf.version = version
	sf.commit = commit
	// Build the form now that we have version info
	if sf.header == nil {
		sf.build()
	} else {
		// Rebuild header if already exists
		sf.header = NewAppHeader(sf.version, sf.commit, RepoURL)
	}
	return sf
}
