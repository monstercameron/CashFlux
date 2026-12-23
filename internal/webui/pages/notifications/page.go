// SPDX-License-Identifier: MIT

// Package notifications is the page that lists what needs attention, most severe first. page.go
// holds the page, list.go the alerts, button.go what settles one, commands.go what hides them,
// drawer.go one alert, wins.go what went well, history.go the past ones and copy.go the wording.
package notifications

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The address says which of the two lists is shown. The current alerts have no word.
const (
	viewKey     = "view"
	viewHistory = "history"
)

type page struct {
	area   notifications.API
	kernel *kernel.Kernel
	rc     *router.Context
	do     *design.Command
	// seen runs apart from do, so that noting the visit never holds up a button.
	seen *design.Command
	data *design.Data[board]
	wins *design.Data[[]notifications.Win]
}

// Page returns the page on the notifications area.
func Page(area notifications.API) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{
			area: area, kernel: design.Use(ctx).Kernel, rc: rc, do: design.NewCommand(ctx), seen: design.NewCommand(ctx),
			data: design.ReadBy(ctx, func(t *rx.Track) string { return rc.Query(t, design.MemberKey) }, reader(area)), wins: design.Read(ctx, area.Wins),
		}
		p.visit(ctx)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Title:   kit.Msg("web.notifications.title"),
				Scope:   p.members,
				MoreFn:  p.more,
				Opening: func(t *rx.Track) *design.Opening { return p.opening(ctx, t) },
				Body: func(ctx context.Context) h.Node {
					return h.Fragment(p.views(ctx), h.IfElse(p.inHistory, p.history, func(ctx context.Context) h.Node {
						return h.Fragment(p.alerts(ctx), p.goingWell(ctx))
					}))
				},
			}),
			p.drawer(ctx),
		)
	}
}

func (p *page) inHistory(t *rx.Track) bool { return p.rc.Query(t, viewKey) == viewHistory }

// board holds the current alerts by how much they matter.
type board struct{ urgent, look, info notifications.Page }

// reader reads the board, for one member or for everyone. Before the first time it looks for new alerts, because nothing else in
// the new interface does yet. The shell will, and then this goes.
func reader(area notifications.API) func(context.Context, string) (board, error) {
	var mu sync.Mutex
	checked := false
	check := func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		if checked {
			return nil
		}
		_, err := area.Check(ctx)
		checked = err == nil
		return err
	}
	return func(ctx context.Context, member string) (board, error) {
		var out board
		if err := check(ctx); err != nil {
			return out, err
		}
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

// visit notes once that the person has seen what is here, which empties the bell.
func (p *page) visit(ctx context.Context) {
	noted := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		wins, ready := p.wins.Get(t)
		if noted || !p.data.Ready(t) || !ready {
			return
		}
		noted = true
		keys := make([]string, len(wins))
		for i, win := range wins {
			keys[i] = win.Key
		}
		p.seen.Run(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return p.area.Visit(ctx, keys...) }})
	})
}

// opening says how many things need the person, and names the only one.
func (p *page) opening(ctx context.Context, t *rx.Track) *design.Opening {
	b, ok := p.data.Get(t)
	if !ok || p.inHistory(t) {
		return nil
	}
	count := func(key string, in notifications.Page) design.Sentence {
		alert := design.Word("alert", "")
		if len(in.Entries) > 0 {
			alert = design.Figure("alert", say(ctx, in.Entries[0].Alerts[0].Title), design.Plain)
		}
		return design.SayCount("web.notifications.answer."+key, in.Shown, alert)
	}
	var answer []design.Sentence
	switch urgent, look := b.urgent.Shown > 0, b.look.Shown > 0; {
	case urgent && look:
		answer = []design.Sentence{count("urgent", b.urgent), count("also", b.look)}
	case urgent:
		answer = []design.Sentence{count("urgent", b.urgent)}
	case look:
		answer = []design.Sentence{count("look", b.look)}
	default:
		answer = []design.Sentence{design.Say("web.notifications.answer.none")}
	}
	return &design.Opening{Answer: answer}
}

// say writes a text of the kernel. One of an older version has no key, only its words.
func say(ctx context.Context, text notifications.Text) string {
	if text.Key == "" {
		return text.String()
	}
	return design.Use(ctx).Notices([]kernel.Notice{{Code: text.Key, Args: text.Args}})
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
func (p *page) views(ctx context.Context) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(p.rc.Query(t, viewKey)) })
	return design.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.notifications.view"), Value: chosen,
		Options: []kit.Option{
			{Value: "", Label: kit.Msg("web.notifications.view.now")},
			{Value: viewHistory, Label: kit.Msg("web.notifications.view.history")},
		},
		OnChange: func(view string) { p.rc.SetQuery(viewKey, view) },
	})
}

func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	settings := widgets.MenuEntry{ID: "settings", Label: kit.Msg("web.notifications.settings"), OnSelect: func() { p.rc.Navigate("/settings?view=alerts") }}
	if p.inHistory(t) {
		return []widgets.MenuEntry{settings, {ID: "clear", Label: kit.Msg("web.notifications.clear"), Tone: widgets.ToneDanger, OnSelect: p.clearHistory}}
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
