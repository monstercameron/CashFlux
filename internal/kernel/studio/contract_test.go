// SPDX-License-Identifier: MIT

package studio_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

// TestAllCommandsErrorViewerUndoAndEmptyHousehold verifies the Part 2 contract across all 7
// studio commands: viewer denial (ErrForbidden), error rejection without partial writes, exact
// Undo restore, and clean behavior (no panic) on an empty household for every query and command.
func TestAllCommandsErrorViewerUndoAndEmptyHousehold(t *testing.T) {
	ctx := t.Context()

	t.Run("viewer denied on all 7 commands", func(t *testing.T) {
		h := household(t)
		h.add(t, on(figure("income"), "home"))
		opened := h.form(t, studio.Seed{TileID: "us:t"})
		fig := h.figure(t, "kept")
		h.Identity.Become(domain.RoleViewer)
		before := h.Store.Dump()

		calls := []struct {
			name string
			run  func() error
		}{
			{"AddTile", func() error { _, err := h.AddTile(ctx, figure("expense")); return err }},
			{"EditTile", func() error {
				_, err := h.EditTile(ctx, studio.Edit{Draft: opened.Draft, Stamp: opened.Stamp})
				return err
			}},
			{"RemoveTile", func() error { _, err := h.RemoveTile(ctx, "us:t"); return err }},
			{"Press", func() error { _, err := h.Press(ctx, "us:t", "a", "p1"); return err }},
			{"AddFigure", func() error {
				_, err := h.AddFigure(ctx, studio.FigureDraft{Title: "Extra", Formula: "1"})
				return err
			}},
			{"EditFigure", func() error {
				_, err := h.EditFigure(ctx, studio.FigureEdit{
					FigureDraft: studio.FigureDraft{Name: "kept", Title: "Kept", Formula: "income"},
					Stamp:       fig.Stamp,
				})
				return err
			}},
			{"RemoveFigure", func() error { _, err := h.RemoveFigure(ctx, "kept"); return err }},
		}
		if len(calls) != 7 {
			t.Fatalf("tested %d commands, want 7", len(calls))
		}
		for _, c := range calls {
			if err := c.run(); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("%s: got %v, want ErrForbidden", c.name, err)
			}
		}
		if !reflect.DeepEqual(before, h.Store.Dump()) {
			t.Error("viewer calls mutated the store")
		}
	})

	t.Run("errors leave store unchanged on all 7 commands", func(t *testing.T) {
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

		h := household(t)
		h.add(t, on(figure("income"), "home"))
		checkErr(t, "AddTile", h.Fixture, kernel.ErrInvalid, func() error {
			d := figure("income")
			d.ID = "bad"
			_, err := h.AddTile(ctx, d)
			return err
		})
		checkErr(t, "EditTile", h.Fixture, kernel.ErrNotFound, func() error {
			_, err := h.EditTile(ctx, studio.Edit{Draft: studio.Draft{ID: "us:gone"}})
			return err
		})
		checkErr(t, "RemoveTile", h.Fixture, kernel.ErrNotFound, func() error {
			_, err := h.RemoveTile(ctx, "us:gone")
			return err
		})
		checkErr(t, "Press", h.Fixture, kernel.ErrInvalid, func() error {
			_, err := h.Press(ctx, "us:t", "a", " ")
			return err
		})
		checkErr(t, "AddFigure", h.Fixture, kernel.ErrInvalid, func() error {
			_, err := h.AddFigure(ctx, studio.FigureDraft{Name: "income", Title: "Dup", Formula: "1"})
			return err
		})
		checkErr(t, "EditFigure", h.Fixture, kernel.ErrNotFound, func() error {
			_, err := h.EditFigure(ctx, studio.FigureEdit{FigureDraft: studio.FigureDraft{Name: "gone"}})
			return err
		})
		checkErr(t, "RemoveFigure", h.Fixture, kernel.ErrNotFound, func() error {
			_, err := h.RemoveFigure(ctx, "gone")
			return err
		})
	})

	t.Run("undo restores exact store on all 7 commands", func(t *testing.T) {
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

		t.Run("AddTile", func(t *testing.T) {
			h := household(t)
			checkUndo(t, "AddTile", h.Fixture, func() (kernel.Receipt, error) {
				return h.AddTile(ctx, on(figure("income"), "home", "trip"))
			})
		})

		t.Run("EditTile", func(t *testing.T) {
			h := household(t)
			h.add(t, on(figure("income"), "home", "trip"))
			opened := h.form(t, studio.Seed{TileID: "us:t"})
			opened.Draft.Title = "Updated"
			opened.Draft.Lines[0].Formula = "expense"
			opened.Draft.Places = []string{"trip", "shop"}
			checkUndo(t, "EditTile", h.Fixture, func() (kernel.Receipt, error) {
				return h.EditTile(ctx, studio.Edit{Draft: opened.Draft, Stamp: opened.Stamp})
			})
		})

		t.Run("RemoveTile", func(t *testing.T) {
			h := household(t)
			h.add(t, on(figure("income"), "home", "trip"))
			checkUndo(t, "RemoveTile", h.Fixture, func() (kernel.Receipt, error) {
				return h.RemoveTile(ctx, "us:t")
			})
		})

		t.Run("Press", func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = append(c.Reactions, studio.Reactions()...) })
			api := studio.New(f.Kernel, studio.Deeds{
				AddTask: func(ctx context.Context, id, title string) (kernel.Receipt, error) {
					return f.Do(ctx, kernel.Command{Name: "tasks.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
						return kernel.Create(tx, kernel.Tasks, domain.Task{ID: id, Title: title, Status: domain.StatusOpen})
					}})
				},
			})
			btn := steps(studio.Step{Kind: studio.Button, Press: studio.AddTask, Value: "Buy tea"})
			if _, err := api.AddTile(ctx, btn); err != nil {
				t.Fatal(err)
			}
			checkUndo(t, "Press", f, func() (kernel.Receipt, error) {
				return api.Press(ctx, "us:t", "a", "p1")
			})
		})

		t.Run("AddFigure", func(t *testing.T) {
			h := household(t)
			checkUndo(t, "AddFigure", h.Fixture, func() (kernel.Receipt, error) {
				return h.AddFigure(ctx, studio.FigureDraft{Title: "Spare", Formula: "income - expense", Shown: studio.Amount})
			})
		})

		t.Run("EditFigure", func(t *testing.T) {
			h := household(t)
			d := h.figure(t, "kept")
			checkUndo(t, "EditFigure", h.Fixture, func() (kernel.Receipt, error) {
				return h.EditFigure(ctx, studio.FigureEdit{
					FigureDraft: studio.FigureDraft{Name: "kept", Title: "Net kept", Formula: "income", Shown: d.Shown, About: "Updated"},
					Stamp:       d.Stamp,
				})
			})
		})

		t.Run("RemoveFigure", func(t *testing.T) {
			h := household(t)
			checkUndo(t, "RemoveFigure", h.Fixture, func() (kernel.Receipt, error) {
				return h.RemoveFigure(ctx, "kept")
			})
		})
	})

	t.Run("empty household queries and all 7 commands", func(t *testing.T) {
		f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions = append(c.Reactions, studio.Reactions()...) })
		api := studio.New(f.Kernel, studio.Deeds{})

		// All 10 queries behave cleanly on an empty household.
		if p, err := api.Page(ctx); err != nil || len(p.Tiles) != 0 || p.Used != 0 || p.OwnFigures != 0 {
			t.Errorf("Page: got %+v, %v", p, err)
		}
		if tl, err := api.Tiles(ctx, studio.TilesQuery{Values: true}); err != nil || tl.Count != 0 || tl.Total != 0 {
			t.Errorf("Tiles: got %+v, %v", tl, err)
		}
		if ready, err := api.Ready(ctx); err != nil || len(ready) == 0 {
			t.Errorf("Ready: got %d, %v", len(ready), err)
		}
		if fm, err := api.Form(ctx, studio.Seed{}); err != nil || !strings.HasPrefix(fm.Draft.ID, "us:") || len(fm.Figures) == 0 {
			t.Errorf("Form: got id=%q figs=%d, %v", fm.Draft.ID, len(fm.Figures), err)
		}
		if _, err := api.Tile(ctx, "us:gone", studio.View{}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Tile: got %v, want ErrNotFound", err)
		}
		if _, err := api.Preview(ctx, figure("income"), studio.View{}); err != nil {
			t.Errorf("Preview: got %v", err)
		}
		if converted, err := api.ToSteps(ctx, figure("income")); err != nil || len(converted.Steps) == 0 {
			t.Errorf("ToSteps: got %d steps, %v", len(converted.Steps), err)
		}
		if figs, err := api.Figures(ctx, ""); err != nil || figs.Own != 0 || len(figs.Groups) == 0 {
			t.Errorf("Figures: got own=%d groups=%d, %v", figs.Own, len(figs.Groups), err)
		}
		if _, err := api.Figure(ctx, "income"); err != nil {
			t.Errorf("Figure(income): got %v", err)
		}
		if _, err := api.Figure(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Figure(gone): got %v, want ErrNotFound", err)
		}
		if chk, err := api.Check(ctx, "income"); err != nil || chk.Problem != nil {
			t.Errorf("Check: got %+v, %v", chk, err)
		}

		// All 7 commands behave cleanly on an empty household.
		before := f.Store.Dump()
		if _, err := api.EditTile(ctx, studio.Edit{Draft: studio.Draft{ID: "us:gone"}}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("EditTile: got %v, want ErrNotFound", err)
		}
		if _, err := api.RemoveTile(ctx, "us:gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("RemoveTile: got %v, want ErrNotFound", err)
		}
		if _, err := api.Press(ctx, "us:gone", "a", "p1"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("Press: got %v, want ErrNotFound", err)
		}
		if _, err := api.EditFigure(ctx, studio.FigureEdit{FigureDraft: studio.FigureDraft{Name: "gone"}}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("EditFigure: got %v, want ErrNotFound", err)
		}
		if _, err := api.RemoveFigure(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("RemoveFigure: got %v, want ErrNotFound", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("empty-household errors mutated the store")
		}

		for _, step := range []struct {
			name string
			run  func() (kernel.Receipt, error)
		}{
			{"AddTile", func() (kernel.Receipt, error) { return api.AddTile(ctx, on(figure("income"), "home")) }},
			{"AddFigure", func() (kernel.Receipt, error) {
				return api.AddFigure(ctx, studio.FigureDraft{Title: "First", Formula: "income - expense"})
			}},
		} {
			snap := f.Store.Dump()
			rec, err := step.run()
			if err != nil {
				t.Fatalf("empty household %s: %v", step.name, err)
			}
			if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(snap, f.Store.Dump()) {
				t.Fatalf("empty household %s undo: %v", step.name, err)
			}
		}
	})
}
