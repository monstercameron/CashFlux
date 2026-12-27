// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// afterTyping is how long the page waits for the next digit before working out the extra payment.
const afterTyping = 300 * time.Millisecond

// road is the way out of debt: what is left of each debt over the years, one band above the other.
// The kernel has worked out every place of the slider, so the bands follow the thumb at once.
func (p *plan) road(ctx context.Context, page rx.Getter[debt.Page]) h.Node {
	now := func(t *rx.Track) debt.Plan {
		if plan := page(t).Plan; plan != nil {
			return *plan
		}
		return debt.Plan{}
	}
	place := rx.New(0.0)
	rx.WatchSync(ctx, func(t *rx.Track) { place.Set(float64(now(t).At)) })
	shown := func(t *rx.Track) debt.Stop { return stopAt(now(t), int(place.Get(t))) }
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:      "road",
		Title:   kit.Fn(func(t *rx.Track) string { return firstGone(ctx, shown(t)) }),
		Longest: func(t *rx.Track) string { return longestTitle(ctx, now(t)) },
		Control: func(ctx context.Context) h.Node { return p.trying(ctx, page, now, place, shown) },
		Picture: p.bands(ctx, now, shown),
		Note: func(t *rx.Track) []design.Sentence {
			plan := now(t)
			if !plan.Interest.IsPositive() {
				return nil
			}
			return []design.Sentence{design.Say("web.debt.interest", design.Word("interest", design.Whole(plan.Interest)), design.Word("monthly", design.Whole(plan.Monthly)))}
		},
	})
}

// stopAt is the stop under the thumb. A typed amount lies between two stops: the slider then rests
// on the one below it, and the typed one is what counts.
func stopAt(plan debt.Plan, place int) debt.Stop {
	if place == plan.At || place < 0 || place >= len(plan.Stops) {
		return plan.Chosen
	}
	return plan.Stops[place]
}

// firstGone is the message of the picture.
func firstGone(ctx context.Context, stop debt.Stop) string {
	if stop.Effect == debt.Still || len(stop.Road.Debts) == 0 {
		return i18n.T(ctx, "web.debt.road.never")
	}
	first, month := stop.Road.Debts[0], design.Month(stop.Road.Debts[0].Done)
	together := 0
	for _, d := range stop.Road.Debts {
		if !d.Done.IsZero() && design.Month(d.Done) == month {
			together++
		}
	}
	args := []i18n.Arg{i18n.Str("debt", first.Name), i18n.Str("month", month), i18n.Int("count", together)}
	switch {
	case len(stop.Road.Debts) == 1:
		return i18n.T(ctx, "web.debt.road.one", args...)
	case together == 2 && len(stop.Road.Debts) == 2:
		return i18n.T(ctx, "web.debt.road.two", append(args, i18n.Str("other", stop.Road.Debts[1].Name))...)
	case together == len(stop.Road.Debts):
		return i18n.Plural(ctx, "web.debt.road.all.once", float64(together), args...)
	case together == 2:
		return i18n.T(ctx, "web.debt.road.both", append(args, i18n.Str("other", stop.Road.Debts[1].Name))...)
	case together > 2:
		return i18n.Plural(ctx, "web.debt.road.many", float64(together), args...)
	}
	return i18n.T(ctx, "web.debt.road.first", args...)
}

// longestTitle is the longest message that the slider can lead to. The title keeps the room for it, so
// that the slider stays where it is under the finger.
func longestTitle(ctx context.Context, plan debt.Plan) string {
	longest := firstGone(ctx, plan.Chosen)
	for _, stop := range plan.Stops {
		if text := firstGone(ctx, stop); utf8.RuneCountInString(text) > utf8.RuneCountInString(longest) {
			longest = text
		}
	}
	return longest
}

// stopsKey identifies the slider stop currency and stop amounts so WhatIf refreshes when stops
// change without remounting the range input on every arrow press or typed amount.
func stopsKey(plan debt.Plan) string {
	var b strings.Builder
	b.WriteString(plan.Minimums.Currency)
	for _, s := range plan.Stops {
		b.WriteByte(',')
		b.WriteString(decimal(s.Extra))
	}
	return b.String()
}

