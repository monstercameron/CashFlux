// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type billDraft struct {
	Label      string
	Amount     *money.Money
	Cadence    accounts.BillCadence
	NextDue    time.Time
	PaidFromID string
	CategoryID string
	Provider   string
}

func newBillDraft(form accounts.BillMoveForm) billDraft {
	out := billDraft{
		Label:      form.Draft.Label,
		Cadence:    form.Draft.Cadence,
		NextDue:    form.Draft.NextDue,
		PaidFromID: form.Draft.PaidFromID,
		CategoryID: form.Draft.CategoryID,
		Provider:   form.Draft.Provider,
	}
	if out.Cadence == "" {
		out.Cadence = accounts.BillCadences()[0]
	}
	if abs, err := form.Draft.Amount.AbsChecked(); err == nil && abs.IsPositive() {
		out.Amount = &abs
	}
	return out
}

func billIntro(ctx context.Context, form accounts.BillMoveForm) []design.Sentence {
	account := design.Word("account", accountName(ctx, form.AccountName))
	if form.HistoryCount > 0 {
		return []design.Sentence{design.SayCount("web.accounts.moveBill.intro.history", form.HistoryCount, account,
			design.Word("count", design.CountText(form.HistoryCount)))}
	}
	return []design.Sentence{design.Say("web.accounts.moveBill.intro.none", account)}
}

func (p *page) movingBill(ctx context.Context, form accounts.BillMoveForm) h.Node {
	recurringID := kernel.NewID()
	done := rx.NewEqual(kit.Msg("web.accounts.moveBill.done", design.Named("name", form.AccountName)), nil)
	return design.Editor(ctx, design.EditorOpts[billDraft]{
		Answer:    rx.Const(billIntro(ctx, form)),
		Initial:   newBillDraft(form),
		Fields:    billFields(form),
		SaveLabel: kit.Msg("web.accounts.act.moveBill"),
		Saved:     kit.Fn(func(t *rx.Track) string { return done.Get(t).Getter(ctx)(t) }),
		Save: func(ctx context.Context, d billDraft) (kernel.Receipt, error) {
			name := strings.TrimSpace(d.Label)
			if name == "" {
				name = form.AccountName
			}
			moved, err := p.area.MoveToBills(ctx, billMove(form, recurringID, d))
			if err == nil {
				done.Set(kit.Msg("web.accounts.moveBill.done", design.Named("name", name)))
			}
			return moved.Receipt, err
		},
		Close:  p.close,
		GiveUp: p.close,
	})
}

func billMove(form accounts.BillMoveForm, recurringID string, d billDraft) accounts.BillMove {
	amount := money.Zero(form.Currency)
	if d.Amount != nil {
		amount = *d.Amount
	}
	dueDay := 0
	if !d.NextDue.IsZero() && d.NextDue.Equal(form.Draft.NextDue) {
		dueDay = form.Draft.DueDay
	}
	return accounts.BillMove{
		AccountID:   form.Draft.AccountID,
		RecurringID: recurringID,
		Stamp:       form.Draft.Stamp,
		Label:       d.Label,
		Provider:    d.Provider,
		Amount:      amount,
		Cadence:     d.Cadence,
		NextDue:     d.NextDue,
		DueDay:      dueDay,
		PaidFromID:  d.PaidFromID,
		CategoryID:  d.CategoryID,
	}
}

func billSelect(m *validate.TypedForm[billDraft], field widgets.Field, get func(billDraft) string, set func(*billDraft, string), opts []kit.Option) widgets.FormField[billDraft] {
	field.Kind, field.Options = widgets.FieldSelect, opts
	return design.TextInput(m, field, get, set)
}

func billFields(form accounts.BillMoveForm) func(*validate.TypedForm[billDraft]) []widgets.FormField[billDraft] {
	return func(m *validate.TypedForm[billDraft]) []widgets.FormField[billDraft] {
		cadences := accounts.BillCadences()
		if now := m.Peek().Cadence; now != "" && !slices.Contains(cadences, now) {
			cadences = append(slices.Clone(cadences), now)
		}
		return []widgets.FormField[billDraft]{
			design.TextInput(m, widgets.Field{Name: "label", Label: kit.Msg("web.accounts.moveBill.label"), Required: true},
				func(d billDraft) string { return d.Label }, func(d *billDraft, v string) { d.Label = v }),
			design.AmountInput(m, widgets.Field{Name: "amount", Label: kit.Msg("web.accounts.moveBill.amount"), Required: true},
				func(d billDraft) *money.Money { return d.Amount }, func(d *billDraft, v *money.Money) { d.Amount = v },
				func(billDraft) string { return form.Currency }),
			billSelect(m, widgets.Field{Name: "cadence", Label: kit.Msg("web.accounts.moveBill.cadence")},
				func(d billDraft) string { return string(d.Cadence) }, func(d *billDraft, v string) { setText(&d.Cadence, v) },
				design.WordOptions("web.accounts.moveBill.every.", cadences...)),
			design.DayInput(m, widgets.Field{Name: "nextDue", Label: kit.Msg("web.accounts.moveBill.nextDue"), Required: true},
				func(d billDraft) time.Time { return d.NextDue }, func(d *billDraft, v time.Time) { d.NextDue = v }),
			billSelect(m, widgets.Field{Name: "paidFromId", Label: kit.Msg("web.accounts.moveBill.paidFrom")},
				func(d billDraft) string { return d.PaidFromID }, func(d *billDraft, v string) { d.PaidFromID = v },
				billAccountOptions(form)),
			billSelect(m, widgets.Field{Name: "categoryId", Label: kit.Msg("web.accounts.moveBill.category")},
				func(d billDraft) string { return d.CategoryID }, func(d *billDraft, v string) { d.CategoryID = v },
				billCategoryOptions(form)),
			design.TextInput(m, widgets.Field{Name: "provider", Label: kit.Msg("web.accounts.moveBill.provider")},
				func(d billDraft) string { return d.Provider }, func(d *billDraft, v string) { d.Provider = v }),
		}
	}
}

func billAccountOptions(form accounts.BillMoveForm) []kit.Option {
	out := make([]kit.Option, 0, len(form.Accounts)+1)
	out = append(out, kit.Option{Value: "", Label: kit.Msg("web.accounts.moveBill.chooseLater")})
	for _, a := range form.Accounts {
		out = append(out, kit.Option{Value: a.ID, Label: kit.Lit(a.Name)})
	}
	return out
}

func billCategoryOptions(form accounts.BillMoveForm) []kit.Option {
	out := make([]kit.Option, 0, len(form.Categories)+1)
	out = append(out, kit.Option{Value: "", Label: kit.Msg("web.accounts.moveBill.noCategory")})
	for _, c := range form.Categories {
		out = append(out, kit.Option{Value: c.ID, Label: kit.Lit(c.Name)})
	}
	return out
}
