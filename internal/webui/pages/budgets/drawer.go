// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"errors"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// record is what the open drawer shows, with what it was loaded for. A panel fills in only what it
// needs.
type record struct {
	asked
	why     budgets.Why
	choices budgets.Choices
	usual   *money.Money
	offer   budgets.CoverOffer

	proposal budgets.Proposal
	closing  budgets.Closing
	leftover budgets.Leftover
	rules    budgets.Rules
	classes  []budgets.CategoryClass
	// err says why there is nothing to show.
	err error
}

func (p *plan) record(ctx context.Context, want asked) (record, error) {
	at := want.panel
	out := record{asked: want}
	switch {
	case !at.open(), at.plain(): // the page has it already
	case at.adds():
		if out.choices, out.err = p.area.Choices(ctx); out.err == nil && at.category != "" {
			out.usual, out.err = p.area.Usual(ctx, budgets.UsualAsk{CategoryIDs: []string{at.category}, Period: budgets.Monthly, Day: want.day})
		}
	case at.verb == openVerb && slices.Contains(chores, at.id):
		out.err = p.chore(ctx, &out)
	case at.verb == coverVerb && at.id == everyID:
		out.offer, out.err = p.area.CoverOffer(ctx, budgets.CoverAsk{Day: want.day, MemberID: want.member, PoolOnly: at.from == fromPool})
	default:
		if out.why, out.err = p.area.Why(ctx, at.id, want.day); out.err != nil {
			return out, nil
		}
		switch {
		case at.verb == editVerb:
			out.choices, out.err = p.area.Choices(ctx)
		case at.verb == coverVerb && !out.why.Line.Saving:
			out.offer, out.err = p.area.CoverOffer(ctx, budgets.CoverAsk{Day: want.day, MemberID: want.member, To: map[string]money.Money{at.id: {}}, PoolOnly: at.from == fromPool})
		}
	}
	return out, nil
}

// chore loads what a drawer needs that is not about one budget.
func (p *plan) chore(ctx context.Context, out *record) (err error) {
	switch out.panel.id {
	case planID:
		out.proposal, err = p.area.Proposal(ctx, budgets.PlanAsk{Day: out.day, MemberID: out.member, Start: p.startOf()})
	case closeID:
		if out.closing, err = p.area.Closing(ctx, out.day, out.member); err == nil {
			out.leftover, err = p.area.Leftover(ctx, out.member)
		}
	case rulesID:
		out.rules, err = p.area.Rules(ctx)
	case classesID:
		out.classes, err = p.area.Classes(ctx)
	}
	return err
}

// follow returns what the drawer shows, as it changes. The drawer slides out after its panel has
// left the address, and keeps what it showed until then.
func (p *plan) follow(ctx context.Context) rx.Getter[record] {
	at := p.opened.Peek().panel
	return p.opened.Follow(ctx, func(r record) bool { return r.panel == at && r.err == nil })
}

// drawer shows what the address opens. When one drawer follows another, the first stays until the
// second has loaded.
func (p *plan) drawer(ctx context.Context) h.Node {
	rt := design.Use(ctx)
	keptForm, warned := rx.New(""), rx.New("")
	drawerState := func(t *rx.Track) (panel, string, bool) { return p.drawerState(t) }
	p.watchViewerForm(ctx, rt, drawerState, keptForm, warned)
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return pureDrawerKey(drawerState, keptForm.Get)(t) },
		Ready: p.data.Ready,
		Close: p.close,
		Title: func(key string) kit.Text { return p.drawerTitle(ctx, panelOf(key)) },
		Body: func(ctx context.Context, key string, _ func()) h.Node {
			at := panelOf(key)
			viewOnly := func(t *rx.Track) bool {
				page, ok := p.data.Get(t)
				return at.changes() && ok && !page.CanEdit
			}
			notice := h.If(viewOnly, func(ctx context.Context) h.Node {
				return h.P(h.Role("status"), h.Text(func(t *rx.Track) string {
					design.Tongue(ctx)(t)
					return rt.Problem(kernel.ErrForbidden)
				}))
			})
			var body h.Node
			switch at.id {
			case savingID:
				body = p.savings(ctx)
			case everydayID:
				body = p.everyday(ctx)
			case adjustID:
				body = p.adjusting(ctx, p.asked(rx.Untracked()))
			default:
				now := p.opened.Follow(ctx, func(r record) bool { return r.panel.key() == key })
				body = design.Anew(ctx, now, alike, p.opens)
			}
			return h.Fragment(notice, body)
		},
	})
}

func (p *plan) drawerState(t *rx.Track) (panel, string, bool) {
	now := p.asked(t).panel
	page, ok := p.data.Get(t)
	canEdit := p.canEdit()
	if ok {
		canEdit = page.CanEdit
	}
	key := now.key()
	if now.open() && !now.plain() {
		loaded, _ := p.opened.Get(t)
		key = loaded.panel.key()
	}
	return now, key, canEdit
}

