// SPDX-License-Identifier: MIT

// Package categories is the page that keeps the categories tidy. page.go holds the page and what it
// says first, list.go the two lists, tools.go what finds and orders them, look.go what the address
// asks for, drawer.go what opens beside them, uneven.go the receipts whose parts do not add up,
// record.go one category, form.go and merge.go the forms, and copy.go the wording.
package categories

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	area         categories.API
	rc           *router.Context
	data         *design.Data[categories.Page]
	missing      *design.Data[[]categories.MissingRef]
	opened       *design.Data[record]
	do           *design.Command
	wayBack      *design.WayBack
	phone        rx.Getter[bool]
	unfoldAt     *rx.Signal[string]
	loadedSearch *rx.Signal[string]
	listRef      *h.ElRef
	focusID      *rx.Signal[string]
	focusSearch  *rx.Signal[string]
}

// Page returns the page on the categories area.
func Page(area categories.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, rc: rc, do: design.NewCommand(ctx), phone: observers.MatchMedia(ctx, ds.BelowMD), loadedSearch: rx.New(""), listRef: &h.ElRef{}, focusID: rx.New(""), focusSearch: rx.New("")}
		p.unfoldAt = rx.New(unfoldedParam(rc.Location(rx.Untracked()).RawQuery))
		rx.WatchSync(ctx, func(t *rx.Track) {
			p.unfoldAt.Set(unfoldedParam(rc.Location(t).RawQuery))
		})
		p.data = design.ReadBy(ctx, viewAt(rc), func(ctx context.Context, v categories.View) (categories.Page, error) {
			out, err := area.Page(ctx, v)
			if err == nil {
				p.loadedSearch.Set(strings.TrimSpace(v.Search))
			}
			return out, err
		})
		p.missing = design.ReadBy(ctx, func(*rx.Track) struct{} { return struct{}{} }, func(ctx context.Context, _ struct{}) ([]categories.MissingRef, error) {
			return area.Missing(ctx)
		})
		p.opened = design.ReadBy(ctx, panelAt(rc), p.record)
		p.wayBack = design.NewWayBack(ctx, rc, drawerKind)
		p.watchFocus(ctx)
		add := widgets.Action{ID: "add", Label: kit.Msg("web.categories.add"), Href: panel{verb: openVerb, id: design.OpenNew}.href()}
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if p.canEdit(rx.Untracked()) && !panelAt(rc)(rx.Untracked()).open() {
						p.open(panel{verb: openVerb, id: design.OpenNew})
					}
				}},
				Title:    kit.Msg("web.categories.title"),
				Main:     &add,
				MainWhen: func(t *rx.Track) bool { now, _ := p.data.Get(t); return now.CanEdit && now.Count > 0 },
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { now, ok := p.data.Get(t); return ok && !now.CanEdit },
				Opening: func(t *rx.Track) *design.Opening {
					now, _ := p.data.Get(t)
					gone, _ := p.missing.Get(t)
					return p.opening(ctx, now, gone)
				},
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[categories.Page]{
						Data: p.data, Lines: 8,
						View: func(ctx context.Context, now rx.Getter[categories.Page]) h.Node {
							return h.IfElse(func(t *rx.Track) bool { return now(t).Standing.Case == categories.NoCategories },
								func(ctx context.Context) h.Node { return p.emptyView(ctx, add) },
								func(ctx context.Context) h.Node { return p.lists(ctx, now) },
							)
						},
					})
				},
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) canEdit(t *rx.Track) bool {
	now, _ := p.data.Get(t)
	return now.CanEdit
}

// startSet is the step of the setup that offers a set of categories.
const startSet = "/setup?view=categories"

// emptyView shows the invitation with its actions for editors, or a quiet sentence for viewers.
func (p *page) emptyView(ctx context.Context, add widgets.Action) h.Node {
	return h.IfElse(p.canEdit, func(ctx context.Context) h.Node {
		add.Href = ""
		add.OnClick = func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }
		add.Variant = kit.Outline
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Title: kit.Msg("web.categories.empty.title"), Text: kit.Msg("web.categories.empty.text"), HeadingLevel: 2,
			Actions: []widgets.Action{
				{ID: "set", Label: kit.Msg("web.categories.empty.set"), OnClick: func() { p.rc.Navigate(startSet) }},
				add,
			},
		})
	}, func(ctx context.Context) h.Node {
		return design.EmptyState(ctx, widgets.EmptyOpts{
			Title: kit.Msg("web.categories.empty.viewer"), HeadingLevel: 2,
		})
	})
}

// more are the things people do here a few times a year, and on a phone the order of the lists.
func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	now, _ := p.data.Get(t)
	var out []widgets.MenuEntry
	entry := func(id string) {
		out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.categories.more." + id), OnSelect: func() { p.open(panel{verb: openVerb, id: id}) }})
	}
	if now.CanEdit && now.Count > 0 && now.CanAsk {
		entry(iconsID)
	}
	if now.CanEdit && now.Count > 1 {
		entry(mergeID)
	}
	if now.CanEdit && now.Unused > 0 {
		entry(unusedID)
	}
	if p.phone(t) && now.Count > 0 {
		if len(out) > 0 {
			out = append(out, widgets.MenuEntry{Separator: true})
		}
		out = append(out, p.orders()...)
	}
	return out
}

