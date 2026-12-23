// SPDX-License-Identifier: MIT

package pages_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
)

// TestAllCommandsErrorViewerUndoAndEmptyHousehold verifies the Part 2 contract across all 9
// pages commands: viewer denial (ErrForbidden), error rejection without partial writes, exact
// Undo restore, and clean behavior (no panic) on an empty household for every query and command.
func TestAllCommandsErrorViewerUndoAndEmptyHousehold(t *testing.T) {
	ctx := t.Context()

	t.Run("viewer denied on all 9 commands", func(t *testing.T) {
		f, api := household(t)
		trip := row(t, api, "trip")
		f.Identity.Become(domain.RoleViewer)
		before := f.Store.Dump()

		calls := []struct {
			name string
			run  func() error
		}{
			{"Add", func() error { _, err := api.Add(ctx, pages.Draft{ID: "x", Name: "X"}); return err }},
			{"Edit", func() error { _, err := api.Edit(ctx, pages.Edit{Draft: trip.Draft, Stamp: trip.Stamp}); return err }},
			{"Move", func() error { _, err := api.Move(ctx, "car", "shop"); return err }},
			{"Remove", func() error { _, err := api.Remove(ctx, "car"); return err }},
			{"PutTile", func() error { _, err := api.PutTile(ctx, "car", "us:list"); return err }},
			{"TakeOff", func() error { _, err := api.TakeOff(ctx, "trip", "us:cost"); return err }},
			{"PlaceTile", func() error { _, err := api.PlaceTile(ctx, "trip", "us:cost", "us:cost"); return err }},
			{"ResizeTile", func() error { _, err := api.ResizeTile(ctx, "trip", "us:cost", pages.Full); return err }},
			{"RemoveLeft", func() error { _, err := api.RemoveLeft(ctx, "shop"); return err }},
		}
		if len(calls) != 9 {
			t.Fatalf("tested %d commands, want 9", len(calls))
		}
		for _, c := range calls {
			if err := c.run(); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("%s: got %v, want ErrForbidden", c.name, err)
			}
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("viewer calls mutated the store")
		}
	})

	t.Run("errors leave store unchanged on all 9 commands", func(t *testing.T) {
		checkErr := func(t *testing.T, name string, f *kerneltest.Fixture, wantErr error, run func() error) {
			t.Helper()
			before := f.Store.Dump()
			err := run()
			if err == nil {
				t.Fatalf("%s: expected error, got nil", name)
			}
			if wantErr != nil && !errors.Is(err, wantErr) {
				t.Fatalf("%s: got %v, want %v", name, err, wantErr)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("%s: failed command mutated the store", name)
			}
		}

		f, api := household(t)
		checkErr(t, "Add", f, kernel.ErrInvalid, func() error {
			_, err := api.Add(ctx, pages.Draft{ID: "x", Name: " "})
			return err
		})
		checkErr(t, "Edit", f, kernel.ErrNotFound, func() error {
			_, err := api.Edit(ctx, pages.Edit{Draft: pages.Draft{ID: "gone", Name: "Gone"}})
			return err
		})
		checkErr(t, "Move", f, kernel.ErrNotFound, func() error {
			_, err := api.Move(ctx, "gone", "car")
			return err
		})
		checkErr(t, "Remove", f, kernel.ErrNotFound, func() error {
			_, err := api.Remove(ctx, "gone")
			return err
		})
		checkErr(t, "PutTile", f, kernel.ErrNotFound, func() error {
			_, err := api.PutTile(ctx, "car", "us:gone")
			return err
		})
		checkErr(t, "TakeOff", f, kernel.ErrNotFound, func() error {
			_, err := api.TakeOff(ctx, "car", "us:list")
			return err
		})
		checkErr(t, "PlaceTile", f, kernel.ErrNotFound, func() error {
			_, err := api.PlaceTile(ctx, "trip", "us:cost", "us:list")
			return err
		})
		checkErr(t, "ResizeTile", f, kernel.ErrInvalid, func() error {
			_, err := api.ResizeTile(ctx, "trip", "us:cost", 0)
			return err
		})
		checkErr(t, "RemoveLeft", f, kernel.ErrNotFound, func() error {
			_, err := api.RemoveLeft(ctx, "gone")
			return err
		})
	})

	t.Run("undo restores exact store on all 9 commands", func(t *testing.T) {
		checkUndo := func(t *testing.T, name string, f *kerneltest.Fixture, run func() (kernel.Receipt, error)) {
			t.Helper()
			before := f.Store.Dump()
			receipt, err := run()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !receipt.Changed() {
				t.Fatalf("%s: expected receipt.Changed() == true", name)
			}
			if _, err := f.Undo(ctx, receipt); err != nil {
				t.Fatalf("%s undo: %v", name, err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("%s: undo did not restore exact store state", name)
			}
		}

		t.Run("Add", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "Add", f, func() (kernel.Receipt, error) {
				return api.Add(ctx, pages.Draft{ID: "new", Name: "New page", Opening: "Kept {{shop_kept}}"})
			})
		})

		t.Run("Edit", func(t *testing.T) {
			f, api := household(t)
			trip := row(t, api, "trip")
			checkUndo(t, "Edit", f, func() (kernel.Receipt, error) {
				return api.Edit(ctx, pages.Edit{
					Draft: pages.Draft{ID: "trip", Name: "Holiday", Opening: "{{income}}", Hidden: false},
					Stamp: trip.Stamp,
				})
			})
		})

		t.Run("Move", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "Move", f, func() (kernel.Receipt, error) {
				return api.Move(ctx, "car", "shop")
			})
		})

		t.Run("Remove", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "Remove", f, func() (kernel.Receipt, error) {
				return api.Remove(ctx, "trip")
			})
		})

		t.Run("PutTile", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "PutTile", f, func() (kernel.Receipt, error) {
				return api.PutTile(ctx, "car", "us:list")
			})
		})

		t.Run("TakeOff", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "TakeOff", f, func() (kernel.Receipt, error) {
				return api.TakeOff(ctx, "trip", "us:cost")
			})
		})

		t.Run("PlaceTile", func(t *testing.T) {
			f, api := household(t)
			if _, err := api.PutTile(ctx, "trip", "us:list"); err != nil {
				t.Fatal(err)
			}
			checkUndo(t, "PlaceTile", f, func() (kernel.Receipt, error) {
				return api.PlaceTile(ctx, "trip", "us:list", "us:cost")
			})
		})

		t.Run("ResizeTile", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "ResizeTile", f, func() (kernel.Receipt, error) {
				return api.ResizeTile(ctx, "trip", "us:cost", pages.Full)
			})
		})

		t.Run("RemoveLeft", func(t *testing.T) {
			f, api := household(t)
			checkUndo(t, "RemoveLeft", f, func() (kernel.Receipt, error) {
				return api.RemoveLeft(ctx, "shop")
			})
		})
	})

	t.Run("empty household queries and all 9 commands", func(t *testing.T) {
		f := kerneltest.New(t)
		api := pages.New(f.Kernel)

		// All 3 queries behave cleanly on an empty household.
		if _, err := api.Page(ctx, "shop"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Page: got %v, want ErrNotFound", err)
		}
		if l, err := api.List(ctx); err != nil || len(l.Pages) != 0 || !l.CanEdit {
			t.Errorf("List: got %+v, %v", l, err)
		}
		if slug, err := api.Address(ctx, "My Shop", ""); err != nil || slug != "my-shop" {
			t.Errorf("Address: got %q, %v", slug, err)
		}

		// All 9 commands behave cleanly on an empty household.
		before := f.Store.Dump()
		if _, err := api.Edit(ctx, pages.Edit{Draft: pages.Draft{ID: "gone", Name: "Gone"}}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Edit: got %v, want ErrNotFound", err)
		}
		if _, err := api.Move(ctx, "a", "b"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Move: got %v, want ErrNotFound", err)
		}
		if _, err := api.Remove(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Remove: got %v, want ErrNotFound", err)
		}
		if _, err := api.PutTile(ctx, "gone", "us:t"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("PutTile: got %v, want ErrNotFound", err)
		}
		if _, err := api.TakeOff(ctx, "gone", "us:t"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("TakeOff: got %v, want ErrNotFound", err)
		}
		if _, err := api.PlaceTile(ctx, "gone", "us:a", "us:b"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("PlaceTile: got %v, want ErrNotFound", err)
		}
		if _, err := api.ResizeTile(ctx, "gone", "us:t", pages.Full); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("ResizeTile: got %v, want ErrNotFound", err)
		}
		if _, err := api.RemoveLeft(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("RemoveLeft: got %v, want ErrNotFound", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("empty-household errors mutated the store")
		}

		rec, err := api.Add(ctx, pages.Draft{ID: "first", Name: "First page"})
		if err != nil {
			t.Fatalf("empty household Add: %v", err)
		}
		if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatalf("empty household Add undo: %v", err)
		}
	})
}
