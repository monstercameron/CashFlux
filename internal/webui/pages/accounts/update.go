// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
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

// round is one time of going through the balances: which lines there are, in which order. It is
// fixed when the drawer opens, so that nothing moves under the thumb while lines get saved.
type round struct {
	page        *page
	old, lately []bank
	lines       []*line // the old ones, from top to bottom
	named       bool    // some account has a bank, so the others say that they have none
	do          *design.Command
	done        h.ElRef
}

// bank is the lines of one bank, because its app shows its accounts together.
type bank struct {
	name string
	ids  []string
}

func (p *page) update(ctx context.Context, at panel) h.Node {
	if at.verb == confirmVerb {
		if check, ok := p.check(rx.Untracked(), at.id); ok {
			return p.updateOne(ctx, check)
		}
		return design.Gone(ctx, p.close)
	}
	r := &round{page: p, do: design.NewCommand(ctx)}
	for _, held := range p.checks.Peek().Banks {
		r.named = r.named || held.Name != ""
		old, lately := bank{name: held.Name}, bank{name: held.Name}
		for _, check := range held.Rows {
			if check.Old {
				old.ids = append(old.ids, check.AccountID)
			} else {
				lately.ids = append(lately.ids, check.AccountID)
			}
		}
		if len(old.ids) > 0 {
			r.old = append(r.old, old)
		}
		if len(lately.ids) > 0 {
			r.lately = append(r.lately, lately)
		}
	}
	return r.draw(ctx)
}

func (r *round) draw(ctx context.Context) h.Node {
	items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		key := "web.accounts.check.text"
		if len(r.old) == 0 {
			key = "web.accounts.check.none"
		}
		return h.P(ds.Muted, kit.Msg(key).Node(ctx))
	}}
	for _, held := range r.old {
		items = append(items, func(ctx context.Context) h.Node { return r.bank(ctx, held, true) })
	}
	if len(r.lately) > 0 {
		count := 0
		for _, held := range r.lately {
			count += len(held.ids)
		}
		items = append(items, func(ctx context.Context) h.Node {
			return kit.Disclosure(ctx, kit.DisclosureOpts{
				Common: kit.Common{ID: "lately"}, Quiet: true, Open: len(r.old) == 0,
				Summary: kit.Msg("web.accounts.check.lately", i18n.Str("count", strconv.Itoa(count))),
				Body: func(ctx context.Context) h.Node {
					banks := make([]func(context.Context) h.Node, len(r.lately))
					for i, held := range r.lately {
						banks[i] = func(ctx context.Context) h.Node { return r.bank(ctx, held, false) }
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

func (r *round) bank(ctx context.Context, held bank, old bool) h.Node {
	var items []func(context.Context) h.Node
	if r.named {
		name := kit.Lit(held.name)
		if held.name == "" {
			name = kit.Msg("web.accounts.bank.none")
		}
		items = append(items, func(ctx context.Context) h.Node { return h.H3(ds.Muted, name.Node(ctx)) })
	}
	for _, id := range held.ids {
		check, _ := r.page.check(rx.Untracked(), id)
		l := &line{round: r, id: id, seen: rx.New(check.Shown), again: rx.New(false), owed: rx.New(owedWord(check)), do: design.NewCommand(ctx)}
		l.field = newAmountField(ctx, nil, check.Shown.Currency)
		if old {
			r.lines = append(r.lines, l)
		}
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

// line is one balance to confirm or to type in. It saves by itself, so that going to the bank's app
// and back loses nothing.
type line struct {
	round *round
	id    string
	field *amountField
	owed  *rx.Signal[string]
	// seen is the balance on the screen when the person began to type. The kernel refuses to replace
	// another one.
	seen  *rx.Signal[money.Money]
	again *rx.Signal[bool] // opened once more after it was saved
	do    *design.Command
}

// Which way a debt stands.
const (
	owedWay  = "owe"
	favorWay = "favor"
)

func owedWord(check accounts.Check) string {
	if check.Owed || check.Amount.IsZero() {
		return owedWay
	}
	return favorWay
}

func (l *line) check(t *rx.Track) accounts.Check {
	check, _ := l.round.page.check(t, l.id)
	return check
}

// waits reports that nobody has dealt with the balance today.
func (l *line) waits(t *rx.Track) bool { return !l.check(t).CheckedToday || l.again.Get(t) }

func (l *line) draw(context.Context) h.Node {
	return h.IfElse(l.waits, l.form, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Between: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					check := l.check(t)
					if check.Debt && !check.Amount.IsZero() && check.Owed {
						return i18n.T(ctx, "web.accounts.check.now.owing", i18n.Str("account", check.Name), i18n.Str("amount", design.AmountText(check.Amount)))
					}
					return i18n.T(ctx, "web.accounts.check.now", i18n.Str("account", check.Name), i18n.Str("amount", stands(ctx, check)))
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Msg("web.accounts.check.changeOf", i18n.Str("account", l.check(rx.Untracked()).Name))},
					Label:  kit.Msg("web.accounts.check.change"), Variant: kit.Ghost, OnClick: func() { l.again.Set(true); l.field.ref.Focus() },
				})
			},
		}})
	})
}

func (l *line) form(ctx context.Context) h.Node {
	check := l.check(rx.Untracked())
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now := l.check(t); l.field.empty(t) && now.AccountID != "" {
			l.seen.Set(now.Shown)
		}
	})
	controls := []func(context.Context) h.Node{l.button}
	if check.Debt {
		controls = []func(context.Context) h.Node{func(ctx context.Context) h.Node { return l.way(ctx, check.Name) }, l.button}
	}
	return h.Form(h.Attr("novalidate", ""), h.Submit(func() { l.save(ctx) }), widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return l.field.draw(ctx, "check-"+l.id, l.label(check), kit.Fn(func(t *rx.Track) string { return had(ctx, l.check(t), l.round.page.checks.Peek().Today) }), l.do.IsBusy)
		},
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, JustifyContent: widgets.JustifyEnd, Items: controls})
		},
	}}))
}

