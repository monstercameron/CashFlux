// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// reading is what a bank showed on a day.
type reading struct {
	Amount *money.Money
	Way    string
	Day    time.Time
}

// question is a reading in a form that can be compared, to ask the kernel what it would change.
type question struct {
	amount money.Money
	way    string
	day    time.Time
}

func (r reading) question() question {
	if r.Amount == nil {
		return question{}
	}
	return question{*r.Amount, r.Way, r.Day}
}

// reply is what a reading would change, or nothing when it cannot be used as it is.
type reply struct {
	asked  question
	change *accounts.Balance
}

// confirming asks for the balance of an account as long as there is one to confirm.
func (p *page) confirming(ctx context.Context, accountID string, checks rx.Getter[accounts.Checks]) h.Node {
	type asked struct {
		check       accounts.Check
		there, edit bool
	}
	now := func(t *rx.Track) asked {
		check, there := p.check(t, accountID)
		return asked{check, there, checks(t).CanEdit}
	}
	same := func(a, b asked) bool {
		x, y := a.check, b.check
		return a.there == b.there && a.edit == b.edit && x.Name == y.Name && x.Debt == y.Debt && x.Valued == y.Valued &&
			x.Shown.Currency == y.Shown.Currency && owedWord(x) == owedWord(y)
	}
	seen := rx.New(now(rx.Untracked()).check.Shown)
	return design.Anew(ctx, now, same, func(ctx context.Context, open asked) h.Node {
		return p.ifCanEdit(ctx, open.edit, func() h.Node {
			if !open.there {
				return p.notConfirmed(ctx, accountID)
			}
			return p.updateOne(ctx, open.check, seen)
		})
	})
}

// updateOne asks for the balance of one account: an amount and Go. The day is there for whoever reads
// a statement.
func (p *page) updateOne(ctx context.Context, check accounts.Check, seen *rx.Signal[money.Money]) h.Node {
	debt := check.Debt
	update := func(q question) accounts.BalanceUpdate {
		return accounts.BalanceUpdate{Target: q.amount, Owed: debt && q.way == owedWay, Day: q.day, Description: i18n.T(ctx, "web.accounts.check.entry")}
	}
	entry := kernel.NewID()
	// unread is set while a field holds something that is no amount or no day, or no day at all.
	current, unread := rx.New(question{}), rx.New(false)
	answered := design.ReadBy(ctx, current.Get, func(ctx context.Context, asked question) (reply, error) {
		if asked == (question{}) {
			return reply{}, nil
		}
		change, err := p.area.PreviewBalance(ctx, check.AccountID, update(asked))
		var invalid *kernel.InvalidError
		if errors.As(err, &invalid) {
			return reply{asked: asked}, nil // the form says what is wrong when it is saved
		}
		return reply{asked, &change}, err
	})
	// answer is nil while the kernel has not answered what the form says now, so that no figure on
	// the screen belongs to something else.
	answer := func(t *rx.Track) *accounts.Balance {
		if unread.Get(t) {
			return nil
		}
		if now, ok := answered.Get(t); ok && now.asked == current.Get(t) {
			return now.change
		}
		return nil
	}
	start := reading{Way: owedWord(check), Day: design.Today(ctx)}
	// Without an amount the balance on the screen is confirmed. That is the one of today, so another day needs its own.
	confirms := func(r reading) bool { return r.Amount == nil && r.Day.Equal(start.Day) }
	unchanged := rx.New(true)
	return design.Editor(ctx, design.EditorOpts[reading]{
		Initial: start, Close: p.back,
		SaveLabel: kit.Fn(func(t *rx.Track) string {
			if unchanged.Get(t) && !unread.Get(t) {
				return i18n.T(ctx, "web.accounts.check.right")
			}
			return i18n.T(ctx, "web.accounts.check.save")
		}),
		Saved: kit.Msg("web.accounts.check.saved", design.Named("account", check.Name)),
		Save: func(ctx context.Context, r reading) (kernel.Receipt, error) {
			if confirms(r) {
				return p.area.ConfirmBalances(ctx, check.AccountID)
			}
			if r.Amount == nil {
				return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "balance", Code: accounts.ProblemMissing}}}
			}
			u, shown := update(r.question()), seen.Peek()
			u.EntryID, u.Shown = entry, &shown
			if !r.Day.Equal(start.Day) {
				// The balance on the screen is the one of today. For another day the kernel has said
				// what it replaces.
				u.Shown = nil
				if change := answer(rx.Untracked()); change != nil {
					u.Shown = &change.Now
				}
			}
			receipt, err := p.area.SetBalance(ctx, check.AccountID, u)
			return receipt, p.meanwhile(check.AccountID, seen, err)
		},
		Fields: func(m *validate.TypedForm[reading]) []widgets.FormField[reading] {
			return p.readingFields(ctx, m, check, answer)
		},
		Shown: func(m *validate.TypedForm[reading], fields []widgets.FormField[reading]) {
			rx.WatchSync(ctx, func(t *rx.Track) {
				now := m.Value(t)
				current.Set(now.question())
				unchanged.Set(confirms(now))
			})
			rx.WatchSync(ctx, func(t *rx.Track) {
				unread.Set(slices.ContainsFunc(fields, func(f widgets.FormField[reading]) bool {
					return f.Validate != nil && !f.Validate(f.Binding.Value.Get(t), nil).Zero()
				}))
			})
		},
	})
}

