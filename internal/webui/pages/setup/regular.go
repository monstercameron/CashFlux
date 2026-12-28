// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"net/url"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// regularDraft is pay or a bill as the form asks for it.
type regularDraft struct {
	Name      string
	Amount    *money.Money
	Next      time.Time
	Every     string
	AccountID string
	Currency  string // of the household, while nothing has settled it
}

// regularForm asks for pay or for a bill: the same questions about either. Whoever skips the accounts
// settles the currency here.
func (g *guide) regularForm(ctx context.Context, step setup.Step) h.Node {
	id := kernel.NewID()
	return design.Anew(ctx, g.page, nil, func(ctx context.Context, page setup.Page) h.Node { return g.askRegular(ctx, step, id, page) })
}

func (g *guide) askRegular(ctx context.Context, step setup.Step, id string, page setup.Page) h.Node {
	form := regularQuestions{copy: "web.setup." + string(step), accounts: page.PaidFrom, page: page}
	initial, add, rhythms := regularDraft{Currency: page.Currency}, g.area.AddBill, page.BillRhythms
	if step == setup.Pay {
		form.accounts, add, rhythms = page.PaidInto, g.area.AddPay, page.PayRhythms
		initial.Name = i18n.T(ctx, "web.setup.pay.standard")
	}
	for _, rhythm := range rhythms {
		form.rhythms = append(form.rhythms, kit.Option{Value: string(rhythm), Label: kit.Msg("web.setup.every." + string(rhythm))})
	}
	if len(rhythms) > 0 {
		initial.Every = string(rhythms[0])
	}
	if len(form.accounts) > 0 {
		initial.AccountID = form.accounts[0].AccountID
	}
	return ask(ctx, g, asked[regularDraft]{
		step: step, initial: initial, fields: func(m *validate.TypedForm[regularDraft]) []widgets.FormField[regularDraft] {
			return form.fields(ctx, m)
		},
		save: func(ctx context.Context, d regularDraft) (kernel.Receipt, error) {
			draft := recurring.Draft{ID: id, Name: d.Name, NextDue: d.Next, AccountID: d.AccountID}
			if d.Amount != nil {
				draft.Amount = *d.Amount
			}
			for _, rhythm := range rhythms {
				if string(rhythm) == d.Every {
					draft.Cadence = rhythm
				}
			}
			receipt, err := add(ctx, draft)
			if currencyFixed(err) {
				g.data.Reload()
			}
			return receipt, err
		},
	})
}

// regularQuestions is what differs between the form for pay and the one for a bill.
type regularQuestions struct {
	copy     string
	rhythms  []kit.Option
	accounts []setup.Choice
	page     setup.Page
}

func (q regularQuestions) fields(ctx context.Context, m *validate.TypedForm[regularDraft]) []widgets.FormField[regularDraft] {
	dayField := widgets.Field{Name: "nextDue", Label: kit.Msg(q.copy + ".day"), Required: true}
	if q.copy == "web.setup.bills" && !q.page.Today.IsZero() {
		today := q.page.Today.Format(time.DateOnly)
		dayField.Validate = func(value string, _ func(string) string) kit.Text {
			if value != "" && value < today {
				return kit.Msg("web.setup.bills.pastDue")
			}
			return kit.Text{}
		}
	}
	amountInput := design.AmountInput[regularDraft]
	if q.page.CurrencyFixed {
		amountInput = design.AccountAmountInput[regularDraft]
	}
	out := []widgets.FormField[regularDraft]{
		design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.setup.what"), Placeholder: kit.Msg(q.copy + ".namePh"), Required: true},
			func(d regularDraft) string { return d.Name }, func(d *regularDraft, v string) { d.Name = v }),
		amountInput(m, widgets.Field{Name: "amount", Label: kit.Msg(q.copy + ".amount"), Help: kit.Msg(q.copy + ".amountHelp"), Required: true},
			func(d regularDraft) *money.Money { return d.Amount }, func(d *regularDraft, v *money.Money) { d.Amount = v }, q.currency),
		design.DayInput(m, dayField,
			func(d regularDraft) time.Time { return d.Next }, func(d *regularDraft, v time.Time) { d.Next = v }),
		design.ChosenInput(m, widgets.Field{Name: "cadence", Label: kit.Msg("web.setup.often"), Required: true},
			func(d regularDraft) string { return d.Every }, func(d *regularDraft, v string) { d.Every = v }, q.rhythms),
	}
	if !q.page.CurrencyFixed {
		return append(out, currencyField(ctx, m, q.page, func(d *regularDraft) *string { return &d.Currency }))
	}
	if len(q.accounts) < 2 {
		return out
	}
	return append(out, design.ChosenInput(m, widgets.Field{Name: "account", Label: kit.Msg(q.copy + ".account"), Required: true},
		func(d regularDraft) string { return d.AccountID }, func(d *regularDraft, v string) { d.AccountID = v }, q.choices()))
}

// currency is that of the chosen account, because the money moves there.
func (q regularQuestions) currency(d regularDraft) string {
	if i := slices.IndexFunc(q.accounts, func(c setup.Choice) bool { return c.AccountID == d.AccountID }); i >= 0 {
		return q.accounts[i].Currency
	}
	return d.Currency
}

func (q regularQuestions) choices() []kit.Option {
	out := make([]kit.Option, len(q.accounts))
	for i, account := range q.accounts {
		out[i] = kit.Option{Value: account.AccountID, Label: kit.Lit(account.Name)}
	}
	return out
}

func (g *guide) regularList(ctx context.Context, step setup.Step) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.setup." + string(step)), Rows: design.Field(g.data, func(page setup.Page) []design.Row {
		var out []design.Row
		for _, item := range regulars(page, step) {
			out = append(out, design.Row{
				ID: item.ID, Title: item.Name, Href: "/recurring?open=" + url.QueryEscape(item.ID), Total: &kernel.Total{Amount: item.Amount},
				Facts: []design.Fact{{Text: design.DayAlone(ctx, item.Next, page.Today)}, {Text: i18n.T(ctx, "web.setup.every."+string(item.Every))}},
			})
		}
		return out
	})})
}

func regulars(page setup.Page, step setup.Step) []setup.Regular {
	if step == setup.Pay {
		return page.Pay
	}
	return page.Bills
}
