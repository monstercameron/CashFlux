// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// afterTyping is how long the page waits for the next digit before it asks for the split.
const afterTyping = 300 * time.Millisecond

// question asks how much there is and where it is.
func (p *page) question(ctx context.Context, now rx.Getter[sheet]) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return len(now(t).sources) > 0 },
			func(ctx context.Context) h.Node { return p.fields(ctx, now) },
			func(ctx context.Context) h.Node { return h.P(kit.Msg("web.allocate.from.none").Node(ctx)) })
	}})
}

func (p *page) fields(ctx context.Context, now rx.Getter[sheet]) h.Node {
	code := func(t *rx.Track) string { return now(t).from().Free.Currency }
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, FillNarrow: true, Grid: true, Columns: 2, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			// The field cannot change its currency, so another one gets a new field.
			return h.Key(code, func(ctx context.Context, code string) h.Node { return p.amountField(ctx, now, code) })
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(now(t).sources) > 1 }, func(ctx context.Context) h.Node { return p.sourceField(ctx, now) })
		},
	}})
}

func (p *page) amountField(ctx context.Context, now rx.Getter[sheet], code string) h.Node {
	// Without an amount in the address the field shows all that can be spared.
	asked := func(t *rx.Track) string {
		text, s := p.rc.Query(t, amountKey), now(t)
		if text == "" && s.look.amount == "" && s.Amount != nil {
			return written(*s.Amount)
		}
		return text
	}
	draft := rx.New(asked(rx.Untracked()))
	sent := "" // the amount that this field wrote into the address last
	typed := rx.Debounce(ctx, afterTyping, func() {
		text := draft.Peek()
		amount, ok := parse(text, code)
		p.wrong.Set(!ok && strings.TrimSpace(text) != "")
		if ok {
			sent = written(amount)
			p.put(map[string]string{amountKey: sent})
		}
	})
	// The address also changes by "Use" and Back. What was typed stays as long as it says the same, and when the
	// field's own amount arrives there while somebody types on: of "1,2,3" it made "1.20".
	rx.WatchSync(ctx, func(t *rx.Track) {
		text := asked(t)
		if text == sent {
			return
		}
		sent = ""
		here, typedOK := parse(draft.Peek(), code)
		there, ok := parse(text, code)
		if !ok || !typedOK || there != here {
			draft.Set(text)
		}
		p.wrong.Set(!ok && text != "")
	})
	// An empty field is one that somebody is about to fill. Left empty, it shows the amount again.
	left := h.OnBlur(func(h.Event) {
		if strings.TrimSpace(draft.Peek()) == "" {
			draft.Set(asked(rx.Untracked()))
		}
	})
	// With several accounts, their list says how much is free in each.
	free := func(t *rx.Track) string {
		from := now(t).from()
		if len(now(t).sources) > 1 {
			return ""
		}
		return i18n.T(ctx, "web.allocate.amount.free", design.Named("account", from.Name), amount("free", from.Free))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
				Common: kit.Common{ID: "amount", Description: kit.Fn(free), Attrs: []h.Item{left}}, Label: kit.Msg("web.allocate.amount"),
				Evaluate: design.EvaluatePlain(code), InputMode: "decimal",
				Draft: draft, Currency: code, Scale: uint8(min(max(currency.Decimals(code), 0), 255)),
				Invalid: p.wrong.Get, Error: kit.Msg("web.allocate.amount.wrong"), OnInput: func(text string) {
					_, ok := parse(text, code)
					p.wrong.Set(!ok && strings.TrimSpace(text) != "")
					typed()
				},
			})
		},
		func(context.Context) h.Node {
			some := func(t *rx.Track) bool {
				s := now(t)
				return s.look.amount != "" && s.Available.IsPositive() && (s.Amount == nil || *s.Amount != s.Available)
			}
			return h.If(some, func(ctx context.Context) h.Node {
				label := func(t *rx.Track) string {
					s := now(t)
					return i18n.T(ctx, "web.allocate.free", amount("amount", s.Available), design.Named("account", s.from().Name))
				}
				return h.Div(design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "use-free", Size: kit.SizeSm}, Label: kit.Fn(label), Variant: kit.Outline,
					OnClick: func() { p.wrong.Set(false); p.put(map[string]string{amountKey: ""}) },
				}))
			})
		},
	}})
}

func (p *page) sourceField(ctx context.Context, now rx.Getter[sheet]) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(now(t).ask.FromAccountID) })
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: "from"}, Label: kit.Msg("web.allocate.from"), Value: chosen,
		OptionsFn: func(t *rx.Track) []kit.Option {
			sources := now(t).sources
			options := make([]kit.Option, len(sources))
			for i, source := range sources {
				options[i] = kit.Option{Value: source.AccountID, Label: kit.Msg("web.allocate.from.option", design.Named("account", source.Name), amount("free", source.Free))}
			}
			return options
		},
		// The chosen amounts are in the currency of the account, and what can be spared is another amount.
		OnChange: func(id string) { p.put(map[string]string{accountKey: id, fixedKey: "", tryKey: ""}) },
	})
}

// from is where the money is.
func (s sheet) from() allocation.Source {
	if s.Source == nil {
		return allocation.Source{}
	}
	return *s.Source
}

func day(ctx context.Context, name string, s sheet, at time.Time) i18n.Arg {
	return i18n.Str(name, design.Day(ctx, at, s.Today))
}
