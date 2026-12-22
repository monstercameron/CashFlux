// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shareTitle names the sum, for the head of the check and for its button.
func (p *page) shareTitle(ctx context.Context) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		s, _ := p.data.Get(t)
		if s.Amount == nil {
			return ""
		}
		return i18n.T(ctx, "web.allocate.share.title", amount("amount", *s.Amount))
	})
}

// shareOut is the check before sharing out: what happens to each part, and one button that does it.
func (p *page) shareOut(ctx context.Context) h.Node {
	now := func(t *rx.Track) sheet { s, _ := p.data.Get(t); return s }
	id := kernel.NewID() // pressing twice shares out once
	changed := rx.New(false)
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(changed.Get, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.allocate.share.changed"), Live: true})
			})
		},
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.allocate.list"), Plain: true, Rows: func(t *rx.Track) []design.Row { return parts(ctx, now(t)) }})
		},
		func(ctx context.Context) h.Node { return h.P(kit.Msg("web.allocate.share.note").Node(ctx)) },
		func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{
				Common: kit.Common{ID: "share", Disabled: func(t *rx.Track) bool { return !now(t).CanShare }}, Busy: p.do.IsBusy, Block: true,
				Label: p.shareTitle(ctx),
				OnClick: func() {
					s := p.data.Peek()
					if s.Amount == nil {
						return
					}
					p.do.Run(design.RunOpts{
						Do: func(ctx context.Context) (kernel.Receipt, error) {
							return p.area.Share(ctx, allocation.Share{ID: id, Ask: s.ask, Stamp: s.Stamp})
						},
						Done:     kit.Msg("web.allocate.share.done", amount("amount", *s.Amount)),
						Then:     func(kernel.Receipt) { p.shared() },
						Conflict: func() { changed.Set(true); p.data.Reload() },
					})
				},
			})
		},
	}})
}

// parts are the places that get something, with what happens to it, and what stays.
func parts(ctx context.Context, s sheet) []design.Row {
	var rows []design.Row
	account := i18n.Str("account", s.from().Name)
	for _, place := range s.Places {
		if place.Gets == nil || place.Gets.IsZero() {
			continue
		}
		key := map[allocation.Does]string{
			allocation.SetAside: "web.allocate.share.aside", allocation.Transfer: "web.allocate.share.move", allocation.Stay: "web.allocate.share.stay",
		}[place.Does]
		rows = append(rows, design.Row{ID: place.ID, Title: place.Name, Detail: i18n.T(ctx, key, account), Total: &kernel.Total{Amount: *place.Gets}})
	}
	if !s.Rest.IsZero() {
		rows = append(rows, design.Row{ID: "rest", Title: i18n.T(ctx, "web.allocate.share.rest"), Total: &kernel.Total{Amount: s.Rest}})
	}
	return rows
}

// shared closes the check and clears the amount, in one step of the history.
func (p *page) shared() {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Del(design.OpenKey)
	query.Del(amountKey)
	to := at.Path
	if rest := query.Encode(); rest != "" {
		to += "?" + rest
	}
	p.rc.Navigate(to, router.WithReplace(), router.WithScroll(false))
}
