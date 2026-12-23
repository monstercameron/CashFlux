// SPDX-License-Identifier: MIT

package admin

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// checked is what the server said last, and what went wrong when it was asked again. A server that
// does not answer is an answer to the question of this page, so it is not an error here.
type checked struct {
	admin.Overview
	// round is the one the overview is from, and asked the last one that has ended.
	round, asked int
	trouble      error
}

// check returns the query for the overview. While the server gives no answer, the last one stays.
func (p *page) check() func(context.Context, int) (checked, error) {
	var last atomic.Pointer[checked]
	return func(ctx context.Context, round int) (checked, error) {
		overview, err := p.area.Overview(ctx)
		switch {
		case ctx.Err() != nil:
			return checked{}, ctx.Err()
		case err == nil:
			now := checked{Overview: overview, round: round, asked: round}
			last.Store(&now)
			return now, nil
		}
		before := checked{round: round}
		if kept := last.Load(); kept != nil && kept.Access == admin.Granted {
			before = *kept
		}
		before.asked, before.trouble = round, err
		return before, nil
	}
}

// opening says whether the server is all right, and what is wrong when it is not.
func (p *page) opening(ctx context.Context, t *rx.Track) *design.Opening {
	now, loaded := p.overview.Get(t)
	access := p.access(t)
	if !loaded || access != admin.Granted && (access != "" || now.trouble == nil) {
		return nil
	}
	if now.trouble != nil {
		return p.trouble(ctx, now, now.asked < p.round.Get(t))
	}
	return &design.Opening{Answer: answer(now.Overview), Links: append(console(now.Overview), p.asks("again", "web.admin.again", now.asked < p.round.Get(t)))}
}

// asks is a button that asks the server again, and says so while there is no answer.
func (p *page) asks(id, label string, asking bool) widgets.Action {
	if asking {
		label = "web.admin.checking"
	}
	return widgets.Action{ID: id, Label: kit.Msg(label), OnClick: p.again}
}

func (p *page) trouble(ctx context.Context, now checked, asking bool) *design.Opening {
	lead, what := "web.admin.trouble.wrong", design.Say("web.admin.trouble.said", design.Word("problem", design.Use(ctx).Problem(now.trouble)))
	var invalid *kernel.InvalidError
	if errors.As(now.trouble, &invalid) && invalid.Problems[0].Code == admin.ProblemUnreachable {
		lead, what = "web.admin.trouble.silent", design.Say("web.admin.trouble.check")
	}
	out := &design.Opening{Answer: []design.Sentence{design.Say(lead)}, Attention: []design.Attention{{
		ID: "trouble", Tone: design.Bad, Text: what, Action: p.asks("retry", "web.admin.trouble.retry", asking),
	}}}
	if now.Access == admin.Granted {
		out.Answer = append(out.Answer, design.Say("web.admin.trouble.since", design.Word("time", design.Moment(ctx, now.Checked, now.Today))))
		out.Links = console(now.Overview)
	}
	return out
}

// console is the way to where things are changed. It opens beside the app, which stays as it is.
func console(now admin.Overview) []widgets.Action {
	if now.ConsoleURL == "" {
		return nil
	}
	return []widgets.Action{{ID: "console", Label: kit.Msg("web.admin.console"), Href: now.ConsoleURL,
		Attrs: []h.Item{h.Attr("target", "_blank"), h.Attr("rel", "noopener")}}}
}

// answer is one sentence, and the rest as notes under it.
func answer(now admin.Overview) []design.Sentence {
	users := func(some, none string) design.Sentence {
		if now.Users == 0 {
			return design.Say(none)
		}
		return design.SayCount(some, now.Users, number(now.Users))
	}
	if now.Waiting != nil && now.Waiting.Count > 0 {
		return []design.Sentence{
			design.SayCount("web.admin.answer.waiting", now.Waiting.Count, number(now.Waiting.Count)),
			users("web.admin.answer.runsWith", "web.admin.answer.runsEmpty"),
		}
	}
	has := users("web.admin.answer.users", "web.admin.answer.noUsers")
	if now.Waiting == nil {
		return []design.Sentence{design.Say("web.admin.answer.runs"), has, design.Say("web.admin.answer.unchecked")}
	}
	return []design.Sentence{design.Say("web.admin.answer.none"), has}
}

func number(n int) design.Part {
	return design.Figure("number", design.Decimal(int64(n), 0), design.Plain)
}
