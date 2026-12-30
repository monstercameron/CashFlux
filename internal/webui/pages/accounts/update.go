// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"maps"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// check finds the balance of an account among those that can be confirmed.
func (p *page) check(t *rx.Track, accountID string) (accounts.Check, bool) {
	all, _ := p.checks.Get(t)
	for _, bank := range all.Banks {
		for _, check := range bank.Rows {
			if check.AccountID == accountID {
				return check, true
			}
		}
	}
	return accounts.Check{}, false
}

// round is one time of going through the balances: which lines there are, in which order. A line keeps
// its place while lines get saved, so that nothing moves under the thumb.
type round struct {
	page *page
	// ctx outlives a drawing, and all are the lines by the id of their account, with what is typed in them.
	ctx context.Context
	all map[string]*line

	old, lately []bank
	lines       []*line // the old ones, from top to bottom
	left        []*line // those whose account is away, with an amount that was typed and not saved
	named       bool    // some account has a bank, so the others say that they have none
	do          *design.Command
	done        h.ElRef
}

// bank is the lines of one bank, because its app shows its accounts together.
type bank struct {
	name  string
	lines []*line
}

func (p *page) update(ctx context.Context, at panel) h.Node {
	checks := design.Field(p.checks, func(all accounts.Checks) accounts.Checks { return all })
	if at.verb == confirmVerb {
		return p.confirming(ctx, at.id, checks)
	}
	r := &round{page: p, ctx: ctx, all: map[string]*line{}, do: design.NewCommand(ctx)}
	design.GuardDirty(ctx, func(t *rx.Track) bool {
		checks(t) // the lines can be others by now
		return slices.ContainsFunc(r.every(), func(l *line) bool { return !l.field.empty(t) })
	})
	return design.Anew(ctx, checks, sameLines, func(ctx context.Context, now accounts.Checks) h.Node {
		return p.ifCanEdit(ctx, now.CanEdit, func() h.Node { r.arrange(now); return r.draw(ctx) })
	})
}

// every is all lines in which something can be typed, also those that were confirmed lately.
func (r *round) every() []*line {
	every := slices.Concat(r.lines, r.left)
	for _, held := range r.lately {
		every = append(every, held.lines...)
	}
	return every
}

// sameLines reports that the same accounts stand at the same banks. Everything else on a line keeps up by itself.
// Their order does not count: the kernel puts the balance that was confirmed last at the end, and the line that
// was just saved would leave its place and fold the list it is in.
func sameLines(a, b accounts.Checks) bool {
	return a.CanEdit == b.CanEdit && maps.Equal(accountsIn(a), accountsIn(b))
}

// identified is what makes a line another one.
type identified struct {
	bank, name, currency string
	debt, valued         bool
}

func accountsIn(all accounts.Checks) map[string]identified {
	out := map[string]identified{}
	for _, held := range all.Banks {
		for _, check := range held.Rows {
			out[check.AccountID] = identified{held.Name, check.Name, check.Shown.Currency, check.Debt, check.Valued}
		}
	}
	return out
}

// arrange puts the lines under their banks. One that waited when it was first there stays among the old ones. An
// account that is away takes no amount with it that somebody typed.
func (r *round) arrange(now accounts.Checks) {
	r.old, r.lately, r.lines, r.left, r.named = nil, nil, nil, nil, false
	for _, held := range now.Banks {
		r.named = r.named || held.Name != ""
		old, lately := bank{name: held.Name}, bank{name: held.Name}
		for _, check := range held.Rows {
			l := r.line(check)
			if l.old {
				old.lines = append(old.lines, l)
			} else {
				lately.lines = append(lately.lines, l)
			}
		}
		if len(old.lines) > 0 {
			r.old, r.lines = append(r.old, old), append(r.lines, old.lines...)
		}
		if len(lately.lines) > 0 {
			r.lately = append(r.lately, lately)
		}
	}
	there := accountsIn(now)
	for _, id := range slices.Sorted(maps.Keys(r.all)) {
		if _, stays := there[id]; !stays && !r.all[id].field.empty(rx.Untracked()) {
			r.left = append(r.left, r.all[id])
		}
	}
}

