// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
)

func TestNewPeopleWithoutDrawerUsesMemory(t *testing.T) {
	p := device.NewPeople(nil)
	if got, err := p.Chosen(); err != nil || got != "" {
		t.Fatalf("initial chosen = %q, %v", got, err)
	}
	ok(t, p.Choose("ana"))
	if got, err := p.Chosen(); err != nil || got != "ana" {
		t.Fatalf("chosen = %q, %v", got, err)
	}
	ok(t, p.KeepPINs(map[string]household.PIN{"ana": {Hash: "h", Salt: "s"}}))
	pins, err := p.PINs()
	ok(t, err)
	if got := pins["ana"]; got.Hash != "h" || got.Salt != "s" {
		t.Errorf("got %+v", got)
	}
}

func TestNewPeopleWithDrawerPersistsAndFailsClosed(t *testing.T) {
	d := &drawer{values: map[string]string{}}
	p := device.NewPeople(d)

	ok(t, p.Choose("ana"))
	if d.values["cashflux:active-identity"] != "ana" {
		t.Fatalf("stored identity = %q", d.values["cashflux:active-identity"])
	}
	if got, err := p.Chosen(); err != nil || got != "ana" {
		t.Fatalf("chosen = %q, %v", got, err)
	}

	ok(t, p.KeepPINs(map[string]household.PIN{"ana": {Hash: "hash-1", Salt: "salt-1"}}))
	if d.values["cashflux:member-pins"] == "" {
		t.Fatal("PINs were not written under cashflux:member-pins")
	}
	// A fresh instance on the same drawer sees both values.
	again := device.NewPeople(d)
	pins, err := again.PINs()
	ok(t, err)
	if got := pins["ana"]; got.Hash != "hash-1" || got.Salt != "salt-1" {
		t.Errorf("reloaded PIN = %+v", got)
	}

	// Clearing all PINs removes the key.
	ok(t, again.KeepPINs(map[string]household.PIN{}))
	if _, exists := d.values["cashflux:member-pins"]; exists {
		t.Errorf("empty PINs left %q", d.values["cashflux:member-pins"])
	}

	// Damaged or null JSON fails closed.
	for _, bad := range []string{"{", "null"} {
		d.values["cashflux:member-pins"] = bad
		if _, err := again.PINs(); err == nil {
			t.Errorf("%q was accepted as PINs", bad)
		}
	}

	// Unreadable drawer fails closed on reads and Choose.
	d.unread, d.failsAt = errors.New("locked"), 1
	if _, err := again.PINs(); err == nil {
		t.Error("PINs succeeded on unreadable drawer")
	}
	d.failsAt = 1
	if _, err := again.Chosen(); err == nil {
		t.Error("Chosen succeeded on unreadable drawer")
	}
	d.failsAt = 1
	if err := again.Choose("ben"); err == nil {
		t.Error("Choose succeeded on unreadable drawer")
	}
}
