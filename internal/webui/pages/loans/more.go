// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"net/url"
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
// sentences follow the thumb without asking anything. They stand above the controls, where neither a
// thumb nor a keypad covers them.
func (v *view) more(ctx context.Context, page rx.Getter[loans.Page], loan rx.Getter[loans.Loan]) h.Node {
	place := rx.New(0.0)
	rx.WatchSync(ctx, func(t *rx.Track) { place.Set(float64(loan(t).Place)) })
	shown := func(t *rx.Track) loans.Stop { return stopAt(loan(t), int(place.Get(t))) }
	return widgets.Panel(ctx, widgets.PanelOpts{
		Common: kit.Common{ID: "more"}, Title: kit.Msg("web.loans.more"), HeadingLevel: 2, BodyGap: new(widgets.GapMD),
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				h.P(ds.Prose, h.Aria("live", "polite"), h.Key(func(t *rx.Track) string { return resultText(ctx, loan(t), shown(t)) }, func(ctx context.Context, _ string) h.Node {
					return result(ctx, loan(rx.Untracked()), shown(rx.Untracked()))
				})),
				widgets.Stack(ctx, widgets.StackOpts{
					Grid: true, Responsive: widgets.ResponsiveColumns{Base: 1, MD: 2, LG: 1}, Items: []func(context.Context) h.Node{
						func(ctx context.Context) h.Node { return v.slider(ctx, loan, place) },
						func(ctx context.Context) h.Node { return v.amount(ctx, loan) },
					},
				}),
				h.If(func(t *rx.Track) bool { return page(t).CanPay && loan(t).Chosen != nil }, func(ctx context.Context) h.Node {
					return payExtra(ctx, loan)
				}),
				h.If(func(t *rx.Track) bool { return loan(t).TwoWeeks != nil }, func(ctx context.Context) h.Node {
					return v.twoWeeks(ctx, loan)
				}),
			)
		},
	})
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

func resultText(ctx context.Context, l loans.Loan, stop loans.Stop) string {
	var text strings.Builder
	for _, sentence := range says(ctx, l, stop) {
		text.WriteString(sentence.String(ctx) + " ")
	}
	return text.String()
}

func result(ctx context.Context, l loans.Loan, stop loans.Stop) h.Node {
	var parts []h.Item
	for _, sentence := range says(ctx, l, stop) {
		parts = append(parts, sentence.Nodes(ctx), h.T(" "))
	}
	return h.Fragment(parts...)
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
func (v *view) slider(ctx context.Context, loan rx.Getter[loans.Loan], place *rx.Signal[float64]) h.Node {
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
		return kit.Slider(ctx, kit.SliderOpts{
			Common: kit.Common{ID: "extra"}, Label: kit.Msg("web.loans.more.slider", i18n.Str("payment", now.payment)),
			Value: place, Max: float64(now.stops - 1), Step: 1,
			Format: func(at float64) string {
				extra := stopAt(loan(rx.Untracked()), int(at)).Extra
				return i18n.T(ctx, "web.loans.more.extra", i18n.Str("extra", design.AmountText(extra)))
			},
			OnChange: func(at float64) { v.try(addressAmount(loan(rx.Untracked()).Stops[int(at)].Extra)) },
		})
	})
}

// amount is a field for any other amount. It and the slider change the same word of the address.
func (v *view) amount(ctx context.Context, loan rx.Getter[loans.Loan]) h.Node {
	code := func(t *rx.Track) string { return stopAt(loan(t), 0).Extra.Currency }
	return h.Key(code, func(ctx context.Context, code string) h.Node {
		minor := rx.New(int64(0))
		rx.WatchSync(ctx, func(t *rx.Track) {
			var extra money.Money
			if chosen := loan(t).Chosen; chosen != nil {
				extra = chosen.Extra
			}
			minor.Set(extra.Amount)
		})
		return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
			Common: kit.Common{ID: "other"}, Label: kit.Msg("web.loans.more.other", i18n.Str("currency", currency.Symbol(code))),
			Value: minor, Currency: code, Scale: uint8(currency.Decimals(code)), Evaluate: design.EvaluateAmount(code),
			OnInput: func(text string) {
				if strings.TrimSpace(text) == "" {
					v.try("")
				}
			},
			OnChange: func(minor int64) { v.try(addressAmount(money.New(minor, code))) },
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
		return "/accounts?" + url.Values{design.OpenKey: {"transfer"}, "to": {l.AccountID}, "amount": {addressAmount(l.Chosen.Extra)}}.Encode()
	}
	return h.Key(address, func(ctx context.Context, address string) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Items: []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "pay"}, Label: kit.Msg("web.loans.more.do"), Variant: kit.Outline, Href: address})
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
	text := func(t *rx.Track) string {
		weeks := now(t)
		parts := []design.Part{
			design.Word("half", design.AmountText(weeks.Half)), design.Word("saved", design.Whole(weeks.Saves)), design.Word("more", design.AmountText(weeks.MoreAYear)),
		}
		if weeks.Sooner == (loans.Span{}) {
			return design.Say("web.loans.more.weeks.cheaper", parts...).String(ctx)
		}
		return design.Say("web.loans.more.weeks", append(parts, design.Word("span", span(ctx, weeks.Sooner)))...).String(ctx)
	}
	return h.Div(
		h.P(ds.Muted, h.Text(text)),
		kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "weeks", Size: kit.SizeSm}, Label: kit.Msg("web.loans.more.try"), Variant: kit.Ghost,
			OnClick: func() { v.try(addressAmount(now(rx.Untracked()).Extra)) },
		}))
}
