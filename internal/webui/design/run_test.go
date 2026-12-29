// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestTheMessageSaysHowAChangeCanBeTakenBack(t *testing.T) {
	changed := []kernel.Change{{Table: "accounts", ID: "visa", After: json.RawMessage(`{}`)}}
	for _, c := range []struct {
		name    string
		receipt kernel.Receipt
		final   bool
		says    string
		undo    bool
	}{
		{name: "as always", receipt: kernel.Receipt{Changes: changed}, undo: true},
		{name: "only from this message", receipt: kernel.Receipt{Changes: changed, OnlyNow: true}, says: "You can only undo this here.", undo: true},
		{name: "never, and why", receipt: kernel.Receipt{Changes: changed, OnlyNow: true, Final: "kernel.undo.inUse"}, says: "something else still uses it"},
		{name: "never, says the page", receipt: kernel.Receipt{Changes: changed, OnlyNow: true}, final: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
				command := design.NewCommand(ctx)
				return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Go"), OnClick: func() {
					command.Run(design.RunOpts{Do: func(context.Context) (kernel.Receipt, error) { return c.receipt, nil }, Done: kit.Lit("Records replaced"), Final: c.final})
				}})
			})
			s.Press("button", "Go")
			s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "Records replaced") })
			if !strings.Contains(s.Text(), c.says) {
				t.Errorf("%q is missing in %q", c.says, s.Text())
			}
			if c.says == "" && strings.Contains(s.Text(), "only undo it") {
				t.Errorf("it says more than it should: %q", s.Text())
			}
			if got := strings.Contains(s.Text(), "Undo"); got != c.undo {
				t.Errorf("Undo is offered: %v", got)
			}
		})
	}
}

func TestATileHasItsSettingsOnTheBack(t *testing.T) {
	turned := rx.New(false)
	text := func(says string) func(context.Context) h.Node {
		return func(context.Context) h.Node { return h.P(h.T(says)) }
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Board(ctx, design.BoardOpts{Label: kit.Lit("Home"), Tiles: rx.Const([]design.Placed{{ID: "bills", Size: design.TileHalf}}),
			Tile: func(context.Context, string) design.Tile {
				return design.Tile{Title: kit.Lit("Bills"), Body: text("Two are due"), Back: text("Show paid ones"), Turned: turned.Get}
			}})
	})
	for _, back := range []bool{false, true, false} {
		turned.Set(back)
		s.Flush()
		if got := strings.Contains(s.Text(), "Show paid ones"); got != back || strings.Contains(s.Text(), "Two are due") == back || !strings.Contains(s.Text(), "Bills") {
			t.Errorf("turned over: %v, but it shows %q", back, s.Text())
		}
	}
}

func TestMultipleStudioTileNoticesCollapse(t *testing.T) {
	var notices []kernel.Notice
	for i := range 15 {
		notices = append(notices, kernel.Notice{Code: "studio.notice.tile", Args: []any{"Tile " + string(rune('A'+i))}})
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Delete"), OnClick: func() {
			command.Run(design.RunOpts{
				Do: func(context.Context) (kernel.Receipt, error) {
					return kernel.Receipt{Changes: []kernel.Change{{Table: "pages", ID: "p1"}}, Notices: notices}, nil
				},
				Done: kit.Lit("Page deleted"),
			})
		}})
	})
	s.Press("button", "Delete")
	s.WaitFor("collapsed notice", func() bool {
		return strings.Contains(s.Text(), "15 tiles are now in Studio.")
	})
	if strings.Contains(s.Text(), "Tile A") || strings.Contains(s.Text(), "Tile B") {
		t.Fatalf("expected individual tile notices to be collapsed, got %q", s.Text())
	}
}

func TestSuccessDismissesLingeringFailedToast(t *testing.T) {
	var toasts *design.Toaster
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		toasts = design.Use(ctx).Toasts
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Restore"), OnClick: func() {
			command.Run(design.RunOpts{
				Do: func(context.Context) (kernel.Receipt, error) {
					return kernel.Receipt{Changes: []kernel.Change{{Table: "backup", ID: "b1"}}}, nil
				},
				Done:  kit.Lit("Your data comes from the backup now"),
				Final: true,
			})
		}})
	})
	toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit("The file is damaged"), Duration: -1})
	s.WaitFor("error toast", func() bool { return strings.Contains(s.Text(), "The file is damaged") })
	s.Press("button", "Restore")
	s.WaitFor("success toast", func() bool { return strings.Contains(s.Text(), "Your data comes from the backup now") })
	s.WaitFor("error toast dismissed", func() bool { return !strings.Contains(s.Text(), "The file is damaged") })
}

// A window that cannot save must not say "Changes saved" beside the warning about it. Often it finds out
// only by trying to save that very change, and it can work again later.
func TestNothingIsCalledSavedWhileTheWindowCannotSave(t *testing.T) {
	stuck := rx.New(false)
	app := webuitest.New(t)
	app.CannotSave = stuck.Get
	changed := kernel.Receipt{Changes: []kernel.Change{{Table: "accounts", ID: "visa"}}, OnlyNow: true}
	s := draw(t, app, func(ctx context.Context) h.Node {
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Save"), OnClick: func() {
			command.Run(design.RunOpts{Do: func(context.Context) (kernel.Receipt, error) { return changed, nil }, Done: kit.Lit("Changes saved")})
		}})
	})
	says := func(want, not string) {
		t.Helper()
		s.WaitFor(want, func() bool { return strings.Contains(s.Text(), want) })
		if strings.Contains(s.Text(), not) {
			t.Errorf("it also says %q: %q", not, s.Text())
		}
		for _, stays := range []string{"You can only undo this here.", "Undo"} {
			if !strings.Contains(s.Text(), stays) {
				t.Errorf("%q is missing in %q", stays, s.Text())
			}
		}
	}
	s.Press("button", "Save")
	says("Changes saved", "not saved")
	stuck.Set(true)
	says("Changed, but not saved", "Changes saved")
	s.Press("button", "Save")
	says("Changed, but not saved", "Changes saved")
	stuck.Set(false)
	says("Changes saved", "not saved")
}

func TestSubmitOutlivesCancelledRenderContext(t *testing.T) {
	var command *design.Command
	var baseCtx context.Context
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		baseCtx = ctx
		command = design.NewCommand(ctx)
		return h.Div()
	})
	renderCtx, cancel := context.WithCancel(baseCtx)
	var seenErr error
	err := command.Submit(renderCtx, design.RunOpts{
		Do: func(doCtx context.Context) (kernel.Receipt, error) {
			cancel() // simulates drawer or panel closing while the command is in flight
			seenErr = doCtx.Err()
			return kernel.Receipt{}, seenErr
		},
	})
	if err != nil || seenErr != nil {
		t.Fatalf("Submit cancelled in-flight command when render context ended: err=%v doCtx.Err=%v", err, seenErr)
	}
}
