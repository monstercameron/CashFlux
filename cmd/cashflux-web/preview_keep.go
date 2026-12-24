// SPDX-License-Identifier: MIT

//go:build (js && wasm && preview) || !js

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	previewPrefix      = "cashflux-preview:"
	previewIdentityKey = "cashflux:active-identity"
	previewMenuPrefix  = "cashflux:nav-menu:"
	previewValueTable  = "appkv"
)

// previewStore is the slice of localStorage used by preview persistence.
type previewStore interface {
	Get(key string) (string, bool, error)
	Set(key, value string) error
	Remove(key string) error
	Keys() ([]string, error)
}

func isPreviewMenuKey(key string) bool {
	return strings.HasPrefix(key, previewMenuPrefix) && len(key) > len(previewMenuPrefix)
}

func validPreviewMenu(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	var obj map[string]json.RawMessage
	return json.Unmarshal([]byte(raw), &obj) == nil && obj != nil
}

// previewWarnOnce returns a callback that logs the first preview storage error through log.
func previewWarnOnce(log *slog.Logger) func(error) {
	var once sync.Once
	return func(err error) {
		if err == nil || log == nil {
			return
		}
		once.Do(func() {
			log.Warn("preview storage is unavailable; menu and member choices will not be kept", "err", err)
		})
	}
}

// previewDrawer keeps who is using the app for the next time, and everything else, such as PINs, until the
// window closes. Without storage that works it keeps nothing for the next time, and the app goes on.
type previewDrawer struct {
	mu     sync.Mutex
	store  previewStore
	values map[string]string
	warn   func(error)
}

var _ device.Drawer = (*previewDrawer)(nil)

func newPreviewDrawer(store previewStore, warn func(error)) *previewDrawer {
	if warn == nil {
		warn = func(error) {}
	}
	d := &previewDrawer{store: store, values: map[string]string{}, warn: warn}
	kept, _, err := store.Get(previewPrefix + previewIdentityKey)
	if err != nil {
		warn(err)
	}
	d.values[previewIdentityKey] = kept
	return d
}

// Get implements device.Drawer.
func (d *previewDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.values[name], nil
}

// Set implements device.Drawer.
func (d *previewDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	maps.Copy(d.values, values)
	person, chosen := values[previewIdentityKey]
	if !chosen {
		return nil
	}
	keep := func() error { return d.store.Set(previewPrefix+previewIdentityKey, person) }
	if person == "" {
		keep = func() error { return d.store.Remove(previewPrefix + previewIdentityKey) }
	}
	if err := keep(); err != nil {
		d.warn(err)
	}
	return nil
}

// loadPreviewMenus restores valid kept menu values into state via setKV. Invalid JSON entries are
// ignored and removed from store.
func loadPreviewMenus(store previewStore, setKV func(key, value string) error, warn func(error)) {
	if warn == nil {
		warn = func(error) {}
	}
	keys, err := store.Keys()
	if err != nil {
		warn(err)
		return
	}
	slices.Sort(keys)
	for _, full := range keys {
		if !strings.HasPrefix(full, previewPrefix) {
			continue
		}
		key := strings.TrimPrefix(full, previewPrefix)
		if !isPreviewMenuKey(key) {
			continue
		}
		raw, ok, err := store.Get(full)
		if err != nil {
			warn(err)
			return
		}
		if !ok {
			continue
		}
		if !validPreviewMenu(raw) {
			if rmErr := store.Remove(full); rmErr != nil {
				warn(rmErr)
				return
			}
			continue
		}
		if err := setKV(key, raw); err != nil {
			warn(err)
		}
	}
}

// previewMenuKeysForReceipt returns the sorted menu KV keys touched by a menu or history undo
// commit.
func previewMenuKeysForReceipt(r kernel.Receipt) []string {
	if !strings.HasPrefix(r.Command, "menu.") && r.Command != "history.undo" {
		return nil
	}
	var keys []string
	seen := map[string]bool{}
	for _, c := range r.Changes {
		if c.Table == previewValueTable && isPreviewMenuKey(c.ID) && !seen[c.ID] {
			seen[c.ID] = true
			keys = append(keys, c.ID)
		}
	}
	slices.Sort(keys)
	return keys
}

// syncPreviewMenuKey makes store match the current state value for key, removing empty or invalid
// entries and skipping writes when unchanged.
func syncPreviewMenuKey(store previewStore, key, value string, present bool, warn func(error)) {
	full := previewPrefix + key
	kept, ok, err := store.Get(full)
	if err != nil {
		warn(err)
		return
	}
	if !present || value == "" || !validPreviewMenu(value) {
		if ok {
			if err := store.Remove(full); err != nil {
				warn(err)
			}
		}
		return
	}
	if !ok || kept != value {
		if err := store.Set(full, value); err != nil {
			warn(err)
		}
	}
}

type previewMenuObserver struct {
	store previewStore
	getKV func(key string) (string, bool)
	warn  func(error)
}

func newPreviewMenuObserver(store previewStore, getKV func(key string) (string, bool), warn func(error)) kernel.Observer {
	if warn == nil {
		warn = func(error) {}
	}
	return previewMenuObserver{store: store, getKV: getKV, warn: warn}
}

func (o previewMenuObserver) Committed(_ context.Context, receipt kernel.Receipt) {
	for _, key := range previewMenuKeysForReceipt(receipt) {
		value, present := o.getKV(key)
		syncPreviewMenuKey(o.store, key, value, present, o.warn)
	}
}
