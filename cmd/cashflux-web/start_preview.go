// SPDX-License-Identifier: MIT

//go:build js && wasm && preview

package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/airelay"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// openPreview restores kept member menus and returns the preview drawer (active member ID only)
// and menu observer. With ?start=empty nothing is read or written.
func openPreview(state *appstate.App) (device.Drawer, kernel.Observer) {
	if startsEmpty() {
		return nil, nil
	}
	store := browserPreviewStore{}
	warn := previewWarnOnce(state.Log())
	loadPreviewMenus(store, state.SetKV, warn)
	return newPreviewDrawer(store, warn), newPreviewMenuObserver(store, state.GetKV, warn)
}

type browserPreviewStore struct{}

func tryLocalStorage(fn func(js.Value) error) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("localStorage: %v", cause)
		}
	}()
	ls := js.Global().Get("localStorage")
	if !ls.Truthy() {
		return errors.New("localStorage is unavailable")
	}
	return fn(ls)
}

func (browserPreviewStore) Get(key string) (value string, ok bool, err error) {
	err = tryLocalStorage(func(ls js.Value) error {
		got := ls.Call("getItem", key)
		if got.IsNull() || got.IsUndefined() {
			return nil
		}
		value, ok = got.String(), true
		return nil
	})
	return value, ok, err
}

func (browserPreviewStore) Set(key, value string) error {
	return tryLocalStorage(func(ls js.Value) error {
		ls.Call("setItem", key, value)
		return nil
	})
}

func (browserPreviewStore) Remove(key string) error {
	return tryLocalStorage(func(ls js.Value) error {
		ls.Call("removeItem", key)
		return nil
	})
}

func (browserPreviewStore) Keys() (keys []string, err error) {
	err = tryLocalStorage(func(ls js.Value) error {
		n := ls.Get("length").Int()
		for i := range n {
			got := ls.Call("key", i)
			if !got.IsNull() && !got.IsUndefined() {
				keys = append(keys, got.String())
			}
		}
		return nil
	})
	return keys, err
}

// startsEmpty reports that the address asks for the app of a new person, who has entered nothing:
// /budgets?start=empty. It counts for the page load, and nothing keeps it.
func startsEmpty() bool {
	address, err := url.Parse(js.Global().Get("location").Get("href").String())
	return err == nil && address.Query().Get("start") == "empty"
}

// connectServices switches on the AI services that the development server (tools/webdev) has keys for. The
// page gets a stand-in for each key, so requests have to go through that server.
func connectServices(here *device.Device) {
	meta := js.Global().Get("document").Call("querySelector", `meta[name="cashflux-dev-ai"]`)
	if meta.IsNull() {
		return
	}
	services, key := strings.Fields(meta.Get("content").String()), meta.Get("dataset").Get("key").String()
	go func() {
		ctx := context.Background()
		for _, service := range services {
			var err error
			switch service {
			case airelay.OpenAI:
				err = errors.Join(here.SetRelay(ctx, true), here.SetKey(ctx, settings.KeyDraft{Key: key}), here.SetAIMode(ctx, settings.AIKey))
			case airelay.Jev:
				err = errors.Join(here.SetJevKey(ctx, key), here.SetJev(ctx, true))
			}
			if err != nil {
				os.Stderr.WriteString("cashflux-web: " + service + " of the development server: " + err.Error() + "\n")
			}
		}
	}()
}
