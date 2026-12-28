// SPDX-License-Identifier: MIT

package debt

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// combining tries one new loan in place of some debts of the saved plan. Cards are ticked at first:
// they are what people combine.
func (d *debts) combining(ctx context.Context) h.Node {
	return design.Anew(ctx, d.planned, nil, d.combine)
}

// framed is what the forms beside the plan offer.
type framed struct {
	Planned  []debt.Planned
	Currency string
}

func (d *debts) planned(t *rx.Track) framed {
	now, _ := d.frame.Get(t)
	return framed{now.Planned, now.Currency}
}

func (d *debts) combine(ctx context.Context, frame framed) h.Node {
	var start debt.Offer
	options := make([]kit.Option, len(frame.Planned))
	for i, planned := range frame.Planned {
		options[i] = kit.Option{Value: planned.AccountID, Label: kit.Lit(planned.Name)}
		if planned.Card {
			start.AccountIDs = append(start.AccountIDs, planned.AccountID)
		}
	}
	return design.Worksheet(ctx, design.WorksheetOpts[debt.Offer]{
		Start: start,
		Fields: func(m *validate.TypedForm[debt.Offer]) []widgets.FormField[debt.Offer] {
			return []widgets.FormField[debt.Offer]{
				design.ListInput(m, field("new", "which"), func(o debt.Offer) []string { return o.AccountIDs }, func(o *debt.Offer, ids []string) { o.AccountIDs = ids }, options),
				design.RateInput(m, field("new", "rate"), func(o debt.Offer) *money.Rate { return o.Rate }, func(o *debt.Offer, r *money.Rate) { o.Rate = r }),
				design.NumberInput(m, field("new", "count"), func(o debt.Offer) *int { return o.Count }, func(o *debt.Offer, n *int) { o.Count = n }),
				design.AmountInput(m, field("new", "fee"), func(o debt.Offer) *money.Money { return o.Fee }, func(o *debt.Offer, a *money.Money) { o.Fee = a }, func(debt.Offer) string { return frame.Currency }),
			}
		},
		Result: func(ctx context.Context, offer debt.Offer) ([]design.Sentence, error) {
			found, err := d.area.Combine(ctx, offer)
			return combined(ctx, offer, found), err
		},
		Notes: func(ctx context.Context, _ debt.Offer) []string { return []string{i18n.T(ctx, "web.debt.new.check")} },
	})
}

// combined says what the new loan costs against the saved plan, when it ends, and what it is.
func combined(ctx context.Context, offer debt.Offer, c debt.Combined) []design.Sentence {
	if !c.Ready {
		return []design.Sentence{design.Say("web.debt.new.start")}
	}
	var out []design.Sentence
	switch amount := design.AmountText(c.Difference); {
	case !c.Ends:
		out = append(out, design.Say("web.debt.new.never", design.Figure("never", i18n.T(ctx, "web.debt.answer.never.word"), design.Bad)))
	case !c.SavedEnds:
		out = append(out, design.Say("web.debt.new.rescues", month(c.Done)))
	case c.Cost == debt.Less:
		out = append(out, design.SayCount("web.debt.new.cost", len(c.Names), design.Figure("amount", i18n.T(ctx, "web.debt.new.less", i18n.Str("amount", amount)), design.Good)))
	case c.Cost == debt.More:
		out = append(out, design.SayCount("web.debt.new.cost", len(c.Names), design.Figure("amount", i18n.T(ctx, "web.debt.new.more", i18n.Str("amount", amount)), design.Bad)))
	default:
		out = append(out, design.SayCount("web.debt.new.equal", len(c.Names)))
	}
	if c.Ends && c.SavedEnds {
		when := map[debt.Way]string{debt.Less: "web.debt.new.sooner", debt.Equal: "web.debt.new.when", debt.More: "web.debt.new.later"}
		out = append(out, design.Say(when[c.Time], design.Word("month", design.Month(c.Done)), design.Word("span", span(ctx, c.By))))
	}
	out = append(out,
		design.SayCount("web.debt.new.loan", *offer.Count, design.Word("amount", design.AmountText(c.Borrowed)), design.Word("payment", design.AmountText(c.Payment))),
		design.Say("web.debt.new.now", design.Word("amount", design.AmountText(c.Now))))
	if c.Above.IsPositive() {
		out = append(out, design.Say("web.debt.new.above", design.Word("amount", design.AmountText(c.Above))))
	}
	return out
}

// estimating works out a debt that is not in the app.
func (d *debts) estimating(ctx context.Context) h.Node {
	return h.Key(func(t *rx.Track) string { return d.planned(t).Currency }, d.estimate)
}

func (d *debts) estimate(ctx context.Context, code string) h.Node {
	currency := func(debt.Single) string { return code }
	return design.Worksheet(ctx, design.WorksheetOpts[debt.Single]{
		Fields: func(m *validate.TypedForm[debt.Single]) []widgets.FormField[debt.Single] {
			return []widgets.FormField[debt.Single]{
				design.AmountInput(m, field("other", "owed"), func(s debt.Single) *money.Money { return s.Owed }, func(s *debt.Single, a *money.Money) { s.Owed = a }, currency),
				design.RateInput(m, field("other", "rate"), func(s debt.Single) *money.Rate { return s.Rate }, func(s *debt.Single, r *money.Rate) { s.Rate = r }),
				design.AmountInput(m, field("other", "payment"), func(s debt.Single) *money.Money { return s.Payment }, func(s *debt.Single, a *money.Money) { s.Payment = a }, currency),
			}
		},
		Result: func(ctx context.Context, single debt.Single) ([]design.Sentence, error) {
			found, err := d.area.Estimate(ctx, single)
			return estimated(ctx, single, found), err
		},
	})
}

func estimated(ctx context.Context, single debt.Single, e debt.Estimate) []design.Sentence {
	if !e.Ready {
		return []design.Sentence{design.Say("web.debt.other.start")}
	}
	payment := design.Word("payment", design.AmountText(*single.Payment))
	if !e.Ends {
		return []design.Sentence{
			design.Say("web.debt.other.never", payment, design.Figure("never", i18n.T(ctx, "web.debt.answer.never.word"), design.Bad)),
			design.Say("web.debt.answer.needed", design.Word("needed", design.AmountText(e.Needed))),
		}
	}
	return []design.Sentence{
		design.Say("web.debt.other.ends", payment, month(e.Done)),
		design.SayCount("web.debt.other.costs", e.Count, design.Word("interest", design.AmountText(e.Interest))),
	}
}

func field(sheet, name string) widgets.Field {
	return widgets.Field{Name: name, Label: kit.Msg("web.debt." + sheet + "." + name)}
}
