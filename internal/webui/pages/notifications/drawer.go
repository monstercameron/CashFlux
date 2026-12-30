// SPDX-License-Identifier: MIT

package notifications

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// drawer shows one alert and why it is there, or the alerts behind a row of several.
func (p *page) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   func(t *rx.Track) string { return p.rc.Query(t, design.OpenKey) },
		Ready: p.data.Ready,
		Close: func() { design.CloseDrawer(p.rc) },
		Title: func(id string) kit.Text {
			return kit.Fn(func(t *rx.Track) string {
				switch e := p.entry(t, id); len(e.alerts) {
				case 0:
					return kit.Msg("web.notifications.gone.title").Getter(ctx)(t)
				case 1:
					return design.Kept(ctx, e.alerts[0].Title)
				default:
					return several(ctx, e)
				}
			})
		},
		Body: func(ctx context.Context, id string, close func()) h.Node {
			// One alert or several are drawn differently, however many there are.
			return h.Key(func(t *rx.Track) int { return min(len(p.entry(t, id).alerts), 2) }, func(ctx context.Context, size int) h.Node {
				switch size {
				case 0:
					return gone(ctx)
				case 1:
					return p.followed(ctx, id, close)
				}
				return p.severalOf(ctx, id)
			})
		},
	})
}

// followed draws an alert, and draws it again when it says something else. That it counts as read, now that
// it is open, changes nothing.
func (p *page) followed(ctx context.Context, id string, close func()) h.Node {
	last := p.entry(rx.Untracked(), id).alerts[0]
	now := func(t *rx.Track) notifications.Alert {
		if alerts := p.entry(t, id).alerts; len(alerts) == 1 {
			last = alerts[0]
		}
		return last
	}
	same := func(a, b notifications.Alert) bool {
		a.Read, a.New, b.Read, b.New = false, false, false, false
		return design.Same(a, b)
	}
	return design.Anew(ctx, now, same, func(ctx context.Context, a notifications.Alert) h.Node { return p.alert(ctx, a, close) })
}

// entry is what is open now. It has no alerts when they are gone.
func (p *page) entry(t *rx.Track, id string) entry {
	b, _ := p.data.Get(t)
	e, _ := b.find(id)
	return e
}

func gone(ctx context.Context) h.Node {
	return design.EmptyState(ctx, widgets.EmptyOpts{
		Compact: true, HeadingLevel: 3, Title: kit.Msg("web.notifications.gone.title"), Text: kit.Msg("web.notifications.gone.text"),
		Actions: []widgets.Action{{ID: "history", Label: kit.Msg("web.notifications.gone.open"), Variant: kit.Secondary, Href: historyAddress}},
	})
}

// severalOf lists the alerts behind one row, each with its own button.
func (p *page) severalOf(ctx context.Context, id string) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.notifications.title"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		b, _ := p.data.Get(t)
		alerts := p.entry(t, id).alerts
		rows := make([]design.Row, len(alerts))
		for i, alert := range alerts {
			rows[i] = p.row(ctx, b, one(alert))
		}
		return rows
	}})
}

func (p *page) alert(ctx context.Context, a notifications.Alert, close func()) h.Node {
	var parts []func(context.Context) h.Node
	if !a.Body.Empty() {
		parts = append(parts, func(ctx context.Context) h.Node { return h.P(h.T(design.Kept(ctx, a.Body))) })
	}
	return h.Div(h.Data("record", ""), widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: append(parts,
		func(ctx context.Context) h.Node { return because(ctx, a) },
		func(ctx context.Context) h.Node { return p.buttons(ctx, a, close) },
	)}))
}

// because gives the evidence, in the figures of the moment the alert was raised, without what the
// alert already says.
func because(ctx context.Context, a notifications.Alert) h.Node {
	why, body := []string(nil), design.Kept(ctx, a.Body)
	for _, text := range []notifications.Text{a.Why.Trigger, a.Why.Threshold, a.Why.Observed} {
		if said := design.Kept(ctx, text); said != "" && said != body {
			why = append(why, said)
		}
	}
	noticed := h.P(h.T(i18n.T(ctx, "web.notifications.fact.noticed", i18n.Str("day", dayOf(ctx, a.RaisedAt)))))
	if len(why) == 0 {
		return noticed
	}
	return h.Fragment(widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: []widgets.Description{
		{Term: kit.Msg("web.notifications.why"), Value: kit.Lit(strings.Join(why, " "))},
	}}), noticed)
}

// dayOf writes the day of a moment, on the clock of the household. Days are midnights in UTC.
func dayOf(ctx context.Context, at time.Time) string {
	k := design.Use(ctx).Kernel
	year, month, day := at.In(k.Now().Location()).Date() // moment: when the app noticed it
	return design.Day(ctx, time.Date(year, month, day, 0, 0, 0, 0, time.UTC), k.Today())
}

func (p *page) buttons(ctx context.Context, a notifications.Alert, close func()) h.Node {
	ids := []string{a.ID}
	var items []func(context.Context) h.Node
	if done, ok := p.doneButton(a, close); ok {
		items = append(items, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Label: done.Label, OnClick: done.OnClick})
		})
	}
	if settle, ok := p.button(a); ok {
		variant := kit.Primary
		if len(items) > 0 {
			variant = kit.Secondary
		}
		items = append(items, func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Label: settle.Label, Variant: variant, Href: settle.Href})
		})
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: append(items,
		func(ctx context.Context) h.Node {
			return design.Menu(ctx, widgets.MenuOpts{Label: kit.Msg("web.notifications.remind"), Variant: kit.Secondary, Items: p.remind(ids, close)})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Label: dismissText(ctx, 1), Variant: kit.Ghost, OnClick: func() { p.dismiss(ids, close) }})
		},
	)})
}
