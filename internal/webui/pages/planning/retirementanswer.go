// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// suggested offers what the household kept in a year as what it adds, while nothing is added.
func (r *retiring) suggested(ctx context.Context, v planning.Retirement) []widgets.Action {
	if v.KeptYear == nil || v.Used.Added != nil && !v.Used.Added.IsZero() {
		return nil
	}
	return []widgets.Action{{ID: "kept", Label: kit.Lit(msg(ctx, "old.kept", i18n.Str("amount", whole(*v.KeptYear)))), OnClick: func() {
		if r.draft != nil {
			now := r.draft.Peek()
			now.Added = v.KeptYear
			r.draft.Store().Set(now)
		}
	}}}
}

// lasting says how long the savings last, or what they become while nobody has said what is spent.
// Nobody knows how they grow, so it goes from the lower growth to the one that is assumed.
func lasting(v planning.Retirement) []design.Sentence {
	year := design.Word("year", strconv.Itoa(*v.Used.Year))
	if v.State == planning.RetirementNoSpending {
		if v.Lower == nil || whole(v.Lower.End) == whole(v.End) {
			return []design.Sentence{say("old", year, figure("amount", v.End, design.Plain)), say("old.noSpending")}
		}
		return []design.Sentence{say("old.range", year, figure("low", v.Lower.End, design.Plain), figure("amount", v.End, design.Plain)), say("old.noSpending")}
	}
	spending := amount("spending", *v.Used.Spent)
	if v.Lower == nil || whole(v.Lower.End) == whole(v.End) {
		return []design.Sentence{lastingYears(v, year), say("old.then", amount("amount", v.End), spending)}
	}
	return []design.Sentence{lastingYears(v, year), say("old.then.range", amount("low", v.Lower.End), amount("amount", v.End), spending)}
}

func lastingYears(v planning.Retirement, year design.Part) design.Sentence {
	years := func(name string, count int) design.Part {
		return design.Figure(name, strconv.Itoa(count), design.Plain)
	}
	short := v.State == planning.RetirementShort
	switch {
	case v.Lower != nil && v.Lower.LastsYears != v.LastsYears && short:
		return sayCount("old.short.range", v.LastsYears, years("low", v.Lower.LastsYears), years("years", v.LastsYears), year)
	case v.Lower != nil && v.Lower.LastsYears != v.LastsYears:
		return sayCount("old.lasts.range", v.Horizon, years("low", v.Lower.LastsYears), years("years", v.Horizon), year)
	case !short:
		return sayCount("old.lasts", v.Horizon, years("years", v.Horizon), year)
	case v.LastsYears == 0:
		return say("old.none", year)
	}
	return sayCount("old.short", v.LastsYears, years("years", v.LastsYears), year)
}
