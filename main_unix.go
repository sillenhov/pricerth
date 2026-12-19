//go:build !windows

package main

import (
	"context"
	"fmt"
	"html"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"pricerth/internal/clipboard"
	"pricerth/internal/deskenv"
	"pricerth/internal/ui"
	"pricerth/internal/watch"
)

const (
	platformName  = "Hyprland"
	platformGuide = `  pricerth applet          keep the price checker and workspaces in the tray
  pricerth applet prices   open or restore the persistent price check window
  pricerth applet status | home | workspace | hide | pause | resume | quit
  pricerth applet open PATH   send a copied item file to the running applet
  pricerth runeshapes      toggle live prices on Runeshape Combinations
  pricerth check           check the hovered item on key release`
	setupDoc   = "README.md"
	appletName = "com.pricerth.Applet"
	appletPath = "/com/pricerth/Applet"
)

type applet struct {
	events   chan ui.DesktopCommand
	mu       sync.Mutex
	paused   bool
	changed  chan bool
	shortcut chan bool
}

func newApplet() *applet {
	return &applet{events: make(chan ui.DesktopCommand, 16), changed: make(chan bool, 1), shortcut: make(chan bool, 2)}
}

// Command is the entire session bus API. Clients cannot request files,
// retrieve clipboard contents, or change pricing preferences.
func (a *applet) Command(action, text string) (string, *dbus.Error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(text) > 1<<20 || (text != "") != (action == "open") {
		return "", dbus.MakeFailedError(fmt.Errorf("expected one item, up to 1 MiB, for open only"))
	}
	switch action {
	case "status":
		if a.paused {
			return "paused", nil
		}
		return "ready", nil
	case "check", "runeshapes":
		if a.paused {
			return "paused", nil
		}
	case "prices", "home", "hide", "workspace", "open", "quit", "pause", "resume":
	default:
		return "", dbus.MakeFailedError(fmt.Errorf("unknown applet command"))
	}
	select {
	case a.events <- ui.DesktopCommand{Action: action, Text: text}:
		if action == "pause" || action == "resume" {
			a.paused = action == "pause"
			select {
			case <-a.changed:
			default:
			}
			a.changed <- a.paused
		}
		return "ok", nil
	default:
		return "", dbus.MakeFailedError(fmt.Errorf("applet busy"))
	}
}

func appletRequest(args []string) (action, text string, err error) {
	switch {
	case len(args) == 1 && (args[0] == "check" || args[0] == "runeshapes"):
		return args[0], "", nil
	case len(args) == 1:
		return "start", "", nil
	case len(args) == 2:
		switch args[1] {
		case "status", "runeshapes", "prices", "home", "hide", "workspace", "pause", "resume", "quit":
			return args[1], "", nil
		}
	case len(args) == 3 && args[1] == "open" && args[2] != "":
		text, err = readItemText(args[2])
		if err == nil && (len(text) == 0 || len(text) > 1<<20) {
			err = fmt.Errorf("expected an item file up to 1 MiB")
		}
		return "open", text, err
	}
	return "", "", fmt.Errorf("see pricerth --help for applet commands")
}

func platformCommand(args []string) (int, bool) {
	// GTK must pick its X11 backend before it opens the display (see package deskenv).
	deskenv.PrepareGTK()
	// Keep file-based checks, scripts, diagnostics and other desktops independent.
	// Under Hyprland and on X11 desktops (GNOME, KDE through XWayland) a plain
	// check goes to the resident applet, starting it if needed.
	direct := len(args) == 1 && (args[0] == "check" || args[0] == "runeshapes") &&
		(os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" || deskenv.X11())
	if !direct && (len(args) == 0 || args[0] != "applet") {
		return 0, false
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		printUsage(os.Stdout)
		return 0, true
	}
	action, text, err := appletRequest(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pricerth:", err)
		return 2, true
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		if direct && action == "check" {
			return 0, false
		}
		fmt.Fprintln(os.Stderr, "pricerth: no desktop session bus:", err)
		return 1, true
	}
	defer bus.Close()
	if action == "start" || action == "check" || action == "runeshapes" {
		a := newApplet()
		if err = bus.Export(a, appletPath, appletName); err == nil {
			var reply dbus.RequestNameReply
			reply, err = bus.RequestName(appletName, dbus.NameFlagDoNotQueue)
			if err == nil && reply == dbus.RequestNameReplyPrimaryOwner {
				if action != "start" {
					a.Command(action, "")
				}
				return a.run(bus), true
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "pricerth:", err)
			return 1, true
		}
		if action == "start" {
			action = "status"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var status string
	err = bus.Object(appletName, appletPath).CallWithContext(ctx, appletName+".Command", 0, action, text).Store(&status)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pricerth: applet unavailable:", err)
		return 1, true
	}
	if status != "ok" {
		fmt.Fprintln(os.Stdout, status)
	}
	return 0, true
}

func (a *applet) run(bus *dbus.Conn) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() { <-ctx.Done(); a.Command("quit", "") }()
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			listenShortcut(ctx, a.shortcut, func() { a.Command("check", "") })
		}()
		defer func() {
			cancel()
			select {
			case <-stopped:
			case <-time.After(time.Second):
			}
		}()
	}
	stop := a.tray(ctx)
	defer stop()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		const service = "org.freedesktop.Notifications"
		const path = "/org/freedesktop/Notifications"
		match := []dbus.MatchOption{dbus.WithMatchSender(service), dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(service), dbus.WithMatchMember("ActionInvoked")}
		signals := make(chan *dbus.Signal, 8)
		var mu sync.Mutex
		targets := map[uint32]uint64{}
		if err := bus.AddMatchSignal(match...); err == nil {
			defer bus.RemoveMatchSignal(match...)
			bus.Signal(signals)
			defer bus.RemoveSignal(signals)
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case signal, ok := <-signals:
						if !ok {
							return
						}
						if signal == nil || signal.Name != service+".ActionInvoked" || len(signal.Body) != 2 || signal.Body[1] != "default" {
							continue
						}
						id, ok := signal.Body[0].(uint32)
						if !ok {
							continue
						}
						mu.Lock()
						target := targets[id]
						delete(targets, id)
						mu.Unlock()
						if target != 0 {
							select {
							case a.events <- ui.DesktopCommand{Action: "home", AlertID: target}:
							case <-ctx.Done():
								return
							}
						}
					}
				}
			}()
		}
		watch.Run(ctx, func(n watch.Notice) {
			deadline, done := context.WithTimeout(ctx, 2*time.Second)
			defer done()
			obj := bus.Object(service, path)
			var id uint32
			if err := obj.CallWithContext(deadline, service+".Notify", 0, "Pricerth", uint32(0), "", "Pricerth · Price alert", html.EscapeString(n.Message), []string{"default", "Open"}, map[string]dbus.Variant{}, int32(-1)).Store(&id); err != nil {
				if ctx.Err() == nil {
					fmt.Fprintln(os.Stderr, "Pricerth notification unavailable. Check Watch for alerts.")
				}
				return
			}
			mu.Lock()
			if len(targets) >= 64 {
				clear(targets)
			}
			targets[id] = n.ID
			mu.Unlock()
		})
	}()
	defer func() { cancel(); <-stopped }()
	r := newCheckRuntime()
	return ui.RunDesktop(a.events, r.reopen, r.check, func() (string, error) {
		ui.EndPrevious()
		if err := ui.WaitForGame(); err != nil {
			return "", err
		}
		return clipboard.CopyAndRead()
	})
}
