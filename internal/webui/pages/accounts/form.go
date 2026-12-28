// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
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

// household is the owner of what belongs to everyone.
const household = "group"

// draft is an account in its form.
type draft struct {
	accounts.Draft
	// Bank is the id of a bank of the directory, or a name that is not in it.
	Bank string
	// Amount is what a new account holds now, or what an account held before its first transaction.
	// For a debt, Way says on which side of zero it is.
	Amount *money.Money
	Way    string
	// RateKind and RateFrom are asked when changing the rate of a loan that has booked interest.
	RateKind accounts.RateKind
	RateFrom time.Time
}

// owed reports a debt.
func (d draft) owed() bool { return string(d.Class()) == "liability" }

// accountForm is the form for one account, with what there is to choose from.
type accountForm struct {
	accounts.Form
	adds bool
}

// adding is the form for a new account.
func (p *page) adding(ctx context.Context, form accounts.Form) h.Node {
	form.ID = kernel.NewID()
	if k := panelAt(p.rc)(rx.Untracked()).kind; isKnownType(k) {
		setText(&form.Type, k)
	}
	// The account belongs to the person whose accounts the page shows, or it would vanish at once.
	if member := p.look(rx.Untracked()).member; slices.ContainsFunc(form.Owners, func(o accounts.Owner) bool { return o.ID == member }) {
		form.OwnerID = member
	}
	f := accountForm{form, true}
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: f.draft(), Fields: f.fields(ctx), Close: p.close,
		Save: func(ctx context.Context, d draft) (kernel.Receipt, error) {
			return p.area.Add(ctx, f.filledIn(d))
		},
		SaveLabel: kit.Msg("web.accounts.form.save"), Saved: kit.Msg("web.accounts.added"),
	})
}

// editing is the form for an account that exists. It leads back to the account.
func (p *page) editing(ctx context.Context, form accounts.Form) h.Node {
	f := accountForm{Form: form}
	save := func(f accountForm) func(context.Context, draft) (kernel.Receipt, error) {
		return func(ctx context.Context, d draft) (kernel.Receipt, error) {
			return p.area.Edit(ctx, accounts.Edit{Draft: f.filledIn(d), Stamp: f.Stamp, RateKind: d.RateKind, RateFrom: d.RateFrom})
		}
	}
	return design.Editor(ctx, design.EditorOpts[draft]{
		Initial: f.draft(), Fields: f.fields(ctx), Save: save(f), Says: p.previewEdit(f),
		Reload: func(ctx context.Context) (draft, func(context.Context, draft) (kernel.Receipt, error), error) {
			newest, err := p.area.Form(ctx, form.ID)
			f := accountForm{Form: newest}
			return f.draft(), save(f), err
		},
		SaveLabel: kit.Msg("web.accounts.form.save"), Saved: kit.Msg("web.accounts.saved"),
		Close: p.back(form.ID),
	})
}

func (p *page) previewEdit(f accountForm) func(context.Context, draft) ([]design.Sentence, error) {
	if !f.HasBookedInterest && !f.PaidAtZero {
		return nil
	}
	return func(ctx context.Context, d draft) ([]design.Sentence, error) {
		prev, err := p.area.PreviewEdit(ctx, accounts.Edit{Draft: f.filledIn(d), Stamp: f.Stamp, RateKind: d.RateKind, RateFrom: d.RateFrom})
		if err != nil || prev.NeedsRateChoice {
			return nil, err
		}
		if prev.Months == 0 && !aprDiffers(d.APR, f.APR) {
			return nil, nil
		}
		return ratePreviewSentences(prev), nil
	}
}

func ratePreviewSentences(prev accounts.EditPreview) []design.Sentence {
	if prev.Months == 0 {
		return []design.Sentence{design.Say("web.loans.form.preview.none")}
	}
	switch {
	case prev.OwedChange.IsPositive():
		return []design.Sentence{design.SayCount("web.loans.form.preview.more", prev.Months, design.Word("amount", design.FullAmount(prev.OwedChange)))}
	case prev.OwedChange.IsNegative():
		return []design.Sentence{design.SayCount("web.loans.form.preview.less", prev.Months, design.Word("amount", design.FullAmount(prev.OwedChange.Neg())))}
	default:
		return []design.Sentence{design.SayCount("web.loans.form.preview.same", prev.Months)}
	}
}

// draft is the account as its form opens.
func (f accountForm) draft() draft {
	out := draft{Draft: f.Draft, Bank: f.bank(), Way: owedWay}
	if f.adds {
		return out
	}
	start := f.Opened
	if out.owed() && !start.Owed {
		out.Way = favorWay
	}
	if !out.owed() && start.Owed {
		start.Amount = negOf(start.Amount)
	}
	if !start.Amount.IsZero() {
		out.Amount = &start.Amount // an account that started with nothing leaves the field empty
	}
	return out
}

