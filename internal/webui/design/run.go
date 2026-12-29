// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// outcome is the message about the last change. A newer one replaces it, because only the last
// change can safely be undone.
const outcome = "outcome"

// undoFor is how long Undo stays on offer.
const undoFor = 12 * time.Second

// Command runs one command of the kernel at a time and tells the person how it went.
type Command struct {
	runtime *Runtime
	router  *router.Context // of the page, or nil when it has none
	busy    *rx.Signal[bool]
	mark    func(ids ...string) // marks saved records on the page

	mu      sync.Mutex
	running bool
	waiting []RunOpts
}

// NewCommand returns a Command owned by the part of the page at ctx.
func NewCommand(ctx context.Context) *Command {
	c := &Command{runtime: Use(ctx), router: router.From(ctx), busy: rx.New(false), mark: func(ids ...string) { MarkSaved(ctx, ids...) }}
	holdDrawerClose(ctx, c.IsBusy)
	return c
}

// IsBusy reports that the command is running, for the button that started it.
func (c *Command) IsBusy(t *rx.Track) bool { return c.busy.Get(t) }

// RunOpts parameterises Command.Run.
type RunOpts struct {
	// Do calls the kernel.
	Do func(context.Context) (kernel.Receipt, error)
	// Done says what happened, in the words of the button: "Budget added".
	Done kit.Text
	// Then runs after success, for example to close the drawer. The data is read again after it, so a
	// record that was deleted is left before the page finds out that it is gone.
	Then func(kernel.Receipt)
	// Invalid receives rejected inputs, for the form to show at its fields. Without it they are
	// shown in a message.
	Invalid func([]kernel.Problem)
	// Conflict runs when somebody else changed the record. Without it a message says so.
	Conflict func()
	// Final leaves out Undo, for a change that cannot be taken back. Done is then shown even when no
	// record changed: a new PIN is kept outside the records.
	Final bool
}

// Run starts the command unless it is already running, so pressing twice does nothing twice.
func (c *Command) Run(o RunOpts) { c.start(o, false) }

// Queue runs the command after the ones before it, for ticking quickly down a list. One that fails
// says so and does not hold up the others.
func (c *Command) Queue(o RunOpts) { c.start(o, true) }

func (c *Command) start(o RunOpts, waits bool) {
	if !c.begin(o, waits) {
		return
	}
	c.busy.Set(true) // outside the lock, because what this draws anew may start a command
	app.Go(c.runtime.app, func(ctx context.Context) {
		for more := true; more; {
			release := c.runtime.refresh.hold()
			endOutcome := c.beginOutcome(o)
			receipt, err := o.Do(ctx)
			var next RunOpts
			next, more = c.next()
			c.report(o, receipt, err)
			endOutcome()
			release()
			o = next
		}
	})
}

// begin reports whether the caller is to run the command. Otherwise it is dropped, or it waits.
func (c *Command) begin(o RunOpts, waits bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running && waits {
		c.waiting = append(c.waiting, o)
	}
	free := !c.running
	c.running = true
	return free
}

// next returns the command that waits, or ends the run. It comes before the report, so that what
// follows a success may start a command of its own.
func (c *Command) next() (RunOpts, bool) {
	c.mu.Lock()
	if len(c.waiting) > 0 {
		defer c.mu.Unlock()
		next := c.waiting[0]
		c.waiting = c.waiting[1:]
		return next, true
	}
	c.running = false
	c.mu.Unlock()
	c.busy.Set(false)
	return RunOpts{}, false
}

func (c *Command) report(o RunOpts, receipt kernel.Receipt, err error) {
	if err != nil {
		c.explain(o, err)
		return
	}
	if o.Then != nil {
		o.Then(receipt)
	}
	c.mark(kept(receipt)...)
	if (receipt.Changed() || o.Final) && !o.Done.Zero() {
		c.confirm(o, receipt)
	}
}

// kept are the records a command added or changed, without those it deleted.
func kept(receipt kernel.Receipt) []string {
	var ids []string
	for _, change := range receipt.Changes {
		if len(change.After) > 0 {
			ids = append(ids, change.ID)
		}
	}
	return ids
}

func (c *Command) beginOutcome(o RunOpts) func() {
	if o.Done.Zero() {
		return func() {}
	}
	return c.runtime.Toasts.beginOutcome()
}

// Submit runs a command for widgets.Form, which waits for it, keeps the person's input when it
// fails and shows rejected inputs at their fields. Use it as the form's OnSubmit.
func (c *Command) Submit(ctx context.Context, o RunOpts) error {
	defer c.runtime.refresh.hold()()
	defer c.beginOutcome(o)()
	receipt, err := o.Do(context.WithoutCancel(ctx))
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
	c.report(o, receipt, nil)
	return nil
}

