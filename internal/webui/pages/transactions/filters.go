// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// choicesResult distinguishes loaded deferred FilterChoices from the initial inactive zero value
// so the filter drawer waits until choices arrive before sliding open.
type choicesResult struct {
	choices transactions.Choices
	loaded  bool
}

// filterChoices loads filter dropdown options lazily when the filter drawer opens or a filter is
// active, keeping unfiltered page opens free of the Choices table scan. Once loaded it stays
// latched so reopening the drawer never re-queries or flashes empty options.
func (p *ledger) filterChoices(ctx context.Context) *design.Data[choicesResult] {
	if p.opener == nil {
		return nil
	}
	wants := func(t *rx.Track) bool {
		if p.rc.Query(t, design.OpenKey) == "filters" {
			return true
		}
		asked := p.look(t)
		return asked.filtered() || strings.Contains(asked.words, savedKey+"=")
	}
	seen := rx.New(wants(rx.Untracked()))
	rx.WatchSync(ctx, func(t *rx.Track) {
		if wants(t) && !seen.Peek() {
			seen.Set(true)
		}
	})
	return design.ReadBy(ctx, seen.Get, func(ctx context.Context, needed bool) (choicesResult, error) {
		if !needed {
			return choicesResult{}, nil
		}
		got, err := p.opener.FilterChoices(ctx)
		return choicesResult{choices: got, loaded: err == nil}, err
	})
}

func (p *ledger) choicesReady(t *rx.Track) bool {
	if p.choices == nil {
		return true
	}
	if res, ok := p.choices.Get(t); ok && res.loaded {
		return true
	}
	return p.choices.Err(t) != nil
}

func (p *ledger) choicesNow(t *rx.Track) transactions.Choices {
	if p.choices != nil {
		if res, ok := p.choices.Get(t); ok && res.loaded {
			return res.choices
		}
	}
	s, _ := p.data.Get(t)
	return s.Choices
}

// filters are the choices of the filter drawer. What only a link asks for, such as one shop, is
// among them while it is on, so that a person sees why the list is short and can take it off.
func (p *ledger) filters(ctx context.Context) []design.Filter {
	choices := func(several bool, id, extra string, pick func(transactions.Choices) []transactions.Choice) design.Filter {
		return design.Filter{ID: id, Several: several, Label: kit.Msg("web.transactions." + id), Options: func(t *rx.Track) []kit.Option {
			var out []kit.Option
			if !several {
				out = append(out, kit.Option{Label: kit.Msg("web.transactions.any")})
			}
			if extra != "" {
				out = append(out, kit.Option{Value: transactions.None, Label: kit.Msg(extra)})
			}
			for _, choice := range pick(p.choicesNow(t)) {
				out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)})
			}
			return out
		}}
	}
	words := func(id, prefix string, values func(transactions.Choices) []string) design.Filter {
		return design.Filter{ID: id, Label: kit.Msg("web.transactions." + id), Options: func(t *rx.Track) []kit.Option {
			out := []kit.Option{{Label: kit.Msg("web.transactions.any")}}
			for _, value := range values(p.choicesNow(t)) {
				out = append(out, kit.Option{Value: value, Label: kit.Msg(prefix + value)})
			}
			return out
		}}
	}
	out := []design.Filter{
		p.timeFilter(ctx),
		choices(true, categoryKey, "web.transactions.category.none", func(c transactions.Choices) []transactions.Choice { return c.Categories }),
		choices(true, accountKey, "", func(c transactions.Choices) []transactions.Choice { return c.Accounts }),
		choices(true, design.MemberKey, "web.transactions.member.none", func(c transactions.Choices) []transactions.Choice { return c.Members }),
		{ID: "amounts", Label: kit.Msg("web.transactions.amount"), Range: p.amounts()},
		p.flowFilter(words),
		words(stateKey, "web.transactions.state.", func(c transactions.Choices) []string {
			chosen := p.rc.PeekQuery(stateKey)
			return slices.DeleteFunc(textsOf(states), func(state string) bool {
				// These two are rare, and a link above the list leads to what CashFlux sorted.
				rare := state == string(transactions.Uneven) && !c.Uneven || state == string(transactions.Sorted)
				return rare && state != chosen
			})
		}),
		choices(true, tagKey, "", func(c transactions.Choices) []transactions.Choice {
			seen := make(map[string]bool, len(c.Tags))
			tags := make([]transactions.Choice, 0, len(c.Tags))
			for _, tag := range c.Tags {
				seen[tag] = true
				tags = append(tags, transactions.Choice{ID: tag, Name: tag})
			}
			for _, tag := range several(p.rc.QueryAll(rx.Untracked(), tagKey)) {
				if !seen[tag] {
					seen[tag] = true
					tags = append(tags, transactions.Choice{ID: tag, Name: tag})
				}
			}
			return tags
		}),
		choices(false, budgetKey, "", func(c transactions.Choices) []transactions.Choice { return c.Budgets }),
		p.billFilter(),
		choices(false, eventKey, "", func(c transactions.Choices) []transactions.Choice { return c.Events }),
		choices(false, bankKey, "", func(c transactions.Choices) []transactions.Choice { return c.Banks }),
		words(kindKey, "web.kind.", func(c transactions.Choices) []string { return textsOf(c.Kinds) }),
		words(sourceKey, "web.transactions.source.", func(c transactions.Choices) []string { return textsOf(c.Sources) }),
	}
	for _, key := range []string{shopKey, documentKey} {
		if value := p.rc.PeekQuery(key); value != "" {
			label := kit.Lit(value)
			if key == documentKey {
				label = kit.Msg("web.transactions.document.one")
			}
			out = append(out, design.Filter{ID: key, Label: kit.Msg("web.transactions." + key), Options: rx.Const([]kit.Option{{Label: kit.Msg("web.transactions.any")}, {Value: value, Label: label}})})
		}
	}
	if value := known(elsewheres, p.rc.PeekQuery(elsewhereKey)); value != "" {
		out = append(out, design.Filter{ID: elsewhereKey, Label: kit.Msg("web.transactions.elsewhere"), Options: rx.Const([]kit.Option{
			{Label: kit.Msg("web.transactions.any")},
			{Value: string(value), Label: kit.Msg("web.transactions.elsewhere." + string(value))},
		})})
	}
	return slices.Clip(out)
}

