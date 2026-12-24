// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package screens — events.go holds the /events route: the management surface for
// first-class spending events (TX10). It lists each event with its date range,
// total, and transaction count, and offers add / inline-edit / delete. Creating an
// event auto-associates the transactions in its range (with a confirmation count);
// "View transactions" drops the event's date range onto the ledger filter.
package screens

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

const eventDateLayout = "2006-01-02"

// parseEventDate parses a yyyy-mm-dd input into a UTC calendar date; a blank
// string yields the zero time (an open-ended end).
func parseEventDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, true
	}
	t, err := time.Parse(eventDateLayout, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// formatEventRange renders an event's date range for a row ("Jun 1 – Jun 12,
// 2026", or "Jun 1, 2026 – open-ended").
func formatEventRange(e events.Row) string {
	start := e.FirstDay.Format("Jan 2, 2006")
	if e.LastDay.IsZero() {
		return start + " – " + uistate.T("events.openEnded")
	}
	return start + " – " + e.LastDay.Format("Jan 2, 2006")
}

// eventDraft reads the form's text into a draft, or returns the wording for a date it cannot read.
func eventDraft(id, name, first, last, note string) (events.Draft, string) {
	start, ok := parseEventDate(first)
	if !ok {
		return events.Draft{}, uistate.T(events.ProblemFirstDay)
	}
	end, ok := parseEventDate(last)
	if !ok {
		return events.Draft{}, uistate.T("events.problem.unreadable")
	}
	return events.Draft{ID: id, Name: name, FirstDay: start, LastDay: end, Note: note}, ""
}

// eventsTaggedNotice says how many transactions saving an event tagged.
func eventsTaggedNotice(n int) string {
	if n == 0 {
		return uistate.T("events.taggedNone")
	}
	return uistate.TN("events.taggedOne", "events.tagged", n)
}

// takeProposed takes everything on the days of an event that was just saved, except what was proposed
// before: this page cannot let the person choose. The new one does.
func takeProposed(ctx context.Context, area events.API, id string, saved events.Tagged, before events.Choosing) (events.Tagged, error) {
	if saved.Proposed == 0 {
		return saved, nil
	}
	all, err := area.Choosing(ctx, id)
	if err != nil {
		return saved, err
	}
	choice := events.Choice{EventID: id}
	for _, payment := range all.Payments {
		known := slices.ContainsFunc(before.Payments, func(p events.Payment) bool { return p.ID == payment.ID })
		if payment.Place == events.Proposed && !known {
			choice.Take = append(choice.Take, payment.Ref)
		}
	}
	taken, err := area.Choose(ctx, choice)
	saved.Transactions += taken.Transactions
	return saved, err
}

// Events is the /events route — the spending-events management surface (TX10).
func Events() ui.Node {
	host, err := uistate.Kernel()
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()
	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()

	ctx := context.Background()
	page, err := host.Events.Page(ctx)
	if err != nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), Attr("role", "alert"), uistate.KernelProblem(err))})
	}
	today := host.Kernel.Today().Format(eventDateLayout)

	// --- add-form state ---
	adding := ui.UseState(false)
	draftID := ui.UseState("")
	nameS := ui.UseState("")
	startS := ui.UseState(today)
	endS := ui.UseState("")
	noteS := ui.UseState("")
	errS := ui.UseState("")
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	onStart := ui.UseEvent(func(v string) { startS.Set(v) })
	onEnd := ui.UseEvent(func(v string) { endS.Set(v) })
	onNote := ui.UseEvent(func(v string) { noteS.Set(v) })

	resetForm := func() {
		nameS.Set("")
		draftID.Set(kernel.NewID())
		startS.Set(today)
		endS.Set("")
		noteS.Set("")
		errS.Set("")
	}
	openAdd := ui.UseEvent(Prevent(func() { resetForm(); adding.Set(true) }))
	cancelAdd := ui.UseEvent(Prevent(func() { adding.Set(false); errS.Set("") }))
	saveAdd := ui.UseEvent(Prevent(func() {
		draft, problem := eventDraft(draftID.Get(), nameS.Get(), startS.Get(), endS.Get(), noteS.Get())
		if problem != "" {
			errS.Set(problem)
			return
		}
		saved, err := host.Events.Add(ctx, draft)
		if err == nil {
			saved, err = takeProposed(ctx, host.Events, draft.ID, saved, events.Choosing{})
		}
		if err != nil {
			errS.Set(uistate.KernelProblem(err))
			return
		}
		uistate.PostNotice(eventsTaggedNotice(saved.Transactions), false)
		adding.Set(false)
		resetForm()
	}))

	// --- row callbacks ---
	saveEvent := func(edit events.Edit) string {
		before, err := host.Events.Choosing(ctx, edit.ID)
		if err != nil {
			return uistate.KernelProblem(err)
		}
		saved, err := host.Events.Edit(ctx, edit)
		if err == nil {
			_, err = takeProposed(ctx, host.Events, edit.ID, saved, before)
		}
		if err != nil {
			return uistate.KernelProblem(err)
		}
		uistate.PostNotice(uistate.T("events.saved"), false)
		return ""
	}
	deleteEvent := func(e events.Row) {
		uistate.ConfirmModal(uistate.T("events.deleteConfirm", e.Name), true, func(ok bool) {
			if !ok {
				return
			}
			if _, err := host.Events.Remove(ctx, e.ID); err != nil {
				uistate.PostNotice(uistate.KernelProblem(err), true)
			}
		})
	}
	viewEvent := func(e events.Row) {
		f := txFilter.Get()
		f.From = e.FirstDay.Format(eventDateLayout)
		if e.LastDay.IsZero() {
			f.To = ""
		} else {
			f.To = e.LastDay.Format(eventDateLayout)
		}
		f = f.Normalize()
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	var addForm ui.Node = Fragment()
	if adding.Get() {
		addForm = Div(css.Class("card", tw.P3, tw.Mb3), Attr("data-testid", "event-add-form"),
			Div(css.Class(tw.Grid, tw.Gap2),
				Label(css.Class("fctrl-label"), uistate.T("events.name")),
				Input(css.Class("field"), Type("text"), Placeholder(uistate.T("events.namePh")),
					Attr("data-testid", "event-name"), OnInput(onName), uiw.FieldValue(nameS.Get())),
				Div(css.Class(tw.Flex, tw.Gap2),
					Div(css.Class(tw.Flex1),
						Label(css.Class("fctrl-label"), uistate.T("events.start")),
						Input(css.Class("field"), Type("date"), Attr("data-testid", "event-start"), OnInput(onStart), uiw.FieldValue(startS.Get()))),
					Div(css.Class(tw.Flex1),
						Label(css.Class("fctrl-label"), uistate.T("events.end")),
						Input(css.Class("field"), Type("date"), Attr("data-testid", "event-end"), OnInput(onEnd), uiw.FieldValue(endS.Get()))),
				),
				Span(css.Class("text-dim", tw.FontSM), uistate.T("events.endHint")),
				Label(css.Class("fctrl-label"), uistate.T("events.note")),
				Input(css.Class("field"), Type("text"), Placeholder(uistate.T("events.notePh")), OnInput(onNote), uiw.FieldValue(noteS.Get())),
				If(errS.Get() != "", Div(css.Class("form-error"), Attr("role", "alert"), errS.Get())),
				Div(css.Class(tw.Flex, tw.Gap2),
					Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "event-save"),
						OnClick(saveAdd), uistate.T("events.save")),
					Button(css.Class("btn btn-ghost"), Type("button"), OnClick(cancelAdd), uistate.T("events.cancel")),
				),
			),
		)
	}

	var list ui.Node
	if len(page.Events) == 0 {
		list = uiw.EmptyState(uiw.EmptyStateProps{
			Icon:   icon.Calendar,
			Body:   uistate.T("events.empty"),
			Class:  "empty-cta",
			TestID: "events-empty",
			Action: uiw.ActionButton(uiw.ActionButtonProps{
				Label:   uistate.T("events.add"),
				Icon:    icon.Plus,
				Kind:    uiw.ActionPrimary,
				TestID:  "events-empty-add",
				OnClick: func() { resetForm(); adding.Set(true) },
			}),
		})
	} else {
		list = Div(css.Class(tw.Grid, tw.Gap2), Attr("data-testid", "events-list"),
			MapKeyed(page.Events,
				func(e events.Row) any { return e.ID + string(e.Stamp) },
				func(e events.Row) ui.Node {
					// Show the SIGNED net (spending negative, income positive) rather
					// than spend-only: an event whose range caught income too would
					// otherwise read a misleading $0.00.
					net := fmtMoney(e.Net.Amount)
					if !e.Net.Complete() {
						net += " " + uistate.T("events.missingRates", strings.Join(e.Net.Missing, ", "))
					}
					return ui.CreateElement(eventRow, eventRowProps{
						Event:    e,
						CanEdit:  page.CanEdit,
						SpendStr: net,
						OnSave:   saveEvent,
						OnDelete: deleteEvent,
						OnView:   viewEvent,
					})
				},
			),
		)
	}

	return Fragment(
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Mb3),
			H2(css.Class(tw.TextLg, tw.FontSemibold), uistate.T("events.title")),
			If(page.CanEdit, Button(css.Class("btn btn-primary", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
				Attr("data-testid", "events-add"), Title(uistate.T("events.addTitle")), OnClick(openAdd),
				uiw.Icon(icon.Plus, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("events.add")))),
		),
		addForm,
		list,
	)
}