// line is the one for an account, with what somebody typed there. In another currency that is another amount, so the
// line begins anew and says why the figure has to be looked at again.
func (r *round) line(check accounts.Check) *line {
	before := r.all[check.AccountID]
	if before != nil && before.seen.Peek().Currency == check.Shown.Currency {
		before.name = check.Name
		return before
	}
	l := &line{round: r, id: check.AccountID, name: check.Name, old: check.Old,
		seen: rx.New(check.Shown), again: rx.New(false), owed: rx.New(debtWay(check.Shown)), do: design.NewCommand(r.ctx)}
	l.field = newAmountField(r.ctx, nil, check.Shown.Currency)
	r.all[l.id] = l
	if before != nil && !before.field.empty(rx.Untracked()) {
		l.field.set(before.field.text.Peek())
		l.field.why.Set(kit.Msg("web.accounts.check.currency", i18n.Str("currency", check.Shown.Currency)))
	}
	return l
}

func (r *round) draw(ctx context.Context) h.Node {
	if len(r.old) == 0 && len(r.lately) == 0 && len(r.left) == 0 {
		return h.Key(func(t *rx.Track) bool {
			s, _ := r.page.data.Get(t)
			return s.PutAway > 0
		}, func(ctx context.Context, putAway bool) h.Node {
			o := r.page.emptyAccounts(true, putAway, false)
			o.Compact, o.HeadingLevel = true, 3
			return design.EmptyState(ctx, o)
		})
	}
	items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		key := "web.accounts.check.text"
		if len(r.old) == 0 {
			key = "web.accounts.check.none"
		}
		return h.P(ds.Muted, kit.Msg(key).Node(ctx))
	}}
	for _, l := range r.left {
		items = append(items, func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return !l.field.empty(t) }, l.leftOver)
		})
	}
	for _, held := range r.old {
		items = append(items, func(ctx context.Context) h.Node { return r.bank(ctx, held) })
	}
	if len(r.lately) > 0 {
		count := 0
		for _, held := range r.lately {
			count += len(held.lines)
		}
		items = append(items, func(ctx context.Context) h.Node {
			return kit.Disclosure(ctx, kit.DisclosureOpts{
				Common: kit.Common{ID: "lately"}, Quiet: true, Open: len(r.old) == 0,
				Summary: kit.Msg("web.accounts.check.lately", i18n.Str("count", design.CountText(count))),
				Body: func(ctx context.Context) h.Node {
					banks := make([]func(context.Context) h.Node, len(r.lately))
					for i, held := range r.lately {
						banks[i] = func(ctx context.Context) h.Node { return r.bank(ctx, held) }
					}
					return widgets.Stack(ctx, widgets.StackOpts{Items: banks})
				},
			})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: append(items, r.ending)})
}

// ending confirms what is left in one press, or ends the round.
func (r *round) ending(ctx context.Context) h.Node {
	left := func(t *rx.Track) []string {
		var ids []string
		for _, line := range r.lines {
			if line.waits(t) && line.field.empty(t) {
				ids = append(ids, line.id)
			}
		}
		return ids
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, JustifyContent: widgets.JustifyEnd, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(left(t)) > 1 }, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "all-right", Disabled: r.do.IsBusy}, Label: kit.Msg("web.accounts.check.allRight"), Variant: kit.Outline,
					OnClick: func() { r.page.confirm(ctx, r.do, left(rx.Untracked()), r.done.Focus) },
				})
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "round-done", Attrs: []h.Item{h.Ref(&r.done)}}, Label: kit.Msg("web.accounts.check.done"), Variant: kit.Secondary, OnClick: r.page.close,
			})
		},
	}})
}

func (r *round) bank(ctx context.Context, held bank) h.Node {
	var items []func(context.Context) h.Node
	if r.named {
		name := kit.Lit(held.name)
		if held.name == "" {
			name = kit.Msg("web.accounts.bank.none")
		}
		items = append(items, func(ctx context.Context) h.Node { return h.H3(ds.Muted, name.Node(ctx)) })
	}
	for _, l := range held.lines {
		items = append(items, l.draw)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: items})
}

// next moves the caret to the next line that waits, or to the end.
func (r *round) next(after *line) {
	i := slices.Index(r.lines, after)
	if i < 0 {
		return
	}
	for _, line := range r.lines[i+1:] {
		if line.waits(rx.Untracked()) {
			line.field.ref.Focus()
			return
		}
	}
	r.done.Focus()
}
