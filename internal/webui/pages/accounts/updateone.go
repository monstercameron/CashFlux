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

// reading is what a bank showed on a day, in a form. Way says on which side of zero a debt was.
type reading struct {
	accounts.Reading
	Way    string
	Source string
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

// seenOn remembers the balance that the person saw for a day before today, so that a change
// elsewhere on that day is never replaced silently and saving again after a conflict uses it.
type seenOn struct {
	day    time.Time
	amount money.Money
	ok     bool
}

func (s seenOn) forDay(day time.Time) *money.Money {
	if !s.ok || !s.day.Equal(day) {
		return nil
	}
	v := s.amount
	return &v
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
			x.Shown.Currency == y.Shown.Currency && debtWay(x.Shown) == debtWay(y.Shown)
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
	debt, valued := check.Debt, check.Valued
	update := func(q question, source string) accounts.BalanceUpdate {
		desc := i18n.T(ctx, "web.accounts.check.entry")
		if valued {
			desc = strings.TrimSpace(source)
			if desc == "" {
				desc = i18n.T(ctx, "web.accounts.value.entry")
			}
		}
		return accounts.BalanceUpdate{Target: q.amount, Owed: debt && q.way == owedWay, Day: q.day, Description: desc}
	}
	entry := kernel.NewID()
	// unread is set while a field holds something that is no amount or no day, or no day at all.
	current, unread := rx.New(question{}), rx.New(false)
	answered := design.ReadBy(ctx, current.Get, func(ctx context.Context, asked question) (reply, error) {
		if asked == (question{}) || debt && asked.amount.IsNegative() {
			return reply{}, nil
		}
		change, err := p.area.PreviewBalance(ctx, check.AccountID, update(asked, ""))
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
	today := design.Today(ctx)
	start := reading{Reading: accounts.Reading{Day: today}, Way: debtWay(check.Shown)}
	unchanged, earlier := rx.New(true), rx.New(seenOn{})
	stillRight := func(t *rx.Track) bool { return unchanged.Get(t) && !unread.Get(t) }
	return design.Editor(ctx, design.EditorOpts[reading]{
		Initial: start, Close: p.back, Unsaid: stillRight,
		SaveLabel: kit.Fn(func(t *rx.Track) string {
			if stillRight(t) {
				return i18n.T(ctx, "web.accounts.check.right")
			}
			return i18n.T(ctx, "web.accounts.check.save")
		}),
		Saved: kit.Msg("web.accounts.check.saved", design.Named("account", accountName(ctx, check.Name))),
		Save: func(ctx context.Context, r reading) (kernel.Receipt, error) {
			return p.saveOne(ctx, check.AccountID, debt, entry, today, r, update(r.question(), r.Source), seen, earlier, answer)
		},
		Fields: func(m *validate.TypedForm[reading]) []widgets.FormField[reading] {
			return p.readingFields(ctx, m, check, answer)
		},
		Shown: func(m *validate.TypedForm[reading], fields []widgets.FormField[reading]) {
			rx.WatchSync(ctx, func(t *rx.Track) {
				now := m.Value(t)
				current.Set(now.question())
				unchanged.Set(now.Confirms(today))
				if had := earlier.Peek(); had.ok && !had.day.Equal(now.Day) {
					earlier.Set(seenOn{})
				}
			})
			rx.WatchSync(ctx, func(t *rx.Track) {
				if change := answer(t); change != nil && change.Earlier {
					if had := earlier.Peek(); !had.ok || !had.day.Equal(change.Day) {
						earlier.Set(seenOn{day: change.Day, amount: change.Now, ok: true})
					}
				}
			})
			rx.WatchSync(ctx, func(t *rx.Track) {
				unread.Set(slices.ContainsFunc(fields, func(f widgets.FormField[reading]) bool {
					return f.Validate != nil && !f.Validate(f.Binding.Value.Get(t), nil).Zero()
				}))
			})
		},
	})
}

func (p *page) saveOne(ctx context.Context, accountID string, debt bool, entry string, today time.Time, r reading, u accounts.BalanceUpdate,
	seen *rx.Signal[money.Money], earlier *rx.Signal[seenOn], answer rx.Getter[*accounts.Balance]) (kernel.Receipt, error) {
	if r.Confirms(today) {
		return p.area.ConfirmBalances(ctx, accountID)
	}
	if r.Amount == nil {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "balance", Code: accounts.ProblemMissing}}}
	}
	if err := unsignedDebt(debt, "balance", r.Amount); err != nil {
		return kernel.Receipt{}, err
	}
	u.EntryID = entry
	if r.OfToday(today) {
		shown := seen.Peek()
		u.Shown = &shown
	} else if shown := earlier.Peek().forDay(r.Day); shown != nil {
		u.Shown = shown
	} else if change := answer(rx.Untracked()); change != nil {
		u.Shown = &change.Now
	}
	receipt, err := p.area.SetBalance(ctx, accountID, u)
	return receipt, p.meanwhile(ctx, accountID, debt, u, r.OfToday(today), seen, earlier, err)
}

