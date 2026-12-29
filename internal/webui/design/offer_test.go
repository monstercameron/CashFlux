// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A message offers Undo for as long as it would go through. When something else has changed the record since, it says so
// and leads to Activity. A change of another record leaves the offer alone.
func TestAMessageOffersNoUndoThatIsRefused(t *testing.T) {
	app := webuitest.New(t)
	named := func(id, name string) kernel.Command {
		return kernel.Command{Name: "test.name", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: name, Kind: domain.KindExpense})
		}}
	}
	run := func(cmd kernel.Command) {
		t.Helper()
		if _, err := app.Kernel.Do(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	run(named("food", "Food"))
	s := draw(t, app, func(ctx context.Context) h.Node {
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save"), OnClick: func() {
			command.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
				return app.Kernel.Do(ctx, named("food", "Groceries"))
			}, Done: kit.Lit("Changes saved")})
		}})
	})
	s.Press("button", "Save")
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "Changes saved") })
	run(named("fun", "Fun"))
	s.Flush()
	s.Press("button", "Undo")
	s.WaitFor("the Undo", func() bool { return strings.Contains(s.Text(), "Undone") })
	if got := kerneltest.All(t, app.Fixture, kernel.Categories); len(got) != 2 || got[0].Name != "Food" {
		t.Errorf("after the Undo there is %v", got)
	}

	s.Press("button", "Save")
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "Changes saved") })
	run(named("food", "Meals"))
	s.WaitFor("the way to Activity", func() bool { return strings.Contains(s.Text(), "Open Activity") })
	if text := s.Text(); strings.Contains(text, "Undo") || !strings.Contains(text, "Changes saved") || !strings.Contains(text, "Something else has changed it since.") {
		t.Errorf("the message says %q", text)
	}
}

// Somebody can press before the message knows. Then nothing changes, and the refusal leads to Activity too.
func TestAnUndoThatComesTooLateLeadsToActivity(t *testing.T) {
	app := webuitest.New(t)
	named := func(name string) kernel.Command {
		return kernel.Command{Name: "test.name", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: name, Kind: domain.KindExpense})
		}}
	}
	s := draw(t, app, func(ctx context.Context) h.Node {
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save"), OnClick: func() {
			command.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
				receipt, err := app.Kernel.Do(ctx, named("Food"))
				if err == nil {
					_, err = app.Kernel.Do(ctx, named("Meals"))
				}
				return receipt, err
			}, Done: kit.Lit("Changes saved")})
		}})
	})
	s.Press("button", "Save")
	s.Press("button", "Undo")
	s.WaitFor("the refusal", func() bool { return strings.Contains(s.Text(), "Open Activity") })
	if got := kerneltest.All(t, app.Fixture, kernel.Categories); len(got) != 1 || got[0].Name != "Meals" {
		t.Errorf("it changed something: %v", got)
	}
}

// Attaching a second document, or saving a second edit to the same record through a form, must not
// turn the older message into "Something else has changed it since…": while the newer save commits
// and finishes writing, the older message stays quiet or simply goes before the new one replaces it.
func TestANewerSaveDoesNotWarnAboutTheOlderMessage(t *testing.T) {
	app := webuitest.New(t)
	type draft struct{ Name string }
	step := 0
	finishSecond := make(chan struct{})
	secondCommitted := make(chan struct{})
	named := func(name string) kernel.Command {
		return kernel.Command{Name: "test.name", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: name, Kind: domain.KindExpense})
		}}
	}
	s := draw(t, app, func(ctx context.Context) h.Node {
		return design.Editor(ctx, design.EditorOpts[draft]{
			Initial:   draft{Name: "Food"},
			SaveLabel: kit.Lit("Attach document"),
			Saved:     kit.Lit("Document attached"),
			Save: func(ctx context.Context, d draft) (kernel.Receipt, error) {
				step++
				name := "First"
				if step > 1 {
					name = "Second"
				}
				receipt, err := app.Kernel.Do(ctx, named(name))
				if step > 1 {
					close(secondCommitted)
					<-finishSecond
				}
				return receipt, err
			},
			Fields: func(m *validate.TypedForm[draft]) []widgets.FormField[draft] {
				return []widgets.FormField[draft]{
					design.TextInput(m, widgets.Field{Name: "name", Label: kit.Lit("Name")},
						func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
				}
			},
		})
	})
	s.Press("button", "Attach document")
	s.WaitFor("first message", func() bool {
		return strings.Contains(s.Text(), "Document attached") && strings.Contains(s.Text(), "Undo")
	})

	s.Press("button", "Attach document")
	<-secondCommitted
	s.Flush()
	if text := s.Text(); strings.Contains(text, "Something else has changed it since") || strings.Contains(text, "Open Activity") {
		close(finishSecond)
		t.Fatalf("during a newer save of the same kind, the older message said: %q", text)
	}
	// Even after refresh's longestHold (1 s) fires while the second save still writes to disk, the
	// older message simply goes instead of warning that something else changed it.
	time.Sleep(1150 * time.Millisecond)
	s.Flush()
	if text := s.Text(); strings.Contains(text, "Something else has changed it since") || strings.Contains(text, "Open Activity") || strings.Contains(text, "Undo") {
		close(finishSecond)
		t.Fatalf("while a slow newer save still ran, the older message stayed or warned: %q", text)
	}
	close(finishSecond)
	s.WaitFor("second message", func() bool {
		return strings.Contains(s.Text(), "Document attached") && strings.Contains(s.Text(), "Undo")
	})
	if text := s.Text(); strings.Contains(text, "Something else has changed it since") || strings.Contains(text, "Open Activity") {
		t.Fatalf("after the second save, the message said: %q", text)
	}
}

// When the person loses the right to change records while an Undo message is up, Undo leaves the
// message without claiming that something else changed the record.
func TestAMessageDropsUndoWhenThePersonLosesTheRight(t *testing.T) {
	app := webuitest.New(t)
	named := func(id, name string) kernel.Command {
		return kernel.Command{Name: "test.name", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: id, Name: name, Kind: domain.KindExpense})
		}}
	}
	if _, err := app.Kernel.Do(t.Context(), named("food", "Food")); err != nil {
		t.Fatal(err)
	}
	s := draw(t, app, func(ctx context.Context) h.Node {
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save"), OnClick: func() {
			command.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
				return app.Kernel.Do(ctx, named("food", "Groceries"))
			}, Done: kit.Lit("Changes saved")})
		}})
	})
	s.Press("button", "Save")
	s.WaitFor("the message with Undo", func() bool {
		return strings.Contains(s.Text(), "Changes saved") && strings.Contains(s.Text(), "Undo")
	})
	app.Identity.Become(domain.RoleViewer)
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "member-viewer", Name: "Kim", Role: domain.RoleViewer})
	app.Tell(t.Context(), "sync.changed")
	s.WaitFor("Undo to go away", func() bool {
		return strings.Contains(s.Text(), "Changes saved") && !strings.Contains(s.Text(), "Undo")
	})
	if text := s.Text(); strings.Contains(text, "Something else has changed it since") || strings.Contains(text, "Open Activity") {
		t.Fatalf("after losing edit right, message said: %q", text)
	}
}
