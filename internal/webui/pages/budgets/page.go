// SPDX-License-Identifier: MIT

// Package budgets is the page that says what is left to spend. page.go holds the page, look.go
// what its address asks for, answer.go what it says first, list.go the budgets, flex.go the method
// with one amount, plan.go the panel that compares the plan with the income, and savings.go the
// saving accounts. drawer.go holds what opens beside them: one budget in budget.go, its form in
// form.go and fields.go, and moving money in move.go. planning.go plans a month, closing.go ends one,
// adjust.go changes all amounts, rules.go says how the household budgets, and year.go shows twelve
// months side by side. The copy files hold the wording.
package budgets

import (
	"context"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// plan is the page while it is open.
type plan struct {
	area   budgets.API
	rc     *router.Context
	kernel *kernel.Kernel
	// today is the day everything on the page was worked out on.
	today  rx.Getter[time.Time]
	data   *design.Data[budgets.Page]
	opened *design.Data[record]
	whole  *design.Data[budgets.Year]
	do     *design.Command
	// wayBack leads from a form to the drawer it was opened from.
	wayBack *design.WayBack
	// planFrom is the address before Plan <next month> changed ?month=.
	planFrom string
	// lastMonth remembers the active month when switching to Year view so returning restores it.
	lastMonth time.Time
	// seenCategories remembers category IDs offered in forms so a deleted ID never becomes a new category name.
	// Guarded by seenMu because form rendering updates it while usualHintField reads it in a background fetch.
	seenMu         sync.RWMutex
	seenCategories map[string]bool
	wide           rx.Getter[bool]
}

func (p *plan) rememberCategories(cats []budgets.CategoryChoice) {
	p.seenMu.Lock()
	defer p.seenMu.Unlock()
	if p.seenCategories == nil {
		return
	}
	for _, c := range cats {
		p.seenCategories[c.ID] = true
	}
}

func (p *plan) sawCategory(id string) bool {
	if p == nil {
		return false
	}
	p.seenMu.RLock()
	defer p.seenMu.RUnlock()
	return p.seenCategories[id]
}

// Page returns the page on the budgets area.
func Page(area budgets.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &plan{area: area, rc: rc, kernel: design.Use(ctx).Kernel, today: design.Use(ctx).Today, do: design.NewCommand(ctx), seenCategories: map[string]bool{}, wide: design.WideSplit(ctx)}
		p.data = design.ReadBy(ctx, p.view, area.Page)
		p.opened = design.ReadBy(ctx, p.asked, p.record)
		p.whole = design.ReadBy(ctx, p.yearAsked, p.loadYear)
		p.wayBack = design.NewWayBack(ctx, rc, drawerKind)
		add := panel{verb: openVerb, id: design.OpenNew}
		// With one amount for everything there is nothing to add: the page has the way to change it.
		adds := func(t *rx.Track) bool { page, ok := p.data.Get(t); return ok && page.CanEdit && page.Pool == nil }
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if adds(rx.Untracked()) && !p.asked(rx.Untracked()).panel.open() {
						p.open(add)
					}
				}},
				Title: kit.Msg("web.budgets.title"),
				Scope: p.scope,
				Main:  &widgets.Action{ID: "add", Label: kit.Msg("web.budgets.add"), Href: add.href()},
				// Without budgets the empty view offers it.
				MainWhen: func(t *rx.Track) bool { page, _ := p.data.Get(t); return adds(t) && len(page.Budgets) > 0 },
				ViewOnly: func(t *rx.Track) bool { page, ok := p.data.Get(t); return ok && !page.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { return p.opening(ctx, t) },
				MoreFn:   func(t *rx.Track) []widgets.MenuEntry { return p.monthly(t) },
				Body:     func(context.Context) h.Node { return h.IfElse(p.yearly, p.year, p.month) },
			}),
			p.drawer(ctx),
		)
	}
}

func (p *plan) canEdit() bool { return p.kernel.Allows(kernel.EditRecords) }

// oneAmount reports that one amount for all everyday spending is the budget. The others are then on no page.
func (p *plan) oneAmount(t *rx.Track) bool { page, _ := p.data.Get(t); return page.Pool != nil }

// monthly is what people do once a month or less.
func (p *plan) monthly(t *rx.Track) []widgets.MenuEntry {
	page, ok := p.data.Get(t)
	if !ok || !page.CanEdit {
		return nil
	}
	from := p.view(t).From
	next := from.AddDate(0, 1, 0) // from is the first of a month
	entry := func(id string, label kit.Text) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: label, OnSelect: func() { p.open(panel{verb: openVerb, id: id}) }}
	}
	rules := entry(rulesID, kit.Msg("web.budgets.more.rules"))
	if page.Pool != nil || len(page.Budgets) == 0 {
		return []widgets.MenuEntry{rules}
	}
	planning := entry(planID, kit.Msg("web.budgets.next.title", i18n.Str("month", design.Month(next))))
	planning.OnSelect = func() { p.planFor(next) }
	return []widgets.MenuEntry{
		planning, entry(closeID, kit.Msg("web.budgets.more.close", i18n.Str("month", design.Month(from)))),
		entry(adjustID, kit.Msg("web.budgets.more.all")), rules,
	}
}

