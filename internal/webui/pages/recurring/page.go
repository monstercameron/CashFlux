// SPDX-License-Identifier: MIT

// Package recurring is the page that says what is about to leave the accounts and whether the money
// will be there. page.go holds the page, look.go what its address asks for, answer.go what it says
// first, cash.go the picture below it, day.go one day of that, try.go and slider.go a payment on
// another day, and move.go what puts it there. ahead.go, calendar.go and items.go are its three views,
// dues.go a row of the first two, commands.go what a press does, and drawer.go which drawer is open.
// record.go is the one that reads an item, form.go and pay.go those that ask for something, check.go
// and price.go what the app noticed, and sums.go what explains.
package recurring

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/scheduler"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area    recurring.API
	rc      *router.Context
	look    rx.Getter[look]
	data    *design.Data[sheet]
	review  *design.Data[recurring.Review]
	choices *design.Data[recurring.Choices]
	opened  *design.Data[record]
	do      *design.Command
	// folded holds the groups a person closed or opened, by whether they are closed now.
	folded *rx.Signal[map[string]bool]
	// whole holds the stretches that show all their rows.
	whole *rx.Signal[map[string]bool]
	trial *trial
	// pointed is the day somebody points at, in the picture or in a list.
	pointed *rx.Signal[string]
}

// sheet is what the kernel returned, with what it was asked for. While another month loads, the
// page keeps showing the one before.
type sheet struct {
	look look
	recurring.Page
}

// Page returns the page on the recurring area.
func Page(area recurring.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		always := func(_, _ map[string]bool) bool { return false }
		p := &page{area: area, rc: rc, do: design.NewCommand(ctx), folded: rx.NewEqual(map[string]bool{}, always), whole: rx.NewEqual(map[string]bool{}, always), pointed: rx.New("")}
		p.look = lookAt(rc, design.Use(ctx).Kernel.Today)
		p.data = design.ReadBy(ctx, p.look, func(ctx context.Context, asked look) (sheet, error) {
			view := asked.view()
			view.SkipReview = true
			view.SkipGroups = asked.layout != allView
			view.SkipAgenda = asked.layout != calendarView
			out, err := area.Page(ctx, view)
			return sheet{asked, out}, err
		})
		// Defer Review and Choices until after first paint on browser builds so full-ledger
		// discovery never blocks the initial render; load immediately for direct drawer links.
		stage := design.NewStage(ctx, design.StageOptions{Initial: 0})
		deferred := stage.Ready(0)
		panelNow := panelAt(rc)
		showsReview := func(t *rx.Track) bool {
			at := panelNow(t)
			return at == (panel{openVerb, checkID}) || at.verb == foundVerb || at.verb == priceVerb
		}
		needReview := func(t *rx.Track) bool { return deferred(t) || showsReview(t) }
		p.review = design.ReadBy(ctx, needReview, func(ctx context.Context, load bool) (recurring.Review, error) {
			if !load {
				return recurring.Review{}, nil
			}
			if err := afterTheAnswer(ctx, showsReview); err != nil {
				return recurring.Review{}, err
			}
			return area.Review(ctx)
		})
		showsChoices := func(t *rx.Track) bool {
			at := panelNow(t)
			return at.adds() || at.verb == editVerb || at.verb == payVerb
		}
		needChoices := func(t *rx.Track) bool { return deferred(t) || showsChoices(t) }
		p.choices = design.ReadBy(ctx, needChoices, func(ctx context.Context, load bool) (recurring.Choices, error) {
			if !load {
				return recurring.Choices{}, nil
			}
			if err := afterTheAnswer(ctx, showsChoices); err != nil {
				return recurring.Choices{}, err
			}
			return area.Choices(ctx)
		})
		p.opened = design.ReadBy(ctx, panelNow, p.record)
		p.trial = p.tries(ctx)
		add := widgets.Action{ID: "add", Label: kit.Msg("web.recurring.add"), Href: panel{openVerb, design.OpenNew}.href()}
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if p.data.Peek().CanEdit && panelAt(rc)(rx.Untracked()) == (panel{}) {
						p.open(panel{openVerb, design.OpenNew})
					}
				}},
				Title: kit.Msg("web.recurring.title"),
				Main:  &add,
				// An empty page has the same button in its middle.
				MainWhen: design.Field(p.data, func(s sheet) bool { return s.CanEdit && !s.Empty }),
				MoreFn:   design.Field(p.data, func(s sheet) []widgets.MenuEntry { return p.more(ctx, s) }),
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening: func(t *rx.Track) *design.Opening {
					s, _ := p.data.Get(t)
					rev, _ := p.review.Get(t)
					return p.opening(ctx, s, rev)
				},
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: p.body})
				},
			}),
			p.drawer(ctx),
		)
	}
}

