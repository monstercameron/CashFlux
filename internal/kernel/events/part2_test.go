// SPDX-License-Identifier: MIT

package events_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestEveryCommandPart2 checks error, viewer refusal, Undo, and empty-household handling for all
// five commands of events: Add, Edit, Choose, Remove, and SetTagged.
func TestEveryCommandPart2(t *testing.T) {
	ctx := t.Context()

	// Empty household: Add, Edit, Choose, Remove, SetTagged.
	ef := kerneltest.New(t)
	eapi := events.New(ef.Kernel)
	if p := page(t, eapi); len(p.Events) != 0 || p.Focus != nil {
		t.Fatalf("empty page: %+v", p)
	}
	ebefore := ef.Store.Dump()
	added, err := eapi.Add(ctx, events.Draft{ID: "e1", Name: "Empty trip", FirstDay: day(5), LastDay: day(7)})
	if err != nil || added.Transactions != 0 || added.Proposed != 0 {
		t.Fatalf("empty Add: %+v, %v", added, err)
	}
	row := page(t, eapi).Events[0]
	edited, err := eapi.Edit(ctx, events.Edit{Draft: events.Draft{ID: "e1", Name: "Renamed", FirstDay: day(5), LastDay: day(8)}, Stamp: row.Stamp})
	if err != nil {
		t.Fatalf("empty Edit: %v", err)
	}
	if _, err := eapi.Choose(ctx, events.Choice{EventID: "e1"}); err != nil {
		t.Fatalf("empty Choose: %v", err)
	}
	if _, err := eapi.SetTagged(ctx, "e1", "no-txn", true); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty SetTagged: got %v, want ErrNotFound", err)
	}
	if _, err := ef.Undo(ctx, edited.Receipt); err != nil {
		t.Fatalf("Undo Edit: %v", err)
	}
	removed, err := eapi.Remove(ctx, "e1")
	if err != nil {
		t.Fatalf("empty Remove: %v", err)
	}
	if _, err := ef.Undo(ctx, removed); err != nil {
		t.Fatalf("Undo Remove: %v", err)
	}
	if _, err := eapi.Remove(ctx, "e1"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ebefore, ef.Store.Dump()) {
		t.Fatal("empty household did not return to clean state")
	}

	// Populated household: Undo, viewer refusal, and commit failure for every command.
	f, api := household(t)
	beforeAdd := f.Store.Dump()
	addRes, err := api.Add(ctx, trip())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(ctx, addRes.Receipt); err != nil || !reflect.DeepEqual(beforeAdd, f.Store.Dump()) {
		t.Fatalf("Undo Add: %v", err)
	}
	if _, err := api.Add(ctx, trip()); err != nil {
		t.Fatal(err)
	}

	// Edit Undo
	beforeEdit := f.Store.Dump()
	row = page(t, api).Events[0]
	ed := events.Edit{Draft: row.Draft, Stamp: row.Stamp}
	ed.Name = "Updated"
	editRes, err := api.Edit(ctx, ed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(ctx, editRes.Receipt); err != nil || !reflect.DeepEqual(beforeEdit, f.Store.Dump()) {
		t.Fatalf("Undo Edit: %v", err)
	}

	// SetTagged Undo
	beforeTag := f.Store.Dump()
	tagRes, err := api.SetTagged(ctx, "trip", "after", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(ctx, tagRes); err != nil || !reflect.DeepEqual(beforeTag, f.Store.Dump()) {
		t.Fatalf("Undo SetTagged: %v", err)
	}

	// Choose Undo
	ch, err := api.Choosing(ctx, "trip")
	if err != nil || len(ch.Payments) == 0 {
		t.Fatalf("Choosing: %+v, %v", ch, err)
	}
	beforeChoose := f.Store.Dump()
	chooseRes, err := api.Choose(ctx, events.Choice{EventID: "trip", Leave: []events.Ref{ch.Payments[0].Ref}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(ctx, chooseRes.Receipt); err != nil || !reflect.DeepEqual(beforeChoose, f.Store.Dump()) {
		t.Fatalf("Undo Choose: %v", err)
	}

	// Viewer refusal + FailCommits for all 5 commands including Choose.
	row = page(t, api).Events[0]
	ch, _ = api.Choosing(ctx, "trip")
	renamed := row.Draft
	renamed.Name = "Renamed"
	cmds := map[string]func() error{
		"Add":  func() error { _, err := api.Add(ctx, events.Draft{ID: "x", Name: "X", FirstDay: day(1)}); return err },
		"Edit": func() error { _, err := api.Edit(ctx, events.Edit{Draft: renamed, Stamp: row.Stamp}); return err },
		"Choose": func() error {
			_, err := api.Choose(ctx, events.Choice{EventID: "trip", Leave: []events.Ref{ch.Payments[0].Ref}})
			return err
		},
		"Remove":    func() error { _, err := api.Remove(ctx, "trip"); return err },
		"SetTagged": func() error { _, err := api.SetTagged(ctx, "trip", "after", true); return err },
	}
	before := f.Store.Dump()
	f.Identity.Become(domain.RoleViewer)
	for name, run := range cmds {
		if err := run(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s by viewer: got %v, want ErrForbidden", name, err)
		}
	}
	f.Identity.Become(domain.RoleOwner)
	for name, run := range cmds {
		f.Store.FailCommits(errors.New("disk full"))
		if err := run(); err == nil {
			t.Errorf("%s on failed commit returned nil", name)
		}
		f.Store.FailCommits(nil)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("refused or failed command changed store")
	}
}
