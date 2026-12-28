// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"errors"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opened is the form the address names, or why there is none.
type opened struct {
	id   string
	form loans.Form
	err  error
}

// editor is the drawer for the details of a loan. The Debt page has a drawer of its own, and only one
// can be open.
func (v *view) editor(ctx context.Context) h.Node {
	asked := func(t *rx.Track) string {
		if v.rc.Query(t, design.OpenKey) != "" {
			return ""
		}
		return v.rc.Query(t, editKey)
	}
	loaded := design.ReadBy(ctx, asked, func(ctx context.Context, id string) (opened, error) {
		if id == "" {
			return opened{}, nil
		}
		form, err := v.area.Form(ctx, id)
		return opened{id: id, form: form, err: err}, nil
	})
	return design.Drawer(ctx, design.DrawerOpts{
		// The drawer waits for its form, so that the caret can start in the first field.
		Key: func(t *rx.Track) string {
			if id := asked(t); id != "" {
				if now, _ := loaded.Get(t); now.id == id {
					return editKey + " " + id
				}
			}
			return ""
		},
		Close: func() { design.CloseDrawer(v.rc, editKey) },
		Title: func(string) kit.Text { return kit.Msg("web.loans.form") },
		Body: func(ctx context.Context, key string, close func()) h.Node {
			now := loaded.Follow(ctx, func(o opened) bool { return editKey+" "+o.id == key })
			return design.Anew(ctx, now, nil, func(ctx context.Context, now opened) h.Node { return v.shown(ctx, now, close) })
		},
	})
}

func (v *view) shown(ctx context.Context, now opened, close func()) h.Node {
	if now.err == nil && !now.form.CanEdit {
		now.err = design.Use(ctx).Kernel.Actor().Refusal()
	}
	switch {
	case errors.Is(now.err, kernel.ErrNotFound):
		return design.Gone(ctx, close)
	case now.err != nil:
		return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneDanger, Text: kit.Lit(design.Use(ctx).Problem(now.err))})
	}
	return v.form(ctx, now.form, close)
}

func (v *view) form(ctx context.Context, form loans.Form, close func()) h.Node {
	saveOn := func(stamp kernel.Stamp) func(context.Context, loans.Terms) (kernel.Receipt, error) {
		return func(ctx context.Context, terms loans.Terms) (kernel.Receipt, error) {
			receipt, err := v.area.SetTerms(ctx, loans.Edit{Terms: terms, Stamp: stamp})
			if err == nil && !receipt.Changed() {
				v.data.Reload() // the examples commit nothing that would make the view read again
			}
			return receipt, err
		}
	}
	return design.Editor(ctx, design.EditorOpts[loans.Terms]{
		Initial: form.Terms, Close: close, Save: saveOn(form.Stamp),
		Fields: func(model *validate.TypedForm[loans.Terms]) []widgets.FormField[loans.Terms] {
			return fields(ctx, model, form)
		},
		Says:      v.preview(form),
		SaveLabel: kit.Msg("web.loans.form.save"), Saved: kit.Msg("web.loans.saved"),
		Reload: func(ctx context.Context) (loans.Terms, func(context.Context, loans.Terms) (kernel.Receipt, error), error) {
			newest, err := v.area.Form(ctx, form.AccountID)
			return newest.Terms, saveOn(newest.Stamp), err
		},
	})
}

func (v *view) preview(form loans.Form) func(context.Context, loans.Terms) ([]design.Sentence, error) {
	if !form.HasBookedInterest && !form.PaidAtZero {
		return nil
	}
	return func(ctx context.Context, terms loans.Terms) ([]design.Sentence, error) {
		prev, err := v.area.PreviewTerms(ctx, terms)
		if err != nil || prev.NeedsRateChoice {
			return nil, err
		}
		if prev.Months == 0 && !rateDiffers(terms.Rate, form.Rate) {
			return nil, nil
		}
		return previewSentences(prev), nil
	}
}