// longestWait is how long something waits for the browser at most, on a page that never comes to rest.
const longestWait = 500 * time.Millisecond

// afterTheAnswer waits until the browser has drawn what the page says and has nothing else to do, unless
// an open drawer shows what is loaded. The timer of a design.Stage alone does not do that: while the page
// is worked out it runs down, and what waits for it then runs before the browser gets its turn.
func afterTheAnswer(ctx context.Context, shown rx.Getter[bool]) error {
	if shown(rx.Untracked()) {
		return nil
	}
	// It is no reason to load nothing when the browser cannot say that it is idle.
	_, _ = scheduler.RequestIdle(ctx, longestWait)
	return ctx.Err()
}

// more are the things people do here less than once a week.
func (p *page) more(ctx context.Context, s sheet) []widgets.MenuEntry {
	if s.Empty {
		return nil
	}
	entry := func(id string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.recurring.more." + id), OnSelect: func() { p.open(panel{openVerb, id}) }}
	}
	out := []widgets.MenuEntry{entry(checkID)}
	if s.CanEdit {
		out = append(out, entry(keepID))
	}
	if s.CanEdit && s.ToPost > 0 {
		out = append(out, widgets.MenuEntry{ID: "post", Label: kit.Lit(plural(ctx, "web.recurring.more.post", s.ToPost)), OnSelect: func() { p.post(ctx) }})
	}
	return append(out, widgets.MenuEntry{ID: "download", Label: kit.Msg("web.recurring.more.download"), OnSelect: p.download(ctx)})
}

// contents says which parts there are to draw.
type contents struct {
	empty, canEdit bool
}

func (p *page) body(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) contents {
		now := s(t)
		return contents{empty: now.Empty, canEdit: now.CanEdit}
	}, func(ctx context.Context, c contents) h.Node {
		if c.empty {
			return p.nothingYet(ctx, s, c.canEdit)
		}
		views := map[string]func(context.Context, rx.Getter[sheet]) h.Node{aheadView: p.ahead, calendarView: p.calendar, allView: p.items}
		return design.Stacked(ctx,
			func(ctx context.Context) h.Node { return p.cash(ctx, s) },
			func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
					p.tools,
					func(ctx context.Context) h.Node {
						return h.Key(func(t *rx.Track) string { return s(t).look.layout }, func(ctx context.Context, view string) h.Node {
							return views[view](ctx, s)
						})
					},
				}})
			})
	})
}

// nothingYet also says when the app has already found what could stand here.
func (p *page) nothingYet(ctx context.Context, _ rx.Getter[sheet], canEdit bool) h.Node {
	return h.Key(func(t *rx.Track) int {
		rev, _ := p.review.Get(t)
		return len(rev.Found)
	}, func(ctx context.Context, found int) h.Node {
		o := widgets.EmptyOpts{Title: kit.Msg("web.recurring.empty.title"), Text: kit.Msg("web.recurring.empty.text"), HeadingLevel: 2}
		if canEdit {
			o.Actions = []widgets.Action{{ID: "add-first", Label: kit.Msg("web.recurring.add"), OnClick: func() { p.open(panel{openVerb, design.OpenNew}) }}}
		}
		if found > 0 {
			o.Text = kit.Lit(plural(ctx, "web.recurring.empty.found", found))
			o.Actions = append(o.Actions, widgets.Action{ID: "look", Label: kit.Msg("web.recurring.empty.look"), Variant: kit.Outline, OnClick: func() { p.open(panel{openVerb, checkID}) }})
		}
		return design.EmptyState(ctx, o)
	})
}

