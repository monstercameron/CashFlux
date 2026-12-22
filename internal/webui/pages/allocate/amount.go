// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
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
	return widgets.Panel(ctx, widgets.PanelOpts{Body: func(ctx context.Context) h.Node {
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
	address := rx.At(p.rc.Query, amountKey)
	draft, wrong := rx.New(address(rx.Untracked())), rx.New(false)
	typed := rx.Debounce(ctx, afterTyping, func() {
		text := draft.Peek()
		amount, ok := parse(text, code)
		wrong.Set(!ok && strings.TrimSpace(text) != "")
		switch {
		case ok:
			p.rc.SetQuery(amountKey, written(amount), router.WithReplace(), router.WithScroll(false))
		case strings.TrimSpace(text) == "":
			p.rc.SetQuery(amountKey, "", router.WithReplace(), router.WithScroll(false))
		}
	})
	// The address also changes by "Use" and Back. What was typed stays as long as it says the same.
	rx.WatchSync(ctx, func(t *rx.Track) {
		asked := address(t)
		here, typedOK := parse(draft.Peek(), code)
		if there, ok := parse(asked, code); !ok || !typedOK || there != here {
			draft.Set(asked)
		}
		_, ok := parse(asked, code)
		wrong.Set(!ok && asked != "")
	})
	// With several accounts, their list says how much is free in each.
	free := func(t *rx.Track) string {
		from := now(t).from()
		if len(now(t).sources) > 1 {
			return ""
		}
		return i18n.T(ctx, "web.allocate.amount.free", i18n.Str("account", from.Name), amount("free", from.Free))
	}
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapXS, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
				Common: kit.Common{ID: "amount", Description: kit.Fn(free)}, Label: kit.Msg("web.allocate.amount"),
				Draft: draft, Currency: code, Scale: uint8(currency.Decimals(code)),
				Invalid: wrong.Get, Error: kit.Msg("web.allocate.amount.wrong"), OnInput: func(string) { typed() },
			})
		},
		func(context.Context) h.Node {
			some := func(t *rx.Track) bool { return now(t).Available.IsPositive() }
			return h.If(some, func(ctx context.Context) h.Node {
				label := func(t *rx.Track) string {
					return i18n.T(ctx, "web.allocate.free", amount("amount", now(t).Available))
				}
				return h.Div(kit.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "use-free", Size: kit.SizeSm}, Label: kit.Fn(label), Variant: kit.Outline,
					OnClick: func() { p.use(p.data.Peek().Available) },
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
				options[i] = kit.Option{Value: source.AccountID, Label: kit.Msg("web.allocate.from.option", i18n.Str("account", source.Name), amount("free", source.Free))}
			}
			return options
		},
		OnChange: func(id string) { p.rc.SetQuery(accountKey, id, router.WithScroll(false)) },
	})
}

// check is the button under the list. It is there only when there is something to share out.
func (p *page) check(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return now(t).CanEdit && now(t).Amount != nil }, func(ctx context.Context) h.Node {
		return kit.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "check", Disabled: func(t *rx.Track) bool { return !now(t).CanShare || now(t).look != p.look(t) }},
			Label:  kit.Msg("web.allocate.check"), Block: true, OnClick: func() { p.open(openShare) },
		})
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