// trying is the slider with what it does, a field for any other amount, and what to do with the
// plan that is tried.
func (p *plan) trying(ctx context.Context, page rx.Getter[debt.Page], now rx.Getter[debt.Plan], place *rx.Signal[float64], shown rx.Getter[debt.Stop]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Tries(ctx, func(context.Context) h.Node { return p.other(now) }, func(ctx context.Context) h.Node {
				return h.Key(func(t *rx.Track) string { return stopsKey(now(t)) }, func(ctx context.Context, _ string) h.Node {
					return design.WhatIf(ctx, design.WhatIfOpts{
						ID: "extra", Value: place, Stops: len(now(rx.Untracked()).Stops),
						Label: kit.Fn(func(t *rx.Track) string {
							return i18n.T(ctx, "web.debt.more.slider", i18n.Str("minimums", design.AmountText(now(t).Minimums)))
						}),
						Format: func(at int) string { return design.FullAmount(stopAt(now(rx.Untracked()), at).Extra) },
						Says: func(t *rx.Track) []design.Sentence {
							if p.invalid.Get(t) {
								return nil
							}
							return []design.Sentence{outcome(ctx, shown(t))}
						},
						Settled: func(at int) {
							if offered := now(rx.Untracked()).Stops; at >= 0 && at < len(offered) {
								p.invalid.Set(false)
								p.clearExtra(0)
								p.try(extraKey, decimal(offered[at].Extra))
							}
						},
					})
				})
			})
		},
		func(context.Context) h.Node { return p.keep(page) },
	}})
}

// other takes any amount, and is empty while there is nothing extra. One below zero is put back to the
// amount before it.
func (p *plan) other(now rx.Getter[debt.Plan]) h.Node {
	return h.Key(func(t *rx.Track) string { return now(t).Minimums.Currency }, func(ctx context.Context, code string) h.Node {
		// asked is the amount the field asked for last. When that comes back, the field stays as it is,
		// because somebody may be typing on.
		minor, draft := rx.New(int64(0)), rx.New("")
		var askedMu sync.Mutex
		asked := money.Zero(code)
		getAsked := func() money.Money {
			askedMu.Lock()
			defer askedMu.Unlock()
			return asked
		}
		setAsked := func(extra money.Money) {
			askedMu.Lock()
			asked = extra
			askedMu.Unlock()
		}
		show := func(extra money.Money) {
			p.invalid.Set(false)
			minor.Set(extra.Amount)
			setAsked(extra)
			if extra.IsZero() {
				draft.Set("")
			} else {
				draft.Set(decimal(extra))
			}
		}
		schedule := rx.Debounce(ctx, afterTyping, func() {
			if p.do.IsBusy(rx.Untracked()) {
				return
			}
			extra, seq, ok := p.peekExtra()
			if !ok || !p.markExtraSent(extra, seq) {
				return
			}
			setAsked(extra)
			p.try(extraKey, decimal(extra))
		})
		ask := func(extra money.Money) {
			p.queueExtra(extra)
			schedule()
		}
		rx.WatchSync(ctx, func(t *rx.Track) {
			extra := now(t).Chosen.Extra
			if pending, seq, ok := p.peekExtra(); ok {
				if extra == pending {
					p.clearExtra(seq)
					setAsked(extra)
				}
				return
			}
			if extra != getAsked() {
				show(extra)
			}
		})
		decimals := currency.Decimals(code)
		return p.otherField(ctx, now, code, decimals, minor, draft, show, ask)
	})
}

