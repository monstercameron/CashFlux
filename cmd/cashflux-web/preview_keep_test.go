// SPDX-License-Identifier: MIT

//go:build !js

package main

import (
	"bytes"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

type fakePreviewStore struct {
	data      map[string]string
	getErr    error
	setErr    error
	removeErr error
	keysErr   error
	writes    int
}

func newFakePreviewStore() *fakePreviewStore { return &fakePreviewStore{data: map[string]string{}} }

func (f *fakePreviewStore) Get(key string) (string, bool, error) {
	if f.getErr != nil {
		return "", false, f.getErr
	}
	v, ok := f.data[key]
	return v, ok, nil
}

func (f *fakePreviewStore) Set(key, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.data[key] = value
	f.writes++
	return nil
}

func (f *fakePreviewStore) Remove(key string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	delete(f.data, key)
	return nil
}

func (f *fakePreviewStore) Keys() ([]string, error) {
	if f.keysErr != nil {
		return nil, f.keysErr
	}
	out := make([]string, 0, len(f.data))
	for k := range f.data {
		out = append(out, k)
	}
	return out, nil
}

func TestPreviewDrawerKeepsOnlyActiveIdentity(t *testing.T) {
	store := newFakePreviewStore()
	d := newPreviewDrawer(store, nil)

	if err := d.Set(map[string]string{
		previewIdentityKey:     "ana",
		"cashflux:member-pins": `{"ana":"secret"}`,
		"cashflux:dataset":     `{"private":true}`,
	}); err != nil {
		t.Fatal(err)
	}

	// Only active-identity is written to localStorage with the preview prefix.
	wantStore := map[string]string{previewPrefix + previewIdentityKey: "ana"}
	if !maps.Equal(store.data, wantStore) {
		t.Fatalf("store = %v, want %v", store.data, wantStore)
	}
	if got, err := d.Get(previewIdentityKey); err != nil || got != "ana" {
		t.Fatalf("Get(identity) = %q, %v", got, err)
	}
	if got, err := d.Get("cashflux:member-pins"); err != nil || got != `{"ana":"secret"}` {
		t.Fatalf("Get(pins) = %q, %v", got, err)
	}

	// A new drawer on the same store sees active-identity, but not PINs.
	reloaded := newPreviewDrawer(store, nil)
	if got, _ := reloaded.Get(previewIdentityKey); got != "ana" {
		t.Fatalf("reloaded identity = %q, want ana", got)
	}
	if got, _ := reloaded.Get("cashflux:member-pins"); got != "" {
		t.Fatalf("reloaded pins leaked = %q", got)
	}

	// Empty value deletes from store and memory.
	if err := d.Set(map[string]string{previewIdentityKey: "", "cashflux:member-pins": ""}); err != nil {
		t.Fatal(err)
	}
	if len(store.data) != 0 {
		t.Fatalf("store not emptied: %v", store.data)
	}
	if got, _ := d.Get("cashflux:member-pins"); got != "" {
		t.Fatalf("memory pins not cleared: %q", got)
	}
}

// A browser that refuses storage, as in a private window, still lets somebody say who they are.
func TestPreviewDrawerWorksWithoutStorage(t *testing.T) {
	store, refused := newFakePreviewStore(), errors.New("refused")
	store.getErr, store.setErr, store.removeErr = refused, refused, refused
	var buf bytes.Buffer
	d := newPreviewDrawer(store, previewWarnOnce(slog.New(slog.NewTextHandler(&buf, nil))))
	for _, person := range []string{"ana", "ben", ""} {
		if err := d.Set(map[string]string{previewIdentityKey: person}); err != nil {
			t.Fatal(err)
		}
		if got, err := d.Get(previewIdentityKey); err != nil || got != person {
			t.Fatalf("chosen = %q, %v, want %q", got, err, person)
		}
	}
	if count := strings.Count(buf.String(), "level=WARN"); count != 1 {
		t.Fatalf("told %d times, want once:\n%s", count, buf.String())
	}
}

func TestLoadPreviewMenus(t *testing.T) {
	store := newFakePreviewStore()
	valid := `{"groups":[{"id":"plan","hidden":true}]}`
	store.data[previewPrefix+"cashflux:nav-menu:ana"] = valid
	store.data[previewPrefix+"cashflux:nav-menu:bad"] = `{not-json`
	store.data[previewPrefix+"cashflux:nav-menu:num"] = `7`
	store.data[previewPrefix+"cashflux:nav-menu:"] = valid
	store.data[previewPrefix+"cashflux:active-identity"] = "ana"
	store.data["other-app:cashflux:nav-menu:x"] = valid

	state := map[string]string{}
	loadPreviewMenus(store, func(k, v string) error {
		state[k] = v
		return nil
	}, nil)

	wantState := map[string]string{"cashflux:nav-menu:ana": valid}
	if !maps.Equal(state, wantState) {
		t.Fatalf("loaded state = %v, want %v", state, wantState)
	}
	if _, exists := store.data[previewPrefix+"cashflux:nav-menu:bad"]; exists {
		t.Error("invalid JSON menu was not removed")
	}
	if _, exists := store.data[previewPrefix+"cashflux:nav-menu:num"]; exists {
		t.Error("non-object JSON menu was not removed")
	}
	if store.data[previewPrefix+"cashflux:active-identity"] != "ana" {
		t.Error("active identity was touched by loadPreviewMenus")
	}
}

func TestSyncPreviewMenus(t *testing.T) {
	store := newFakePreviewStore()
	state := map[string]string{}
	valid := `{"groups":[{"id":"plan","hidden":true}]}`
	obs := newPreviewMenuObserver(store, func(k string) (string, bool) {
		v, ok := state[k]
		return v, ok
	}, nil)
	menuReceipt := func(cmd, id string) kernel.Receipt {
		return kernel.Receipt{Command: cmd, Changes: []kernel.Change{{Table: previewValueTable, ID: id}}}
	}

	state["cashflux:nav-menu:ben"] = valid
	obs.Committed(t.Context(), menuReceipt("events.add", "cashflux:nav-menu:ben"))
	if _, exists := store.data[previewPrefix+"cashflux:nav-menu:ben"]; exists {
		t.Fatal("unrelated command synced menu key")
	}
	obs.Committed(t.Context(), menuReceipt("menu.hide", "cashflux:nav-menu:ben"))
	if store.data[previewPrefix+"cashflux:nav-menu:ben"] != valid {
		t.Fatalf("menu.hide did not persist: %v", store.data)
	}
	writesAfterHide := store.writes
	obs.Committed(t.Context(), menuReceipt("menu.hide", "cashflux:nav-menu:ben"))
	if store.writes != writesAfterHide {
		t.Fatal("unchanged value triggered extra write")
	}
	delete(state, "cashflux:nav-menu:ben")
	obs.Committed(t.Context(), menuReceipt("menu.reset", "cashflux:nav-menu:ben"))
	if _, exists := store.data[previewPrefix+"cashflux:nav-menu:ben"]; exists {
		t.Fatal("menu.reset did not remove key")
	}
	state["cashflux:nav-menu:ben"] = valid
	obs.Committed(t.Context(), menuReceipt("menu.reset.undo", "cashflux:nav-menu:ben"))
	if store.data[previewPrefix+"cashflux:nav-menu:ben"] != valid {
		t.Fatal("menu.reset.undo did not restore key")
	}
	delete(state, "cashflux:nav-menu:ben")
	obs.Committed(t.Context(), menuReceipt("history.undo", "cashflux:nav-menu:ben"))
	if _, exists := store.data[previewPrefix+"cashflux:nav-menu:ben"]; exists {
		t.Fatal("history.undo did not remove key")
	}

	gotKeys := previewMenuKeysForReceipt(kernel.Receipt{
		Command: "menu.move",
		Changes: []kernel.Change{
			{Table: previewValueTable, ID: "cashflux:nav-menu:ben"},
			{Table: previewValueTable, ID: "cashflux:nav-menu:ana"},
			{Table: previewValueTable, ID: "cashflux:nav-menu:ana"},
			{Table: previewValueTable, ID: "other"},
			{Table: "other", ID: "cashflux:nav-menu:cam"},
		},
	})
	wantKeys := []string{"cashflux:nav-menu:ana", "cashflux:nav-menu:ben"}
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("previewMenuKeysForReceipt = %v, want %v", gotKeys, wantKeys)
	}
}
