// SPDX-License-Identifier: MIT

package routines

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
)

// work is something the app does by itself. It returns the notices about what could not be done.
type work struct {
	name string
	do   func(context.Context) ([]kernel.Notice, error)
}

// works returns them in their order: debts come first, because the rest reads their balances. A cover settles
// the period that has ended before anything new is booked, bills that book themselves start the workflows that
// wait for them, and what is moved to savings is what all that has left. Old payments come last, so that the
// person's own workflows file them first.
func (r *Routines) works() []work {
	monthly := func(move func(context.Context, string) (accounts.AutomaticMove, error), description string) func(context.Context) ([]kernel.Notice, error) {
		return func(ctx context.Context) ([]kernel.Notice, error) {
			moved, err := move(ctx, r.o.Translate(description))
			r.leftOut(ctx, moved.LeftOut)
			return moved.Notices, err
		}
	}
	return []work{
		{"debts", r.debts},
		{"covers", func(ctx context.Context) ([]kernel.Notice, error) {
			receipt, err := r.host.Budgets.ApplyStandingCovers(ctx)
			return receipt.Notices, err
		}},
		{"bills", r.bills},
		{"workflows", func(ctx context.Context) ([]kernel.Notice, error) {
			due, err := r.host.Workflows.RunDue(ctx)
			for _, run := range due.Runs { // also with an error: then only the note that they were done is missing
				if run.Failed {
					r.failed(ctx, run)
				}
			}
			return due.Notices, err
		}},
		// Those that an earlier start left as well.
		{"errands", func(ctx context.Context) ([]kernel.Notice, error) { return nil, r.o.Errands(ctx) }},
		{"sweep", monthly(r.host.Accounts.RunMonthlySweep, "workflows.sweepTransfer")},
		{"round-up", monthly(r.host.Accounts.RunMonthlyRoundUp, "workflows.roundUpTransfer")},
		{"documents", func(ctx context.Context) ([]kernel.Notice, error) {
			receipt, err := r.host.Accounts.RemindOfRenewals(ctx, r.renewal())
			return receipt.Notices, err
		}},
		{"old payments", r.oldPayments},
	}
}

// waits returns how long the app's own work still has to wait for what other devices have sent, so that two of them do
// not do the same before they hear from each other. All of it waits together, because each work builds on the ones before
// it: what is moved to savings is what the bills of the day have left. It waits once a day at most, and for as long as
// Options.Unsynced says. Without sync, without a connection and once that time is over, it goes on.
func (r *Routines) waits() time.Duration {
	r.unsynced, r.wait = r.o.Unsynced()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.wait <= 0 {
		r.waitsUntil = time.Time{}
		return 0
	}
	now := r.host.Kernel.Now()
	left := r.waitsUntil.Sub(now)
	// A deadline of another day is over, and one that is too far away was set before somebody corrected the clock.
	if r.waitsUntil.IsZero() || left > r.wait || left <= 0 && r.waitsUntil.Format(time.DateOnly) != now.Format(time.DateOnly) {
		r.waitsUntil, left = now.Add(r.wait), r.wait
	}
	return max(0, left)
}

func (r *Routines) bills(ctx context.Context) ([]kernel.Notice, error) {
	// The days that have passed can have brought a payment that was entered for later, or a due date close to one.
	// What is paid is not booked again. When no payment can be looked for, the bills are booked all the same.
	_, unmatched := r.host.Recurring.Match(ctx)
	posted, err := r.host.Recurring.PostDue(ctx)
	return posted.Notices, errors.Join(err, unmatched)
}

// renewal is the wording of the task that reminds of a document that runs out.
func (r *Routines) renewal() accounts.RenewalTask {
	return accounts.RenewalTask{
		Title: func(document string) string {
			if document == "" {
				return r.o.Translate("accounts.renewalUnnamed")
			}
			return r.o.Translate("accounts.renewalTitle", document)
		},
		Notes: r.o.Translate("accounts.renewalNotes"),
	}
}

