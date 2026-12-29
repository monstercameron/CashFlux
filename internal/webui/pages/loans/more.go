// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// more is the extra amount to try. The kernel has worked out every stop of the slider already, so the
// sentences follow the thumb without asking anything.
func (v *view) more(ctx context.Context, page rx.Getter[loans.Page], loan rx.Getter[loans.Loan], place *rx.Signal[float64], shown rx.Getter[loans.Stop]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Tries(ctx, func(ctx context.Context) h.Node { return h.Div(h.Data("screen", ""), v.amount(ctx, loan)) }, func(ctx context.Context) h.Node { return v.slider(ctx, loan, place, shown) })
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return page(t).CanPay && loan(t).Chosen != nil }, func(ctx context.Context) h.Node {
				return payExtra(ctx, loan)
			})
		},
	}})
}

// stopAt is what the thumb stands on. An amount that was typed lies between two stops: it counts
// while the thumb rests on the one below it.
func stopAt(l loans.Loan, place int) loans.Stop {
	if l.Chosen != nil && place == l.Place {
		return *l.Chosen
	}
	if place < len(l.Stops) {
		return l.Stops[place]
	}
	return loans.Stop{}
}

// says is what one extra amount does, and what it takes each month.
func says(ctx context.Context, l loans.Loan, stop loans.Stop) []design.Sentence {
	if stop.Extra.IsZero() {
		return say("web.loans.more.start")
	}
	extra := design.Word("extra", design.AmountText(stop.Extra))
	month := design.Figure("month", design.Month(stop.Ends), design.Plain)
	sooner := design.Word("span", span(ctx, stop.Sooner))
	saved := design.Figure("saved", design.Whole(stop.Saves), design.Good)
	pay := design.Say("web.loans.more.pay", design.Word("new", design.AmountText(stop.Pays)), design.Word("old", design.AmountText(l.Payment)))
	var does design.Sentence
	switch free := stop.Saves.IsZero(); stop.Effect {
	case loans.Sooner:
		does = design.Say("web.loans.more.sooner", extra, month, sooner, saved)
		if free {
			does = design.Say("web.loans.more.soonerFree", extra, month, sooner)
		}
	case loans.Cheaper:
		does = design.Say("web.loans.more.cheaper", extra, saved)
		if free {
			does = design.Say("web.loans.more.same", extra)
		}
	case loans.EndsNow:
		does = design.Say("web.loans.more.ends", extra, month)
	case loans.Still:
		does = design.Say("web.loans.more.still", extra)
	}
	return []design.Sentence{does, pay}
}

// slider goes over the places of the stops, so that no amount is ever a float. It is drawn anew for a
// typed amount, because what it says beside the thumb would stay the one of the stop.
func (v *view) slider(ctx context.Context, loan rx.Getter[loans.Loan], place *rx.Signal[float64], shown rx.Getter[loans.Stop]) h.Node {
	type look struct {
		account, payment, typed string
		stops                   int
	}
	return h.Key(func(t *rx.Track) look {
		l := loan(t)
		out := look{account: l.AccountID, payment: design.AmountText(l.Payment), stops: len(l.Stops)}
		if l.Chosen != nil && l.Chosen.Extra != l.Stops[l.Place].Extra {
			out.typed = design.AmountText(l.Chosen.Extra)
		}
		return out
	}, func(ctx context.Context, now look) h.Node {
		return design.WhatIf(ctx, design.WhatIfOpts{
			ID: "extra", Label: kit.Msg("web.loans.more.slider", i18n.Str("payment", now.payment)),
			Value: place, Stops: now.stops,
			Format: func(t *rx.Track, at int) string {
				extra := stopAt(loan(t), at).Extra
				return i18n.T(ctx, "web.loans.more.extra", i18n.Str("extra", design.FullAmount(extra)))
			},
			Says: func(t *rx.Track) []design.Sentence { return says(ctx, loan(t), shown(t)) },
			Settled: func(at int) {
				if stops := loan(rx.Untracked()).Stops; at >= 0 && at < len(stops) {
					v.try(addressAmount(stops[at].Extra))
				}
			},
		})
	})
}

