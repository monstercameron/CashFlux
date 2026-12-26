// SPDX-License-Identifier: MIT

package device_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func TestLasting(t *testing.T) {
	ctx, f := t.Context(), home(t)
	is := func(d *device.Device, want settings.Permission, due bool) {
		t.Helper()
		if got := must(t, d.Safety).Lasting; got != want {
			t.Errorf("the browser %q, want %q", got, want)
		}
		if got := d.LastingDue(ctx); got != due {
			t.Errorf("it is offered: %v", got)
		}
	}
	is(f.Device, settings.PermissionNone, false)
	if got := must(t, f.AskLasting); got != settings.PermissionNone {
		t.Errorf("asked nobody and got %q", got)
	}

	agreed, answer, broken := false, settings.PermissionRefused, error(nil)
	d := device.New(f.app, device.Options{Drawer: f.drawer, Lasting: func(_ context.Context, ask bool) (settings.Permission, error) {
		switch {
		case broken != nil:
			return "", broken
		case agreed:
			return settings.PermissionOn, nil
		case ask:
			agreed = answer == settings.PermissionOn
			return answer, nil
		}
		return settings.PermissionOff, nil
	}})
	is(d, settings.PermissionOff, true)
	broken = errors.New("broken")
	if err := failed(d.AskLasting(ctx)); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
	is(d, settings.PermissionNone, false)
	broken = nil
	is(d, settings.PermissionOff, true) // nobody has answered
	if got := must(t, d.AskLasting); got != settings.PermissionRefused {
		t.Errorf("got %q", got)
	}
	is(d, settings.PermissionRefused, false)
	answer = settings.PermissionOn
	if got := must(t, d.AskLasting); got != settings.PermissionOn {
		t.Errorf("got %q", got)
	}
	is(d, settings.PermissionOn, false)
	agreed = false
	is(d, settings.PermissionRefused, false)
}

func TestLastingLater(t *testing.T) {
	f := home(t)
	d := device.New(f.app, device.Options{Drawer: f.drawer, Lasting: func(context.Context, bool) (settings.Permission, error) { return settings.PermissionOff, nil }})
	ok(t, d.LastingLater(t.Context()))
	if d.LastingDue(t.Context()) {
		t.Error("it is offered again")
	}
	f.drawer.fails = device.ErrNoRoom
	refused(t, d.LastingLater(t.Context()), ": settings.problem.noRoom")
}

func TestLastingNotOfferedOnSampleHousehold(t *testing.T) {
	ctx, f := t.Context(), home(t)
	d := device.New(f.app, device.Options{Drawer: f.drawer, Lasting: func(context.Context, bool) (settings.Permission, error) {
		return settings.PermissionOff, nil
	}})
	if !d.LastingDue(ctx) {
		t.Fatal("expected LastingDue on non-sample household")
	}
	if err := f.app.SetKV("cashflux:sampleActive", "1"); err != nil {
		t.Fatalf("SetKV sampleActive: %v", err)
	}
	if d.LastingDue(ctx) {
		t.Fatal("LastingDue must be false while sample household is active")
	}
	if err := f.app.SetKV("cashflux:sampleActive", "0"); err != nil {
		t.Fatalf("clear sampleActive: %v", err)
	}
	if !d.LastingDue(ctx) {
		t.Fatal("expected LastingDue once sample household is no longer active")
	}
}
