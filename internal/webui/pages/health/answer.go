// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

var bandTones = map[health.Band]design.Tone{
	health.Excellent: design.Good, health.Good: design.Good, health.Fair: design.Watch, health.Weak: design.Watch, health.Critical: design.Bad,
}

// opening is nil until the page has loaded, and when there is no account to say anything about.
func opening(ctx context.Context, p health.Page, loaded bool) *design.Opening {
	if !loaded || p.Empty {
		return nil
	}
	return &design.Opening{Answer: answer(ctx, p), Links: links(ctx, p)}
}

// answer is the score, and below it what it leaves out and what costs it most. What is left out comes
// first, because a partial judgement must not look complete.
func answer(ctx context.Context, p health.Page) []design.Sentence {
	switch {
	case p.Score == nil && !p.Ready.IsZero():
		return []design.Sentence{design.Say("web.health.answer.wait", design.Figure("day", design.Day(ctx, p.Ready, p.Today), design.Plain))}
	case p.Score == nil:
		return []design.Sentence{design.Say("web.health.answer.tooLittle"), design.Say("web.health.answer.needs")}
	}
	out := []design.Sentence{design.Say(scoreKey(p),
		design.Figure("score", strconv.Itoa(p.Score.Points), bandTones[p.Score.Band]))}
	if len(p.Missing) > 0 {
		out = append(out, design.Say("web.health.answer.partial", currencies(ctx, p.Missing)))
	}
	if p.Score.Gap == "" {
		return append(out, design.Say("web.health.answer.full"))
	}
	return append(out, parts[p.Score.Gap].gap(ctx, p))
}

// scoreKey is the sentence for the score. It does not call a score good without a word about a part
// that has no points at all.
func scoreKey(p health.Page) string {
	key := "web.health.answer." + string(p.Score.Band)
	if gap, _ := factorOf(p, p.Score.Gap); gap.Rating != health.NoPoints {
		return key
	}
	switch p.Score.Band {
	case health.Excellent, health.Good, health.Fair:
		return key + ".gap"
	}
	return key
}

func links(ctx context.Context, p health.Page) []widgets.Action {
	out := []widgets.Action{
		{ID: "first", Label: kit.Msg("web.health.first"), Href: "/plan"},
		{ID: "how", Label: kit.Msg("web.health.how"), Href: openAddress(openScore)},
	}
	if len(p.Missing) > 0 && p.CanEdit {
		out = append(out, widgets.Action{ID: "rate", Label: kit.Msg("web.health.rate", i18n.Str("currencies", strings.Join(p.Missing, i18n.T(ctx, "web.health.sep")))), Href: currencyRates})
	}
	return out
}
