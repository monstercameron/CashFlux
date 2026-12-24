// SPDX-License-Identifier: MIT

// Package activity is the page that says what changed, who did it, and takes it back. page.go holds
// the page, look.go what its address asks for, list.go the changes by day, panel.go the drawer with
// change.go and undo.go in it, words.go how a change is put into words, and copy.go the wording.
package activity

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// history is the page while it is open.
type history struct {
	area   activity.API
	rc     *router.Context
	data   *design.Data[activity.Page]
	opened *design.Data[opened]
	do     *design.Command
	// changed is set when an undo was refused because the plan was no longer the one shown.
	changed *rx.Signal[bool]
	// pointed is the day somebody points at in the time line or in the list.
	pointed *rx.Signal[string]
}

// restorePoints is where a whole earlier state of the household can be brought back.
const restorePoints = "/settings?view=data"

// Page returns the page on the activity area.
func Page(area activity.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &history{area: area, rc: rc, do: design.NewCommand(ctx), changed: rx.New(false), pointed: rx.New("")}
		p.data = design.ReadBy(ctx, viewAt(rc), area.Page)
		p.opened = design.ReadBy(ctx, panelAt(rc), p.load)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title: kit.Msg("web.activity.title"),
				Scope: func(ctx context.Context) h.Node {
					return design.MemberFilter(ctx, rc, design.Field(p.data, members))
				},
				More: []widgets.MenuEntry{{ID: "restore", Label: kit.Msg("web.activity.restore"), OnSelect: func() { rc.Navigate(restorePoints) }}},
				ViewOnly: func(t *rx.Track) bool {
					page, ok := p.data.Get(t)
					return ok && !page.CanEdit
				},
				Opening: func(t *rx.Track) *design.Opening {
					page, _ := p.data.Get(t)
					return opening(ctx, page)
				},
				Body: p.body,
			}),
			p.drawer(ctx),
		)
	}
}

func members(page activity.Page) []design.MemberChoice {
	out := make([]design.MemberChoice, len(page.Members))
	for i, member := range page.Members {
		out[i] = design.MemberChoice{ID: member.ID, Name: member.Name}
	}
	return out
}

func (p *history) body(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[activity.Page]{
		Data: p.data, Lines: 8,
		Empty: func(page activity.Page) bool { return !page.Partial && page.Opening.Case == activity.Empty },
		EmptyView: &widgets.EmptyOpts{
			Title: kit.Msg("web.activity.empty.title"), Text: kit.Msg("web.activity.empty.text"), HeadingLevel: 2,
		},
		View: func(ctx context.Context, page rx.Getter[activity.Page]) h.Node {
			return design.Stacked(ctx,
				func(ctx context.Context) h.Node { return p.strip(ctx, page) },
				func(ctx context.Context) h.Node {
					return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
						func(ctx context.Context) h.Node { return p.filters(ctx, page) }, func(ctx context.Context) h.Node { return p.list(ctx, page) },
					}})
				})
		},
	})
}

// opening says what happened today, or when something last did.
func opening(ctx context.Context, page activity.Page) *design.Opening {
	if page.Partial {
		return &design.Opening{Answer: []design.Sentence{design.Say("web.activity.preparing")}}
	}
	o := page.Opening
	day := design.Word("day", design.Day(ctx, o.LastDay, page.Today))
	who := design.Word("name", o.Person.Name)
	count := design.Figure("number", design.Decimal(int64(o.Count), 0), design.Plain)
	mine := design.Figure("mine", design.Decimal(int64(o.Mine), 0), design.Plain)
	you := func(key string) string {
		if o.Person.You {
			return key + ".you"
		}
		return key
	}
	var said design.Sentence
	switch o.Case {
	case activity.OnlyYou:
		said = design.SayCount("web.activity.answer.you", o.Count, count)
	case activity.OnlyOne:
		said = design.SayCount("web.activity.answer.one", o.Count, count, who)
	case activity.Mixed:
		said = design.SayCount("web.activity.answer.mixed", o.Count, count, mine)
	case activity.Others:
		said = design.SayCount("web.activity.answer.others", o.Count, count)
	case activity.Unsigned:
		said = design.SayCount("web.activity.answer.unsigned", o.Count, count)
	case activity.Quiet:
		said = design.Say("web.activity.answer.quiet", day)
		if o.Person.ID != "" {
			said = design.Say(you("web.activity.answer.quietOne"), day, who)
		}
	case activity.OneRecord:
		said = design.SayCount("web.activity.answer.record", o.Count, count, design.Word("record", o.Record), day)
	case activity.Never:
		said = design.Say("web.activity.answer.nothing")
		switch {
		case o.Person.ID != "":
			said = design.Say(you("web.activity.answer.never"), who)
		case o.Record != "":
			said = design.Say("web.activity.answer.neverRecord", design.Word("record", o.Record))
		}
	default:
		return nil
	}
	out := &design.Opening{Answer: []design.Sentence{said}}
	if o.Case == activity.OneRecord || o.Case == activity.Never && o.Person.ID == "" {
		out.Links = []widgets.Action{{ID: "all", Label: kit.Msg("web.activity.answer.all"), Href: "/activity"}}
	}
	return out
}
