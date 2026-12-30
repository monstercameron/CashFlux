// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk_test

import (
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestOutside(t *testing.T) {
	global := js.Global()
	obj := global.Get("Object")
	desc := obj.Call("getOwnPropertyDescriptor", global, "Notification")
	t.Cleanup(func() {
		if desc.Truthy() {
			obj.Call("defineProperty", global, "Notification", desc)
		} else {
			global.Get("Reflect").Call("deleteProperty", global, "Notification")
		}
	})

	for name, c := range map[string]struct {
		notification string
		on           bool
		want         settings.Permission
		fails        bool
	}{
		"a browser that cannot":         {"undefined", true, settings.PermissionNone, false},
		"an incomplete object":          {"({})", true, settings.PermissionNone, false},
		"already refused, switch on":    {"({permission: 'denied', requestPermission: () => { throw Error('asked') }})", true, settings.PermissionRefused, false},
		"already refused, switch off":   {"({permission: 'denied', requestPermission: () => { throw Error('asked') }})", false, settings.PermissionRefused, false},
		"switch off without asking":     {"({permission: 'default', requestPermission: () => { throw Error('asked') }})", false, settings.PermissionOff, false},
		"switch off when granted":       {"({permission: 'granted', requestPermission: () => { throw Error('asked') }})", false, settings.PermissionOff, false},
		"already granted without ask":   {"({permission: 'granted', requestPermission: () => { throw Error('asked') }})", true, settings.PermissionOn, false},
		"no requestPermission function": {"({permission: 'default'})", true, settings.PermissionNone, false},
		"non-promise requestPermission": {"({permission: 'default', requestPermission: () => null})", true, settings.PermissionNone, false},
		"person agrees":                 {"({permission: 'default', requestPermission: async () => 'granted'})", true, settings.PermissionOn, false},
		"person refuses":                {"({permission: 'default', requestPermission: async () => 'denied'})", true, settings.PermissionRefused, false},
		"person dismisses":              {"({permission: 'default', requestPermission: async () => 'default'})", true, settings.PermissionOff, false},
		"asking fails":                  {"({permission: 'default', requestPermission: async () => { throw Error('no') }})", true, settings.PermissionOff, true},
	} {
		global.Get("Object").Call("defineProperty", global, "Notification", map[string]any{"configurable": true, "writable": true, "value": global.Call("eval", c.notification)})
		got, err := browserdisk.Outside(t.Context(), c.on)
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %q, %v (want %q, fails=%v)", name, got, err, c.want, c.fails)
		}
	}
}

func installNotifyEnv(t *testing.T) (install func(notifExpr, swExpr string), flush func()) {
	t.Helper()
	global := js.Global()
	obj := global.Get("Object")
	notifDesc := obj.Call("getOwnPropertyDescriptor", global, "Notification")
	nav := global.Get("navigator")
	hadNav := nav.Truthy()
	var swDesc js.Value
	if hadNav {
		swDesc = obj.Call("getOwnPropertyDescriptor", nav, "serviceWorker")
	}
	t.Cleanup(func() {
		if notifDesc.Truthy() {
			obj.Call("defineProperty", global, "Notification", notifDesc)
		} else {
			global.Get("Reflect").Call("deleteProperty", global, "Notification")
		}
		if hadNav {
			if swDesc.Truthy() {
				obj.Call("defineProperty", nav, "serviceWorker", swDesc)
			} else {
				global.Get("Reflect").Call("deleteProperty", nav, "serviceWorker")
			}
		} else {
			global.Get("Reflect").Call("deleteProperty", global, "navigator")
		}
		global.Get("Reflect").Call("deleteProperty", global, "__notifyLog")
	})

	install = func(notifExpr, swExpr string) {
		global.Set("__notifyLog", global.Get("Array").New())
		obj.Call("defineProperty", global, "Notification", map[string]any{"configurable": true, "writable": true, "value": global.Call("eval", notifExpr)})
		target := global.Get("navigator")
		if !target.Truthy() {
			target = obj.New()
			obj.Call("defineProperty", global, "navigator", map[string]any{"configurable": true, "writable": true, "value": target})
		}
		obj.Call("defineProperty", target, "serviceWorker", map[string]any{"configurable": true, "writable": true, "value": global.Call("eval", swExpr)})
	}
	flush = func() {
		ch := make(chan struct{}, 1)
		var cb js.Func
		cb = js.FuncOf(func(js.Value, []js.Value) any {
			cb.Release()
			ch <- struct{}{}
			return nil
		})
		global.Get("Promise").Call("resolve").Call("then", cb)
		<-ch
	}
	return install, flush
}

