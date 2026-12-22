// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func formParts() []part {
	return append([]part{
		{"scope", "The month and the member a page is about", scopePart},
		{"filters", "Search, filters and saved views", filtersPart},
		{"form", "A form with every kind of field", func(ctx context.Context, rc *router.Context) h.Node { return formPart(ctx, rc, plan{Currency: "USD"}) }},
		{"form-filled", "A form that is filled in", func(ctx context.Context, rc *router.Context) h.Node { return formPart(ctx, rc, holiday()) }},
	}, answerParts()...)
}

func scopePart(ctx context.Context, rc *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.specimen.title"), Main: &widgets.Action{ID: "add", Label: kit.Lit("Add budget")},
		Scope: func(ctx context.Context) h.Node {
			return h.Fragment(
				design.Period(ctx, rc, design.PeriodOpts{Today: rx.Const(time.Date(2026, time.September, 14, 0, 0, 0, 0, time.UTC))}),
				design.MemberFilter(ctx, rc, rx.Const([]design.MemberChoice{{ID: "ana", Name: "Ana"}, {ID: "ben", Name: "Ben"}})),
			)
		},
	})
}

func filtersPart(ctx context.Context, rc *router.Context) h.Node {
	names := map[string]string{"": "Any", "high": "Important", "low": "Low", "accounts": "Accounts", "goals": "Goals", "day": "Day", "mine": "My order"}
	views := rx.NewEqual([]string{"This week", "House"}, nil)
	filter := func(id, label string, order ...string) design.Filter {
		return design.Filter{ID: id, Label: kit.Lit(label), Options: rx.Const(choices(names, order...))}
	}
	return design.Page(ctx, design.PageOpts{Title: kit.Msg("web.specimen.title"), Body: func(ctx context.Context) h.Node {
		return design.Filters(ctx, rc, design.FiltersOpts{
			Search: kit.Lit("Search to-dos"), Matches: rx.Const("Show 14 to-dos"),
			Filters: []design.Filter{filter("by", "Arrange by", "day", "mine"), filter("priority", "Priority", "", "high", "low"), filter("about", "About", "", "accounts", "goals")},
			Views: &design.ViewsOpts{
				Names: views.Get, Active: rx.Const(""), Choose: func(string) {}, Forget: func(string) {},
				Save: func(name string) { views.Set(append([]string{name}, views.Peek()...)) },
			},
		})
	}})
}

type plan struct {
	Name, Currency, Repeats, Account string
	Amount, Limit                    *money.Money
	Rate                             *int
	Shared                           bool
	People                           []string
	Own                              map[string]any
}

func holiday() plan {
	return plan{
		Name: "Summer holiday", Currency: "USD", Repeats: "monthly", Account: "joint",
		Amount: new(money.New(123450, "USD")), Limit: new(money.New(500000, "USD")), Rate: new(425),
		Shared: true, People: []string{"ana", "ben"}, Own: map[string]any{"shop": "Corner market"},
	}
}

func formPart(ctx context.Context, rc *router.Context, record plan) h.Node {
	return behindPage(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return rc.Query(t, "view") },
		Close: func() { rc.SetQuery("view", "") },
		Title: func(string) kit.Text { return kit.Lit("Change the plan") },
		Body: func(ctx context.Context, _ string, close func()) h.Node {
			refuse := func(context.Context, plan) (kernel.Receipt, error) {
				return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "limit", Code: "web.form.tooLarge"}}}
			}
			return design.Editor(ctx, design.EditorOpts[plan]{
				Title: kit.Lit("Change the plan"), Initial: record, Fields: planFields, Save: refuse,
				SaveLabel: kit.Lit("Save the plan"), Saved: kit.Lit("Saved."), Close: close,
			})
		},
	})
}

// behindPage opens a drawer over a page that is long enough to be seen beside it.
func behindPage(ctx context.Context, o design.DrawerOpts) h.Node {
	return design.Page(ctx, design.PageOpts{
		Title: kit.Msg("web.specimen.title"),
		Body:  func(ctx context.Context) h.Node { return design.Drawer(ctx, o) },
	})
}

func choices(labels map[string]string, order ...string) []kit.Option {
	var out []kit.Option
	for _, value := range order {
		out = append(out, kit.Option{Value: value, Label: kit.Lit(labels[value])})
	}
	return out
}

func planFields(m *validate.TypedForm[plan]) []widgets.FormField[plan] {
	field := func(name, label, help string) widgets.Field {
		return widgets.Field{Name: name, Label: kit.Lit(label), Help: kit.Lit(help)}
	}
	names := map[string]string{
		"USD": "US dollar", "EUR": "Euro", "JPY": "Japanese yen", "once": "Once", "monthly": "Every month", "yearly": "Every year",
		"joint": "Joint checking", "savings": "Rainy day savings", "ana": "Ana", "ben": "Ben", "caro": "Caro",
	}
	code := func(p plan) string { return p.Currency }
	return append([]widgets.FormField[plan]{
		design.TextInput(m, field("name", "Name", ""), func(p plan) string { return p.Name }, func(p *plan, v string) { p.Name = v }),
		design.ChoiceInput(m, field("currency", "Currency", ""), code, func(p *plan, v string) { p.Currency = v }, choices(names, "USD", "EUR", "JPY")),
		design.AmountInput(m, field("amount", "Amount", "What you set aside each time."), func(p plan) *money.Money { return p.Amount }, func(p *plan, v *money.Money) { p.Amount = v }, code),
		design.PickInput(m, field("account", "Account", ""), func(p plan) string { return p.Account }, func(p *plan, v string) { p.Account = v },
			func(context.Context, plan) ([]kit.Option, error) { return choices(names, "joint", "savings"), nil }),
		design.SwitchInput(m, field("shared", "Shared with the household", "Everyone can see it."), func(p plan) bool { return p.Shared }, func(p *plan, v bool) { p.Shared = v }),
		design.ListInput(m, field("people", "Who pays", ""), func(p plan) []string { return p.People }, func(p *plan, v []string) { p.People = v }, choices(names, "ana", "ben", "caro")),
	}, design.Fold(kit.Lit("More choices"), append([]widgets.FormField[plan]{
		design.ChoiceInput(m, field("repeats", "Repeats", ""), func(p plan) string { return p.Repeats }, func(p *plan, v string) { p.Repeats = v }, choices(names, "once", "monthly", "yearly")),
		design.AmountInput(m, field("limit", "Upper limit", ""), func(p plan) *money.Money { return p.Limit }, func(p *plan, v *money.Money) { p.Limit = v }, code),
		design.PercentInput(m, field("rate", "Interest a year", ""), func(p plan) *int { return p.Rate }, func(p *plan, v *int) { p.Rate = v }),
	}, design.CustomInputs(m, []design.CustomField{
		{Key: "shop", Label: "Shop", Kind: "text"}, {Key: "visits", Label: "Visits", Kind: "number"},
	}, func(p plan) map[string]any { return p.Own }, func(p *plan, v map[string]any) { p.Own = v })...)...)...)
}
