//go:build !windows

package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"

	"fyne.io/systray"
)

func (a *applet) tray(ctx context.Context) func() {
	// Preload the icon before the desktop queries the StatusNotifierItem.
	systray.SetTitle("Pricerth")
	systray.SetTooltip("Pricerth · Open projects")
	systray.SetIcon(trayIcon())
	systray.SetOnTapped(func() { a.Command("home", "") })
	start, stop := systray.RunWithExternalLoop(func() {
		state := systray.AddMenuItem("Use a binding for pricerth check", "")
		state.Disable()
		prices := systray.AddMenuItem("Price check window", "Keep new price checks in one movable window")
		home := systray.AddMenuItem("Projects, watches and windows", "Review saved goals and budgets")
		show := systray.AddMenuItem("Show workspaces", "Restore pinned checks and workspaces")
		hide := systray.AddMenuItem("Hide windows", "Keep every project open")
		systray.AddSeparator()
		pause := systray.AddMenuItem("Pause shortcut", "")
		quit := systray.AddMenuItem("Quit Pricerth", "Close all windows and stop the applet")
		go func() {
			paused, registered := false, false
			update := func() {
				switch {
				case paused:
					state.SetTitle("Shortcut paused")
				case registered:
					state.SetTitle("Shortcut ready · pricerth:check")
				default:
					state.SetTitle("Use a binding for pricerth check")
				}
			}
			for {
				select {
				case <-ctx.Done():
					return
				case <-prices.ClickedCh:
					a.Command("prices", "")
				case <-home.ClickedCh:
					a.Command("home", "")
				case <-show.ClickedCh:
					a.Command("workspace", "")
				case <-hide.ClickedCh:
					a.Command("hide", "")
				case <-quit.ClickedCh:
					a.Command("quit", "")
					return
				case <-pause.ClickedCh:
					if paused {
						a.Command("resume", "")
					} else {
						a.Command("pause", "")
					}
				case registered = <-a.shortcut:
					update()
				case paused = <-a.changed:
					update()
					if paused {
						pause.SetTitle("Resume shortcut")
					} else {
						pause.SetTitle("Pause shortcut")
					}
				}
			}
		}()
	}, nil)
	start()
	return stop
}

// Gold coin with a dark P. Tray hosts scale the transparent PNG to panel size.
func trayIcon() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			dx, dy := 2*x-31, 2*y-31
			if dx*dx+dy*dy > 950 {
				continue
			}
			fill := color.RGBA{244, 204, 120, 255}
			if x >= 10 && x < 14 && y >= 7 && y < 26 ||
				x >= 14 && x < 22 && (y >= 7 && y < 11 || y >= 15 && y < 19) ||
				x >= 20 && x < 24 && y >= 9 && y < 17 {
				fill = color.RGBA{24, 29, 37, 255}
			}
			im.SetRGBA(x, y, fill)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}