func (p *plan) opening(ctx context.Context, t *rx.Track) *design.Opening {
	// The months to step through stand below the answer of a wide page, and stay there while it is read.
	waiting := &design.Opening{Pending: true}
	if p.yearly(t) {
		year, ok := p.whole.Get(t)
		if !ok {
			if p.whole.Err(t) != nil {
				return nil
			}
			return waiting
		}
		out := yearAnswer(ctx, year)
		if out != nil {
			out.Subject = "year:" + p.rc.Query(t, design.MemberKey)
		}
		return out
	}
	page, ok := p.data.Get(t)
	if !ok {
		if p.data.Err(t) != nil {
			return nil
		}
		return waiting
	}
	return p.answer(ctx, page)
}

// bare reports a household without any budget, as far as the page can tell. Another month, a year or one
// member can be empty as well, but then there is a way back to need.
func (p *plan) bare(t *rx.Track) bool {
	page, _ := p.data.Get(t)
	return page.Phase == budgets.Current && len(page.Budgets) == 0 && page.StartsOn.IsZero() && page.Pool == nil && !p.yearly(t) && p.view(t).MemberID == ""
}

// scope steps through the months or years and chooses whose budgets to see. Without budgets there is
// nothing to choose from.
func (p *plan) scope(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return !p.bare(t) }, p.scopes)
}

func (p *plan) scopes(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, AlignItems: widgets.AlignItemsCenter, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.IfElse(p.yearly, func(ctx context.Context) h.Node { return design.Period(ctx, p.rc, p.years()) },
				func(ctx context.Context) h.Node { return design.Period(ctx, p.rc, p.period()) })
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return !p.oneAmount(t) }, p.views)
		},
		func(ctx context.Context) h.Node { return design.MemberFilter(ctx, p.rc, design.Field(p.data, members)) },
	}})
}

func members(page budgets.Page) []design.MemberChoice {
	out := make([]design.MemberChoice, len(page.Members))
	for i, member := range page.Members {
		out[i] = design.MemberChoice(member)
	}
	return out
}

// month is the evidence for one month.
func (p *plan) month(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[budgets.Page]{Data: p.data, Lines: 8, View: func(ctx context.Context, page rx.Getter[budgets.Page]) h.Node {
		flex := func(t *rx.Track) bool { return page(t).Pool != nil }
		// The budgets come first. The browser gets a turn before what no budget counts and the plan, so
		// that a tap does not wait until all of it is drawn.
		stage := design.NewStage(ctx, design.StageOptions{Initial: 1})
		return h.Fragment(stage.Listeners(), h.IfElse(flex,
			func(ctx context.Context) h.Node {
				return stack(ctx,
					func(ctx context.Context) h.Node { return p.flex(ctx, page) },
					func(ctx context.Context) h.Node { return p.overflowPool(ctx, page) },
					func(context.Context) h.Node { return notCounted(page) })
			},
			func(ctx context.Context) h.Node {
				return stack(ctx,
					func(ctx context.Context) h.Node { return p.evidence(ctx, page) },
					func(ctx context.Context) h.Node { return p.overflowPool(ctx, page) },
					func(ctx context.Context) h.Node {
						return stage.Wrap(ctx, 1, 0, func(ctx context.Context) h.Node { return p.around(ctx, page) })
					},
					func(ctx context.Context) h.Node {
						return stage.Wrap(ctx, 1, 0, func(context.Context) h.Node { return notCounted(page) })
					})
			}))
	}})
}

// notCounted says how often a balance was corrected, and by how much, because that is neither income nor
// spending and stands nowhere else on the page.
func notCounted(page rx.Getter[budgets.Page]) h.Node {
	some := func(t *rx.Track) bool { return page(t).Corrected > 0 }
	return h.If(some, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.apart"), Title: kit.Msg("web.budgets.apart"), Rows: func(t *rx.Track) []design.Row {
			now := page(t)
			title := design.Plural(ctx, "web.budgets.apart.corrected", now.Corrected)
			return []design.Row{{ID: "corrected", Title: title, Total: &now.CorrectedAmount, Signed: true}}
		}})
	})
}

// stack puts parts of the page under each other.
func stack(ctx context.Context, parts ...func(context.Context) h.Node) h.Node {
	return design.Stacked(ctx, parts...)
}
