// SPDX-License-Identifier: MIT

package investments

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pricing is one time of going through the prices, with the broker at hand. A line keeps its place while
// others get saved, so that nothing moves under the thumb.
type pricing struct {
	page *page
	// ctx outlives a drawing, and all are the lines by the id of their security, with what is typed in them.
	ctx context.Context
	all map[string]*priceLine

	day         *rx.Signal[string] // that of all prices typed here
	dayRaw      *rx.Signal[string] // preserves in-progress or out-of-range typed input
	dayErr      *rx.Signal[kit.Text]
	dayRef      h.ElRef
	old, lately []*priceLine
	do          *design.Command
	done        h.ElRef
}

// prices asks for the prices of everything held, or for that of one holding.
func (p *page) prices(ctx context.Context, holdingID string) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) investments.Prices { return *open(t).prices }
	initial := now(rx.Untracked()).Today.Format(time.DateOnly)
	r := &pricing{page: p, ctx: ctx, all: map[string]*priceLine{}, day: rx.New(initial), dayRaw: rx.New(initial), dayErr: rx.NewEqual(kit.Text{}, nil), do: design.NewCommand(ctx)}
	rx.WatchSync(ctx, func(t *rx.Track) {
		raw, today := strings.TrimSpace(r.dayRaw.Get(t)), now(t).Today
		r.day.Get(t)
		if day, err := time.Parse(time.DateOnly, raw); err == nil && !today.IsZero() && day.After(today) {
			r.dayErr.Set(kit.Msg("web.investments.prices.day.future"))
			return
		}
		r.dayErr.Set(kit.Text{})
	})
	return design.Anew(ctx, now, sameQuotes, func(ctx context.Context, all investments.Prices) h.Node {
		r.arrange(all, holdingID)
		return r.draw(ctx, all.Today)
	})
}

// sameQuotes reports that the same securities are held. Everything else on a line keeps up by itself.
func sameQuotes(a, b investments.Prices) bool {
	return a.Today.Equal(b.Today) && slices.EqualFunc(a.Rows, b.Rows, func(a, b investments.Quote) bool {
		return a.SecurityID == b.SecurityID && a.Name == b.Name && a.Ticker == b.Ticker && a.Currency == b.Currency && slices.Equal(a.HoldingIDs, b.HoldingIDs)
	})
}

// arrange puts the lines in their order. One that waited when it was first there stays among the old ones.
func (r *pricing) arrange(all investments.Prices, holdingID string) {
	r.old, r.lately = nil, nil
	for _, quote := range all.Rows {
		if holdingID != "" && !slices.Contains(quote.HoldingIDs, holdingID) {
			continue
		}
		line := r.all[quote.SecurityID]
		if line == nil || line.currency != quote.Currency { // what is typed means nothing in another currency
			line = newPriceLine(r.ctx, r, quote)
			line.old = quote.Old || quote.Price == nil || holdingID != ""
			r.all[line.id] = line
		}
		if line.old {
			r.old = append(r.old, line)
		} else {
			r.lately = append(r.lately, line)
		}
	}
}

func (r *pricing) draw(ctx context.Context, today time.Time) h.Node {
	if len(r.old)+len(r.lately) == 0 {
		return design.Gone(ctx, r.page.close)
	}
	items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		return kit.DateField(ctx, kit.DateFieldOpts{
			Common: kit.Common{ID: "prices-day", Attrs: []h.Item{h.Ref(&r.dayRef)}},
			Label:  kit.Msg("web.investments.prices.day"), Value: r.day, RawValue: r.dayRaw, Max: today.Format(time.DateOnly), Required: true,
			Invalid: func(t *rx.Track) bool { return !r.dayErr.Get(t).Zero() },
			Error:   kit.Fn(func(t *rx.Track) string { return r.dayErr.Get(t).Getter(ctx)(t) }),
		})
	}}
	for _, line := range r.old {
		items = append(items, line.draw)
	}
	if len(r.lately) > 0 {
		items = append(items, r.newer)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: append(items, r.behind, r.ending)})
}