// meanwhile says that the balance has changed since it was shown, and what it is now. Other errors stay as they are.
func (p *page) meanwhile(accountID string, seen *rx.Signal[money.Money], err error) error {
	if !errors.Is(err, kernel.ErrConflict) {
		return err
	}
	now, ok := p.check(rx.Untracked(), accountID)
	if !ok {
		return err
	}
	seen.Set(now.Shown) // it is on the screen by now, so the next press may replace it
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "balance", Code: accounts.ProblemMeanwhile, Args: []any{now.Shown}}}}
}

func (p *page) readingFields(ctx context.Context, m *validate.TypedForm[reading], check accounts.Check, answer rx.Getter[*accounts.Balance]) []widgets.FormField[reading] {
	label := kit.Msg("web.accounts.check.field", design.Named("account", check.Name))
	if check.Valued {
		label = kit.Msg("web.accounts.check.worth", design.Named("account", check.Name))
	}
	now := kit.Fn(func(t *rx.Track) string {
		live, ok := p.check(t, check.AccountID)
		if !ok {
			live = check
		}
		return had(ctx, live, design.Today(ctx))
	})
	out := []widgets.FormField[reading]{design.AmountInput(m, widgets.Field{Name: "balance", Label: label, Help: now},
		func(r reading) *money.Money { return r.Amount }, func(r *reading, v *money.Money) { r.Amount = v }, func(reading) string { return check.Shown.Currency })}
	if check.Debt {
		out = append(out, design.ChoiceInput(m, widgets.Field{Name: "way", Label: kit.Msg("web.accounts.check.way")},
			func(r reading) string { return r.Way }, func(r *reading, v string) { r.Way = v }, ways()))
	}
	return append(out,
		design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.accounts.check.day"), Validate: someDay},
			func(r reading) time.Time { return r.Day }, func(r *reading, v time.Time) { r.Day = v }),
		preview[reading]("correction", func(t *rx.Track) string {
			if change := answer(t); change != nil {
				return p.corrects(ctx, *change, check.Debt)
			}
			return ""
		}))
}

// someDay refuses a day that was emptied: the balance of no day would be taken for the one of today.
func someDay(text string, _ func(string) string) kit.Text {
	if text == "" {
		return kit.Msg("web.accounts.check.noDay")
	}
	return kit.Text{}
}

// corrects says what a reading changes. The balance on the screen is the one of today, so for an earlier day it also
// says what CashFlux had then, and what becomes of the balances after it.
func (p *page) corrects(ctx context.Context, change accounts.Balance, debt bool) string {
	var out []string
	say := func(key string, args ...i18n.Arg) { out = append(out, i18n.T(ctx, "web.accounts.check."+key, args...)) }
	if change.Earlier {
		key, had := "then", change.Now
		if debt && !had.IsPositive() {
			key, had = "then.debt", had.Abs()
		}
		say(key, i18n.Str("when", design.OnDay(ctx, change.Day, p.today())), i18n.Str("amount", design.AmountText(had)))
	}
	switch {
	case change.Difference.IsZero():
		say("same")
	default:
		out = append(out, differs(ctx, change.Difference, debt))
		if !change.Until.IsZero() {
			say("until", i18n.Str("day", design.Day(ctx, change.Until, p.today())))
		} else if change.Earlier {
			say("after")
		}
	}
	return strings.Join(out, " ")
}

// preview is a line in a form that says what saving would do. It avoids mounting a competing
// aria-live region alongside the page-level answer.
func preview[T any](name string, text rx.Getter[string]) widgets.FormField[T] {
	return widgets.FormField[T]{Field: widgets.Field{Name: name, Label: kit.Msg("web.accounts.check.preview"), Span: -1, Render: func(context.Context, widgets.FieldBinding) h.Node {
		return h.Div(quiet(text))
	}}}
}

// differs says how far a balance is from the one CashFlux worked out. Of a debt it says who owes more,
// because a sign could mean either.
func differs(ctx context.Context, by money.Money, debt bool) string {
	key := "more"
	if by.IsNegative() != debt {
		key = "less"
	}
	if debt {
		key += ".debt"
	}
	return i18n.T(ctx, "web.accounts.check."+key, i18n.Str("amount", design.AmountText(by.Abs())))
}
