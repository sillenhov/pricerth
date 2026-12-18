//go:build !windows

package main

/*
// Layer Shell needs to resolve Wayland calls before libwayland-client.
#cgo pkg-config: gtk4-layer-shell-0 wayland-client
#include <wayland-client.h>
#include <string.h>
#include <stdlib.h>
#include <errno.h>
#include <poll.h>

// Wire descriptors for the two objects in hyprland-global-shortcuts-v1.
// A separate display isolates shortcut negotiation from GTK's event queue.
static const struct wl_message shortcut_events[] = {
 {"pressed","uuu",NULL}, {"pending","uuu",NULL}
};
static const struct wl_message shortcut_requests[] = {{"destroy","",NULL}};
static const struct wl_interface shortcut_iface = {
 "hyprland_global_shortcut_v1",1,1,shortcut_requests,2,shortcut_events
};
static const struct wl_interface *register_types[] = {&shortcut_iface,NULL,NULL,NULL,NULL};
static const struct wl_message manager_requests[] = {
 {"register_shortcut","nssss",register_types},{"destroy","",NULL}
};
static const struct wl_interface manager_iface = {
 "hyprland_global_shortcuts_manager_v1",1,2,manager_requests,0,NULL
};

struct keypad {
 struct wl_display *display;
 struct wl_proxy *manager,*key;
 int pending;
};

static void trigger(void *data,void *key,uint32_t h,uint32_t l,uint32_t ns) {
 ((struct keypad*)data)->pending=1;
}
static void (*key_listener[])(void)={(void(*)(void))trigger,(void(*)(void))trigger};
static void global_added(void *data,struct wl_registry *reg,uint32_t name,const char *iface,uint32_t version) {
 struct keypad *p=data;
 if (strcmp(iface,manager_iface.name) || p->manager) return;
 p->manager=wl_registry_bind(reg,name,&manager_iface,1);
 if(!p->manager) return;
 p->key=wl_proxy_marshal_constructor(p->manager,0,&shortcut_iface,NULL,
   "check","pricerth","Price the hovered item","Super+F");
 if (p->key) wl_proxy_add_listener(p->key,key_listener,p);
}
static void global_removed(void *data,struct wl_registry *reg,uint32_t name) {}
static const struct wl_registry_listener registry_listener={global_added,global_removed};
static void keypad_free(struct keypad *p) {
 if(p->key) wl_proxy_destroy(p->key);
 if(p->manager) wl_proxy_destroy(p->manager);
 if(p->display) wl_display_disconnect(p->display);
 free(p);
}
static struct keypad *keypad_open(void) {
 struct keypad *p=calloc(1,sizeof(*p));
 if(!p) return NULL;
 p->display=wl_display_connect(NULL);
 if(!p->display) {keypad_free(p);return NULL;}
 struct wl_registry *r=wl_display_get_registry(p->display);
 wl_registry_add_listener(r,&registry_listener,p);
 int ok=wl_display_roundtrip(p->display)>=0 && p->key && wl_display_roundtrip(p->display)>=0;
 wl_registry_destroy(r);
 if(!ok){keypad_free(p);return NULL;}
 return p;
}
static int keypad_read(struct keypad *p,int stop) {
 struct pollfd fds[]={{wl_display_get_fd(p->display),POLLIN,0},{stop,POLLIN,0}};
 while(!p->pending){
  int result=poll(fds,2,-1);
  if(result<0 && errno==EINTR) continue;
  if(result<=0 || fds[1].revents || wl_display_dispatch(p->display)<0) return 0;
 }
 p->pending=0;
 return 1;
}
*/
import "C"

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func listenShortcut(ctx context.Context, available chan<- bool, check func()) {
	p := C.keypad_open()
	if p == nil {
		fmt.Fprintln(os.Stderr, "Pricerth shortcut unavailable. Use a release binding for pricerth check.")
		return
	}
	defer C.keypad_free(p)
	read, write, err := os.Pipe()
	if err != nil {
		return
	}
	defer read.Close()
	defer write.Close()
	stop := context.AfterFunc(ctx, func() { write.Close() })
	defer stop()
	// Lua callbacks can send an activation on release. The native dispatcher
	// may send a deactivation or the pair. Both use a release-only key binding.
	cleanup := publishShortcut(os.Getenv("XDG_RUNTIME_DIR"))
	defer cleanup()
	available <- true
	defer func() { available <- false }()
	var last time.Time
	for C.keypad_read(p, C.int(read.Fd())) != 0 && ctx.Err() == nil {
		if time.Since(last) < 90*time.Millisecond {
			continue
		}
		last = time.Now()
		check()
	}
}

// The release binding uses this marker only while the compositor has
// registered our shortcut. It can start a new applet after Quit or a crash.
func publishShortcut(dir string) func() {
	if dir == "" {
		return func() {}
	}
	file := filepath.Join(dir, "pricerth-shortcut.pid")
	tmp, err := os.CreateTemp(dir, ".pricerth-shortcut.*")
	if err != nil {
		return func() {}
	}
	defer os.Remove(tmp.Name())
	pid := strconv.Itoa(os.Getpid())
	_, err = tmp.WriteString(pid)
	if tmp.Close() != nil || err != nil || os.Rename(tmp.Name(), file) != nil {
		return func() {}
	}
	return func() {
		if data, err := os.ReadFile(file); err == nil && string(data) == pid {
			_ = os.Remove(file)
		}
	}
}
