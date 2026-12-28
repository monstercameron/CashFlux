// SPDX-License-Identifier: MIT

package assistant

import (
	"cmp"
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	aiSettings       = "/settings?view=ai"
	currencySettings = "/settings?view=currencies"
)

// opening is what each view says first. An open conversation is its own answer.
func (p *page) opening(ctx context.Context, t *rx.Track) *design.Opening {
	start, ok := p.start.Get(t)
	if start.Empty || p.isOpen(t) {
		return nil
	}
	out := &design.Opening{Attention: attention(start.Service), Notes: 1}
	switch p.view(t) { // the first two do not wait for the start, or their answer would push down what they show
	case insightsView:
		if now, ok := p.insights.Get(t); ok && now.Empty {
			return nil
		} else if ok && !now.Today.IsZero() {
			out.Answer = monthAnswer(ctx, now)
		} else if p.insights.Err(t) == nil {
			out.Pending = true
		}
	case automationsView:
		if now, ok := p.runs.Get(t); ok && now.Digest != "" {
			out.Answer = costAnswer(now)
		} else if p.runs.Err(t) == nil {
			out.Pending = true
		}
	default:
		if !ok {
			out.Pending = p.start.Err(t) == nil
			return out
		}
		if p.deferFindings && p.found != nil {
			if summary, ready := p.found.Get(t); ready && !summary.Today.IsZero() {
				merged := start
				merged.Findings, merged.First, merged.Unchecked = summary.Findings, summary.First, summary.Unchecked
				out.Answer, out.Links = findingsAnswer(ctx, merged)
				return out
			}
			if p.found.Err(t) != nil {
				// The inline error notice with Try again is shown in the body; do not stay on "Checking…".
				return out
			}
			out.Answer = []design.Sentence{design.Say("web.assistant.answer.checking")}
			out.Pending = true
			return out
		}
		out.Answer, out.Links = findingsAnswer(ctx, start)
	}
	return out
}

func attention(service assistant.Service) []design.Attention {
	switch service.State {
	case assistant.LimitReached:
		text := design.Say("web.assistant.limit.reached")
		if service.Limit != nil {
			text = design.Say("web.assistant.limit.reachedOf", design.Word("amount", design.AmountText(*service.Limit)))
		}
		return []design.Attention{{ID: "limit", Tone: design.Watch, Text: text,
			Action: widgets.Action{ID: "limit-change", Label: kit.Msg("web.assistant.limit.change"), Href: aiSettings}}}
	case assistant.KeyRefused:
		return []design.Attention{{ID: "key", Tone: design.Watch, Text: design.Say("web.assistant.key.refused", design.Word("service", service.Name)),
			Action: widgets.Action{ID: "key-check", Label: kit.Msg("web.assistant.key.check"), Href: aiSettings}}}
	}
	return nil
}

func findingsAnswer(ctx context.Context, start assistant.Page) ([]design.Sentence, []widgets.Action) {
	currencies := strings.Join(start.Unchecked, i18n.T(ctx, "web.assistant.sep"))
	switch {
	case start.Findings > 0 && start.First != nil:
		see := kit.Msg("web.assistant.answer.see")
		if start.Findings > 1 {
			see = kit.Lit(design.Plural(ctx, "web.assistant.answer.seeAll", start.Findings))
		}
		answer := []design.Sentence{
			design.SayCount("web.assistant.answer.findings", start.Findings, design.Word("finding", said(ctx, start.First.Says, start.Today))),
		}
		if currencies != "" {
			answer = append(answer, design.Say(factCopy+string(assistant.SayUnchecked), design.Word("currencies", currencies)))
		}
		return answer, []widgets.Action{{ID: "see", Label: see, Href: to("/assistant", viewKey, insightsView)}}
	case currencies != "":
		return []design.Sentence{design.Say("web.assistant.answer.partial", design.Word("currencies", currencies))},
			[]widgets.Action{{ID: "rate", Label: kit.Lit(design.Say("web.assistant.answer.rate", design.Word("currencies", currencies)).String(ctx)), Href: currencySettings}}
	}
	return []design.Sentence{design.Say("web.assistant.answer.none")}, nil
}

func monthAnswer(ctx context.Context, now assistant.Insights) []design.Sentence {
	m := now.Month
	if m.Spent.Amount.IsZero() && len(m.Spent.Missing) == 0 {
		return []design.Sentence{design.Say("web.assistant.month.none")}
	}
	key := map[assistant.Comparison]string{
		assistant.More: "web.assistant.month.more", assistant.Less: "web.assistant.month.less", assistant.Same: "web.assistant.month.same",
		assistant.NotCompared: "web.assistant.month.first",
	}[m.Compared]
	var beforeMissing string
	if m.Compared == assistant.NotCompared {
		switch {
		case len(m.Spent.Missing) > 0:
			key = "web.assistant.month.uncompared"
		case len(m.BeforeMissing) > 0:
			key = "web.assistant.month.uncompared.before"
			beforeMissing = strings.Join(m.BeforeMissing, i18n.T(ctx, "web.assistant.sep"))
		}
	}
	out := []design.Sentence{design.Say(key,
		design.Figure("amount", design.AmountText(m.Spent.Amount), design.Plain), design.Figure("change", design.AmountText(m.Difference), design.Plain),
		design.Word("before", design.Day(ctx, m.Before, now.Today)), design.Word("currencies", beforeMissing))}
	if mover := map[assistant.Comparison]string{assistant.More: "web.assistant.month.rose", assistant.Less: "web.assistant.month.fell"}[m.MoverCompared]; mover != "" {
		out = append(out, design.Say(mover, design.Word("category", cmp.Or(m.Mover, i18n.T(ctx, "web.assistant.month.noCategory")))))
	}
	if len(m.Spent.Missing) > 0 {
		out = append(out, design.Say("web.assistant.month.missing", design.Word("currencies", strings.Join(m.Spent.Missing, i18n.T(ctx, "web.assistant.sep")))))
	}
	return out
}

// costAnswer says first whether anything leaves the device without being asked, and to whom.
func costAnswer(now assistant.Automations) []design.Sentence {
	out := []design.Sentence{design.Say("web.assistant.auto.none")}
	switch {
	case now.On > 0 && now.Service.State == assistant.Ready:
		out[0] = design.SayCount("web.assistant.auto.sends", now.On, design.Word("service", now.Service.Name))
	case now.On > 0:
		out[0] = design.Say("web.assistant.auto.waits")
	}
	cost := design.Figure("amount", design.AmountText(now.Cost.Total), design.Plain)
	if limit := now.Service.Limit; limit != nil {
		return append(out, design.Say("web.assistant.auto.costOf", cost, design.Word("limit", design.AmountText(*limit))))
	}
	return append(out, design.Say("web.assistant.auto.cost", cost))
}