// explicitDate is the select value representing a month, year, day, or range given directly in the address.
const explicitDate = "date"

func (p *ledger) timeFilter(ctx context.Context) design.Filter {
	overridden := func(t *rx.Track) bool {
		words := p.look(t).values()
		m := words.Get(monthsKey)
		return (m == "" || m == thisMonth) && hasExplicitDate(words)
	}
	return design.Filter{
		ID:       monthsKey,
		Label:    kit.Msg("web.transactions.time"),
		Clears:   []string{monthKey, yearKey, fromKey, toKey},
		HideChip: overridden,
		Options: func(t *rx.Track) []kit.Option {
			var out []kit.Option
			if defaultsToAll(p.look(t).values()) {
				out = []kit.Option{
					{Value: allMonths, Label: kit.Msg("web.transactions.time.all")},
					{Value: thisMonth, Label: kit.Msg("web.transactions.time.month")},
					{Value: "3", Label: kit.Msg("web.transactions.time.several", design.Count("count", 3))},
					{Value: "12", Label: kit.Msg("web.transactions.time.several", design.Count("count", 12))},
				}
			} else {
				out = []kit.Option{
					{Label: kit.Msg("web.transactions.time.month")},
					{Value: "3", Label: kit.Msg("web.transactions.time.several", design.Count("count", 3))},
					{Value: "12", Label: kit.Msg("web.transactions.time.several", design.Count("count", 12))},
					{Value: allMonths, Label: kit.Msg("web.transactions.time.all")},
				}
			}
			if overridden(t) {
				design.Tongue(ctx)(t)
				if label := p.explicitTimeLabel(ctx, t); label != "" {
					out = append(out, kit.Option{Value: explicitDate, Label: kit.Lit(label)})
				}
			}
			return out
		},
	}
}

func (p *ledger) explicitTimeLabel(ctx context.Context, t *rx.Track) string {
	asked := p.look(t).view().Time
	switch asked.Kind {
	case transactions.Month:
		return capital(design.Month(asked.From))
	case transactions.Year:
		return strconv.Itoa(asked.From.Year())
	case transactions.Days:
		return p.days(ctx, t)
	}
	return ""
}

func (p *ledger) billFilter() design.Filter {
	return design.Filter{ID: billKey, Label: kit.Msg("web.transactions.bill"), Options: func(t *rx.Track) []kit.Option {
		choices := p.choicesNow(t)
		out := []kit.Option{{Label: kit.Msg("web.transactions.any")}}
		asked := p.rc.Query(t, billKey)
		seen := false
		for _, choice := range choices.Bills {
			if choice.ID == asked {
				seen = true
			}
			out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)})
		}
		if asked != "" && !seen {
			out = append(out, kit.Option{Value: asked, Label: kit.Msg("web.transactions.bill.one")})
		}
		return out
	}}
}

func (p *ledger) flowFilter(words func(id, prefix string, values func(transactions.Choices) []string) design.Filter) design.Filter {
	f := words(flowKey, "web.transactions.flow.", func(transactions.Choices) []string { return textsOf(flows) })
	// The inline flow bar already shows Money out, Money in, and Transfers; keep the chip only for
	// Balance corrections or while in Review (where the inline flow bar is hidden).
	f.HideChip = func(t *rx.Track) bool {
		now := p.look(t)
		if now.layout == reviewing {
			return false
		}
		switch now.view().Flow {
		case transactions.Out, transactions.In, transactions.Moved:
			return true
		}
		return false
	}
	return f
}

func textsOf[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return out
}
