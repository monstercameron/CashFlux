// SPDX-License-Identifier: MIT

package notifications_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// TestEveryCommandPart2 checks error, viewer/stranger access, Undo, and empty-household handling
// for all ten commands of notifications.
func TestEveryCommandPart2(t *testing.T) {
	ctx := t.Context()

	// Empty household: all 10 commands succeed without panic or error.
	ef := kerneltest.New(t)
	en := notifications.New(ef.Kernel)
	if _, err := en.Check(ctx); err != nil {
		t.Fatalf("empty Check: %v", err)
	}
	note := notifications.Note{ID: "n1", Severity: notifications.Info, Title: copytext.Plain("Note"), Body: copytext.Plain("Body")}
	if _, err := en.Post(ctx, note); err != nil {
		t.Fatalf("empty Post: %v", err)
	}
	if _, err := en.SetRead(ctx, true, "n1"); err != nil {
		t.Fatalf("empty SetRead: %v", err)
	}
	if _, err := en.Snooze(ctx, 2, "n1"); err != nil {
		t.Fatalf("empty Snooze: %v", err)
	}
	if _, err := en.Wake(ctx, "n1"); err != nil {
		t.Fatalf("empty Wake: %v", err)
	}
	d1, err := en.Dismiss(ctx, "n1")
	if err != nil {
		t.Fatalf("empty Dismiss: %v", err)
	}
	if _, err := en.Restore(ctx, d1); err != nil {
		t.Fatalf("empty Restore: %v", err)
	}
	dAll, err := en.DismissAll(ctx)
	if err != nil {
		t.Fatalf("empty DismissAll: %v", err)
	}
	if _, err := en.Restore(ctx, dAll); err != nil {
		t.Fatalf("empty Restore all: %v", err)
	}
	if _, err := en.Visit(ctx, "win:1"); err != nil {
		t.Fatalf("empty Visit: %v", err)
	}
	if _, err := en.ClearHistory(ctx); err != nil {
		t.Fatalf("empty ClearHistory: %v", err)
	}

	// Undo for every command on a populated household.
	undoCheck := func(name string, f *kerneltest.Fixture, receipt kernel.Receipt, before map[string]map[string]string) {
		t.Helper()
		if !receipt.Changed() {
			t.Fatalf("%s did not change store", name)
		}
		if _, err := f.Kernel.Undo(ctx, receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatalf("%s Undo did not restore store: %v", name, err)
		}
	}

	f, n := household(t)
	before := f.Store.Dump()
	raised, err := n.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Check", f, raised.Receipt, before)
	check(t, n)

	before = f.Store.Dump()
	r, err := n.Post(ctx, note)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Post", f, r, before)

	before = f.Store.Dump()
	r, err = n.SetRead(ctx, true, bill)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("SetRead", f, r, before)

	before = f.Store.Dump()
	r, err = n.Snooze(ctx, 2, bill)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Snooze", f, r, before)

	if _, err := n.Snooze(ctx, 2, bill); err != nil {
		t.Fatal(err)
	}
	before = f.Store.Dump()
	r, err = n.Wake(ctx, bill)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Wake", f, r, before)

	before = f.Store.Dump()
	d, err := n.Dismiss(ctx, bill)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Dismiss", f, d.Receipt, before)

	d, err = n.Dismiss(ctx, bill)
	if err != nil {
		t.Fatal(err)
	}
	before = f.Store.Dump()
	r, err = n.Restore(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Restore", f, r, before)

	before = f.Store.Dump()
	da, err := n.DismissAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("DismissAll", f, da.Receipt, before)

	before = f.Store.Dump()
	r, err = n.Visit(ctx, "win:1")
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("Visit", f, r, before)

	before = f.Store.Dump()
	r, err = n.ClearHistory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	undoCheck("ClearHistory", f, r, before)

	// Viewer allowed (EditOwn) and stranger refused (ErrForbidden), plus FailCommits on all 10 commands.
	f2, n2 := checked(t)
	if _, err := n2.Snooze(ctx, 2, low); err != nil {
		t.Fatal(err)
	}
	gone, err := n2.Dismiss(ctx, sofa)
	if err != nil {
		t.Fatal(err)
	}
	cmds := map[string]func() error{
		"Check": func() error { _, err := n2.Check(ctx); return err },
		"Post": func() error {
			_, err := n2.Post(ctx, notifications.Note{ID: "n2", Severity: notifications.Info, Title: copytext.Plain("T")})
			return err
		},
		"SetRead":      func() error { _, err := n2.SetRead(ctx, true, bill); return err },
		"Snooze":       func() error { _, err := n2.Snooze(ctx, 2, bill); return err },
		"Wake":         func() error { _, err := n2.Wake(ctx, low); return err },
		"Dismiss":      func() error { _, err := n2.Dismiss(ctx, bill); return err },
		"DismissAll":   func() error { _, err := n2.DismissAll(ctx); return err },
		"Restore":      func() error { _, err := n2.Restore(ctx, gone); return err },
		"Visit":        func() error { _, err := n2.Visit(ctx, "win:2"); return err },
		"ClearHistory": func() error { _, err := n2.ClearHistory(ctx); return err },
	}
	snap := f2.Store.Dump()
	f2.Identity.Become("stranger")
	for name, run := range cmds {
		if err := run(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by stranger: got %v, want ErrForbidden", name, err)
		}
	}
	f2.Identity.Become(domain.RoleViewer)
	for name, run := range cmds {
		if name == "Check" {
			continue // checked has no new alerts to write; Check failure is tested on a fresh household below.
		}
		f2.Store.FailCommits(errors.New("disk full"))
		if err := run(); err == nil {
			t.Errorf("%s on failed commit returned nil", name)
		}
		f2.Store.FailCommits(nil)
	}
	if !reflect.DeepEqual(snap, f2.Store.Dump()) {
		t.Fatal("refused or failed command changed store")
	}
	f3, n3 := household(t)
	snap3 := f3.Store.Dump()
	f3.Store.FailCommits(errors.New("disk full"))
	if _, err := n3.Check(ctx); err == nil {
		t.Error("Check on failed commit returned nil")
	}
	f3.Store.FailCommits(nil)
	if !reflect.DeepEqual(snap3, f3.Store.Dump()) {
		t.Fatal("failed Check changed store")
	}
}