// opening says whether everything is in a category. Without categories the empty view speaks for it.
func (p *page) opening(ctx context.Context, now categories.Page, missing []categories.MissingRef) *design.Opening {
	out := &design.Opening{}
	link := func(id, href string) {
		out.Links = append(out.Links, widgets.Action{ID: id, Label: kit.Msg("web.categories.answer." + id), Href: href})
	}
	switch now.Standing.Case {
	case categories.SomeWithout:
		out.Answer = append(out.Answer, counted("web.categories.answer.some", now.Standing.Without), design.Say("web.categories.answer.days"))
		sortKey := "sort"
		if !now.CanEdit {
			sortKey = "see"
		}
		out.Links = append(out.Links, widgets.Action{ID: "sort", Label: kit.Msg("web.categories.answer." + sortKey), Href: pageOf("/transactions", "category", "none", "from", now.Since.Format(dayWord), "to", now.Today.Format(dayWord))})
	case categories.AllFiled:
		out.Answer = append(out.Answer, design.Say("web.categories.answer.every"))
	case categories.Waiting:
		out.Answer = append(out.Answer, counted("web.categories.answer.waiting", now.Standing.Categories))
	default:
		return nil
	}
	if now.Standing.Case != categories.Waiting {
		link("reports", pageOf("/reports", "from", now.Since.Format(dayWord), "to", now.Today.Format(dayWord)))
	}
	if len(now.Missing) > 0 {
		out.Attention = append(out.Attention, design.Attention{
			ID: "rate", Tone: design.Watch, Text: design.Say("web.categories.answer.rate", design.Word("currencies", design.Listed(ctx, now.Missing))),
			Action: widgets.Action{ID: "addRate", Label: kit.Msg("web.categories.answer.addRate"), Href: "/settings?view=currencies"},
		})
	}
	if now.Uneven.Count > 0 {
		out.Attention = append(out.Attention, uneven(ctx, now.Uneven))
	}
	out.Attention = append(out.Attention, p.missingAttention(ctx, missing, now.CanEdit)...)
	for _, twin := range now.Twins {
		out.Attention = append(out.Attention, attention(ctx, twin, now.CanEdit))
	}
	return out
}

func (p *page) missingAttention(ctx context.Context, refs []categories.MissingRef, canEdit bool) []design.Attention {
	var repairable int
	var review []string
	for _, ref := range refs {
		if ref.Repairable {
			repairable++
			continue
		}
		var place string
		switch ref.Kind {
		case categories.UsedByRules:
			place = design.Plural(ctx, "web.categories.use.rules", ref.Count)
		case categories.UsedByTransactions:
			place = design.Plural(ctx, "web.categories.use.transactions", ref.Count)
		default:
			place = i18n.T(ctx, "web.categories.use."+string(ref.Kind))
		}
		if ref.Name != "" {
			place = i18n.T(ctx, "web.categories.missing.named", design.Named("place", place), design.Named("name", ref.Name))
		}
		review = append(review, place)
	}
	var out []design.Attention
	if repairable > 0 {
		item := design.Attention{
			ID: "missing-repair", Tone: design.Watch,
			Text: design.SayCount("web.categories.missing.clean", repairable, design.Figure("count", design.CountText(repairable), design.Plain)),
		}
		if canEdit {
			item.Action = widgets.Action{
				ID: "repair-missing", Label: kit.Msg("web.categories.missing.button"), Busy: p.do.IsBusy,
				OnClick: func() {
					p.do.Run(design.RunOpts{
						Do: func(ctx context.Context) (kernel.Receipt, error) {
							res, err := p.area.RepairMissing(ctx)
							return res.Receipt, err
						},
						Done: kit.Msg("web.categories.missing.done"),
					})
				},
			}
		}
		out = append(out, item)
	}
	if len(review) > 0 {
		out = append(out, design.Attention{
			ID: "missing-review", Tone: design.Watch,
			Text: design.Say("web.categories.missing.review", design.Word("places", strings.Join(review, i18n.T(ctx, "web.categories.sep")))),
		})
	}
	return out
}

func counted(key string, count int) design.Sentence {
	return design.SayCount(key, count, design.Figure("count", design.CountText(count), design.Plain))
}

// attention is about two categories with one name. Whoever may not merge them can look at one.
func attention(ctx context.Context, twin categories.Twin, canEdit bool) design.Attention {
	text := design.Say("web.categories.twin.top", design.Word("name", twin.Name))
	if twin.Parent != "" {
		text = design.Say("web.categories.twin.in", design.Word("name", twin.Name), design.Word("parent", twin.Parent))
	}
	actionKey := "web.categories.twin.merge"
	action := widgets.Action{ID: "merge", Label: kit.Msg(actionKey), Href: panel{verb: mergeVerb, id: twin.ID, into: twin.IntoID}.href()}
	if !canEdit {
		actionKey = "web.categories.twin.look"
		action = widgets.Action{ID: "look", Label: kit.Msg(actionKey), Href: panel{verb: openVerb, id: twin.ID}.href()}
	}
	aria := i18n.T(ctx, "web.categories.twin.action", i18n.Str("action", i18n.T(ctx, actionKey)), design.Named("name", twin.Name))
	action.Attrs = []h.Item{h.Aria("label", aria)}
	return design.Attention{ID: twin.ID, Tone: design.Watch, Text: text, Action: action}
}

// choices reads the categories to pick from for a purpose.
func (p *page) choices(ctx context.Context, ask categories.Ask) ([]kit.Option, error) {
	found, err := p.area.Choices(ctx, ask)
	return asOptions(ctx, found), err
}

func asOptions(ctx context.Context, choices []categories.Choice) []kit.Option {
	out := make([]kit.Option, len(choices))
	for i, choice := range choices {
		out[i] = kit.Option{Value: choice.ID, Label: kit.Lit(placed(ctx, choice))}
	}
	return out
}
