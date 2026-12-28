// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// record is what the open drawer shows, with the panel it was loaded for. A panel fills in only what
// it needs.
type record struct {
	panel        panel
	goal         goals.Goal
	asidePreview []goals.AccountAfter
	choices      goals.Choices
	proposal     goals.Proposal
	order        []goals.Ordered
	roundUps     goals.RoundUps
	// edits says that this person may change the goals.
	edits bool
	// err says why there is nothing to show.
	err error
}

func (p *page) record(ctx context.Context, at panel) (record, error) {
	out := record{panel: at}
	if at.goal() {
		out.goal, out.err = p.area.Goal(ctx, at.id)
	}
	if out.err != nil {
		return out, nil
	}
	switch {
	case at.verb == asideVerb && out.goal.CanEdit:
		out.asidePreview, _ = p.area.PreviewSetAside(ctx, asideAsk("", out.goal, initialAsideDraft(out.goal, at.place)))
	case at.verb == editVerb, at.id == design.OpenNew:
		out.choices, out.err = p.area.Choices(ctx)
	case at.verb != design.OpenKey:
	case at.id == asideID:
		out.proposal, out.err = p.area.Proposal(ctx, goals.ProposalAsk{ID: kernel.NewID(), MemberID: p.look(rx.Untracked()).view.MemberID})
	case at.id == orderID:
		out.order, out.err = p.area.Order(ctx, nil)
	case at.id == roundUpsID:
		out.roundUps, out.err = p.area.RoundUps(ctx)
	}
	return out, nil
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has
// left the address, and keeps what it showed until then.
func (p *page) follow(ctx context.Context) rx.Getter[record] {
	at := p.opened.Peek().panel
	return p.opened.Follow(ctx, func(r record) bool { return r.panel == at && r.err == nil })
}

// drawer shows a goal, a form or a list. When one follows another, the first stays until the second
// has loaded.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if panelAt(p.rc, t) == (panel{}) {
				return ""
			}
			loaded, _ := p.opened.Get(t)
			return loaded.panel.key()
		},
		Ready: p.data.Ready,
		Close: func() { p.done(panelAt(p.rc, rx.Untracked()))() },
		Title: func(key string) kit.Text { return p.title(ctx, panelOf(key)) },
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			opened := p.opened.Follow(ctx, func(r record) bool { return r.panel.key() == key })
			now := func(t *rx.Track) record {
				out := opened(t)
				page, _ := p.data.Get(t)
				out.edits = page.CanEdit
				return out
			}
			return design.Anew(ctx, now, alike, func(ctx context.Context, loaded record) h.Node {
				switch {
				case errors.Is(loaded.err, kernel.ErrNotFound):
					return design.Gone(ctx, p.close)
				case loaded.err != nil:
					return p.failed(ctx, loaded.err)
				}
				return p.shown(ctx, loaded)
			})
		},
	})
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by itself.
func alike(a, b record) bool {
	if !design.StillThere(a.err, b.err) || a.edits != b.edits || a.goal.CanEdit != b.goal.CanEdit {
		return false
	}
	if at := a.panel; at.verb == photoVerb || at.verb == design.OpenKey && (at.goal() || at.id == orderID || at.id == roundUpsID) {
		return true
	}
	a.proposal.Plan.ID, b.proposal.Plan.ID = "", "" // each answer has its own
	return design.Same(a, b)
}

// shown draws a panel. Somebody who may only look sees the goal instead of a form about it.
func (p *page) shown(ctx context.Context, open record) h.Node {
	at := open.panel
	if at.verb == design.OpenKey && at.goal() || at.goal() && !open.goal.CanEdit {
		return p.goal(ctx)
	}
	if !at.goal() && !open.edits {
		return p.onlyLooks(ctx)
	}
	switch {
	case at.verb == editVerb && open.goal.Bill != nil, at.goal() && open.goal.Pays != nil && (at.verb == asideVerb || at.verb == takeVerb || at.verb == locateVerb):
		return p.goal(ctx)
	case at.verb == editVerb:
		return p.editing(ctx, open)
	case at.verb == asideVerb:
		return p.settingAside(ctx, open)
	case at.verb == takeVerb:
		return p.takingOut(ctx, open)
	case at.verb == locateVerb:
		return p.locating(ctx, open)
	case at.verb == pauseVerb:
		return p.pausing(ctx, open)
	case at.verb == photoVerb && p.read != nil:
		return p.photographing(ctx, open)
	case at.verb == photoVerb:
		return p.goal(ctx)
	case at.id == design.OpenNew:
		return p.adding(ctx, open)
	case at.id == asideID:
		return p.month(ctx, open.proposal)
	case at.id == orderID:
		return p.ordering(ctx, open.order)
	}
	return p.roundUps(ctx)
}

func (p *page) title(ctx context.Context, at panel) kit.Text {
	if at.verb == design.OpenKey && !at.goal() {
		return kit.Msg("web.goals.title." + at.id)
	}
	key := map[string]string{editVerb: "form.edit", asideVerb: "aside.title", takeVerb: "take.title", locateVerb: "locate.title", pauseVerb: "pause.title", photoVerb: "photo.title"}[at.verb]
	return kit.Fn(func(t *rx.Track) string {
		loaded, _ := p.opened.Get(t)
		switch {
		case loaded.panel != at || loaded.goal.Name == "":
			if at.verb == editVerb {
				return i18n.T(ctx, "web.goals.form.edit")
			}
			return i18n.T(ctx, "web.goals.goal")
		case key == "" || !loaded.goal.CanEdit:
			return loaded.goal.Name
		}
		return i18n.T(ctx, "web.goals."+key, with("goal", loaded.goal.Name))
	})
}

func (p *page) failed(ctx context.Context, err error) h.Node {
	return design.Notice(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: p.opened.Reload}},
	})
}

// onlyLooks stands in for a form that somebody who may only look has followed a link to.
func (p *page) onlyLooks(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx),
		Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: p.close}},
	})
}
