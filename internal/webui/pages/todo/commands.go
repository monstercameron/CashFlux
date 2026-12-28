// SPDX-License-Identifier: MIT

package todo

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// command changes some to-dos.
type command func(context.Context) (tasks.Outcome, error)

// told is a command with a message. say puts what it did into words, once it is known.
func told(do command, say func(tasks.Outcome) string) design.RunOpts {
	var out tasks.Outcome
	return design.RunOpts{
		Do: func(ctx context.Context) (receipt kernel.Receipt, err error) {
			out, err = do(ctx)
			return out.Receipt, err
		},
		Done: kit.Fn(func(*rx.Track) string { return say(out) }),
	}
}

func (p *todo) run(do command, say func(tasks.Outcome) string) { p.do.Run(told(do, say)) }

// counted is a message about how many to-dos changed.
func counted(ctx context.Context, key string) func(tasks.Outcome) string {
	return func(out tasks.Outcome) string { return plural(ctx, key, out.Tasks) }
}

func plural(ctx context.Context, key string, n int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(n), append(args, design.Count("count", n))...)
}

// tick marks a to-do as done or opens it again. Ticks wait for each other, so that going quickly
// down the list misses none.
func (p *todo) tick(ctx context.Context, id string, done bool) {
	if done {
		p.do.Queue(told(func(ctx context.Context) (tasks.Outcome, error) { return p.area.Complete(ctx, id) }, p.completed(ctx)))
		return
	}
	p.do.Queue(told(func(ctx context.Context) (tasks.Outcome, error) { return p.area.Reopen(ctx, id) }, func(tasks.Outcome) string {
		return i18n.T(ctx, "web.todo.did.reopened")
	}))
}

// completed says how many to-dos are done, or when the only one comes back.
func (p *todo) completed(ctx context.Context) func(tasks.Outcome) string {
	return func(out tasks.Outcome) string {
		if !out.Next.IsZero() {
			return i18n.T(ctx, "web.todo.did.doneNext", i18n.Str("day", design.Day(ctx, out.Next, design.Today(ctx))))
		}
		return plural(ctx, "web.todo.did.done", out.Tasks)
	}
}

func (p *todo) reschedule(ctx context.Context, to tasks.When, ids ...string) {
	p.run(func(ctx context.Context) (tasks.Outcome, error) { return p.area.Reschedule(ctx, to, ids...) }, counted(ctx, "web.todo.did.moved"))
}

func (p *todo) prioritize(ctx context.Context, priority tasks.Priority, ids ...string) {
	p.run(func(ctx context.Context) (tasks.Outcome, error) { return p.area.Prioritize(ctx, priority, ids...) }, counted(ctx, "web.todo.did.priority"))
}

func (p *todo) remove(ctx context.Context, ids ...string) {
	p.run(func(ctx context.Context) (tasks.Outcome, error) { return p.area.Remove(ctx, ids...) }, counted(ctx, "web.todo.did.deleted"))
}

// move gives a to-do the place of another one in the household's own order.
func (p *todo) move(id, place string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Move(ctx, id, place) },
		Done: kit.Msg("web.todo.did.ordered"),
	})
}

// separate makes a step a to-do of its own.
func (p *todo) separate(id string) {
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Separate(ctx, id) },
		Done: kit.Msg("web.todo.did.separate"),
	})
}

// add adds a to-do that has nothing but a title and what the page shows.
func (p *todo) add(title string) {
	draft := tasks.Draft{ID: kernel.NewID(), Fields: p.start("")}
	draft.Title = title
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.Add(ctx, draft) },
		Done: kit.Msg("web.todo.did.added"),
	})
}
