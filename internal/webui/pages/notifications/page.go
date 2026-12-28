// SPDX-License-Identifier: MIT

// Package notifications is the page that lists what needs attention, most severe first. page.go
// holds the page, list.go the alerts, button.go what settles one, commands.go what hides them,
// drawer.go one alert, wins.go what went well, history.go the past ones and copy.go the wording.
package notifications

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Tasks completes to-dos directly from Notifications.
type Tasks interface {
	Complete(ctx context.Context, ids ...string) (tasks.Outcome, error)
}

// The address says which of the two lists is shown. The current alerts have no word.
const (
	viewKey     = "view"
	viewNow     = "now"
	viewHistory = "history"
)

type winsState struct {
	loaded bool
	wins   []notifications.Win
}

type page struct {
	area   notifications.API
	tasks  Tasks
	kernel *kernel.Kernel
	rc     *router.Context
	do     *design.Command
	// seen runs apart from do, so that noting the visit never holds up a button.
	seen *design.Command
	data *design.Data[board]
	wins *design.Data[winsState]
}

// Page returns the page on the notifications area without direct to-do completion.
func Page(area notifications.API) router.PageFunc { return New(area, nil) }

// New returns the page on the notifications area with optional direct to-do completion.
func New(area notifications.API, tasks Tasks) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{
			area: area, tasks: tasks, kernel: design.Use(ctx).Kernel, rc: rc, do: design.NewCommand(ctx), seen: design.NewCommand(ctx),
			data: design.ReadAlertsBy(ctx, func(t *rx.Track) string { return rc.Query(t, design.MemberKey) }, reader(area)),
		}
		// Load wins on a macrotask after the alerts paint so scanning the ledger never blocks the first picture.
		winsReady := rx.New(false)
		winsScheduled := false
		rx.WatchSync(ctx, func(t *rx.Track) {
			if winsScheduled || !p.data.Ready(t) {
				return
			}
			winsScheduled = true
			afterFirstPicture(ctx, func() { winsReady.Set(true) })
		})
		p.wins = design.ReadAlertsBy(ctx, winsReady.Get, func(ctx context.Context, ready bool) (winsState, error) {
			if !ready {
				return winsState{}, nil
			}
			wins, err := area.Wins(ctx)
			if err != nil {
				return winsState{}, err
			}
			return winsState{loaded: true, wins: wins}, nil
		})
		p.visit(ctx)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:   kit.Msg("web.notifications.title"),
				MoreFn:  p.more,
				Opening: func(t *rx.Track) *design.Opening { return p.opening(t) },
				Tabs:    p.views(ctx),
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) inHistory(t *rx.Track) bool { return p.rc.Query(t, viewKey) == viewHistory }

// board holds the current alerts by how much they matter.
type board struct{ urgent, look, info notifications.Page }

// reader reads the board, for one member or for everyone. Checking for new alerts belongs to the routines.
func reader(area notifications.API) func(context.Context, string) (board, error) {
	return func(ctx context.Context, member string) (board, error) {
		var out board
		for _, part := range []struct {
			into *notifications.Page
			lens notifications.Lens
		}{
			{&out.urgent, notifications.Lens{MemberID: member, Severity: notifications.Critical}},
			{&out.look, notifications.Lens{MemberID: member, Severity: notifications.Warning}},
			{&out.info, notifications.Lens{MemberID: member, Tab: notifications.Watching}},
		} {
			var err error
			if *part.into, err = area.Page(ctx, part.lens); err != nil {
				return out, err
			}
		}
		return out, nil
	}
}

// visit notes once that the person has seen what is here, which empties the bell. It runs through
// Runtime.Visit so that two windows serialize through the routines lock; when unset, nothing is written.
func (p *page) visit(ctx context.Context) {
	visit := design.Use(ctx).Visit
	if visit == nil {
		return
	}
	noted := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		state, _ := p.wins.Get(t)
		if noted || !p.data.Ready(t) || !state.loaded {
			return
		}
		noted = true
		keys := make([]string, len(state.wins))
		for i, win := range state.wins {
			keys[i] = win.Key
		}
		p.seen.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
			return visit(ctx, func(ctx context.Context) (kernel.Receipt, error) { return p.area.Visit(ctx, keys...) })
		}})
	})
}

