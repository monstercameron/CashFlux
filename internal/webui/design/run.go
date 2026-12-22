// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// outcome is the message about the last change. A newer one replaces it, because only the last
// change can safely be undone.
const outcome = "outcome"

// undoFor is how long Undo stays on offer.
const undoFor = 8 * time.Second

// Command runs one command of the kernel at a time and tells the person how it went.
type Command struct {
	runtime *Runtime
	busy    *rx.Signal[bool]
}

// NewCommand returns a Command owned by the part of the page at ctx.
func NewCommand(ctx context.Context) *Command {
	return &Command{runtime: Use(ctx), busy: rx.New(false)}
}

// IsBusy reports that the command is running, for the button that started it.
func (c *Command) IsBusy(t *rx.Track) bool { return c.busy.Get(t) }

// RunOpts parameterises Command.Run.
type RunOpts struct {
	// Do calls the kernel.
	Do func(context.Context) (kernel.Receipt, error)
	// Done says what happened, in the words of the button: "Budget added".
	Done kit.Text
	// Then runs after success, for example to close the drawer.
	Then func(kernel.Receipt)
	// Invalid receives rejected inputs, for the form to show at its fields. Without it they are
	// shown in a message.
	Invalid func([]kernel.Problem)
	// Conflict runs when somebody else changed the record. Without it a message says so.
	Conflict func()
	// Final leaves out Undo, for a change that cannot be taken back.
	Final bool
}

// Run starts the command unless it is already running, so pressing twice does nothing twice.
func (c *Command) Run(o RunOpts) {
	if c.busy.Peek() {
		return
	}
	c.busy.Set(true)
	app.Go(c.runtime.app, func(ctx context.Context) {
		receipt, err := o.Do(ctx)
		c.busy.Set(false)
		if err != nil {
			c.explain(o, err)
			return
		}
		if o.Then != nil {
			o.Then(receipt)
		}
		if receipt.Changed() && !o.Done.Zero() {
			c.confirm(o, receipt)
		}
	})
}

// Submit runs a command for widgets.Form, which waits for it, keeps the person's input when it
// fails and shows rejected inputs at their fields. Use it as the form's OnSubmit.
func (c *Command) Submit(ctx context.Context, o RunOpts) error {
	receipt, err := o.Do(ctx)
	if err != nil {
		var invalid *kernel.InvalidError
		if errors.As(err, &invalid) {
			return c.fieldErrors(invalid)
		}
		if errors.Is(err, kernel.ErrConflict) && o.Conflict != nil {
			o.Conflict()
		}
		return errors.New(c.runtime.Problem(err))
	}
	if o.Then != nil {
		o.Then(receipt)
	}
	if receipt.Changed() && !o.Done.Zero() {
		c.confirm(o, receipt)
	}
	return nil
}

// fieldErrors is the shape widgets.Form reads rejected inputs from.
type fieldErrors map[string]string

func (e fieldErrors) Error() string                  { return "the input was rejected" }
func (e fieldErrors) FieldErrors() map[string]string { return e }

func (c *Command) fieldErrors(invalid *kernel.InvalidError) error {
	out := make(fieldErrors, len(invalid.Problems))
	for _, p := range invalid.Problems {
		if out[p.Field] == "" {
			out[p.Field] = c.runtime.Problem(&kernel.InvalidError{Problems: []kernel.Problem{p}})
		}
	}
	return out
}

func (c *Command) explain(o RunOpts, err error) {
	var invalid *kernel.InvalidError
	switch {
	case errors.As(err, &invalid) && o.Invalid != nil:
		o.Invalid(invalid.Problems)
	case errors.Is(err, kernel.ErrConflict) && o.Conflict != nil:
		o.Conflict()
	default:
		c.runtime.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(c.runtime.Problem(err)), Duration: -1})
	}
}

func (c *Command) confirm(o RunOpts, receipt kernel.Receipt) {
	toast := widgets.Toast{ID: outcome, Tone: widgets.ToneSuccess, Text: o.Done, Duration: undoFor}
	if notes := c.runtime.Notices(receipt.Notices); notes != "" {
		toast.Title, toast.Text = o.Done, kit.Lit(notes)
	}
	if !o.Final {
		toast.ActionLabel = kit.Msg("web.undo")
		toast.OnAction = func() { c.undo(receipt) }
	}
	c.runtime.Toasts.Show(toast)
}

func (c *Command) undo(receipt kernel.Receipt) {
	app.Go(c.runtime.app, func(ctx context.Context) {
		if _, err := c.runtime.Kernel.Undo(ctx, receipt); err != nil {
			c.explain(RunOpts{}, err)
			return
		}
		c.runtime.Toasts.Show(widgets.Toast{ID: outcome, Text: kit.Msg("web.undone"), Duration: undoFor})
	})
}