// eventRowProps configures one event row on the /events surface.
type eventRowProps struct {
	Event    events.Row
	CanEdit  bool
	SpendStr string
	// OnSave returns the wording of a problem, or "" once the event is saved.
	OnSave   func(events.Edit) string
	OnDelete func(events.Row)
	OnView   func(events.Row)
}

// eventRow renders one event: its name, date range, total and count, plus
// inline-edit / delete / view-transactions actions. It owns its handler hooks
// (per the GWC rule: On* handlers live in a per-row component, never in a loop)
// and an internal edit-mode state seeded from the event.
func eventRow(props eventRowProps) ui.Node {
	e := props.Event
	editing := ui.UseState(false)
	nameS := ui.UseState(e.Name)
	startS := ui.UseState(e.FirstDay.Format(eventDateLayout))
	endInit := ""
	if !e.LastDay.IsZero() {
		endInit = e.LastDay.Format(eventDateLayout)
	}
	endS := ui.UseState(endInit)
	noteS := ui.UseState(e.Note)
	errS := ui.UseState("")
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	onStart := ui.UseEvent(func(v string) { startS.Set(v) })
	onEnd := ui.UseEvent(func(v string) { endS.Set(v) })
	onNote := ui.UseEvent(func(v string) { noteS.Set(v) })

	startEdit := ui.UseEvent(Prevent(func() { editing.Set(true) }))
	cancelEdit := ui.UseEvent(Prevent(func() {
		nameS.Set(e.Name)
		startS.Set(e.FirstDay.Format(eventDateLayout))
		endS.Set(endInit)
		noteS.Set(e.Note)
		errS.Set("")
		editing.Set(false)
	}))
	saveEdit := ui.UseEvent(Prevent(func() {
		draft, problem := eventDraft(e.ID, nameS.Get(), startS.Get(), endS.Get(), noteS.Get())
		draft.Planned = e.Planned // this form does not show it
		if problem == "" {
			problem = props.OnSave(events.Edit{Draft: draft, Stamp: e.Stamp})
		}
		if problem != "" {
			errS.Set(problem)
			return
		}
		editing.Set(false)
	}))
	del := ui.UseEvent(Prevent(func() { props.OnDelete(e) }))
	view := ui.UseEvent(Prevent(func() { props.OnView(e) }))

	if editing.Get() {
		return Div(css.Class("card", tw.P3), Attr("data-testid", "event-row-"+e.ID),
			Div(css.Class(tw.Grid, tw.Gap2),
				Input(css.Class("field"), Type("text"), OnInput(onName), uiw.FieldValue(nameS.Get())),
				Div(css.Class(tw.Flex, tw.Gap2),
					Input(css.Class("field", tw.Flex1), Type("date"), OnInput(onStart), uiw.FieldValue(startS.Get())),
					Input(css.Class("field", tw.Flex1), Type("date"), OnInput(onEnd), uiw.FieldValue(endS.Get())),
				),
				Input(css.Class("field"), Type("text"), Placeholder(uistate.T("events.notePh")), OnInput(onNote), uiw.FieldValue(noteS.Get())),
				If(errS.Get() != "", Div(css.Class("form-error"), Attr("role", "alert"), errS.Get())),
				Div(css.Class(tw.Flex, tw.Gap2),
					Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "event-row-save-"+e.ID),
						OnClick(saveEdit), uistate.T("events.save")),
					Button(css.Class("btn btn-ghost"), Type("button"), OnClick(cancelEdit), uistate.T("events.cancel")),
				),
			),
		)
	}

	return Div(css.Class("card", tw.P3, tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap2),
		Attr("data-testid", "event-row-"+e.ID),
		Div(css.Class(tw.Flex1),
			Div(css.Class(tw.FontSemibold), e.Name),
			Div(css.Class("text-dim", tw.FontSM), formatEventRange(e)),
			If(e.Note != "", Div(css.Class("text-dim", tw.FontSM), e.Note)),
			Div(css.Class("text-dim", tw.FontSM), uistate.TN("events.rowMetaOne", "events.rowMeta", e.Transactions, props.SpendStr)),
		),
		Div(css.Class(tw.InlineFlex, tw.ItemsCenter, tw.Gap15),
			Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "event-view-"+e.ID),
				Title(uistate.T("events.viewTitle")), OnClick(view), uistate.T("events.view")),
			If(props.CanEdit, Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "event-edit-"+e.ID),
				OnClick(startEdit), uistate.T("events.edit"))),
			If(props.CanEdit, Button(css.Class("btn btn-ghost btn-sm"), Type("button"), Attr("data-testid", "event-delete-"+e.ID),
				OnClick(del), uistate.T("events.delete"))),
		),
	)
}
