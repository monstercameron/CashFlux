// SPDX-License-Identifier: MIT

//go:build js && wasm

package browserdisk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"syscall/js"
)

// eraseMarker is the localStorage key that web/erase-device.html and web/device-erase.js check
// against the #start=<ticket> fragment before erasing origin-wide storage.
const eraseMarker = "cashflux:erase-in-progress"

// erasedFlag is the nonpersonal marker written by web/erase-device.html after erasing this device,
// so the next boot starts with an empty household instead of seeding the sample data again.
const erasedFlag = "cf-device-erased-v1"

// WasErased reports whether web/erase-device.html finished erasing this device, so this boot starts
// empty instead of seeding the sample household.
func WasErased() bool {
	storage := js.Global().Get("localStorage")
	if !storage.Truthy() || storage.Get("getItem").Type() != js.TypeFunction {
		return false
	}
	got := storage.Call("getItem", erasedFlag)
	return got.Type() == js.TypeString && got.String() == "1"
}

var replaceLocation = func(target string) {
	loc := js.Global().Get("location")
	if loc.Truthy() && loc.Get("replace").Type() == js.TypeFunction {
		loc.Call("replace", target)
	}
}

// Leave hands erasing this browser over to erase-device.html so that the Wasm app releases its
// databases and open tabs coordinate before IndexedDB, caches and localStorage are removed.
// Pending unencrypted files shared to Documents are removed here as well.
func Leave(ctx context.Context) (string, error) {
	deleteShareCache(ctx)
	ticket, err := markErasePending()
	if err != nil {
		return "", err
	}
	target := eraseURL(ticket)
	replaceLocation(target)
	return target, nil
}

// deleteShareCache removes waiting files saved by the web share target directly from page code
// before handing off to erase-device.html.
func deleteShareCache(ctx context.Context) {
	caches := js.Global().Get("caches")
	if !caches.Truthy() || caches.Get("delete").Type() != js.TypeFunction {
		return
	}
	done := make(chan struct{}, 1)
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		done <- struct{}{}
		return nil
	})
	defer cb.Release()
	caches.Call("delete", "cashflux-web-share").Call("then", cb, cb)
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func markErasePending() (ticket string, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("browserdisk: could not coordinate open tabs: %v", problem)
		}
	}()
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("browserdisk: create erasure ticket: %w", err)
	}
	ticket = hex.EncodeToString(random)
	storage := js.Global().Get("localStorage")
	if !storage.Truthy() || storage.Get("setItem").Type() != js.TypeFunction {
		return "", errors.New("browserdisk: browser local storage is unavailable")
	}
	storage.Call("setItem", "cashflux:erase-in-progress", ticket)
	return ticket, nil
}

func eraseURL(ticket string) string {
	urlCtor := js.Global().Get("URL")
	doc := js.Global().Get("document")
	if urlCtor.Truthy() && doc.Truthy() {
		if base := doc.Get("baseURI"); base.Type() == js.TypeString && base.String() != "" {
			u := urlCtor.New("./erase-device.html", base.String())
			u.Set("hash", "start="+ticket)
			return u.Get("href").String()
		}
	}
	return "/erase-device.html#start=" + ticket
}
