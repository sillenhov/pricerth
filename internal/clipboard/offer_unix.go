//go:build !windows

package clipboard

/*
#cgo pkg-config: wayland-client
#include <wayland-client.h>
#include <poll.h>
#include <string.h>
#include <stdlib.h>
#include <errno.h>

// A short-lived event subscription. There is deliberately no receive request
// in this implementation. Only wl-paste requests the new selection's bytes.
static const struct wl_message offer_requests[]={{"receive","sh",NULL},{"destroy","",NULL}};
static const struct wl_message offer_events[]={{"offer","s",NULL}};

#define DESCRIBE(prefix) \
static const struct wl_interface prefix##_offer={#prefix "_data_control_offer_v1",1,2,offer_requests,1,offer_events}; \
static const struct wl_interface *prefix##_offers[]={&prefix##_offer}; \
static const struct wl_message prefix##_device_events[]={ \
 {"data_offer","n",prefix##_offers},{"selection","?o",prefix##_offers},{"finished","",NULL},{"primary_selection","?o",prefix##_offers}}; \
static const struct wl_interface prefix##_device={#prefix "_data_control_device_v1",1,0,NULL,4,prefix##_device_events}; \
static const struct wl_interface *prefix##_devices[]={&prefix##_device,&wl_seat_interface}; \
static const struct wl_message prefix##_manager_requests[]={{"create_data_source","n",NULL},{"get_data_device","no",prefix##_devices}}; \
static const struct wl_interface prefix##_manager={#prefix "_data_control_manager_v1",1,2,prefix##_manager_requests,0,NULL};

DESCRIBE(ext)
DESCRIBE(zwlr)

struct watch {
 struct wl_display *display;
 struct wl_seat *seat;
 struct wl_proxy *manager,*device,*offer;
 const struct wl_interface *type;
 int changed;
};

static void ignore_type(void *data,struct wl_proxy *offer, const char* mime) {}
static void (*mime_listener[])(void)={(void(*)(void))ignore_type};
static void offered(void *data,struct wl_proxy *dev,struct wl_proxy *offer) {
 struct watch *w=data;
 if(w->offer) wl_proxy_destroy(w->offer);
 w->offer=offer;
 wl_proxy_add_listener(offer,mime_listener,NULL);
}
static void selected(void *data,struct wl_proxy *dev,struct wl_proxy *offer) {
 ((struct watch *)data)->changed=offer!=NULL;
}
static void ended(void *data,struct wl_proxy *dev){((struct watch*)data)->changed=-1;}
static void primary(void *data,struct wl_proxy *dev,struct wl_proxy *offer){}
static void (*device_listener[])(void)={(void(*)(void))offered,(void(*)(void))selected,(void(*)(void))ended,(void(*)(void))primary};
static void found(void *data,struct wl_registry *reg,uint32_t name,const char *iface,uint32_t v) {
 struct watch *w=data;
 if(!w->seat && !strcmp(iface,wl_seat_interface.name)) w->seat=wl_registry_bind(reg,name,&wl_seat_interface,1);
 if(w->manager) return;
 if(!strcmp(iface,ext_manager.name)){
  w->manager=wl_registry_bind(reg,name,&ext_manager,1);
  w->type=&ext_device;
 }else if(!strcmp(iface,zwlr_manager.name)){
  w->manager=wl_registry_bind(reg,name,&zwlr_manager,1);
  w->type=&zwlr_device;
 }
}
static void gone(void *data,struct wl_registry *reg,uint32_t name){}
static const struct wl_registry_listener registry_listener={found,gone};
static void stop_watching(struct watch *w) {
 if(w->offer) wl_proxy_destroy(w->offer);
 if(w->device) wl_proxy_destroy(w->device);
 if(w->manager) wl_proxy_destroy(w->manager);
 if(w->seat) wl_seat_destroy(w->seat);
 if(w->display) wl_display_disconnect(w->display);
 free(w);
}
static struct watch *watch_selection(void) {
 struct watch *w=calloc(1,sizeof(*w));
 if(!w) return NULL;
 w->display=wl_display_connect(NULL);
 if(!w->display) goto error;
 struct wl_registry *reg=wl_display_get_registry(w->display);
 wl_registry_add_listener(reg,&registry_listener,w);
 int success=wl_display_roundtrip(w->display)>=0;
 wl_registry_destroy(reg);
 if(!success || !w->seat || !w->manager) goto error;
 w->device=wl_proxy_marshal_constructor(w->manager,1,w->type,NULL,w->seat);
 if(!w->device) goto error;
 wl_proxy_add_listener(w->device,device_listener,w);
 if(wl_display_roundtrip(w->display)<0 || w->changed<0) goto error;
 w->changed=0; // discard the initial selection without reading its contents
 return w;
error:
 stop_watching(w);
 return NULL;
}
static int wait_selection(struct watch *w,int ms) {
 struct pollfd fd={wl_display_get_fd(w->display),POLLIN,0};
 int n=poll(&fd,1,ms);
 if(n<0 && errno==EINTR) return 0;
 if(n<=0) return n;
 if(wl_display_dispatch(w->display)<0) return -1;
 return w->changed;
}
*/
import "C"

import (
	"errors"
	"time"

	"pricerth/internal/deskenv"
)

// CopyAndRead requests one copy per press. Waiting for a selection event
// handles two copies of identical text without clearing or scraping the clipboard.
// On X11 desktops (see package deskenv) it uses xdotool and xsel instead.
func CopyAndRead() (string, error) {
	if deskenv.X11() {
		return copyAndReadX11()
	}
	w := C.watch_selection()
	if w == nil {
		return "", &ReadError{Tool: "Wayland", Err: errors.New("data control unavailable")}
	}
	defer C.stop_watching(w)
	return copyOnce(sendCtrlC, func() (bool, error) {
		deadline := time.Now().Add(pollTimeout)
		for time.Now().Before(deadline) {
			n := C.wait_selection(w, C.int(max(1, time.Until(deadline)/time.Millisecond+1)))
			if n < 0 {
				return false, errors.New("lost clipboard connection")
			}
			if n > 0 {
				return true, nil
			}
		}
		return false, nil
	}, Read)
}