func previewSentences(prev loans.TermsPreview) []design.Sentence {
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

func rateDiffers(a, b *money.Rate) bool {
	if a == nil || b == nil {
		return a != b
	}
	return a.Cmp(*b) != 0
}

// fields are in the order of a letter from the lender. Nothing has to be filled in: the view says
// what is missing for a date.
func fields(ctx context.Context, model *validate.TypedForm[loans.Terms], form loans.Form) []widgets.FormField[loans.Terms] {
	inCurrency := func(loans.Terms) string { return form.Currency }
	label := func(name string) kit.Text { return kit.Msg("web.loans.form." + name) }
	help := label("rate.help")
	if next := form.Next; next != nil {
		help = kit.Msg("web.loans.form.rateNext", i18n.Str("day", design.Day(ctx, next.From, form.Today)), i18n.Str("rate", design.RateText(next.Rate)))
	}
	out := []widgets.FormField[loans.Terms]{
		design.RateInput(model, widgets.Field{Name: "rate", Label: label("rate"), Help: help},
			func(d loans.Terms) *money.Rate { return d.Rate }, func(d *loans.Terms, v *money.Rate) { d.Rate = v }),
	}
	if form.HasBookedInterest || form.PaidAtZero {
		changedRate := func(t *rx.Track, _ func(string) string) bool {
			return !rateDiffers(model.Value(t).Rate, form.Rate)
		}
		needsDay := func(t *rx.Track, _ func(string) string) bool {
			d := model.Value(t)
			return !rateDiffers(d.Rate, form.Rate) || d.RateKind != loans.RateChanged
		}
		out = append(out,
			design.ChoiceInput(model, widgets.Field{Name: "rateKind", Label: label("rateKind"), Hidden: changedRate},
				func(d loans.Terms) string { return string(d.RateKind) },
				func(d *loans.Terms, v string) {
					d.RateKind = loans.RateKind(v)
					if d.RateKind == loans.RateChanged && d.RateFrom.IsZero() {
						d.RateFrom = form.Today
					}
				},
				[]kit.Option{
					{Value: string(loans.RateWasWrong), Label: label("rateKind.wrong")},
					{Value: string(loans.RateChanged), Label: label("rateKind.changed")},
				}),
			design.DayInput(model, widgets.Field{Name: "rateFrom", Label: label("rateFrom"), Help: label("rateFrom.help"), Hidden: needsDay},
				func(d loans.Terms) time.Time { return d.RateFrom },
				func(d *loans.Terms, v time.Time) { d.RateFrom = v }),
		)
	}
	out = append(out,
		design.AmountInput(model, widgets.Field{Name: "payment", Label: label("payment"), Help: label("payment.help")},
			func(d loans.Terms) *money.Money { return d.Payment }, func(d *loans.Terms, v *money.Money) { d.Payment = v }, inCurrency),
	)
	if form.Mortgage || form.Includes != nil {
		out = append(out, design.AmountInput(model, widgets.Field{Name: "includes", Label: label("includes"), Help: label("includes.help")},
			func(d loans.Terms) *money.Money { return d.Includes }, func(d *loans.Terms, v *money.Money) { d.Includes = v }, inCurrency))
	}
	return append(out,
		design.NumberInput(model, widgets.Field{Name: "dueDay", Label: label("day"), Help: label("day.help")},
			func(d loans.Terms) *int { return d.DueDay }, func(d *loans.Terms, v *int) { d.DueDay = v }),
		design.DayInput(model, widgets.Field{Name: "first", Label: label("first")},
			func(d loans.Terms) time.Time { return d.First }, func(d *loans.Terms, v time.Time) { d.First = v }),
		design.NumberInput(model, widgets.Field{Name: "count", Label: label("count"), Help: label("count.help")},
			func(d loans.Terms) *int { return d.Count }, func(d *loans.Terms, v *int) { d.Count = v }),
	)
}