// amount is a field for any other amount, empty while there is nothing extra. It and the slider change the same word of the address.
func (v *view) amount(ctx context.Context, loan rx.Getter[loans.Loan]) h.Node {
	code := func(t *rx.Track) string { return stopAt(loan(t), 0).Extra.Currency }
	return h.Key(code, func(ctx context.Context, code string) h.Node {
		// asked is the amount the field asked for last. When that comes back, the field stays as it is,
		// because somebody may be typing on.
		minor, draft, asked := rx.New(int64(0)), rx.New(""), money.Zero(code)
		wrong, eval := rx.New(false), design.EvaluateAmount(code) // the field alone would take "0,125" for 125
		read := func(text string) (int64, bool) {
			typed, ok := eval(text)
			return typed, ok && typed >= 0 && !money.New(typed, code).ExceedsMax()
		}
		ask := func(extra money.Money) {
			asked = extra
			v.try(addressAmount(extra))
		}
		rx.WatchSync(ctx, func(t *rx.Track) {
			extra := money.Zero(code)
			if chosen := loan(t).Chosen; chosen != nil {
				extra = chosen.Extra
			}
			if extra != asked {
				asked = extra
				wrong.Set(false)
				minor.Set(extra.Amount)
				draft.Set(addressAmount(extra))
			}
		})
		return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
			Common: kit.Common{ID: "other", Attrs: []h.Item{kit.Msg("web.loans.more.such").Attr(ctx, "placeholder")}},
			Label:  kit.Msg("web.loans.more.other", i18n.Str("currency", currency.Symbol(code))),
			Value:  minor, Draft: draft, Currency: code, Scale: uint8(min(max(currency.Decimals(code), 0), 255)), Evaluate: read,
			Invalid: wrong.Get, Error: kit.Msg("web.loans.more.wrong"),
			OnInput: func(text string) {
				wrong.Set(false)
				if strings.TrimSpace(text) == "" {
					ask(money.Zero(code))
				}
			},
			OnChange: func(int64) {
				typed, ok := read(draft.Peek())
				if wrong.Set(!ok); ok {
					ask(money.New(typed, code))
				}
			},
		})
	})
}

// payExtra leads to the form that books the amount once. The payments of every month are changed at
// the bank.
func payExtra(ctx context.Context, loan rx.Getter[loans.Loan]) h.Node {
	address := func(t *rx.Track) string {
		l := loan(t)
		if l.Chosen == nil {
			return ""
		}
		return design.MoveTo(l.AccountID, l.Chosen.Extra)
	}
	return h.Key(address, func(ctx context.Context, address string) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Items: []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "pay"}, Label: kit.Msg("web.loans.more.do"), Variant: kit.Outline, Href: address})
		}}})
	})
}

func (v *view) twoWeeks(ctx context.Context, loan rx.Getter[loans.Loan]) h.Node {
	now := func(t *rx.Track) loans.TwoWeeks {
		if weeks := loan(t).TwoWeeks; weeks != nil {
			return *weeks
		}
		return loans.TwoWeeks{}
	}
	language := design.Tongue(ctx)
	text := func(t *rx.Track) string {
		_ = language(t)
		weeks := now(t)
		saved := design.Whole(weeks.Saves)
		if weeks.Saves.IsPositive() && saved == design.Whole(money.Zero(weeks.Saves.Currency)) {
			saved = design.AmountText(weeks.Saves)
		}
		parts := []design.Part{
			design.Word("half", design.AmountText(weeks.Half)), design.Word("saved", saved), design.Word("more", design.AmountText(weeks.MoreAYear)),
		}
		if weeks.Sooner == (loans.Span{}) {
			return design.Say("web.loans.more.weeks.cheaper", parts...).String(ctx)
		}
		return design.Say("web.loans.more.weeks", append(parts, design.Word("span", span(ctx, weeks.Sooner)))...).String(ctx)
	}
	return h.Div(
		h.P(ds.Muted, h.Text(text)),
		design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "weeks", Size: kit.SizeSm, Attrs: []h.Item{h.Data("ghost", "")}}, Label: kit.Msg("web.loans.more.try"), Variant: kit.Ghost,
			OnClick: func() { v.try(addressAmount(now(rx.Untracked()).Extra)) },
		}))
}
