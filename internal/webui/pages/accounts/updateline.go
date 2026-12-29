// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// line is one balance to confirm or to type in. It saves by itself, so that going to the bank's app
// and back loses nothing.
type line struct {
	round *round
	id    string
	name  string // of the account, as it was there last
	old   bool   // nobody had confirmed the balance for long when it was first there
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

// owedWord is the way that a debt stands now, with which its form begins.
func owedWord(check accounts.Check) string {
	if check.Side() == accounts.PaidTooMuch {
		return favorWay
	}
	return owedWay
}

func (l *line) check(t *rx.Track) accounts.Check {
	check, _ := l.round.page.check(t, l.id)
	return check
}

// waits reports that nobody has dealt with the balance today, or that an amount is typed and not saved. Another device
// can confirm the balance while somebody types here.
func (l *line) waits(t *rx.Track) bool {
	return !l.check(t).CheckedToday || l.again.Get(t) || !l.field.empty(t)
}

func (l *line) draw(context.Context) h.Node {
	return h.IfElse(l.waits, l.form, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Between: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					check := l.check(t)
					name := design.Named("account", accountName(ctx, check.Name))
					if check.Side() == accounts.StillOwed {
						return i18n.T(ctx, "web.accounts.check.now.owing", name, i18n.Str("amount", design.AmountText(check.Amount)))
					}
					return i18n.T(ctx, "web.accounts.check.now", name, i18n.Str("amount", stands(ctx, check)))
				})
			},
			func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Msg("web.accounts.check.changeOf", design.Named("account", accountName(ctx, l.check(rx.Untracked()).Name)))},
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
		controls = []func(context.Context) h.Node{func(ctx context.Context) h.Node { return l.way(ctx, accountName(ctx, check.Name)) }, l.button}
	}
	now := kit.Fn(func(t *rx.Track) string { return had(ctx, l.check(t), design.Today(ctx)) })
	parts := widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return l.field.draw(ctx, "check-"+l.id, l.label(ctx, check), now, l.do.IsBusy)
		},
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter,
				JustifyContent: widgets.JustifyEnd, Items: controls})
		},
	}})
	return h.Form(h.Attr("novalidate", ""), h.Submit(func() { l.save(ctx) }), design.EnterShowsButton(l.field.empty), parts)
}

func (l *line) label(ctx context.Context, check accounts.Check) kit.Text {
	name := accountName(ctx, check.Name)
	if check.Valued {
		return kit.Msg("web.accounts.check.worth", design.Named("account", name))
	}
	return kit.Lit(name)
}

func (l *line) way(ctx context.Context, name string) h.Node {
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "way-" + l.id, Size: kit.SizeSm}, Label: kit.Lit(name), Value: l.owed, Options: ways(),
	})
}

func ways() []kit.Option { return design.WordOptions("web.accounts.check.", owedWay, favorWay) }

func (l *line) button(ctx context.Context) h.Node {
	name := design.Named("account", accountName(ctx, l.check(rx.Untracked()).Name))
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
	if err := unsignedDebt(check.Debt, "balance", amount); err != nil {
		l.field.why.Set(kit.Lit(design.Use(ctx).Problem(err)))
		l.field.ref.Focus()
		return
	}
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
		Done: kit.Msg("web.accounts.check.saved", design.Named("account", accountName(ctx, check.Name))),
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
		Done: kit.Lit(i18n.Plural(ctx, "web.accounts.check.confirmed", float64(len(ids)), design.Count("count", len(ids)))),
		Then: func(kernel.Receipt) { then() },
	})
}

// stands writes a balance without a minus where words can say it.
func stands(ctx context.Context, check accounts.Check) string {
	switch check.Side() {
	case accounts.StillOwed:
		return i18n.T(ctx, "web.accounts.check.owing", i18n.Str("amount", design.AmountText(check.Amount)))
	case accounts.PaidTooMuch:
		return i18n.T(ctx, "web.accounts.check.favoring", i18n.Str("amount", design.AmountText(check.Amount)))
	}
	return design.AmountText(check.Shown)
}

// had is the balance on record, and when somebody last said it is right.
func had(ctx context.Context, check accounts.Check, today time.Time) string {
	amount := i18n.Str("amount", stands(ctx, check))
	if check.Checked.IsZero() {
		return i18n.T(ctx, "web.accounts.check.never", amount)
	}
	return i18n.T(ctx, "web.accounts.check.had", amount, i18n.Str("day", design.Day(ctx, check.Checked, today)))
}
