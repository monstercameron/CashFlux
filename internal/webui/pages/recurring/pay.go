// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// payment is what somebody says about one due date. The amount is above zero.
type payment struct {
	amount  *money.Money
	on      time.Time
	account string
	// books adds it to the transactions. Without it the due date only counts as paid.
	books bool
	// useAmount updates the bill's expected amount to amount from now on.
	useAmount bool
}

// askedOn is the due date the address asks to pay: when the address names a day, only that open
// due date (never falling back to a later one); without a day, the due date to act on.
func (p *page) askedOn(d recurring.Detail, raw string) *recurring.Due {
	if raw == "" {
		return d.Bill
	}
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return nil
	}
	if d.Bill != nil && d.Bill.Day.Equal(day) {
		return d.Bill
	}
	if i := slices.IndexFunc(d.Ahead, func(due recurring.Due) bool { return due.Day.Equal(day) }); i >= 0 {
		return &d.Ahead[i]
	}
	return nil
}

// payment asks what was paid. A minimum payment is a transfer to the debt, and what has nothing left
// to pay — including a day named in the address that is no longer open — is shown as it is.
func (p *page) payment(ctx context.Context, loaded record) h.Node {
	at := loaded.panel
	return h.Key(func(t *rx.Track) string {
		day := p.rc.Query(t, dueKey)
		now, ok := p.opened.Get(t)
		if !ok || now.panel != at {
			return ""
		}
		due := p.askedOn(now.detail, day)
		if due == nil || due.Way == "" || due.Way == recurring.PayTransfer {
			return "bill"
		}
		return "pay:" + due.Day.Format(time.DateOnly) + ":" + string(due.Way)
	}, func(ctx context.Context, key string) h.Node {
		if key == "" {
			return h.Fragment()
		}
		now := p.opened.Peek()
		due := p.askedOn(now.detail, p.rc.PeekQuery(dueKey))
		if due == nil || due.Way == "" || due.Way == recurring.PayTransfer {
			return p.subject(ctx, at)
		}
		return p.payForm(ctx, now, *due)
	})
}

func (p *page) payForm(ctx context.Context, loaded record, due recurring.Due) h.Node {
	accounts := loaded.choices.Accounts
	start := payment{on: p.data.Peek().Today, books: true}
	if expected, err := due.Amount.AbsChecked(); err == nil {
		start.amount = &expected
	}
	if currencyOf(accounts, due.AccountID) != "" {
		start.paidFrom(accounts, due.AccountID)
	}
	saved := kit.Lit(i18n.T(ctx, "web.recurring.did.marked", i18n.Str("name", due.Name)))
	if isIncome(due) {
		saved = kit.Lit(i18n.T(ctx, "web.recurring.did.received", i18n.Str("name", due.Name)))
	}
	today := p.data.Peek().Today
	when := design.Day(ctx, due.Day, today)
	saysKey := "web.recurring.pay.says"
	if !due.Day.Before(today) {
		saysKey = "web.recurring.pay.says.ahead"
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return says(ctx, rx.Const([]design.Sentence{design.Say(saysKey, design.Word("amount", size(due.Amount)), design.Word("day", when))}))
		},
		func(ctx context.Context) h.Node {
			expected, _ := due.Amount.AbsChecked()
			return design.Editor(ctx, design.EditorOpts[payment]{
				Initial: start, Close: p.close, SaveLabel: kit.Msg("web.recurring.do.record"), Saved: saved,
				Fields: func(m *validate.TypedForm[payment]) []widgets.FormField[payment] {
					return payFields(ctx, m, due, expected, accounts)
				},
				Save: func(ctx context.Context, pay payment) (kernel.Receipt, error) {
					if !pay.books {
						return p.area.MarkPaid(ctx, due.BillID, due.Day)
					}
					if pay.amount != nil && !pay.amount.IsPositive() {
						return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: recurring.ProblemAmount}}}
					}
					out := recurring.Payment{ID: due.ItemID, Due: due.Day, On: pay.on, AccountID: pay.account}
					if pay.amount != nil {
						out.Amount = *pay.amount
						if pay.useAmount && due.ItemID != "" && pay.amount.Currency == due.Amount.Currency && pay.amount.Amount != expected.Amount {
							out.UseAmount = true
						}
					}
					return p.book(ctx, due.Name, out)
				},
			})
		},
	}})
}

// paidFrom chooses the account. The expected amount means nothing in another currency.
func (p *payment) paidFrom(accounts []recurring.Choice, id string) {
	p.account = id
	if code := currencyOf(accounts, id); p.amount != nil && code != "" && p.amount.Currency != code {
		p.amount = nil
	}
}

func currencyOf(accounts []recurring.Choice, id string) string {
	for _, account := range accounts {
		if account.ID == id {
			return account.Currency
		}
	}
	return ""
}

func payFields(ctx context.Context, m *validate.TypedForm[payment], due recurring.Due, expected money.Money, accounts []recurring.Choice) []widgets.FormField[payment] {
	on, from := "web.recurring.pay.on", "web.recurring.item.account"
	if isIncome(due) {
		on, from = "web.recurring.pay.came", "web.recurring.item.into"
	}
	notBooked := func(t *rx.Track, _ func(string) string) bool { return !m.Value(t).books }
	differs := func(p payment) bool {
		return p.books && due.ItemID != "" && p.amount != nil && p.amount.IsPositive() &&
			p.amount.Currency == due.Amount.Currency && p.amount.Amount != expected.Amount
	}
	out := []widgets.FormField[payment]{
		design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.recurring.form.amount"), Required: true, Hidden: notBooked},
			func(p payment) *money.Money { return p.amount }, func(p *payment, v *money.Money) { p.amount = v },
			func(p payment) string {
				if code := currencyOf(accounts, p.account); code != "" {
					return code
				}
				return due.Amount.Currency
			}),
		design.SwitchInput(m, widgets.Field{
			Name: "useAmount",
			Label: kit.Fn(func(t *rx.Track) string {
				if p := m.Value(t); p.amount != nil && p.amount.IsPositive() {
					return i18n.T(ctx, "web.recurring.pay.useFromNow", i18n.Str("amount", design.AmountText(*p.amount)))
				}
				return ""
			}),
			Hidden: func(t *rx.Track, _ func(string) string) bool { return !differs(m.Value(t)) },
		}, func(p payment) bool { return p.useAmount }, func(p *payment, v bool) { p.useAmount = v }),
		design.DayInput(m, widgets.Field{Name: "on", Label: kit.Msg(on), Required: true, Hidden: notBooked},
			func(p payment) time.Time { return p.on }, func(p *payment, v time.Time) { p.on = v }),
		design.PickInput(m, widgets.Field{Name: "account", Label: kit.Msg(from), Required: true, Hidden: notBooked},
			func(p payment) string { return p.account }, func(p *payment, v string) { p.paidFrom(accounts, v) },
			func(context.Context, payment) ([]kit.Option, error) { return optionsOf(accounts), nil }),
	}
	if due.BillID != "" {
		out = append(out, design.SwitchInput(m, widgets.Field{Name: "books", Label: kit.Msg("web.recurring.pay.book"), Help: kit.Msg("web.recurring.pay.bookHelp")},
			func(p payment) bool { return p.books }, func(p *payment, v bool) { p.books = v }))
	}
	return out
}

func optionsOf(choices []recurring.Choice) []kit.Option {
	out := make([]kit.Option, len(choices))
	for i, choice := range choices {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)}
	}
	return out
}
