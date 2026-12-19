//go:build !windows

package deskenv

import "testing"

func TestX11(t *testing.T) {
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	onlyXdotool := func(n string) bool { return n == "xdotool" }
	env := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	tests := []struct {
		name  string
		env   map[string]string
		found func(string) bool
		want  bool
	}{
		{"gnome with tools", map[string]string{"DISPLAY": ":0", "WAYLAND_DISPLAY": "wayland-0"}, all, true},
		{"hyprland", map[string]string{"DISPLAY": ":0", "HYPRLAND_INSTANCE_SIGNATURE": "abc"}, all, false},
		{"no display", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, all, false},
		{"tools missing", map[string]string{"DISPLAY": ":0"}, none, false},
		{"xsel missing", map[string]string{"DISPLAY": ":0"}, onlyXdotool, false},
		{"forced x11", map[string]string{Override: "X11"}, none, true},
		{"forced wayland", map[string]string{"DISPLAY": ":0", Override: "wayland"}, all, false},
	}
	for _, tt := range tests {
		if got := x11(env(tt.env), tt.found); got != tt.want {
			t.Errorf("%s: x11 = %v, want %v", tt.name, got, tt.want)
		}
	}
}
