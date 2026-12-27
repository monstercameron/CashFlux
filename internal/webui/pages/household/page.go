// SPDX-License-Identifier: MIT

// Package household is the page that says who owes whom, and who is here. page.go holds the page,
// people.go and shared.go its two tabs, drawer.go what the address opens, and copy.go the wording.
package household

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The word of the address for the tab, and its value for the shared costs. The people have none.
const (
	viewKey   = "view"
	splitView = "split"
)

// morePerPress is how many older costs and payments a press adds.
const morePerPress = 20

// page is the page while it is open.
type page struct {
	area   household.API
	rc     *router.Context
	data   *design.Data[household.Page]
	opened *design.Data[record]
	do     *design.Command
	// history is how many costs and payments the list shows.
	history *rx.Signal[int]
}

// Page returns the page on the household area.
func Page(area household.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{area: area, rc: rc, do: design.NewCommand(ctx), history: rx.New(morePerPress)}
		p.data = design.ReadBy(ctx, p.history.Get, func(ctx context.Context, shown int) (household.Page, error) {
			return area.Page(ctx, household.View{History: shown})
		})
		p.opened = design.ReadBy(ctx, panelAt(rc), p.record)
		split := p.splitAction()
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:    kit.Msg("web.household.title"),
				Main:     &split,
				MainWhen: design.Field(p.data, func(now household.Page) bool { return now.CanSplit }),
				MoreFn:   design.Field(p.data, p.more),
				ViewOnly: func(t *rx.Track) bool { now, ok := p.data.Get(t); return ok && !now.CanEdit },
				Opening: func(t *rx.Track) *design.Opening {
					now, ok := p.data.Get(t)
					if !ok && p.data.Err(t) == nil {
						return &design.Opening{Pending: true}
					}
					return opening(ctx, now, rc.Query(t, viewKey) != splitView)
				},
				Tabs:     p.views(ctx),
				TabsWhen: func(t *rx.Track) bool { now, ok := p.data.Get(t); return !ok || now.Opening.Case != household.Nobody },
				Body:     p.emptyBody,
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) splitAction() widgets.Action {
	return widgets.Action{ID: "split", Label: kit.Msg("web.household.split"), Href: "?view=split&open=new"}
}

func (p *page) addAction() widgets.Action {
	return widgets.Action{ID: "add", Label: kit.Msg("web.household.add"), Variant: kit.Outline, OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}
}

func (p *page) more(now household.Page) []widgets.MenuEntry {
	if len(now.History) == 0 {
		return nil
	}
	return []widgets.MenuEntry{{ID: "csv", Label: kit.Msg("web.household.csv"), OnSelect: p.download}}
}

// download saves all costs and payments as a file. Closing the browser's question is an answer, not
// a failure.
func (p *page) download() {
	p.do.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
		file, err := p.area.Export(ctx)
		if err == nil {
			err = device.SaveFile(ctx, file.Data, device.SaveFileOptions{SuggestedName: file.Name, MIMEType: file.MIME})
		}
		if errors.Is(err, device.ErrPickerCancelled) {
			err = nil
		}
		return kernel.Receipt{}, err
	}})
}

// opening says who owes whom and what for. toSettle leads to the payments, for whom they are not
// there to see already.
func opening(ctx context.Context, now household.Page, toSettle bool) *design.Opening {
	o := now.Opening
	debt := []design.Part{
		design.Word("from", name(ctx, o.Largest.From)), design.Word("to", name(ctx, o.Largest.To)),
		design.Figure("amount", design.AmountText(o.Largest.Amount), design.Plain),
	}
	var links []widgets.Action
	if toSettle && now.CanEdit {
		links = []widgets.Action{{ID: "settle", Label: kit.Msg("web.household.settleUp"), Href: "?view=split"}}
	}
	nobodyOwes := design.Say("web.household.answer.even")
	switch o.Case {
	case household.Unclear:
		return &design.Opening{Answer: []design.Sentence{design.SayCount("web.household.answer.unclear", len(now.Unclear))}}
	case household.One:
		return &design.Opening{Answer: append([]design.Sentence{design.Say("web.household.answer.one", debt...)}, owedFor(ctx, now)...), Links: links}
	case household.Several:
		return &design.Opening{Answer: append([]design.Sentence{design.SayCount("web.household.answer.many", o.Count), design.Say("web.household.answer.largest", debt...)}, owedFor(ctx, now)...), Links: links}
	case household.Alone:
		return &design.Opening{Answer: []design.Sentence{design.Say("web.household.answer.alone", design.Word("name", o.Name))}}
	case household.Even:
		return &design.Opening{Answer: []design.Sentence{nobodyOwes, design.Say("web.household.answer.last", design.Word("day", design.Day(ctx, o.LastSplit, now.Today)))}}
	case household.NoCosts:
		return &design.Opening{Answer: []design.Sentence{nobodyOwes, design.Say("web.household.answer.none")}}
	}
	return nil
}

// owedFor says what the payments are for. There may be no cost behind them, only a payment too many.
func owedFor(ctx context.Context, now household.Page) []design.Sentence {
	o := now.Opening
	switch {
	case o.Costs == 0:
		return nil
	case o.Since.IsZero():
		return []design.Sentence{design.SayCount("web.household.answer.for", o.Costs)}
	}
	return []design.Sentence{design.SayCount("web.household.answer.since", o.Costs, design.Word("day", design.Day(ctx, o.Since, now.Today)))}
}

func (p *page) emptyBody(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Title: kit.Msg("web.household.empty.title"), Text: kit.Msg("web.household.empty.text"), HeadingLevel: 2,
		Actions: []widgets.Action{{ID: "add", Label: kit.Msg("web.household.add"), OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}},
	})
}

func (p *page) views(ctx context.Context) *widgets.TabsOpts {
	tab := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) {
		tab.Set("people")
		if p.rc.Query(t, viewKey) == splitView {
			tab.Set(splitView)
		}
	})
	loadTab := func(view func(context.Context, rx.Getter[household.Page]) h.Node) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return design.Load(ctx, design.LoadOpts[household.Page]{Data: p.data, Lines: 6, View: view})
		}
	}
	return &widgets.TabsOpts{
		Common: kit.Common{ID: viewKey}, Label: kit.Msg("web.household.tabs"), Value: tab, PanelInset: widgets.TabPanelInsetNone,
		Tabs: []widgets.Tab{
			{ID: "people", Label: kit.Msg("web.household.tab.people"), Body: loadTab(p.peopleAndMonth)},
			{ID: splitView, Label: kit.Msg("web.household.tab.split"), Body: loadTab(p.shared)},
		},
		OnChange: func(id string) {
			p.rc.SetQuery(viewKey, strings.TrimPrefix(id, "people"), router.WithReplace(), router.WithScroll(false))
		},
	}
}