func (p *plan) otherField(ctx context.Context, now rx.Getter[debt.Plan], code string, decimals int, minor *rx.Signal[int64], draft *rx.Signal[string], show, ask func(money.Money)) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
				Common: kit.Common{ID: "amount", Attrs: []h.Item{kit.Msg("web.debt.more.such").Attr(ctx, "placeholder")}},
				Label:  kit.Msg("web.debt.more.other", i18n.Str("currency", currency.Symbol(code))), Value: minor, Draft: draft, Currency: code, Scale: uint8(min(max(decimals, 0), 255)),
				Invalid: p.invalid.Get, Error: kit.Msg("web.debt.more.wrong"),
				OnInput: func(text string) {
					trimmed := strings.TrimSpace(text)
					if trimmed == "" {
						p.invalid.Set(false)
						ask(money.Zero(code))
						return
					}
					if parsed, ok := parseTypedExtra(trimmed, decimals); ok {
						p.invalid.Set(false)
						ask(money.New(parsed, code))
						return
					}
					p.invalid.Set(true)
					p.clearExtra(0)
				},
				OnChange: func(typed int64) {
					if typed < 0 {
						p.invalid.Set(true)
						p.clearExtra(0)
						return
					}
					if p.invalid.Peek() {
						return
					}
					ask(money.New(typed, code))
				},
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common:  kit.Common{ID: "once"},
				Label:   kit.Msg("web.debt.more.once"),
				Variant: kit.Ghost,
				Href:    "/allocate",
			})
		},
	}})
}

// outcome says what the extra itself changes, compared with the same plan without it.
func outcome(ctx context.Context, stop debt.Stop) design.Sentence {
	extra, gone := design.Word("extra", design.AmountText(stop.Extra)), month(stop.Done)
	saved := design.Figure("saved", design.Whole(stop.Less), design.Good)
	sooner := design.Figure("span", span(ctx, stop.Sooner), design.Good)
	switch {
	case stop.Extra.IsZero() && stop.Effect == debt.Still:
		return design.Say("web.debt.more.never")
	case stop.Extra.IsZero():
		return design.Say("web.debt.more.start", gone)
	case stop.Effect == debt.Still:
		return design.Say("web.debt.more.still", extra)
	case stop.Rescues:
		return design.Say("web.debt.more.rescues", extra, gone)
	case stop.Sooner == debt.Span{} && stop.Less.IsZero():
		return design.Say("web.debt.more.same", extra)
	case stop.Sooner == debt.Span{}:
		return design.Say("web.debt.more.cheaper", extra, saved)
	case stop.Less.IsZero():
		return design.Say("web.debt.more.free", extra, gone, sooner)
	}
	return design.Say("web.debt.more.sooner", extra, gone, sooner, saved)
}

// keep offers to save what is tried, or to leave it.
func (p *plan) keep(page rx.Getter[debt.Page]) h.Node {
	return h.If(func(t *rx.Track) bool { return page(t).Trying }, func(ctx context.Context) h.Node {
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "back"}, Label: kit.Msg("web.debt.back"), Variant: kit.Ghost, OnClick: p.goBack})
		}}
		if page(rx.Untracked()).CanEdit {
			items = append([]func(context.Context) h.Node{func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "keep", Disabled: p.invalid.Get}, Label: kit.Msg("web.debt.keep"), Busy: p.do.IsBusy, OnClick: p.save})
			}}, items...)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: items})
	})
}

func (p *plan) save() {
	if p.invalid.Peek() {
		return
	}
	plan := p.data.Peek().Plan
	if plan == nil {
		return
	}
	edit := plan.Edit
	if extra, _, ok := p.peekExtra(); ok {
		edit.Extra = extra
	}
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetPlan(ctx, edit) },
		Done: kit.Msg("web.debt.kept"),
		Then: func(kernel.Receipt) { p.goBack() },
	})
}

// parseTypedExtra parses a non-negative amount with a point decimal separator and valid thousands
// commas (e.g. "1,234.50", "51.67", "75"). Decimal-comma strings like "51,67" are rejected instead
// of stripping commas into 5167.
func parseTypedExtra(text string, decimals int) (int64, bool) {
	whole, fraction, _ := strings.Cut(text, ".")
	if strings.Contains(fraction, ",") {
		return 0, false
	}
	groups := strings.Split(whole, ",")
	if len(groups) > 1 {
		first := strings.TrimLeft(groups[0], "+-")
		if first == "" || len(first) > 3 {
			return 0, false
		}
		for _, group := range groups[1:] {
			if len(group) != 3 {
				return 0, false
			}
		}
	}
	plain := strings.Join(groups, "")
	if fraction != "" {
		plain += "." + fraction
	}
	parsed, err := money.ParseMinor(plain, decimals)
	return parsed, err == nil && parsed >= 0
}
