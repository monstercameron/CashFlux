// SPDX-License-Identifier: MIT

// Package accounts is the page that says what a household has and whether that is still true. page.go
// holds the page, look.go what its address asks for, answer.go what it says first, list.go and row.go
// the lists, drawer.go what opens beside them, and the copy files the wording.
package accounts

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// page is the page while it is open.
type page struct {
	// day is the day everything on the page was worked out on.
	day    rx.Getter[time.Time]
	area   accounts.API
	device Device
	rc     *router.Context
	look   rx.Getter[look]
	data   *design.Data[sheet]
	// checks is read together with the page, so that the drawer to update a balance opens at once
	// and a phone brings up its keypad with the press.
	checks *design.Data[accounts.Checks]
	opened *design.Data[record]
	do     *design.Command
	// wayBack leads from a form to the drawer it was opened from.
	wayBack *design.WayBack
	// folds keeps how the lists are shown, beside what people do with accounts.
	folds *design.Command
	// pointed is the account under the pointer, in the picture or in a list.
	pointed *rx.Signal[string]
	// settledID is the debt that was settled last, until the focus has a place again.
	settledID *rx.Signal[string]
	// around are the contents of the page below its answer.
	around *h.ElRef
	// phone is set where there is no room for tools beside each other.
	phone rx.Getter[bool]
}

// sheet is what the kernel returned, with what it was asked for. While another view loads, the page
// keeps showing the one before.
type sheet struct {
	look look
	accounts.Page
	// debts are the ones that a person has to settle.
	debts []accounts.DebtRepairRow
}

// Page returns the page on the accounts area alone. Old debts are shown there and cannot be settled.
func Page(area accounts.API) router.PageFunc { return New(area, Device{}) }

// New returns the page on the accounts area and the device.
func New(area accounts.API, device Device) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		p := &page{day: design.Use(ctx).Today, area: area, device: device, rc: rc, look: lookAt(rc), do: design.NewCommand(ctx), folds: design.NewCommand(ctx),
			pointed: rx.New(""), settledID: rx.New(""), around: &h.ElRef{}, phone: observers.MatchMedia(ctx, ds.BelowMD)}
		p.data = design.ReadBy(ctx, p.look, func(ctx context.Context, asked look) (sheet, error) {
			out, err := area.Page(ctx, asked.view())
			if err != nil {
				return sheet{}, err
			}
			debts, err := area.DebtRepairs(ctx, accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: device.unsynced()})
			return sheet{asked, out, debts.Waiting()}, err
		})
		p.checks = design.Read(ctx, area.Checks)
		p.opened = design.ReadBy(ctx, askedAt(rc), p.record)
		p.wayBack = design.NewWayBack(ctx, rc, drawerKind)
		p.remind(ctx)
		p.leadToAnswer(ctx)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if p.canUpdate(rx.Untracked()) && !p.asked(rx.Untracked()).open() {
						p.open(panel{verb: openVerb, id: confirmID})
					}
				}},
				Title: kit.Msg("web.accounts.title"),
				Scope: func(ctx context.Context) h.Node {
					return design.MemberFilter(ctx, rc, design.Field(p.data, members))
				},
				// A new account stands beside it: whoever looks for it finds it without opening a menu.
				Second:   &widgets.Action{ID: "add", Label: kit.Msg("web.accounts.add"), Href: panel{verb: openVerb, id: design.OpenNew}.href()},
				Main:     &widgets.Action{ID: "update", Label: kit.Msg("web.accounts.update.all"), Href: panel{verb: openVerb, id: confirmID}.href()},
				MainWhen: p.canUpdate,
				MoreFn:   p.more,
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening:  func(t *rx.Track) *design.Opening { s, _ := p.data.Get(t); return opening(ctx, s) },
				Body: func(ctx context.Context) h.Node {
					return design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 9, View: p.evidence})
				},
			}),
			p.drawer(ctx),
		)
	}
}

func members(s sheet) []design.MemberChoice {
	out := make([]design.MemberChoice, len(s.Members))
	for i, member := range s.Members {
		out[i] = design.MemberChoice{ID: member.ID, Name: member.Name}
	}
	return out
}

func (p *page) canUpdate(t *rx.Track) bool {
	s, _ := p.data.Get(t)
	return s.CanEdit && s.Accounts > 0
}

// more are the things people do here less than once a week.
func (p *page) more(t *rx.Track) []widgets.MenuEntry {
	s, ok := p.data.Get(t)
	if !ok {
		return nil
	}
	var out []widgets.MenuEntry
	entry := func(id, key string) {
		out = append(out, widgets.MenuEntry{ID: id, Label: kit.Msg("web.accounts." + key), OnSelect: func() { p.open(panel{verb: openVerb, id: id}) }})
	}
	if s.CanTransfer {
		entry(transferID, "transfer")
	}
	if s.CanEdit {
		if s.Accounts == 0 && s.PutAway > 0 { // the button beside the main one is there with an account to update
			entry(design.OpenNew, "add")
		}
		entry(groupsID, "groups")
		entry(banksID, "banks")
		if s.CanTransfer {
			entry(spareID, "spare")
		}
	}
	if s.canGroup() && p.phone(t) {
		out = apart(out, p.groupingEntries(s)...)
	}
	if archived := p.look(t).archived; archived || s.PutAway > 0 {
		out = apart(out, p.archivedEntry(archived))
	}
	return out
}

// apart puts more entries under those that are there, with a line between the two.
func apart(entries []widgets.MenuEntry, more ...widgets.MenuEntry) []widgets.MenuEntry {
	if len(entries) > 0 {
		entries = append(entries, widgets.MenuEntry{Separator: true})
	}
	return append(entries, more...)
}

// archivedEntry shows the archived accounts, or hides them again.
func (p *page) archivedEntry(shown bool) widgets.MenuEntry {
	word := "1"
	if shown {
		word = ""
	}
	return widgets.MenuEntry{
		ID: "archived", Label: kit.Msg("web.accounts.archived.show"), Checked: rx.Const(shown),
		OnSelect: func() { design.SetWord(p.rc, archivedKey, word) },
	}
}