// newer are the prices that need nobody today.
func (r *pricing) newer(ctx context.Context) h.Node {
	return kit.Disclosure(ctx, kit.DisclosureOpts{
		Common: kit.Common{ID: "newer"}, Quiet: true, Open: len(r.old) == 0,
		Summary: kit.Lit(design.Plural(ctx, "web.investments.prices.new", len(r.lately))),
		Body: func(ctx context.Context) h.Node {
			items := make([]func(context.Context) h.Node, len(r.lately))
			for i, line := range r.lately {
				items[i] = line.draw
			}
			return widgets.Stack(ctx, widgets.StackOpts{Items: items})
		},
	})
}

func (r *pricing) current(t *rx.Track) investments.Prices {
	if loaded, _ := r.page.opened.Get(t); loaded.prices != nil {
		return *loaded.prices
	}
	return investments.Prices{}
}

// behind names the accounts that say less than their holdings are worth by now.
func (r *pricing) behind(ctx context.Context) h.Node {
	return h.Key(func(t *rx.Track) string {
		out := ""
		for _, item := range attention(ctx, investments.Page{CanEdit: true, Behind: r.current(t).Behind}) {
			out += item.ID + item.Text.String(ctx)
		}
		return out
	}, func(ctx context.Context, _ string) h.Node {
		var alerts []func(context.Context) h.Node
		for _, item := range attention(ctx, investments.Page{CanEdit: true, Behind: r.current(rx.Untracked()).Behind}) {
			action := item.Action
			action.Variant = kit.Secondary // the page has its main button, and there may be several of these
			alerts = append(alerts, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Lit(item.Text.String(ctx)), Actions: []widgets.Action{action}})
			})
		}
		return widgets.Stack(ctx, widgets.StackOpts{Items: alerts, Gap: widgets.GapSM})
	})
}

// ending confirms what is left in one press, or ends the round.
func (r *pricing) ending(ctx context.Context) h.Node {
	left := func(t *rx.Track) []*priceLine {
		var out []*priceLine
		for _, line := range r.old {
			if !line.saved.Get(t) && line.field.empty(t) && line.quote(t).Price != nil {
				out = append(out, line)
			}
		}
		return out
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, JustifyContent: widgets.JustifyEnd, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(left(t)) > 1 }, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "all-right", Disabled: r.do.IsBusy}, Label: kit.Msg("web.investments.prices.allRight"), Variant: kit.Outline,
					OnClick: func() { r.confirm(ctx, r.do, left(rx.Untracked()), r.done.Focus) },
				})
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "round-done", Attrs: []h.Item{h.Ref(&r.done)}}, Label: kit.Msg("web.investments.prices.done"), Variant: kit.Secondary, OnClick: r.page.close,
			})
		},
	}})
}

// readDay validates and returns the day of the prices, attaching any error to prices-day.
func (r *pricing) readDay() (time.Time, bool) {
	raw := strings.TrimSpace(r.dayRaw.Peek())
	if raw == "" {
		r.dayErr.Set(kit.Msg("web.investments.prices.day.missing"))
		r.dayRef.Focus()
		return time.Time{}, false
	}
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		r.dayErr.Set(kit.Msg("web.investments.prices.day.missing"))
		r.dayRef.Focus()
		return time.Time{}, false
	}
	if today := r.current(rx.Untracked()).Today; !today.IsZero() && day.After(today) {
		r.dayErr.Set(kit.Msg("web.investments.prices.day.future"))
		r.dayRef.Focus()
		return time.Time{}, false
	}
	return day, true
}

