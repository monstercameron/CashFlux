// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func billHref(id string) string { return "/recurring?" + url.Values{design.OpenKey: {id}}.Encode() }

func linkTo(path, key, id string) string { return path + "?" + url.Values{key: {id}}.Encode() }

// buttons decides which actions a goal has. While it stays the same the drawer is only updated.
type buttons struct {
	measure         goals.Measure
	standing        goals.Standing
	edit, bill, has bool
	photo           bool
	// debt is the account of the debt it pays off. Nothing is set aside for such a goal.
	debt string
}

func buttonsOf(g goals.Goal) buttons {
	out := buttons{measure: g.Measure, standing: g.Standing, edit: g.CanEdit, bill: g.Bill != nil, has: len(g.Places) > 0, photo: g.PhotoID != ""}
	if g.Pays != nil {
		out.debt, out.has = g.Pays.AccountID, false
	}
	return out
}

// goal is one goal to read: how far it is, what can be done with it, and what is known about it.
func (p *page) goal(ctx context.Context) h.Node {
	open := p.follow(ctx)
	now := func(t *rx.Track) goals.Goal { return open(t).goal }
	return h.Key(func(t *rx.Track) buttons { return buttonsOf(now(t)) }, func(ctx context.Context, can buttons) h.Node {
		o := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return p.stands(ctx, now(t)) },
			Attention: func(t *rx.Track) []design.Attention {
				g := now(t)
				if g.Concern == nil {
					return nil
				}
				need := p.concern(ctx, goals.Page{Today: g.Today, CanEdit: g.CanEdit}, *g.Concern)
				if g.Concern.Kind == goals.ConcernBehind && g.Bills != nil {
					need.Text.Key = "web.goals.need.another" // besides what the bills bring
				}
				return []design.Attention{need}
			},
			Sections: p.sections(ctx, now), Close: p.close,
		}
		if can.edit {
			o.Main, o.Actions = p.mainOf(ctx, now(rx.Untracked()), can)
			o.More = p.rare(ctx, now, can)
		}
		return design.Record(ctx, o)
	})
}

// mainOf is the one thing to do with a goal, and beside it the way to change it.
func (p *page) mainOf(ctx context.Context, g goals.Goal, can buttons) (main *widgets.Action, others []widgets.Action) {
	button := func(id, key string, do func()) *widgets.Action {
		return &widgets.Action{ID: id + "-goal", Label: kit.Msg("web.goals." + key), OnClick: do}
	}
	switch {
	case can.standing == goals.Finished:
		return button("reopen", "reopen", func() {
			p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.Reopen(ctx, g.ID) }, kit.Msg("web.goals.reopened", with("goal", g.Name)))
		}), nil
	case can.standing == goals.Reached:
		main = button("finish", "finish", func() { p.finish(ctx, g) })
	case can.debt != "":
		main = &widgets.Action{ID: "pay-goal", Label: kit.Msg("web.goals.pay"), Href: payHref(can.debt)}
	case can.measure == goals.Money:
		main = button("aside", "aside", func() { p.show(panel{verb: asideVerb, id: g.ID}) })
	case can.measure == goals.Once:
		main = button("done", "done", func() { p.setDone(g.Row, true) })
	case can.measure == goals.Checks:
		main = button("check", "check", func() { p.checkIn(g.ID) })
	default:
		main = &widgets.Action{ID: "todo-goal", Label: kit.Msg("web.goals.todo"), Href: linkTo("/todo", "goal", g.ID) + "&open=new"}
	}
	if can.bill {
		return main, []widgets.Action{{ID: "bill-goal", Label: kit.Msg("web.goals.open.toBill"), Href: billHref(g.Bill.ID)}}
	}
	return main, []widgets.Action{*button("edit", "edit", func() { p.show(panel{verb: editVerb, id: g.ID}) })}
}

// rare is what people do with a goal once in a while.
func (p *page) rare(ctx context.Context, now rx.Getter[goals.Goal], can buttons) []widgets.MenuEntry {
	g := now(rx.Untracked())
	var out []widgets.MenuEntry
	add := func(when bool, id string, do func()) {
		if when {
			out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.goals." + id), OnSelect: do})
		}
	}
	finished, saves := can.standing == goals.Finished, can.measure == goals.Money
	add(saves && can.debt == "" && !finished && can.standing == goals.Reached, "aside", func() { p.show(panel{verb: asideVerb, id: g.ID}) })
	add(saves && !finished && can.has, "take", func() { p.show(panel{verb: takeVerb, id: g.ID}) })
	add(can.standing == goals.Paused, "resume", func() {
		p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.Resume(ctx, g.ID) }, kit.Msg("web.goals.resumed", with("goal", g.Name)))
	})
	add(saves && !finished && can.standing != goals.Paused && can.standing != goals.Reached, "pause", func() { p.show(panel{verb: pauseVerb, id: g.ID}) })
	add(!finished && can.standing != goals.Reached, "finish", func() { p.finish(ctx, g) })
	if !finished {
		out = append(out, widgets.MenuEntry{Separator: true})
		add(can.measure != goals.Steps, "todo", func() { p.rc.Navigate(linkTo("/todo", "goal", g.ID) + "&open=new") })
		add(true, "ask", func() { p.rc.Navigate(linkTo("/assistant", "about", "goal:"+g.ID)) })
	}
	if p.read != nil {
		out = append(out, widgets.MenuEntry{Separator: true})
		add(!can.photo, "photo.add", func() { p.show(panel{verb: photoVerb, id: g.ID}) })
		add(can.photo, "photo.change", func() { p.show(panel{verb: photoVerb, id: g.ID}) })
		add(can.photo, "photo.remove", func() { p.dropPhoto(g) })
	}
	if !can.bill {
		out = append(out, widgets.MenuEntry{Separator: true})
		add(true, "remove", func() {
			p.putAway(ctx, g, p.area.Remove, "web.goals.removed")
		})
	}
	return out
}

func (p *page) finish(ctx context.Context, g goals.Goal) {
	p.putAway(ctx, g, p.area.Finish, "web.goals.finish.done")
}

// putAway finishes or removes a goal, says what is free again and closes its drawer.
func (p *page) putAway(ctx context.Context, g goals.Goal, do func(context.Context, string) (goals.Freed, error), said string) {
	p.freeing(ctx, func(ctx context.Context) (goals.Freed, error) { return do(ctx, g.ID) }, said, func(kernel.Receipt) { p.close() }, with("goal", g.Name))
}