// filledIn is the account the form describes.
func (f accountForm) filledIn(d draft) accounts.Draft {
	out := d.Draft
	if f.KindFixed && string(out.Type) == otherType {
		out.CountsAsDebt = string(f.Class()) == "liability" // the form does not ask what cannot change
	}
	start := accounts.Start{Amount: money.Zero(out.Currency), Owed: d.owed() && d.Way == owedWay}
	if d.Amount != nil {
		start.Amount = *d.Amount
	}
	out.Start = &start
	if d.Bank != f.bank() {
		out.InstitutionID, out.Institution = f.held(d.Bank)
	}
	return out
}

// bank is what the bank field starts with.
func (f accountForm) bank() string {
	if slices.ContainsFunc(f.Institutions, func(b accounts.InstitutionDraft) bool { return b.ID == f.InstitutionID }) {
		return f.InstitutionID
	}
	return f.Institution
}

// held reads the bank field: one of the directory, chosen or typed, or a name of its own.
func (f accountForm) held(bank string) (id, name string) {
	for _, known := range f.Institutions {
		if known.ID == bank || strings.EqualFold(strings.TrimSpace(known.Name), strings.TrimSpace(bank)) {
			return known.ID, ""
		}
	}
	return "", strings.TrimSpace(bank)
}

func (f accountForm) fields(ctx context.Context) func(*validate.TypedForm[draft]) []widgets.FormField[draft] {
	return func(m *validate.TypedForm[draft]) []widgets.FormField[draft] { return f.inputs(ctx, m) }
}

func (f accountForm) inputs(ctx context.Context, m *validate.TypedForm[draft]) []widgets.FormField[draft] {
	out := []widgets.FormField[draft]{
		design.TextInput(m, widgets.Field{Name: "name", Label: kit.Msg("web.accounts.form.name"), Required: true},
			func(d draft) string { return d.Name }, func(d *draft, v string) { d.Name = v }),
		f.kind(m),
	}
	if !f.KindFixed { // right below the kind, because it decides what the amount means
		out = append(out, design.SwitchInput(m, widgets.Field{Name: "counts-as-debt", Label: kit.Msg("web.accounts.form.debt"),
			Hidden: only(m, func(d draft) bool { return string(d.Type) == otherType })},
			func(d draft) bool { return d.CountsAsDebt }, func(d *draft, v bool) { d.CountsAsDebt = v }))
	}
	if f.adds {
		out = append(out, amountIn(m, widgets.Field{Name: "opening", Required: true, Label: kit.Fn(func(t *rx.Track) string {
			switch d := m.Value(t); {
			case d.owed():
				return i18n.T(ctx, "web.accounts.form.owe")
			case property(d):
				return i18n.T(ctx, "web.accounts.form.worth")
			}
			return i18n.T(ctx, "web.accounts.form.have")
		})}))
	}
	banked := func(d draft) bool { return !property(d) || f.bank() != "" }
	out = append(out, design.PickInput(m, widgets.Field{Name: "institution", Label: kit.Msg("web.accounts.form.bank"), Help: kit.Msg("web.accounts.form.bankHelp"), Hidden: only(m, banked)},
		func(d draft) string { return d.Bank }, func(d *draft, v string) { d.Bank = v }, f.banks, design.Free))
	if len(f.Owners) > 2 { // the household and one person need no choice
		ownerField := widgets.Field{Name: "owner", Label: kit.Msg("web.accounts.form.whose")}
		if len(f.Owners) > 4 {
			out = append(out, selectInput(m, ownerField, func(d draft) string { return d.OwnerID }, func(d *draft, v string) { d.OwnerID = v }, f.owners()))
		} else {
			out = append(out, design.ChoiceInput(m, ownerField, func(d draft) string { return d.OwnerID }, func(d *draft, v string) { d.OwnerID = v }, f.owners()))
		}
	}
	out = append(out, f.debtFields(ctx, m)...)
	out = append(out, design.Fold(kit.Msg("web.accounts.form.more"), f.rare(ctx, m)...)...)
	return out
}

func (f accountForm) banks(context.Context, draft) ([]kit.Option, error) {
	out := make([]kit.Option, len(f.Institutions))
	for i, bank := range f.Institutions {
		out[i] = kit.Option{Value: bank.ID, Label: kit.Lit(bank.Name)}
	}
	return out, nil
}

func (f accountForm) owners() []kit.Option {
	out := make([]kit.Option, len(f.Owners))
	for i, owner := range f.Owners {
		out[i] = kit.Option{Value: owner.ID, Label: kit.Lit(owner.Name)}
		if owner.Name == "" {
			out[i].Label = kit.Msg("web.accounts.form.everyone")
		}
	}
	return out
}
