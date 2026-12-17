package ui

import (
	"slices"
	"strings"
	"time"

	"pricerth/internal/project"
)

type settingsTopic struct {
	title, keywords, tab, tool string
}

var settingsTopics = []settingsTopic{
	{"Text size, contrast & window size", "appearance font readability zoom transparency scale position opacity large", "Display", ""},
	{"Workspace keys F4 to F6", "binding shortcut hotkey shortcuts", "Display", ""},
	{"Currency, sources & craft budget", "prices divine exalted chaos cost ninja scout default market pricing crafts", "Pricing & crafts", ""},
	{"Privacy, storage & history", "data cache database local prune clear delete remove retention days saved items drafts searches", "Data", ""},
	{"Quiet hours & notifications", "watch alert mute silence", "Data", "Notifications"},
	{"Backups & restore preview", "import export recovery file copies retention automatic local", "Data", "Backup"},
	{"Appraisal queue", "tags keyboard shortcuts", "Data", "Queue"},
	{"Home & pinned pages", "dashboard favorites navigation tabs compact hide layout", "Dashboard", ""},
	{"Diagnostics", "data health issues problems errors", "Data", "Health"},
	{"Price shortcut & startup", "test key hotkey keybind binding applet tray background sign in launch login autostart setup", "Setup", ""},
	{"Offline practice", "learn tutorial example item demo tiara first check", "Setup", "Practice"},
}

func (vm *viewModel) openSetup() {
	vm.desk.settings = settingsView{tab: "Setup", focusSearch: true}
	vm.goPanel("Display")
}
func (vm *viewModel) practiceButton() formButton {
	return button("Try the offline Tiara", func() {
		if open := vm.desk.items.open; open != nil {
			open(project.WorkItem{Practice: true})
		}
	})
}

func (vm *viewModel) showSetting(t settingsTopic) {
	if t.tool == "Practice" {
		vm.practiceButton().action()
		return
	}
	vm.cancelJob()
	vm.desk.problem = ""
	vm.desk.settings = settingsView{tab: t.tab, tools: dataTools{tab: t.tool}}
	if t.tool == "Notifications" {
		vm.openNotificationRules()
		return
	}
	if t.tool == "Health" {
		vm.desk.settings.refresh()
	}
	vm.redraw()
}

func (vm *viewModel) setupRows(head []formRow) ([]formRow, []formRow) {
	s := &vm.desk.settings
	search := field("Search settings", &s.query, "Try backup, quiet hours or budget")
	left := append(head, search)
	matches := vm.settingMatches()
	for _, topic := range matches {
		left = append(left, buttons(button(topic.title, func() { vm.showSetting(topic) })))
	}
	if len(matches) == 1 {
		left = append(left, hint("Press Enter to open this setting."))
	}
	if len(matches) == 0 {
		left = append(left, hint("No matching settings. Try a shorter word."))
	}
	right := vm.shortcutTestRows()
	if vm.desk.items.open != nil {
		b := vm.practiceButton()
		right = append(right, heading("Practice without the game"), hint("Compare example listings, require a modifier and plan a craft. Practice prices are fictional. Nothing is saved."), primary(b.label, b.action))
	}
	right = append(right, vm.startupRows()...)
	return left, right
}

func (vm *viewModel) shortcutTestRows() []formRow {
	s := &vm.desk.settings
	rows := []formRow{heading("Check your price shortcut")}
	if vm.priceKey == nil {
		return append(rows, hint("Open Setup in the background applet to test your global shortcut."))
	}
	name, paused := vm.priceKey()
	if paused {
		return append(rows, warning("Applet paused. Resume the shortcut from the tray first."))
	}
	rows = append(rows, fact("Background applet", "Running"), fact("Shortcut", name))
	if s.testUntil.After(time.Now()) {
		return append(rows, callout("Press your price shortcut now. This test ends after 15 seconds."), buttons(button("Cancel test", func() { s.testUntil = time.Time{}; vm.redraw() })))
	}
	if s.testResult != "" {
		rows = append(rows, callout(s.testResult))
	}
	return append(rows, buttons(button("Test price shortcut", vm.armShortcutTest)), hint("This test skips game capture and leaves the clipboard untouched."))
}

// All actions, including the timer completion, run on the window thread.
// Only one window can consume the next activation in a resident applet.
func (vm *viewModel) armShortcutTest() {
	for other := range vm.links {
		if other != vm && !other.desk.settings.testUntil.IsZero() {
			other.desk.settings.testUntil = time.Time{}
			other.redraw()
		}
	}
	s := &vm.desk.settings
	until := time.Now().Add(15 * time.Second)
	s.testUntil, s.testResult = until, ""
	if post := vm.post; post != nil {
		time.AfterFunc(15*time.Second, func() {
			post(func() {
				if s.testUntil == until {
					s.testUntil = time.Time{}
					s.testResult = "No press received. Check the binding and try again."
					vm.redraw()
				}
			})
		})
	}
	vm.redraw()
}

func (g projectWindows) consumeShortcutTest() bool {
	for vm := range g {
		s := &vm.desk.settings
		if !s.testUntil.After(time.Now()) || s.tab != "Setup" || !vm.desk.open || vm.renderPage() != "Display" {
			continue
		}
		s.testUntil = time.Time{}
		s.testResult = "Shortcut received. The next press checks an item."
		vm.redraw()
		return true
	}
	return false
}

func (vm *viewModel) settingMatches() []settingsTopic {
	s := &vm.desk.settings
	terms := strings.Fields(strings.ToLower(s.query))
	var matches []settingsTopic
	for _, topic := range settingsTopics {
		if topic.tab == "Data" && (vm.desk.noHistory || vm.sessions.store.Dir == "") || topic.tool == "Practice" && vm.desk.items.open == nil {
			continue
		}
		match := strings.ToLower(topic.title + " " + topic.keywords + " " + topic.tab)
		if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(match, term) }) {
			continue
		}
		matches = append(matches, topic)
	}
	return matches
}
func (vm *viewModel) openMatchedSetting() {
	if topics := vm.settingMatches(); len(topics) == 1 {
		vm.showSetting(topics[0])
	}
}
func (vm *viewModel) cancelKeyTest() { vm.desk.settings.testUntil = time.Time{} }