func TestNotify(t *testing.T) {
	global := js.Global()
	install, flush := installNotifyEnv(t)

	for name, expr := range map[string]string{
		"undefined": "undefined",
		"default":   "(function(){ function N(){ globalThis.__notifyLog.push('built'); } N.permission = 'default'; N.requestPermission = () => { throw Error('asked'); }; return N; })()",
		"denied":    "(function(){ function N(){ globalThis.__notifyLog.push('built'); } N.permission = 'denied'; return N; })()",
		"throws-no": "(function(){ function N(){ throw new TypeError('Illegal constructor'); } N.permission = 'granted'; return N; })()",
	} {
		install(expr, "({getRegistration: async () => undefined})")
		browserdisk.Notify("Rent due", "Due tomorrow", "bill:rent")
		flush()
		flush()
		if got := global.Get("__notifyLog").Length(); got != 0 {
			t.Errorf("%s: built %d notifications, want 0", name, got)
		}
	}

	// Desktop: direct Notification succeeds without touching serviceWorker.
	install(
		"(function(){ function N(title, opts){ globalThis.__notifyLog.push({via: 'page', title, body: opts.body, icon: opts.icon || '', badge: opts.badge || '', hasTag: 'tag' in opts, tag: opts.tag || '', url: opts.data?.url || ''}); } N.permission = 'granted'; N.requestPermission = () => { throw Error('asked'); }; return N; })()",
		"({getRegistration: () => { throw Error('used sw'); }})",
	)
	browserdisk.Notify("Rent due", "Due tomorrow", "bill:rent")
	browserdisk.Notify("Budget", "Over limit", "")
	log := global.Get("__notifyLog")
	if log.Length() != 2 {
		t.Fatalf("desktop: got %d notifications, want 2", log.Length())
	}
	first := log.Index(0)
	if first.Get("via").String() != "page" || first.Get("title").String() != "Rent due" || first.Get("body").String() != "Due tomorrow" || first.Get("icon").String() != "/icon-192.png" || first.Get("badge").String() != "/badge-72.png" || !first.Get("hasTag").Bool() || first.Get("tag").String() != "bill:rent" || first.Get("url").String() != "/notifications?open=bill%3Arent" {
		t.Errorf("first notification mismatch: icon=%q badge=%q url=%q", first.Get("icon").String(), first.Get("badge").String(), first.Get("url").String())
	}
	second := log.Index(1)
	if second.Get("via").String() != "page" || second.Get("title").String() != "Budget" || second.Get("body").String() != "Over limit" || second.Get("icon").String() != "/icon-192.png" || second.Get("badge").String() != "/badge-72.png" || second.Get("hasTag").Bool() || second.Get("url").String() != "/notifications" {
		t.Errorf("second notification mismatch: icon=%q badge=%q url=%q", second.Get("icon").String(), second.Get("badge").String(), second.Get("url").String())
	}

	// Chrome on Android: direct Notification throws Illegal constructor; falls back to serviceWorker.showNotification.
	install(
		"(function(){ function N(){ throw new TypeError('Illegal constructor'); } N.permission = 'granted'; return N; })()",
		"({getRegistration: async () => ({showNotification: async (title, opts) => { globalThis.__notifyLog.push({via: 'sw', title, body: opts.body, icon: opts.icon || '', badge: opts.badge || '', hasTag: 'tag' in opts, tag: opts.tag || '', url: opts.data?.url || ''}); }})})",
	)
	browserdisk.Notify("CashFlux", "You have a new alert in CashFlux", "cashflux:alerts")
	flush()
	flush()
	log = global.Get("__notifyLog")
	if log.Length() != 1 {
		t.Fatalf("android fallback: got %d notifications, want 1", log.Length())
	}
	sw := log.Index(0)
	if sw.Get("via").String() != "sw" || sw.Get("title").String() != "CashFlux" || sw.Get("body").String() != "You have a new alert in CashFlux" || sw.Get("icon").String() != "/icon-192.png" || sw.Get("badge").String() != "/badge-72.png" || !sw.Get("hasTag").Bool() || sw.Get("tag").String() != "cashflux:alerts" || sw.Get("url").String() != "/notifications" {
		t.Errorf("service worker fallback notification mismatch: icon=%q badge=%q url=%q", sw.Get("icon").String(), sw.Get("badge").String(), sw.Get("url").String())
	}
}