// confirm says that prices are right as they are.
func (r *pricing) confirm(ctx context.Context, do *design.Command, lines []*priceLine, then func()) {
	day, ok := r.readDay()
	if !ok {
		return
	}
	ids := make([]string, len(lines))
	for i, line := range lines {
		ids[i] = line.id
	}
	do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return r.page.area.ConfirmPrices(ctx, day, ids...)
		},
		Done: kit.Lit(design.Plural(ctx, "web.investments.prices.confirmed", len(ids))),
		Then: func(kernel.Receipt) {
			for _, line := range lines {
				line.saved.Set(true)
			}
			then()
		},
		Invalid: func(problems []kernel.Problem) {
			if slices.ContainsFunc(problems, func(p kernel.Problem) bool { return p.Field == "day" }) {
				r.dayErr.Set(kit.Lit(design.Use(ctx).Problem(&kernel.InvalidError{Problems: problems})))
				r.dayRef.Focus()
			}
		},
	})
}

// next moves the caret to the next line that waits, or to the end.
func (r *pricing) next(after *priceLine) {
	for _, line := range r.old[slices.Index(r.old, after)+1:] {
		if !line.saved.Peek() {
			line.field.ref.Focus()
			return
		}
	}
	r.done.Focus()
}

// priceLine is the price of one security, for every account that holds it. It saves by itself, so
// that going to the broker and back loses nothing.
type priceLine struct {
	round *pricing
	id    string
	field *priceField
	// old says that the price waited when the line was first there. currency is that of what is typed.
	old      bool
	currency string
	// seen is the price on the screen when the person began to type. The kernel refuses to replace
	// another one.
	seen  *rx.Signal[*investments.Price]
	saved *rx.Signal[bool]
	do    *design.Command
}

func newPriceLine(ctx context.Context, r *pricing, quote investments.Quote) *priceLine {
	return &priceLine{
		round: r, id: quote.SecurityID, currency: quote.Currency, field: newPriceField(ctx), seen: rx.NewEqual(quote.Price, samePrice), saved: rx.New(false), do: design.NewCommand(ctx),
	}
}

func samePrice(a, b *investments.Price) bool { return a == b || a != nil && b != nil && *a == *b }

func (l *priceLine) quote(t *rx.Track) investments.Quote {
	for _, quote := range l.round.current(t).Rows {
		if quote.SecurityID == l.id {
			return quote
		}
	}
	return investments.Quote{}
}

func (l *priceLine) draw(context.Context) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return !l.saved.Get(t) }, l.form, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Between: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return note(func(t *rx.Track) string {
					quote := l.quote(t)
					if quote.Price == nil {
						return ""
					}
					return i18n.T(ctx, "web.investments.prices.now", nameOf(quote.Name, quote.Ticker), i18n.Str("price", price(*quote.Price)))
				})
			},
			func(ctx context.Context) h.Node {
				quote := l.quote(rx.Untracked())
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{Size: kit.SizeSm, AriaLabel: kit.Msg("web.investments.prices.changeOf", nameOf(quote.Name, quote.Ticker))},
					Label:  kit.Msg("web.investments.prices.change"), Variant: kit.Ghost, OnClick: func() { l.saved.Set(false); l.field.ref.Focus() },
				})
			},
		}})
	})
}

func (l *priceLine) form(ctx context.Context) h.Node {
	rx.WatchSync(ctx, func(t *rx.Track) {
		if now := l.quote(t); l.field.empty(t) && now.SecurityID != "" {
			l.seen.Set(now.Price)
		}
	})
	quote := l.quote(rx.Untracked())
	label := kit.Msg("web.investments.prices.field", nameOf(quote.Name, quote.Ticker), i18n.Str("currency", quote.Currency))
	help := kit.Fn(func(t *rx.Track) string {
		now := l.quote(t)
		text := priced(ctx, now.Price, now.Priced, l.round.current(t).Today)
		if held, _ := l.round.page.data.Get(t); inContracts(held.Page, now.HoldingIDs) {
			text = i18n.T(ctx, "web.investments.prices.option", i18n.Str("now", text))
		}
		return text
	})
	return h.Form(h.Attr("novalidate", ""), h.Submit(func() { l.save(ctx) }), widgets.Grid(ctx, widgets.GridOpts{Columns: 2, Gap: widgets.GapSM, Items: []widgets.GridItem{
		{Body: func(ctx context.Context) h.Node { return l.field.draw(ctx, "price-"+l.id, label, help, l.do.IsBusy) }},
		{Body: l.button},
	}}))
}

