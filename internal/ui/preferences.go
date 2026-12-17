package ui

import (
	"fmt"
	"runtime"
	"slices"

	"pricerth/internal/launcher"
)

func (vm *viewModel) startupRows() []formRow {
	rows := []formRow{heading("Launch at sign-in")}
	on, err := launcher.Startup()
	if err != nil {
		return append(rows, warning(err.Error()))
	}
	text, label := "Off", "Enable at sign-in"
	if on {
		text, label = "On", "Disable at sign-in"
	}
	rows = append(rows, fact("Background applet", text), buttons(button(label, func() {
		vm.desk.problem = ""
		if err := launcher.SetStartup(!on); err != nil {
			vm.desk.problem = err.Error()
		}
		vm.redraw()
	})))
	if runtime.GOOS == "windows" {
		return append(rows, hint("Uses the installed copy. Change the global price shortcut in tray Settings."))
	}
	return append(rows, hint("Uses desktop autostart. If your Hyprland session skips it, use the startup line in hyprland.lua.example. Bind the price key in Hyprland."))
}

// Keep the stored page name compatible with saved workspaces.
func pageLabel(name string) string {
	if name == "Display" {
		return "Settings"
	}
	return name
}

var pageKeys = [3]string{"Items", "Watch", "Opportunities"}

func (d *workspace) shortcut(index int) string {
	if name := d.prefs.Pages[index]; name != "" {
		return name
	}
	return pageKeys[index]
}

// Workspace shortcuts are local to the active popup. Keep F2 and F3
// available even if a saved page is unavailable for the current item.
func (vm *viewModel) workspaceKey(index int) bool {
	if index < 0 || index >= len(pageKeys) || (!vm.home && vm.res == nil) {
		return false
	}
	page := vm.desk.shortcut(index)
	if !slices.Contains(vm.deskPages(), page) {
		return false
	}
	vm.desk.editingKey = 0
	if !vm.desk.open {
		vm.desk.page = page
		vm.toggleWorkspace()
	} else if vm.desk.page != page {
		vm.changePage(page)
	}
	return true
}

func (vm *viewModel) shortcutRows() []formRow {
	d := &vm.desk
	rows := []formRow{heading("Workspace shortcuts"), hint("Choose a key, then a page. These keys work while Pricerth has focus.")}
	var keys []formButton
	for i := range pageKeys {
		keys = append(keys, formButton{fmt.Sprintf("F%d · %s", 4+i, pageLabel(d.shortcut(i))), func() {
			if d.editingKey == i+1 {
				d.editingKey = 0
			} else {
				d.editingKey = i + 1
			}
			vm.redraw()
		}, d.editingKey == i+1})
	}
	rows = append(rows, buttons(keys...))
	if d.editingKey == 0 {
		return rows
	}
	i := d.editingKey - 1
	rows = append(rows, heading(fmt.Sprintf("F%d opens", 4+i)))
	for group := range slices.Chunk(append(vm.deskPages(), "Off"), 3) {
		var choices []formButton
		for _, page := range group {
			choices = append(choices, formButton{pageLabel(page), func() { d.prefs.Pages[i] = page; d.editingKey = 0; vm.saveDisplay() }, d.shortcut(i) == page})
		}
		rows = append(rows, buttons(choices...))
	}
	return append(rows, buttons(button("Reset shortcuts", func() { d.prefs.Pages = [3]string{}; d.editingKey = 0; vm.saveDisplay() })))
}