func (l *line) label(check accounts.Check) kit.Text {
	if check.Valued {
		return kit.Msg("web.accounts.check.worth", i18n.Str("account", check.Name))
	}
	return kit.Lit(check.Name)
}

func (l *line) way(ctx context.Context, name string) h.Node {
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "way-" + l.id, Size: kit.SizeSm}, Label: kit.Lit(name), Value: l.owed, Options: ways(),
	})
}

func ways() []kit.Option { return options("web.accounts.check.", owedWay, favorWay) }

func (l *line) button(ctx context.Context) h.Node {
	name := i18n.Str("account", l.check(rx.Untracked()).Name)
	return design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "save-" + l.id, Size: kit.SizeSm, AriaLabel: kit.Fn(func(t *rx.Track) string {
			if l.field.empty(t) {
				return i18n.T(ctx, "web.accounts.check.rightOf", name)
			}
			return i18n.T(ctx, "web.accounts.check.saveOf", name)
		})},
		Type: kit.TypeSubmit, Busy: l.do.IsBusy, Variant: kit.Secondary, Label: kit.Fn(func(t *rx.Track) string {
			if l.field.empty(t) {
				return i18n.T(ctx, "web.accounts.check.right")
			}
			return i18n.T(ctx, "web.accounts.check.save")
		}),
	})
}

// save records what was typed, or that the balance is still right when nothing was.
func (l *line) save(ctx context.Context) {
	amount, ok := l.field.read()
	switch {
	case !ok:
		l.field.ref.Focus()
		return
	case amount == nil:
		l.round.page.confirm(ctx, l.do, []string{l.id}, l.finish)
		return
	}
	check, seen := l.check(rx.Untracked()), l.seen.Peek()
	update := accounts.BalanceUpdate{
		EntryID: kernel.NewID(), Target: *amount, Owed: check.Debt && l.owed.Peek() == owedWay,
		Description: i18n.T(ctx, "web.accounts.check.entry"), Shown: &seen,
	}
	meanwhile := seen
	l.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			receipt, err := l.round.page.area.SetBalance(ctx, l.id, update)
			if errors.Is(err, kernel.ErrConflict) {
				if now, failed := l.round.page.area.Balance(ctx, l.id); failed == nil {
					meanwhile = now.Now
				}
			}
			return receipt, err
		},
		Done: kit.Msg("web.accounts.check.saved", i18n.Str("account", check.Name)),
		Then: func(kernel.Receipt) { l.field.set(""); l.finish() },
		Conflict: func() {
			l.seen.Set(meanwhile)
			l.field.why.Set(kit.Msg("web.accounts.check.meanwhile", i18n.Str("amount", design.AmountText(meanwhile))))
		},
		Invalid: func(problems []kernel.Problem) {
			l.field.why.Set(kit.Lit(design.Use(ctx).Problem(&kernel.InvalidError{Problems: problems})))
		},
	})
}

func (l *line) finish() {
	l.again.Set(false)
	l.round.next(l)
}

// confirm says that balances are right as they are.
func (p *page) confirm(ctx context.Context, do *design.Command, ids []string, then func()) {
	do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.ConfirmBalances(ctx, ids...) },
		Done: kit.Lit(i18n.Plural(ctx, "web.accounts.check.confirmed", float64(len(ids)), i18n.Int("count", len(ids)))),
		Then: func(kernel.Receipt) { then() },
	})
}

// stands writes a balance without a minus where words can say it.
func stands(ctx context.Context, check accounts.Check) string {
	switch {
	case !check.Debt || check.Amount.IsZero():
		return design.AmountText(check.Shown)
	case check.Owed:
		return i18n.T(ctx, "web.accounts.check.owing", i18n.Str("amount", design.AmountText(check.Amount)))
	}
	return i18n.T(ctx, "web.accounts.check.favoring", i18n.Str("amount", design.AmountText(check.Amount)))
}

// had is the balance on record, and when somebody last said it is right.
func had(ctx context.Context, check accounts.Check, today time.Time) string {
	amount := i18n.Str("amount", stands(ctx, check))
	if check.Checked.IsZero() {
		return i18n.T(ctx, "web.accounts.check.never", amount)
	}
	return i18n.T(ctx, "web.accounts.check.had", amount, i18n.Str("day", design.Day(ctx, check.Checked, today)))
}
