// SPDX-License-Identifier: MIT

package events

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// editor is the drawer that opens when the address names an event.
func editor(ctx context.Context, rc *router.Context, area events.API, data *design.Data[events.Page]) h.Node {
	id := rx.At(rc.Query, design.OpenKey)
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   id,
		Ready: data.Ready,
		Close: func() { rc.SetQuery(design.OpenKey, "") },
		Title: func(id string) kit.Text {
			if id == design.OpenNew {
				return kit.Msg("web.events.form.add")
			}
			return kit.Msg("web.events.form.edit")
		},
		Body: func(ctx context.Context, id string, close func()) h.Node {
			return form(ctx, area, data.Peek(), id, close)
		},
	})
}

func form(ctx context.Context, area events.API, page events.Page, id string, close func()) h.Node {
	count := rx.New(0)
	done := func(tagged events.Tagged, err error) (kernel.Receipt, error) {
		count.Set(tagged.Transactions)
		return tagged.Receipt, err
	}
	o := design.EditorOpts[events.Draft]{
		Initial: events.Draft{ID: kernel.NewID(), FirstDay: page.Today}, Fields: fields, Close: close,
		SaveLabel: kit.Msg("web.events.form.save"), Saved: outcome(ctx, "web.events.added", count.Get),
		Save: func(ctx context.Context, draft events.Draft) (kernel.Receipt, error) {
			return done(area.Add(ctx, draft))
		},
	}
	if id != design.OpenNew {
		i := slices.IndexFunc(page.Events, func(row events.Row) bool { return row.ID == id })
		if i < 0 {
			return design.Gone(ctx, close)
		}
		row := page.Events[i]
		o.Initial, o.Saved = row.Draft, outcome(ctx, "web.events.saved", count.Get)
		o.Save = func(ctx context.Context, draft events.Draft) (kernel.Receipt, error) {
			return done(area.Edit(ctx, events.Edit{Draft: draft, Stamp: row.Stamp}))
		}
		o.RemoveLabel, o.Removed = kit.Msg("web.events.form.remove"), kit.Msg("web.events.removed")
		o.Remove = func(ctx context.Context) (kernel.Receipt, error) { return area.Remove(ctx, id) }
	}
	return design.Editor(ctx, o)
}

// outcome says what was saved and how many transactions came with it.
func outcome(ctx context.Context, key string, count rx.Getter[int]) kit.Text {
	return kit.Fn(func(t *rx.Track) string {
		if n := count(t); n > 0 {
			return i18n.Plural(ctx, key, float64(n), i18n.Int("count", n))
		}
		return i18n.T(ctx, key+".none")
	})
}

func fields(model *validate.TypedForm[events.Draft]) []widgets.FormField[events.Draft] {
	return []widgets.FormField[events.Draft]{
		design.TextInput(model, widgets.Field{Name: "name", Label: kit.Msg("web.events.form.name"), Placeholder: kit.Msg("web.events.form.namePh"), Required: true},
			func(d events.Draft) string { return d.Name }, func(d *events.Draft, v string) { d.Name = v }),
		design.DayInput(model, widgets.Field{Name: "firstDay", Label: kit.Msg("web.events.form.first"), Required: true},
			func(d events.Draft) time.Time { return d.FirstDay }, func(d *events.Draft, v time.Time) { d.FirstDay = v }),
		design.DayInput(model, widgets.Field{Name: "lastDay", Label: kit.Msg("web.events.form.last"), Help: kit.Msg("web.events.form.lastHelp")},
			func(d events.Draft) time.Time { return d.LastDay }, func(d *events.Draft, v time.Time) { d.LastDay = v }),
		design.TextInput(model, widgets.Field{Name: "note", Kind: widgets.FieldTextarea, Label: kit.Msg("web.events.form.note")},
			func(d events.Draft) string { return d.Note }, func(d *events.Draft, v string) { d.Note = v }),
	}
}