func (l *priceLine) button(ctx context.Context) h.Node {
	// Without a price on record there is nothing that could still be right.
	word := func(t *rx.Track) string {
		if quote := l.quote(t); quote.Price != nil && l.field.empty(t) {
			return "web.investments.prices.right"
		}
		return "web.investments.prices.save"
	}
	quote := l.quote(rx.Untracked())
	name := nameOf(quote.Name, quote.Ticker)
	return design.Button(ctx, kit.ButtonOpts{
		Common: kit.Common{ID: "save-" + l.id, AriaLabel: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, word(t)+"Of", name) })},
		Type:   kit.TypeSubmit, Busy: l.do.IsBusy, Variant: kit.Secondary, Label: kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, word(t)) }),
	})
}

// save records what was typed, or that the price is still right when nothing was.
func (l *priceLine) save(ctx context.Context) {
	units, ok := l.field.read()
	quote, seen := l.quote(rx.Untracked()), l.seen.Peek()
	switch {
	case !ok:
		l.field.ref.Focus()
		return
	case units == nil && quote.Price == nil:
		l.field.why.Set(kit.Msg("web.investments.prices.missing"))
		l.field.ref.Focus()
		return
	case units == nil:
		l.round.confirm(ctx, l.do, []*priceLine{l}, func() { l.round.next(l) })
		return
	}
	day, ok := l.round.readDay()
	if !ok {
		return
	}
	typed := investments.NewPrice{SecurityID: l.id, Price: investments.Price{Units: *units, Currency: quote.Currency}, Shown: seen}
	meanwhile := seen
	l.do.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			receipt, err := l.round.page.area.SetPrices(ctx, day, typed)
			if errors.Is(err, kernel.ErrConflict) {
				if now, failed := l.round.page.area.Prices(ctx); failed == nil {
					meanwhile = priceIn(now, l.id)
				}
			}
			return receipt, err
		},
		Done: kit.Msg("web.investments.prices.saved", nameOf(quote.Name, quote.Ticker)),
		Then: func(kernel.Receipt) { l.field.set(""); l.saved.Set(true); l.round.next(l) },
		Conflict: func() {
			l.seen.Set(meanwhile)
			now := kit.Msg("web.investments.prices.gone")
			if meanwhile != nil {
				now = kit.Msg("web.investments.prices.meanwhile", i18n.Str("price", price(*meanwhile)))
			}
			l.field.why.Set(now)
		},
		Invalid: func(problems []kernel.Problem) {
			var dayProblems, priceProblems []kernel.Problem
			for _, p := range problems {
				if p.Field == "day" {
					dayProblems = append(dayProblems, p)
				} else {
					priceProblems = append(priceProblems, p)
				}
			}
			if len(dayProblems) > 0 {
				l.round.dayErr.Set(kit.Lit(design.Use(ctx).Problem(&kernel.InvalidError{Problems: dayProblems})))
				l.round.dayRef.Focus()
			}
			if len(priceProblems) > 0 {
				l.field.why.Set(kit.Lit(design.Use(ctx).Problem(&kernel.InvalidError{Problems: priceProblems})))
			}
		},
	})
}

func priceIn(all investments.Prices, id string) *investments.Price {
	for _, quote := range all.Rows {
		if quote.SecurityID == id {
			return quote.Price
		}
	}
	return nil
}

// inContracts reports that a price is that of an option.
func inContracts(p investments.Page, holdings []string) bool {
	return slices.ContainsFunc(p.Accounts, func(a investments.Account) bool {
		return slices.ContainsFunc(a.Rows, func(r investments.Row) bool {
			return r.Unit == investments.ContractsUnit && slices.Contains(holdings, r.ID)
		})
	})
}
