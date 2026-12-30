// SPDX-License-Identifier: MIT

// Package transactions is the page that lists what came in and what went out. page.go holds the
// page, look.go what its address asks for, answer.go what it says first, list.go and row.go the list,
// panel.go the drawers with a file for each, commands.go what a press does, and the copy files the
// wording.
package transactions

import (
	"context"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Importer renders an in-place statement import drawer over Transactions so importing never
// navigates away to another page.
type Importer func(ctx context.Context, smart bool, accountID string, onImported, close func()) h.Node

// ledger is the page while it is open.
type ledger struct {
	area     transactions.API
	opener   transactions.Opener // or nil for an area that has no such way
	files    Receipts
	home     Home
	importer Importer
	rc       *router.Context
	// wayBack leads from an edit form back to the record drawer it was opened from.
	wayBack   *design.WayBack
	look      rx.Getter[look]
	data      *design.Data[sheet]
	stripData *design.Data[transactions.Calendar]
	choices   *design.Data[choicesResult]
	opened    *design.Data[record]
	// pinned are the saved views that show on Home.
	pinned *design.Data[pinnedState]
	do     *design.Command
	phone  rx.Getter[bool]
	// wide says that the list has room for a table; reviewWide says that the frame itself has room
	// for Review's extra columns without scrolling or breaking names.
	wide       rx.Getter[bool]
	reviewWide rx.Getter[bool]
	// first is the household's day until the kernel has answered.
	first rx.Getter[time.Time]
	// currency is the household's, once the kernel has said it. The first read runs beside the building
	// of the page, before data is there to ask.
	currency atomic.Value
	// unfolded holds the groups a person opened, when the list is not by day.
	unfolded *rx.Signal[[]string]
	// pointed is the day somebody points at in the strip or in the list.
	pointed *rx.Signal[string]
	quiet   quietLine
	// chosen are the rows a person selected. Each time the list opens it begins with none.
	chosen *design.Selection
	// reviewChosen are the shops selected in Review, kept separate from transaction ids.
	reviewChosen *design.Selection
	// memberGone says that a saved-view link named a member who has left the household.
	memberGone *rx.Signal[bool]
	// memberGoneQuery holds the rewritten query of the saved view whose member was gone,
	// so spellOut's URL rewrite keeps the notice while navigating away clears it.
	memberGoneQuery atomic.Value
	// returnTo remembers the ledger query before clicking Review so leaving Review restores it.
	returnTo string
	// draftFrom and draftTo seed the custom date range drawer when opened from the Filter drawer.
	draftFrom, draftTo time.Time
	// inFlight tracks presses (action + ref) currently queued or committed while waiting for p.data
	// to reload, so a double click does not submit the same stale stamps twice while a different
	// press on the same row still runs.
	inFlightMu sync.Mutex
	inFlight   map[press]uint8
}

// sheet is what the kernel returned, with what it was asked for. While another view loads, the page
// keeps showing the one before in its own shape.
type sheet struct {
	look look
	transactions.Page
	review   transactions.Review
	calendar transactions.Calendar
	// hasStrip reports that calendar already holds the month strip from the Page read.
	hasStrip bool
	// noAccount says that there is no account in use yet, which every transaction needs. It is looked up
	// only while there is no transaction either.
	noAccount bool
	// saved are the words of the saved view that the address named by its id.
	saved map[string]string
	// forSome says that a row on screen names whom it is for, so that the list has a column for it.
	forSome bool
}

// Page returns the page on the transactions area, without new receipts and without Home.
func Page(area transactions.API) router.PageFunc { return New(area, Receipts{}, nil) }

// New returns the page on the transactions area, with the files that receipts are kept in and
// with Home for saved views.
func New(area transactions.API, files Receipts, home Home) router.PageFunc {
	return WithImporter(area, files, home, nil)
}

// WithImporter returns the page on the transactions area with an optional in-place statement
// import drawer so clicking Import statement never navigates away from Transactions.
func WithImporter(area transactions.API, files Receipts, home Home, importer Importer) router.PageFunc {
	return func(ctx context.Context, rc *router.Context) h.Node {
		if made, ok := area.(*example); ok {
			made.commits = design.Use(ctx).Commits
		}
		wide := observers.MatchMedia(ctx, ds.AtLG)
		frameW := rx.New(0.0)
		reviewWide := reviewRoom(frameW, wide)
		opener, _ := area.(transactions.Opener)
		p := &ledger{area: area, opener: opener, files: files, home: home, importer: importer, rc: rc, wide: wide, reviewWide: reviewWide, look: rx.NewMemo(ctx, lookAt(rc, wide, reviewWide)).Get, do: design.NewCommand(ctx), first: design.Use(ctx).Today, unfolded: rx.NewEqual(nil, sameIDs), pointed: rx.New(""), memberGone: rx.New(false)}
		p.wayBack = design.NewWayBack(ctx, rc, drawerKind)
		p.data = design.ReadBy(ctx, p.look, p.read)
		rx.WatchSync(ctx, func(t *rx.Track) {
			if _, ok := p.data.Get(t); ok {
				p.clearDoneRefs()
			}
		})
		p.stripData = design.ReadBy(ctx, p.stripAsked, p.readStrip)
		p.choices = p.filterChoices(ctx)
		p.opened = design.ReadBy(ctx, p.asked, p.record)
		p.pinned = p.pinnedViews(ctx)
		p.phone = observers.MatchMedia(ctx, ds.BelowMD)
		// What came in without a category gets a suggestion beside the list when the app runs its
		// helpers under the one-window lock. It is no reason to say anything when that does not work,
		// because the list is complete.
		if helper := design.Use(ctx).Helper; helper != nil {
			app.Go(ctx, func(ctx context.Context) {
				_, _ = helper(ctx, func(ctx context.Context) (kernel.Receipt, error) {
					_, err := p.area.AskSmart(ctx)
					return kernel.Receipt{}, err
				})
			})
		}
		p.watchAddress(ctx)
		return h.Fragment(
			design.Page(ctx, design.PageOpts{
				Keys: map[string]func(){design.KeyAdd: func() {
					if p.data.Peek().CanEdit && p.asked(rx.Untracked()) == (panel{}) {
						p.open(panel{openVerb, design.OpenNew})
					}
				}},
				Title:  kit.Msg("web.transactions.title"),
				Scope:  p.scope,
				Second: p.smartImport(ctx),
				Main:   p.adding(),
				MainWhen: func(t *rx.Track) bool {
					s, _ := p.data.Get(t)
					// On a phone the bar at the bottom has this button.
					return s.CanEdit && s.found() != nothingYet && !p.phone(t)
				},
				MoreFn:   p.moreMenu(ctx),
				ViewOnly: func(t *rx.Track) bool { s, ok := p.data.Get(t); return ok && !s.CanEdit },
				Opening: func(t *rx.Track) *design.Opening {
					s, ok := p.data.Get(t)
					if !ok {
						if p.data.Err(t) != nil {
							return nil
						}
						return &design.Opening{Pending: true}
					}
					s.Sorted = p.quiet.says(s.look, s.Sorted)
					out := p.opening(ctx, s)
					if out == nil {
						out = &design.Opening{}
					}
					if p.memberGone.Get(t) {
						out.Attention = append([]design.Attention{{ID: "member-gone", Tone: design.Watch, Text: design.Say("web.transactions.saved.memberGone")}}, out.Attention...)
					}
					out.Subject = answerSubject(s.look)
					return out
				},
				Body: func(ctx context.Context) h.Node { return p.body(ctx, frameW) },
			}),
			p.drawer(ctx),
		)
	}
}

// reviewRoom reports whether the page frame is wide enough for Review's table, falling back to
// the window width before the frame has been measured.
func reviewRoom(frameW *rx.Signal[float64], wide rx.Getter[bool]) rx.Getter[bool] {
	return func(t *rx.Track) bool {
		if w := frameW.Get(t); w > 0 {
			return w >= design.ReviewTableMinWidth
		}
		return wide(t)
	}
}

func (p *ledger) watchAddress(ctx context.Context) {
	p.spellOut(ctx)
	p.dropStrayThisMonth(ctx)
	p.keepThisMonthOnStep(ctx)
	p.watchCustomDates(ctx)
	p.watchLeaveReview(ctx)
	p.fromTheFirstPage(ctx)
}

func (p *ledger) body(ctx context.Context, frameW *rx.Signal[float64]) h.Node {
	return h.Div(
		h.OnMount(func(ctx context.Context, el *h.ElRef) {
			size := observers.ElementSize(ctx, el)
			rx.WatchSync(ctx, func(t *rx.Track) {
				if now := size(t); now.Width > 0 {
					frameW.Set(now.Width)
				}
			})
		}),
		design.Load(ctx, design.LoadOpts[sheet]{Data: p.data, Lines: 8, View: p.evidence}),
	)
}

// read asks the kernel for what the address shows.
func (p *ledger) read(ctx context.Context, asked look) (sheet, error) {
	out, view := sheet{look: asked}, asked.view()
	var err error
	var readIn string // the currency in which the amounts of the address were read
	words := asked.values()
	switch {
	case words.Get(savedKey) != "":
		p.memberGone.Set(false)
		p.memberGoneQuery.Store("")
	case asked.layout == reviewing || words.Get(design.MemberKey) != "":
		p.memberGone.Set(false)
		p.memberGoneQuery.Store("")
	case p.memberGone.Peek():
		if kept, _ := p.memberGoneQuery.Load().(string); kept == "" || words.Encode() != kept {
			p.memberGone.Set(false)
			p.memberGoneQuery.Store("")
		}
	}
	switch {
	case words.Get(savedKey) != "":
		if view, out.saved, err = p.savedView(ctx, words.Get(savedKey), several(words[design.MemberKey])); err != nil {
			return out, err
		}
		asked = lookOf(out.saved, asked.wide)
		if asked.layout == reviewing && p.reviewWide != nil {
			asked.reviewWide = p.reviewWide(rx.Untracked())
		}
		out.look = asked
	case words.Get(minKey)+words.Get(maxKey) != "":
		// How much "100" is depends on the household's currency, which a link asks for before the page
		// has it.
		code, _ := p.currency.Load().(string)
		if code == "" {
			if out.Page, err = p.area.Page(ctx, view); err != nil {
				return out, err
			}
			code = out.Currency
		}
		view.Min, view.Max = design.AmountRange{Min: minKey, Max: maxKey, Currency: rx.Const(code)}.Of(p.rc)(rx.Untracked())
		readIn = code
	}
	if p.opener != nil {
		withStrip := p.stripInPage(asked)
		if out.Page, out.calendar, err = p.opener.PageWithStrip(ctx, view, withStrip, true); err != nil {
			return out, err
		}
		out.hasStrip = withStrip
	} else if out.Page, err = p.area.Page(ctx, view); err != nil {
		return out, err
	}
	p.currency.Store(out.Currency)
	if readIn != "" && readIn != out.Currency {
		// The household has another main currency since, and "100" is another amount in it.
		p.stripData.Reload()
		return p.read(ctx, asked)
	}
	if out.Empty && out.CanEdit {
		form, err := p.area.Form(ctx, "", transactions.Seed{})
		out.noAccount = len(form.Accounts) == 0
		return out, err
	}
	out.forSome = namesSome(out.Page)
	switch asked.layout {
	case reviewing:
		out.review, err = p.area.Review(ctx, view)
	case calendar:
		out.calendar, err = p.area.Calendar(ctx, view)
	}
	return out, err
}

func (p *ledger) today(t *rx.Track) time.Time {
	if s, ok := p.data.Get(t); ok {
		return s.Today
	}
	return p.first(t)
}

func (p *ledger) adding() *widgets.Action {
	return &widgets.Action{ID: "add", Label: kit.Msg("web.transactions.add"), OnClick: func() { p.open(panel{openVerb, design.OpenNew}) }}
}

// smartImport opens the Smart+ statement import drawer in place when wired, falling back to
// /documents otherwise.
func (p *ledger) smartImport(ctx context.Context) *widgets.Action {
	a := design.SmartWith(ctx, widgets.Action{
		ID: "import-smart", Label: kit.Msg("web.transactions.importSmart"), Variant: kit.Outline,
		OnClick: func() {
			if p.importer != nil {
				p.open(panel{openVerb, importSmartID})
				return
			}
			p.rc.Navigate(importHref(p.data.Peek(), true))
		},
	}, "web.smart.import")
	return &a
}

func importHref(s sheet, smart bool) string {
	file := "/documents?open=new"
	if smart {
		file += "&smart=yes"
	}
	if accounts := s.look.view().AccountIDs; len(accounts) == 1 {
		file += "&account=" + url.QueryEscape(accounts[0])
	}
	return file
}

// imports lead to the files transactions come from. Imports books nothing twice, shows every line before it
// is added, and can take a whole file back. includeSmart puts the Smart+ entry first on phones, where the
// header button is hidden.
func (p *ledger) imports(s sheet, includeSmart bool) []widgets.MenuEntry {
	smart, file := importHref(s, true), importHref(s, false)
	var out []widgets.MenuEntry
	if includeSmart {
		out = append(out, design.SmartEntry(widgets.MenuEntry{ID: "import-smart", Label: kit.Msg("web.transactions.importSmart.menu"), OnSelect: func() {
			if p.importer != nil {
				p.open(panel{openVerb, importSmartID})
				return
			}
			p.rc.Navigate(smart)
		}}))
	}
	return append(out,
		widgets.MenuEntry{ID: "import", Label: kit.Msg("web.transactions.import"), OnSelect: func() {
			if p.importer != nil {
				p.open(panel{openVerb, importID})
				return
			}
			p.rc.Navigate(file)
		}},
		widgets.MenuEntry{ID: "imports", Label: kit.Msg("web.transactions.imports"), OnSelect: func() { p.rc.Navigate("/documents") }},
		widgets.MenuEntry{Separator: true},
	)
}

// moreMenu is the menu in the head of the page. The menu asks for its entries again for each of them, so
// they are only made anew when what they depend on changes.
func (p *ledger) moreMenu(ctx context.Context) rx.Getter[[]widgets.MenuEntry] {
	changed := func(_, _ []widgets.MenuEntry) bool { return false }
	return rx.NewMemoEqual(ctx, changed, func(t *rx.Track) []widgets.MenuEntry {
		s, _ := p.data.Get(t)
		phone := p.phone(t)
		out := p.more(ctx, s, phone || s.found() == nothingYet)
		choose := func(start func()) widgets.MenuEntry {
			return widgets.MenuEntry{ID: "select", Label: kit.Msg("web.select"), OnSelect: start}
		}
		switch {
		case !phone:
		case s.look.layout != reviewing && s.found() != nothingYet:
			if s.look.layout == listing && s.CanEdit && s.Count > 0 {
				out = append(out, choose(func() { p.chosen.Start() }))
			}
			out = append(append(out, widgets.MenuEntry{Separator: true}), p.arrangements(false)...)
		case s.look.layout == reviewing && s.CanEdit && s.review.Count > 0:
			out = append(out, choose(func() { p.reviewChosen.Start() }))
		}
		return out
	}).Get
}

// more are the rarer things to do, and the pages about transactions as a whole.
func (p *ledger) more(ctx context.Context, s sheet, includeSmart bool) []widgets.MenuEntry {
	open := func(id string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions." + id), OnSelect: func() { p.open(panel{openVerb, id}) }}
	}
	leave := func(id, href string) widgets.MenuEntry {
		return widgets.MenuEntry{ID: id, Label: kit.Msg("web.transactions." + id), OnSelect: func() { p.rc.Navigate(href) }}
	}
	var out []widgets.MenuEntry
	if s.CanEdit && !s.noAccount {
		out = append(p.imports(s, includeSmart), open(lineID), leave("lately", "/activity"), leave("move", "/accounts?open=transfer"), open(templatesID), leave("duplicates", "/duplicates"))
	}
	return append(out, leave("rules", "/rules"), leave("bills", "/recurring"),
		widgets.MenuEntry{ID: "download", Label: kit.Msg("web.transactions.download"), OnSelect: p.download(ctx)},
		leave("exportAll", "/settings?view=data"))
}
