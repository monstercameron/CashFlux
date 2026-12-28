// SPDX-License-Identifier: MIT

package events

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// form adds or changes an event. When payments on its days wait for an answer, choosing them comes next.
func form(ctx context.Context, area events.API, page events.Page, id, fresh string, close func(), choose func(id string)) h.Node {
	taken, waiting, asks := rx.New(0), rx.New(0), false
	done := func(tagged events.Tagged, err error) (kernel.Receipt, error) {
		taken.Set(tagged.Transactions)
		waiting.Set(tagged.Proposed)
		return tagged.Receipt, err
	}
	added := events.Draft{ID: fresh, FirstDay: page.Today}
	o := design.EditorOpts[events.Draft]{
		Initial: added, Fields: fields(page.Currency), GiveUp: close,
		SaveLabel: kit.Msg("web.events.form.save"), Saved: outcome(ctx, taken.Get, waiting.Get),
		Save: func(ctx context.Context, draft events.Draft) (kernel.Receipt, error) {
			tagged, err := area.Add(ctx, draft)
			asks = err == nil && tagged.Proposed > 0
			return done(tagged, err)
		},
	}
	if id != design.OpenNew {
		i := slices.IndexFunc(page.Events, func(row events.Row) bool { return row.ID == id })
		if i < 0 {
			return design.Gone(ctx, close)
		}
		row := page.Events[i]
		o.Initial, o.Stored, o.Saved = row.Draft, true, kit.Msg("web.events.saved")
		o.Save = func(ctx context.Context, draft events.Draft) (kernel.Receipt, error) {
			tagged, err := area.Edit(ctx, events.Edit{Draft: draft, Stamp: row.Stamp})
			moved := !draft.FirstDay.Equal(row.FirstDay) || !draft.LastDay.Equal(row.LastDay)
			asks = err == nil && moved && tagged.Proposed > 0
			return done(tagged, err)
		}
		o.RemoveLabel, o.Removed = kit.Msg("web.events.form.remove"), kit.Msg("web.events.removed")
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return area.Remove(ctx, id) }
	}
	o.Close = func() {
		if asks {
			choose(o.Initial.ID)
			return
		}
		close()
	}
	return design.Editor(ctx, o)
}

// outcome says what came with a new event, and what is still open.
func outcome(ctx context.Context, taken, waiting rx.Getter[int]) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		count := taken(t)
		switch {
		case count > 0:
			return i18n.Plural(ctx, "web.events.added", float64(count), design.Count("count", count))
		case waiting(t) > 0:
			return i18n.T(ctx, "web.events.added.choose")
		}
		return i18n.T(ctx, "web.events.added.none")
	})
}

// fields are those of the form. An amount that was planned before keeps its currency.
func fields(base string) func(*validate.TypedForm[events.Draft]) []widgets.FormField[events.Draft] {
	currencyOf := func(d events.Draft) string {
		if d.Planned != nil {
			return d.Planned.Currency
		}
		return base
	}
	return func(model *validate.TypedForm[events.Draft]) []widgets.FormField[events.Draft] {
		return []widgets.FormField[events.Draft]{
			design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.events.form.name"), Placeholder: kit.Msg("web.events.form.namePh"), Required: true},
				func(d events.Draft) string { return d.Name }, func(d *events.Draft, v string) { d.Name = v }),
			design.DayInput(model, widgets.Field{Name: "firstDay", Label: kit.Msg("web.events.form.first"), Required: true},
				func(d events.Draft) time.Time { return d.FirstDay }, func(d *events.Draft, v time.Time) { d.FirstDay = v }),
			design.DayInput(model, widgets.Field{Name: "lastDay", Label: kit.Msg("web.events.form.last"), Help: kit.Msg("web.events.form.lastHelp")},
				func(d events.Draft) time.Time { return d.LastDay }, func(d *events.Draft, v time.Time) { d.LastDay = v }),
			design.AmountInput(model, widgets.Field{Name: "planned", Label: kit.Msg("web.events.form.planned"), Help: kit.Msg("web.events.form.plannedHelp")},
				func(d events.Draft) *money.Money { return d.Planned }, func(d *events.Draft, v *money.Money) { d.Planned = v }, currencyOf),
			design.TextInput(model, widgets.Field{Name: "note", Kind: widgets.FieldTextarea, Label: kit.Msg("web.events.form.note")},
				func(d events.Draft) string { return d.Note }, func(d *events.Draft, v string) { d.Note = v }),
		}
	}
}