// opening says how many things need the person. The list right below it names them.
func (p *page) opening(t *rx.Track) *design.Opening {
	b, ok := p.data.Get(t)
	if !ok || p.inHistory(t) {
		return nil
	}
	var answer []design.Sentence
	switch urgent, look := b.urgent.Shown, b.look.Shown; {
	case urgent > 0:
		answer = append(answer, design.SayCount("web.notifications.answer.urgent", urgent, design.Figure("count", design.CountText(urgent), design.Bad)))
		if look > 0 {
			answer = append(answer, design.SayCount("web.notifications.answer.also", look))
		}
	case look > 0:
		answer = append(answer, design.SayCount("web.notifications.answer.look", look, design.Figure("count", design.CountText(look), design.Plain)), design.Say("web.notifications.answer.calm"))
	default:
		answer = append(answer, design.Say("web.notifications.answer.none"))
	}
	return &design.Opening{Answer: answer}
}

// say writes a text of the kernel. One of an older version has no key, only its words.
func say(ctx context.Context, text notifications.Text) string {
	if text.Key == "" {
		return text.String()
	}
	return design.Use(ctx).Notices([]kernel.Notice{{Code: text.Key, Args: inLanguage(text.Args)}})
}

// inLanguage writes the days and months among the values of a kept text in the language of the page. They
// are kept in English.
func inLanguage(args []any) []any {
	out := slices.Clone(args)
	for i, arg := range out {
		word, _ := arg.(string)
		for _, layout := range []string{design.DayFull, design.MonthFull} {
			if day, err := time.Parse(layout, word); err == nil {
				out[i] = design.DateText(day, layout)
			}
		}
	}
	return out
}

// members chooses whose alerts are shown. The history does not say whose an alert was.
func (p *page) members(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return !p.inHistory(t) }, func(ctx context.Context) h.Node {
		return design.MemberFilter(ctx, p.rc, func(t *rx.Track) []design.MemberChoice {
			b, _ := p.data.Get(t)
			out := make([]design.MemberChoice, len(b.urgent.Members))
			for i, m := range b.urgent.Members {
				out[i] = design.MemberChoice(m)
			}
			return out
		})
	})
}

// views switches between the current alerts and the past ones.
func (p *page) views(ctx context.Context) *widgets.TabsOpts {
	initial := viewNow
	if p.inHistory(rx.Untracked()) {
		initial = viewHistory
	}
	chosen := rx.New(initial)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if p.inHistory(t) {
			chosen.Set(viewHistory)
			return
		}
		chosen.Set(viewNow)
	})
	return &widgets.TabsOpts{
		Common: kit.Common{ID: viewKey}, Label: kit.Msg("web.notifications.view"), Value: chosen, PanelInset: widgets.TabPanelInsetNone,
		Tabs: []widgets.Tab{
			{ID: viewNow, Label: kit.Msg("web.notifications.view.now"), Body: func(ctx context.Context) h.Node {
				return h.Fragment(p.members(ctx), p.alerts(ctx), p.goingWell(ctx))
			}},
			{ID: viewHistory, Label: kit.Msg("web.notifications.view.history"), Body: p.history},
		},
		OnChange: func(view string) {
			if view == viewNow {
				view = ""
			}
			p.rc.SetQuery(viewKey, view)
		},
	}
}

func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	settings := widgets.MenuEntry{ID: "settings", Label: kit.Msg("web.notifications.settings"), OnSelect: func() { p.rc.Navigate("/settings?view=alerts") }}
	if p.inHistory(t) {
		return []widgets.MenuEntry{settings, {ID: "clear", Label: kit.Msg("web.notifications.clear"), OnSelect: p.clearHistory}}
	}
	// "Dismiss all" is there from the start. A menu whose commands come and go is drawn anew, and
	// closes under the finger of somebody who was quicker than the alerts.
	ids := func(t *rx.Track) []string {
		b, _ := p.data.Get(t)
		return b.ids()
	}
	return []widgets.MenuEntry{{
		ID: "all", Label: kit.Msg("web.notifications.all"), Disabled: func(t *rx.Track) bool { return len(ids(t)) == 0 },
		OnSelect: func() { p.dismiss(ids(rx.Untracked()), nothing) },
	}, settings}
}