// tools switch between the three views and leave rows out of them.
func (p *page) tools(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{p.views, p.filters}})
}

// filters are the choices of the filter drawer. Only the list of all items can be long enough to
// search in.
func (p *page) filters(ctx context.Context) h.Node {
	named := func(id string, first []kit.Option, pick func(recurring.Choices) []recurring.Choice) design.Filter {
		return design.Filter{ID: id, Label: kit.Msg("web.recurring.filter." + id), Options: design.Field(p.choices, func(c recurring.Choices) []kit.Option {
			out := append([]kit.Option{{Label: kit.Msg("web.recurring.filter.any")}}, first...)
			for _, choice := range pick(c) {
				out = append(out, kit.Option{Value: choice.ID, Label: kit.Lit(choice.Name)})
			}
			return out
		})}
	}
	ofKind := []kit.Option{{Label: kit.Msg("web.recurring.filter.any")}}
	for _, k := range kinds {
		ofKind = append(ofKind, kit.Option{Value: k.word, Label: kit.Msg("web.recurring.kind." + string(k.kind))})
	}
	none := []kit.Option{{Value: recurring.NoBudget, Label: kit.Msg("web.recurring.filter.noBudget")}}
	return h.Key(func(t *rx.Track) bool { s, _ := p.data.Get(t); return s.CanSearch && s.look.layout == allView }, func(ctx context.Context, search bool) h.Node {
		o := design.FiltersOpts{
			Filters: []design.Filter{
				{ID: kindKey, Label: kit.Msg("web.recurring.filter.kind"), Options: rx.Const(ofKind)},
				named(accountKey, nil, func(c recurring.Choices) []recurring.Choice { return c.Accounts }),
				named(budgetKey, none, func(c recurring.Choices) []recurring.Choice { return c.Budgets }),
			},
			Matches: design.Field(p.data, func(s sheet) string { return plural(ctx, "web.recurring.filter.matches", s.shown()) }),
		}
		if search {
			o.Search = kit.Msg("web.recurring.filter.search")
		}
		return design.Filters(ctx, p.rc, o)
	})
}

// shown is how many rows the view has.
func (s sheet) shown() int {
	out := 0
	switch s.look.layout {
	case allView:
		for _, group := range s.Groups {
			out += len(group.Items)
		}
	case calendarView:
		out = len(s.Agenda.Dues)
	default:
		for _, stretch := range s.Ahead {
			out += len(stretch.Dues)
		}
	}
	return out
}

// nothingMatches is the view when the filters leave nothing.
func (p *page) nothingMatches(ctx context.Context) h.Node {
	return h.Div(h.Role("status"), h.Aria("live", "polite"), design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.recurring.none.title"), HeadingLevel: 2, Compact: true,
		Actions: []widgets.Action{{ID: "clear", Label: kit.Msg("web.recurring.none.clear"), Variant: kit.Outline, OnClick: func() {
			p.show(map[string]string{kindKey: "", accountKey: "", budgetKey: "", design.SearchKey: ""})
		}}},
	}))
}

// views switches between the three ways to look at the same bills.
func (p *page) views(ctx context.Context) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(p.look(t).layout) })
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.recurring.view"), Value: chosen,
		Options: options("web.recurring.view.", aheadView, calendarView, allView),
		OnChange: func(layout string) {
			if layout == aheadView {
				layout = ""
			}
			p.show(map[string]string{viewKey: layout, monthKey: "", dayKey: "", design.SearchKey: ""})
		},
	})
}
