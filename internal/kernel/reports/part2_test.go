// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// TestEveryCommandPart2 checks error, viewer, Undo, and empty-household handling for all five
// commands of reports: Choose, SaveView, ForgetView, EditTax, and RemoveCopy.
func TestEveryCommandPart2(t *testing.T) {
	ctx := t.Context()
	f, api := empty(t, "USD")
	if !page(t, api, reports.View{}).Empty {
		t.Fatal("expected empty reports page")
	}

	// Empty household: Choose, SaveView, ForgetView, EditTax, RemoveCopy (with Undo).
	before := f.Store.Dump()
	r, err := api.Choose(ctx, reports.Time{Kind: reports.Month, From: on(3, 1)}, reports.Nothing)
	if err != nil {
		t.Fatalf("empty Choose: %v", err)
	}
	if _, err := f.Undo(ctx, r); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("Undo Choose: %v", err)
	}

	r, err = api.SaveView(ctx, "v1", "Empty view", reports.View{Time: reports.Time{Kind: reports.Month, From: on(3, 1)}})
	if err != nil {
		t.Fatalf("empty SaveView: %v", err)
	}
	if _, err := f.Undo(ctx, r); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("Undo SaveView: %v", err)
	}
	if _, err := api.SaveView(ctx, "v1", "Empty view", reports.View{Time: reports.Time{Kind: reports.Month, From: on(3, 1)}}); err != nil {
		t.Fatalf("re-SaveView: %v", err)
	}
	afterSave := f.Store.Dump()
	fr, err := api.ForgetView(ctx, "v1")
	if err != nil {
		t.Fatalf("empty ForgetView: %v", err)
	}
	if _, err := f.Undo(ctx, fr); err != nil || !reflect.DeepEqual(afterSave, f.Store.Dump()) {
		t.Fatalf("Undo ForgetView: %v", err)
	}
	if _, err := api.ForgetView(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.ForgetView(ctx, "v1"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty ForgetView missing: got %v, want ErrNotFound", err)
	}

	stamp := tax(t, api, 2026).Stamp
	rate := 2500
	beforeTax := f.Store.Dump()
	tr, err := api.EditTax(ctx, reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{Year: 2026, Rate: &rate}})
	if err != nil {
		t.Fatalf("empty EditTax: %v", err)
	}
	if _, err := f.Undo(ctx, tr); err != nil || !reflect.DeepEqual(beforeTax, f.Store.Dump()) {
		t.Fatalf("Undo EditTax: %v", err)
	}

	if _, err := api.RemoveCopy(ctx, "none"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("empty RemoveCopy: got %v, want ErrNotFound", err)
	}
	value(t, f, kernel.Values, "cashflux:report-snapshots", `[{"id":"c1","takenAt":"2026-01-31T10:00:00Z","periodLabel":"Jan","base":"USD","income":100,"expense":50}]`)
	beforeCopy := f.Store.Dump()
	cr, err := api.RemoveCopy(ctx, "c1")
	if err != nil {
		t.Fatalf("RemoveCopy: %v", err)
	}
	if _, err := f.Undo(ctx, cr); err != nil || !reflect.DeepEqual(beforeCopy, f.Store.Dump()) {
		t.Fatalf("Undo RemoveCopy: %v", err)
	}

	// Viewer: EditOwn (Choose, SaveView, ForgetView) allowed; EditRecords (EditTax, RemoveCopy) forbidden.
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Choose(ctx, reports.Time{Kind: reports.Months, Months: 6}, reports.Nothing); err != nil {
		t.Errorf("viewer Choose: %v", err)
	}
	if _, err := api.SaveView(ctx, "vv1", "Viewer view", reports.View{}); err != nil {
		t.Errorf("viewer SaveView: %v", err)
	}
	if _, err := api.ForgetView(ctx, "vv1"); err != nil {
		t.Errorf("viewer ForgetView: %v", err)
	}
	if _, err := api.EditTax(ctx, reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{Year: 2026}}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer EditTax: got %v, want ErrForbidden", err)
	}
	if _, err := api.RemoveCopy(ctx, "c1"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer RemoveCopy: got %v, want ErrForbidden", err)
	}

	// Failed commit leaves store unchanged for all 5 commands.
	f.Identity.Become(domain.RoleOwner)
	if _, err := api.SaveView(ctx, "keep", "Keep", reports.View{}); err != nil {
		t.Fatal(err)
	}
	snap := f.Store.Dump()
	cmds := map[string]func() error{
		"Choose": func() error {
			_, err := api.Choose(ctx, reports.Time{Kind: reports.Year, From: on(3, 1)}, reports.Nothing)
			return err
		},
		"SaveView":   func() error { _, err := api.SaveView(ctx, "v2", "V2", reports.View{}); return err },
		"ForgetView": func() error { _, err := api.ForgetView(ctx, "keep"); return err },
		"EditTax": func() error {
			_, err := api.EditTax(ctx, reports.TaxEdit{Stamp: stamp, TaxDraft: reports.TaxDraft{Year: 2026, Rate: &rate}})
			return err
		},
		"RemoveCopy": func() error { _, err := api.RemoveCopy(ctx, "c1"); return err },
	}
	for name, run := range cmds {
		f.Store.FailCommits(errors.New("disk full"))
		if err := run(); err == nil {
			t.Errorf("%s on failed commit returned nil", name)
		}
		f.Store.FailCommits(nil)
	}
	if !reflect.DeepEqual(snap, f.Store.Dump()) {
		t.Fatal("failed commit changed store")
	}
}