func (p *plan) watchViewerForm(ctx context.Context, rt *design.Runtime, state func(*rx.Track) (panel, string, bool), keptForm, warned *rx.Signal[string]) {
	closeClean := func(now panel) {
		rx.After(ctx, 0, func() {
			if cur := p.asked(rx.Untracked()).panel; cur == now && !p.canEdit() && !rt.Unsaved() {
				if warned.Peek() != now.key() {
					warned.Set(now.key())
					rt.Toasts.Show(widgets.Toast{ID: "view-only", Text: kit.Fn(func(t *rx.Track) string {
						design.Tongue(ctx)(t)
						return rt.Problem(kernel.ErrForbidden)
					})})
				}
				p.close()
			}
		})
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, key, canEdit := state(t)
		if now.open() && now.changes() && !canEdit {
			if rt.Unsaved() {
				if keptForm.Peek() != key {
					keptForm.Set(key)
				}
				return
			}
			if keptForm.Peek() == key && key != "" {
				return
			}
			if keptForm.Peek() != "" {
				keptForm.Set("")
			}
			closeClean(now)
			return
		}
		if keptForm.Peek() != "" {
			keptForm.Set("")
		}
	})
}

// pureDrawerKey reads the current drawer state and any dirty form kept open across a viewer switch
// without mutating page state, so clicks and watchers may call it concurrently.
func pureDrawerKey(state func(*rx.Track) (panel, string, bool), kept func(*rx.Track) string) rx.Getter[string] {
	return func(t *rx.Track) string {
		now, key, canEdit := state(t)
		if now.open() && now.changes() && !canEdit {
			if held := kept(t); held == key && key != "" {
				return key
			}
			return ""
		}
		return key
	}
}

// alike reports two answers for which a drawer that is open is not drawn again: what is read keeps up by itself.
func alike(a, b record) bool {
	forms := a.panel.adds() || a.panel.verb == editVerb || a.panel.verb == coverVerb
	empty := len(a.proposal.Rows) == 0 && len(b.proposal.Rows) == 0
	return design.StillThere(a.err, b.err) && empty == (len(a.proposal.Rows) == 0 || len(b.proposal.Rows) == 0) && (!forms || design.Same(a, b))
}

// opens is what the drawer shows of an answer.
func (p *plan) opens(ctx context.Context, loaded record) h.Node {
	switch at := loaded.panel; {
	case errors.Is(loaded.err, kernel.ErrNotFound):
		return design.Gone(ctx, p.close)
	case loaded.err != nil:
		return design.LoadFailed(ctx, loaded.err, p.opened.Reload)
	case at.id == planID:
		return p.planning(ctx, loaded)
	case at.id == closeID:
		return p.closing(ctx)
	case at.id == rulesID:
		return p.rules(ctx)
	case at.id == classesID:
		return p.classes(ctx)
	case at.adds():
		return p.adding(ctx, loaded)
	case at.verb == editVerb:
		return p.editing(ctx, loaded)
	case at.verb == coverVerb:
		return p.moving(ctx, loaded)
	}
	return p.budget(ctx)
}

func (p *plan) drawerTitle(ctx context.Context, at panel) kit.Text {
	month := i18n.Str("month", design.Month(p.view(rx.Untracked()).From))
	switch {
	case at.id == planID:
		return kit.Msg("web.budgets.next.title", month)
	case at.id == closeID:
		return kit.Msg("web.budgets.more.close", month)
	case at.id == adjustID:
		return kit.Msg("web.budgets.more.all")
	case at.id == rulesID:
		return kit.Msg("web.budgets.more.rules")
	case at.id == classesID:
		return kit.Msg("web.budgets.classes.title")
	case at.adds():
		return kit.Msg("web.budgets.add")
	case at.id == savingID:
		return kit.Msg("web.budgets.save.title")
	case at.id == everydayID:
		return kit.Msg("web.budgets.flex.title")
	case at.verb == editVerb:
		return kit.Msg("web.budgets.form.edit")
	case at.verb == coverVerb && at.id == everyID:
		return kit.Msg("web.budgets.move.all")
	case at.verb == coverVerb:
		return kit.Fn(func(t *rx.Track) string {
			if loaded, _ := p.opened.Get(t); loaded.panel == at && loaded.why.Line.Name != "" {
				return i18n.T(ctx, "web.budgets.move.title", design.Named("budget", loaded.why.Line.Name))
			}
			return kit.Msg("web.budgets.row.move").Getter(ctx)(t)
		})
	}
	return kit.Fn(func(t *rx.Track) string {
		if loaded, _ := p.opened.Get(t); loaded.panel == at && loaded.why.Line.Name != "" {
			return loaded.why.Line.Name
		}
		return kit.Msg("web.budgets.budget").Getter(ctx)(t)
	})
}