// meanwhile says that the balance has changed since it was shown, and what it is now. Other errors stay as they are.
func (p *page) meanwhile(ctx context.Context, accountID string, debt bool, u accounts.BalanceUpdate, ofToday bool,
	seen *rx.Signal[money.Money], earlier *rx.Signal[seenOn], err error) error {
	if !errors.Is(err, kernel.ErrConflict) {
		return err
	}
	var fresh money.Money
	if ofToday {
		if b, failed := p.area.Balance(ctx, accountID); failed == nil {
			fresh = b.Now
		} else if now, ok := p.check(rx.Untracked(), accountID); ok {
			fresh = now.Shown
		} else {
			return err
		}
		seen.Set(fresh) // it is on the screen by now, so the next press may replace it
	} else {
		b, failed := p.area.PreviewBalance(ctx, accountID, u)
		if failed != nil {
			return err
		}
		fresh = b.Now
		earlier.Set(seenOn{day: b.Day, amount: fresh, ok: true})
	}
	return debtMeanwhileProblem(debt, fresh)
}

func (p *page) readingFields(ctx context.Context, m *validate.TypedForm[reading], check accounts.Check, answer rx.Getter[*accounts.Balance]) []widgets.FormField[reading] {
	name := accountName(ctx, check.Name)
	label := kit.Msg("web.accounts.check.field", design.Named("account", name))
	if check.Valued {
		label = kit.Msg("web.accounts.check.worth", design.Named("account", name))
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
	dayLabel := kit.Msg("web.accounts.check.day")
	if check.Valued {
		dayLabel = kit.Msg("web.accounts.value.day")
	}
	out = append(out, design.DayInput(m, widgets.Field{Name: "day", Label: dayLabel, Validate: someDay},
		func(r reading) time.Time { return r.Day }, func(r *reading, v time.Time) { r.Day = v }))
	if check.Valued {
		out = append(out, design.TextInput(m, widgets.Field{
			Name: "source", Label: kit.Msg("web.accounts.value.source"), Help: kit.Msg("web.accounts.value.source.help"),
		}, func(r reading) string { return r.Source }, func(r *reading, v string) { r.Source = v }))
	}
	return append(out,
		preview[reading]("correction", func(t *rx.Track) string {
			if change := answer(t); change != nil {
				return p.corrects(ctx, *change)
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
func (p *page) corrects(ctx context.Context, change accounts.Balance) string {
	if change.Valued {
		return p.correctsValue(ctx, change)
	}
	var out []string
	say := func(key string, args ...i18n.Arg) { out = append(out, i18n.T(ctx, "web.accounts.check."+key, args...)) }
	if change.Earlier {
		key, had := "then", change.Now
		switch change.Side() {
		case accounts.StillOwed, accounts.NothingOwed:
			key, had = "then.debt", absMoney(had)
		case accounts.PaidTooMuch:
			key = "then.favor"
		}
		say(key, i18n.Str("when", design.OnDay(ctx, change.Day, p.today())), i18n.Str("amount", design.AmountText(had)))
	}
	by := change.Shift()
	say(string(by.Kind), i18n.Str("amount", design.AmountText(by.Amount)))
	switch {
	case by.Kind == accounts.NoShift:
	case !change.Until.IsZero():
		say("until", i18n.Str("day", design.Day(ctx, change.Until, p.today())))
	case change.InterestMonths > 0 && !change.InterestChange.IsZero():
		out = append(out, debtInterest(ctx, change.InterestMonths, accounts.DebtSideOf(change.TodayAfter) == accounts.PaidTooMuch, change.TodayAfter))
	case change.Earlier:
		say("after")
	}
	return strings.Join(out, " ")
}

// correctsValue describes a market valuation update in plain words without reconciliation jargon.
func (p *page) correctsValue(ctx context.Context, change accounts.Balance) string {
	var out []string
	if change.Earlier {
		out = append(out, i18n.T(ctx, "web.accounts.check.then",
			i18n.Str("when", design.OnDay(ctx, change.Day, p.today())),
			i18n.Str("amount", design.AmountText(change.Now))))
	}
	by := change.Shift()
	switch by.Kind {
	case accounts.NoShift:
		out = append(out, i18n.T(ctx, "web.accounts.value.preview.same", i18n.Str("now", design.AmountText(change.Now))))
	default:
		dir := "up"
		if by.Kind == accounts.Less {
			dir = "down"
		}
		key := "web.accounts.value.preview." + dir
		args := []i18n.Arg{
			i18n.Str("amount", design.AmountText(by.Amount)),
			i18n.Str("now", design.AmountText(change.Now)),
		}
		if change.ChangeBPS != nil {
			key += ".pct"
			args = append(args, i18n.Str("pct", formatBPS(*change.ChangeBPS)))
		}
		out = append(out, i18n.T(ctx, key, args...))
	}
	if by.Kind != accounts.NoShift && !change.Until.IsZero() {
		out = append(out, i18n.T(ctx, "web.accounts.check.until", i18n.Str("day", design.Day(ctx, change.Until, p.today()))))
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