// fieldErrors is the shape widgets.Form reads rejected inputs from. The first of them stands for
// all where there are no fields to show them at.
type fieldErrors struct {
	first   string
	byField map[string]string
}

func (e fieldErrors) Error() string                  { return e.first }
func (e fieldErrors) FieldErrors() map[string]string { return e.byField }

func (c *Command) fieldErrors(invalid *kernel.InvalidError) error {
	out := fieldErrors{first: c.runtime.Problem(invalid), byField: make(map[string]string, len(invalid.Problems))}
	for _, p := range invalid.Problems {
		if out.byField[p.Field] == "" {
			out.byField[p.Field] = c.runtime.Problem(&kernel.InvalidError{Problems: []kernel.Problem{p}})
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

// tellLate says why a form that was closed meanwhile failed. It stays until somebody closes it,
// and the outcome of another command does not replace it.
func (c *Command) tellLate(err error, title kit.Text) {
	c.runtime.Toasts.Show(widgets.Toast{Tone: widgets.ToneDanger, Title: title, Text: kit.Lit(c.runtime.Problem(err)), Duration: -1})
}

func (c *Command) confirm(o RunOpts, receipt kernel.Receipt) {
	said, tileCount := collapseTileNotices(slices.Clone(receipt.Notices))
	final := o.Final || receipt.Final != ""
	if receipt.Final != "" {
		said = append(said, kernel.Notice{Code: receipt.Final})
	}
	// The words are put together when the message is shown, and again when something about it changes.
	offered := c.runtime.newOffer(receipt)
	says := func() widgets.Toast {
		toast := widgets.Toast{ID: outcome, Tone: widgets.ToneSuccess, Text: o.Done, Duration: undoFor}
		state := offered.state.Load()
		only := receipt.OnlyNow && !final && state == offerOpen
		notes := c.notes(said, tileCount, only)
		if only {
			toast.Duration = -1 // there is no other way back later, so the offer waits until it is closed
		}
		switch {
		case final || state == offerForbidden:
		case state == offerElsewhere:
			notes, toast.ActionLabel, toast.OnAction = c.elsewhere(receipt, notes)
		default:
			toast.ActionLabel, toast.OnAction = kit.Msg("web.undo"), func() { c.undo(o, receipt) }
		}
		if notes != "" {
			toast.Title, toast.Text = o.Done, kit.Lit(notes)
		}
		if receipt.Changed() && c.runtime.cannotSave() {
			return notKept(c.runtime.app, toast, notes)
		}
		return toast
	}
	c.runtime.Toasts.Dismiss("failed")
	if final {
		c.runtime.Toasts.showWhile(nil, says)
		return
	}
	c.runtime.Toasts.showWhile(offered, says)
}

// notes returns what a message says besides that it is done: what else the change set off, and that there is no
// other way back.
func (c *Command) notes(said []kernel.Notice, tiles int, only bool) string {
	if only {
		said = append(slices.Clip(said), kernel.Notice{Code: "kernel.undo.onlyNow"})
	}
	notes := c.runtime.Notices(said)
	if tiles > 1 {
		notes = strings.TrimSpace(i18n.T(c.runtime.app, "web.studio.notice.tiles", Count("count", tiles)) + " " + notes)
	}
	return notes
}

// collapseTileNotices extracts multiple studio.notice.tile notices into a count so deleting a
// custom page with many tiles keeps the Undo toast compact on screen.
func collapseTileNotices(notices []kernel.Notice) ([]kernel.Notice, int) {
	count := 0
	for _, n := range notices {
		if n.Code == "studio.notice.tile" {
			count++
		}
	}
	if count <= 1 {
		return notices, count
	}
	out := make([]kernel.Notice, 0, len(notices)-count)
	for _, n := range notices {
		if n.Code == "studio.notice.tile" {
			continue
		}
		out = append(out, n)
	}
	return out, count
}

func (c *Command) undo(o RunOpts, receipt kernel.Receipt) {
	app.Go(c.runtime.app, func(ctx context.Context) {
		if _, err := c.runtime.Kernel.Undo(ctx, receipt); err != nil {
			if refusedForGood(err) { // it was pressed before the message knew
				c.runtime.Toasts.Show(c.refused(o, receipt))
				return
			}
			c.explain(RunOpts{}, err)
			return
		}
		c.runtime.Toasts.Dismiss("failed")
		c.runtime.Toasts.Show(widgets.Toast{ID: outcome, Text: kit.Msg("web.undone"), Duration: undoFor})
	})
}
