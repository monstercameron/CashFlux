// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// accountDraft is an account as the form asks for it. The amount has no sign: Kind says whether it is
// owed, and Turned that it is the other way round.
type accountDraft struct {
	Kind     string
	Name     string
	Amount   *money.Money
	Turned   bool
	Currency string
}

// accountForm asks for one amount and has an answer to everything else already. The first account is
// called what it is, "Checking", because there is nothing yet to tell it from. It also settles the
// currency, for as long as no amount is recorded.
func (g *guide) accountForm(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[accounts.Form]{
		Data: design.Read(ctx, g.area.AccountForm), Lines: 4,
		View: func(ctx context.Context, form rx.Getter[accounts.Form]) h.Node {
			id := kernel.NewID()
			now := func(t *rx.Track) accountStart { return accountStart{form(t), g.page(t)} }
			return design.Anew(ctx, now, nil, func(ctx context.Context, start accountStart) h.Node { return g.askAccount(ctx, id, start) })
		},
	})
}

// accountStart is what the form for an account begins with.
type accountStart struct {
	blank accounts.Form
	page  setup.Page
}

func (g *guide) askAccount(ctx context.Context, id string, start accountStart) h.Node {
	blank, page := start.blank, start.page
	q := accountQuestions{page: page, first: !stateOf(page, setup.Accounts).Done}
	initial := accountDraft{Kind: string(blank.Type), Currency: blank.Currency}
	if !page.CurrencyFixed {
		initial.Currency = page.Currency
	}
	return ask(ctx, g, asked[accountDraft]{
		step: setup.Accounts, initial: initial,
		fields: func(m *validate.TypedForm[accountDraft]) []widgets.FormField[accountDraft] { return q.fields(ctx, m) },
		save: func(ctx context.Context, d accountDraft) (kernel.Receipt, error) {
			if q.first {
				d.Name = i18n.T(ctx, "web.kind."+d.Kind)
			}
			draft := d.account(blank, id, page.Kinds)
			if draft.Start != nil {
				draft.Start.Text = i18n.T(ctx, "web.setup.accounts.correction")
			}
			if !page.CurrencyFixed {
				receipt, err := g.area.AddFirstAccount(ctx, page.WeekStart, draft)
				if currencyFixed(err) {
					g.data.Reload() // the answer above the form then says where to change it
				}
				return receipt, err
			}
			return g.area.AddAccount(ctx, draft)
		},
	})
}

// account is the draft for the kernel, which gives the balance its sign.
func (d accountDraft) account(blank accounts.Form, id string, kinds []setup.Kind) accounts.Draft {
	kind, out := kindOf(kinds, d.Kind), blank.Draft
	out.ID, out.Name, out.Type, out.Currency = id, d.Name, kind.Type, d.Currency
	if d.Amount != nil {
		turned := d.Turned && kind.Turns
		out.Start = &accounts.Start{Amount: *d.Amount, Owed: (kind.Asks == setup.AsksOwed) != turned, Now: true}
	}
	return out
}

func kindOf(kinds []setup.Kind, name string) setup.Kind {
	if i := slices.IndexFunc(kinds, func(k setup.Kind) bool { return string(k.Type) == name }); i >= 0 {
		return kinds[i]
	}
	return setup.Kind{}
}

// accountQuestions is what the form for an account depends on.
type accountQuestions struct {
	page  setup.Page
	first bool
}

func (q accountQuestions) fields(ctx context.Context, m *validate.TypedForm[accountDraft]) []widgets.FormField[accountDraft] {
	kind := func(t *rx.Track) setup.Kind { return kindOf(q.page.Kinds, m.Value(t).Kind) }
	types := make([]string, len(q.page.Kinds))
	for i, k := range q.page.Kinds {
		types[i] = string(k.Type)
	}
	question := kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.setup.accounts."+string(kind(t).Asks)) })
	turned := kit.Fn(func(t *rx.Track) string {
		if kind(t).Asks == setup.AsksOwed {
			return i18n.T(ctx, "web.setup.accounts.inFavor")
		}
		return i18n.T(ctx, "web.setup.accounts.overdraft")
	})
	out := []widgets.FormField[accountDraft]{design.ChosenInput(m, widgets.Field{Name: "type", Label: kit.Msg("web.setup.accounts.kind"), Required: true},
		func(d accountDraft) string { return d.Kind }, func(d *accountDraft, v string) { d.Kind = v }, design.KindOptions(ctx, types))}
	if !q.first {
		out = append(out, design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.setup.name"), Placeholder: kit.Msg("web.setup.accounts.namePh"), Required: true},
			func(d accountDraft) string { return d.Name }, func(d *accountDraft, v string) { d.Name = v }))
	}
	out = append(out,
		design.AmountInput(m, widgets.Field{Name: "opening", Label: question, Required: true},
			func(d accountDraft) *money.Money { return d.Amount }, func(d *accountDraft, v *money.Money) { d.Amount = v },
			func(d accountDraft) string { return d.Currency }),
		design.SwitchInput(m, widgets.Field{Name: "turned", Label: turned, Hidden: func(t *rx.Track, _ func(string) string) bool { return !kind(t).Turns }},
			func(d accountDraft) bool { return d.Turned }, func(d *accountDraft, v bool) { d.Turned = v }))
	if !q.page.CurrencyFixed {
		out = append(out, currencyField(ctx, m, q.page, func(d *accountDraft) *string { return &d.Currency }))
	}
	return out
}

// accountList repeats what was added under "You own" and "You owe", so that a balance on the wrong
// side is seen at once.
func (g *guide) accountList(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[accounts.Page]{Data: g.accounts, Lines: 3, View: func(ctx context.Context, page rx.Getter[accounts.Page]) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.setup.accounts"), Groups: func(t *rx.Track) []design.Group {
			var out []design.Group
			for _, side := range page(t).Sides {
				group := design.Group{ID: string(side.Kind), Title: i18n.T(ctx, "web.setup.side."+string(side.Kind))}
				for _, kind := range side.Groups {
					for _, account := range kind.Rows {
						group.Rows = append(group.Rows, accountRow(ctx, account))
					}
				}
				out = append(out, group)
			}
			return out
		}})
	}})
}

func accountRow(ctx context.Context, account accounts.Row) design.Row {
	row := design.Row{
		ID: account.AccountID, Title: account.Name, Href: "/accounts?open=" + url.QueryEscape(account.AccountID),
	}
	// The first account is called by its kind, which need not be said twice.
	if kind := i18n.T(ctx, "web.kind."+string(account.Type)); kind != account.Name {
		row.Detail = kind
	}
	if account.Amount != nil {
		row.Total = &kernel.Total{Amount: *account.Amount}
	}
	return row
}