// everything does each work. One that fails does not stop the others.
func (r *Routines) everything(ctx context.Context) {
	month := r.host.Kernel.Now().Format("2006-01")
	for _, w := range r.works() {
		notices, err := w.do(ctx)
		for _, notice := range notices {
			r.tell(ctx, month, notice)
		}
		var invalid *kernel.InvalidError
		switch {
		case err == nil, errors.Is(err, kernel.ErrForbidden): // somebody else has just begun to use the app
		case errors.As(err, &invalid) && len(invalid.Problems) > 0 && !kernel.IsUnreadable(err):
			problem := invalid.Problems[0]
			r.say(ctx, id(w.name, month, problem.Code), kernel.Notice{Code: "routines.transfer"}, kernel.Notice{Code: problem.Code, Args: problem.Args})
		default:
			r.o.Log.ErrorContext(ctx, "the app's own work failed", "work", w.name, "err", err)
			r.say(ctx, id("failed", r.host.Kernel.Now().Format(time.DateOnly)), kernel.Notice{Code: "routines.failed"}, kernel.Notice{Code: "routines.failed.text"})
		}
	}
}

// tell says what a command could not do and what the person can do about it, and how often a workflow ran. A command
// may have other notices, which are not about that.
func (r *Routines) tell(ctx context.Context, month string, notice kernel.Notice) {
	switch notice.Code {
	case recurring.NoticeNotPosted: // the name and the due date
		r.say(ctx, id(append([]any{"bill"}, notice.Args...)...), kernel.Notice{Code: "routines.bill"}, kernel.Notice{Code: "routines.bill.text", Args: notice.Args})
	case workflows.NoticeOften: // the name and how often
		r.post(ctx, notifications.Info, id(append([]any{"often", r.today()}, notice.Args...)...), kernel.Notice{Code: "routines.often", Args: notice.Args}, kernel.Notice{Code: "routines.often.text"})
	case budgets.NoticeStandingCover: // the name
		r.say(ctx, id(append([]any{"cover", month}, notice.Args...)...), kernel.Notice{Code: "routines.cover"}, kernel.Notice{Code: "routines.cover.text", Args: notice.Args})
	}
}

// leftOut names the months whose change a round-up does not move, once.
func (r *Routines) leftOut(ctx context.Context, months []time.Time) {
	if len(months) == 0 {
		return
	}
	const month = "January 2006" // the pages write it in their language
	first, last := months[0].Format(month), months[len(months)-1].Format(month)
	text := kernel.Notice{Code: "routines.leftOut.many", Args: []any{first, last}}
	if len(months) == 1 {
		text = kernel.Notice{Code: "routines.leftOut.one", Args: []any{first}}
	}
	r.post(ctx, notifications.Info, id("round-up", "left out", months[len(months)-1]), kernel.Notice{Code: "routines.leftOut"}, text)
}

// failed says why a workflow did nothing.
func (r *Routines) failed(ctx context.Context, run workflows.Run) {
	why := kernel.Notice{Code: "routines.workflow.text"}
	reason := func(code string, args []string) {
		if code == "" || why.Code != "routines.workflow.text" {
			return
		}
		why.Code = code
		for _, arg := range args {
			why.Args = append(why.Args, arg)
		}
	}
	reason(run.Reason, run.Args)
	for _, effect := range run.Effects {
		if effect.State == workflows.Failed {
			reason(effect.Reason, effect.Args)
		}
	}
	title := kernel.Notice{Code: "routines.workflow", Args: []any{run.Name}}
	if strings.TrimSpace(run.Name) == "" { // from an earlier version
		title = kernel.Notice{Code: "routines.workflow.unnamed"}
	}
	r.say(ctx, id("workflow", run.ID), title, why)
}

// id names a message, so that it is there only once however often the work is tried. A dismissed one does not
// come back.
func id(parts ...any) string {
	out := make([]string, len(parts))
	for i, part := range parts {
		if day, ok := part.(time.Time); ok {
			part = day.Format(time.DateOnly)
		}
		out[i] = url.QueryEscape(fmt.Sprint(part)) // a note's id must not contain "@"
	}
	return "routine:" + strings.Join(out, ":")
}

// say puts a warning among the alerts.
func (r *Routines) say(ctx context.Context, id string, title, body kernel.Notice) {
	r.post(ctx, notifications.Warning, id, title, body)
}

func (r *Routines) post(ctx context.Context, severity notifications.Severity, id string, title, body kernel.Notice) {
	_, err := r.host.Notifications.Post(ctx, notifications.Note{ID: id, Severity: severity,
		Title: kernelcopy.Text(title, r.o.Translate), Body: kernelcopy.Text(body, r.o.Translate)})
	if err != nil {
		r.o.Log.WarnContext(ctx, "a message was not kept", "id", id, "err", err)
	}
}
