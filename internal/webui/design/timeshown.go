// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// RangeOpts parameterises TimeShown.
type RangeOpts struct {
	// Today is the household's day, usually Runtime.Today, so that the name follows when a new day begins.
	Today rx.Getter[time.Time]
	// First is the day of the first record, for the list of months. Leave it out for two years.
	First rx.Getter[time.Time]
	// Shown is the time the page shows when that is not what the address says, for example the one
	// used last. Without a time in it the page shows everything.
	Shown rx.Getter[Range]
	// Choose hears of a new time after the address has it, for example to remember it.
	Choose func(Range)
	// Against also asks what to compare with.
	Against bool
}

// TimeShown is the button that names the time a page shows, for its scope. It opens a drawer,
// ?open=time, with the usual times, any month and any two days. The keys [ and ] go to the time
// before and after, as long as this one.
func TimeShown(ctx context.Context, rc *router.Context, o RangeOpts) h.Node {
	if o.Shown == nil {
		o.Shown = RangeOf(rc)
	}
	show := func(r Range) {
		setRange(rc, r)
		if o.Choose != nil {
			o.Choose(r)
		}
	}
	key := func(combo string, by int) h.Item {
		return SingleKeyShortcut(ctx, combo, func(h.Event) {
			next, ok := o.Shown(rx.Untracked()).step(by, o.Today(rx.Untracked()))
			if ok && rc.PeekQuery(OpenKey) == "" { // a drawer covers the page
				show(next)
			}
		}, h.SkipEditable())
	}
	language := i18n.Locale(ctx)
	name := func(t *rx.Track) string { language(t); return o.Shown(t).name(ctx, o.Today(t)) }
	title := kit.Msg("web.time")
	return h.Div(key("[", -1), key("]", 1),
		Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "time-open", AriaLabel: kit.Fn(func(t *rx.Track) string { return title.Getter(ctx)(t) + ": " + name(t) })},
			Label:  kit.Fn(name), Trailing: iconOpen.Draw, Variant: kit.Outline,
			OnClick: func() { rc.SetQuery(OpenKey, openTime, router.WithScroll(false)) },
		}),
		h.Span(ds.SrOnly, h.Aria("live", "polite"), h.Text(name)),
		Drawer(ctx, DrawerOpts{
			id: timeID, Key: rx.At(rc.Query, OpenKey), Title: func(string) kit.Text { return title }, Close: func() { setWord(rc, OpenKey, "") },
			Body: func(ctx context.Context, _ string, _ func()) h.Node { return o.form(ctx, show) },
		}))
}

// The choices of the drawer that are no word of the address.
const (
	thisMonth  = "thisMonth"
	lastMonth  = "lastMonth"
	thisYear   = "thisYear"
	lastYear   = "lastYear"
	lastTwelve = "months"
	everything = "all"
	oneMonth   = "month"
	otherDays  = "days"
	asNow      = "now" // a time that only an address or a key could ask for
)

// timeDraft is the drawer as filled in.
type timeDraft struct {
	Choice, Month, Against string
	From, To               time.Time
}

func (o RangeOpts) form(ctx context.Context, show func(Range)) h.Node {
	today, now := o.Today(rx.Untracked()), o.Shown(rx.Untracked())
	model := validate.NewTypedFormEqual(ctx, draftOf(now, today), func(a, b timeDraft) bool { return reflect.DeepEqual(a, b) })
	chosen := func(d timeDraft) Range { return d.shown(now, today) }
	fields := append(plainFields(o.fields(ctx, model, now, today)), saysField(func(t *rx.Track) []Sentence {
		from, to, ok := chosen(model.Value(t)).days(today)
		if !ok || to.Before(from) {
			return nil
		}
		return []Sentence{Say("web.time.shows", Word("days", daysText(ctx, from, to)))}
	}))
	return plainForm(ctx, func(t *rx.Track) { model.Value(t) }, widgets.FormOpts[turn]{
		Fields: fields, SubmitLabel: kit.Msg("web.time.show"),
		OnSubmit: func(context.Context, turn) error { show(chosen(model.Peek())); return nil },
	})
}

func (o RangeOpts) fields(ctx context.Context, model *validate.TypedForm[timeDraft], now Range, today time.Time) []widgets.FormField[timeDraft] {
	language := i18n.Locale(ctx)
	options := choicesOf("web.time.", thisMonth, lastMonth, lastTwelve, thisYear, lastYear, everything, oneMonth, otherDays)
	options[2].Label = kit.Fn(func(t *rx.Track) string { language(t); return Range{Months: 12}.name(ctx, today) })
	options[6].Label = kit.Msg("web.time.oneMonth")
	if model.Peek().Choice == asNow {
		options = append(options, kit.Option{Value: asNow, Label: kit.Fn(func(t *rx.Track) string { language(t); return now.name(ctx, today) })})
	}
	only := func(choice string) func(*rx.Track, func(string) string) bool {
		return func(t *rx.Track, _ func(string) string) bool { return model.Value(t).Choice != choice }
	}
	fields := []widgets.FormField[timeDraft]{
		TextInput(model, widgets.Field{Name: "choice", Kind: widgets.FieldRadio, Label: kit.Msg("web.time"), Options: options},
			func(d timeDraft) string { return d.Choice }, func(d *timeDraft, v string) { d.Choice = v }),
		TextInput(model, widgets.Field{Name: "month", Kind: widgets.FieldSelect, Label: kit.Msg("web.time.month"), Hidden: only(oneMonth), Options: o.months(ctx, model.Peek().Month, today)},
			func(d timeDraft) string { return d.Month }, func(d *timeDraft, v string) { d.Month = v }),
		DayInput(model, widgets.Field{Name: "from", Label: kit.Msg("web.time.from"), Required: true, Hidden: only(otherDays)},
			func(d timeDraft) time.Time { return d.From }, func(d *timeDraft, v time.Time) { d.From = v }),
		DayInput(model, widgets.Field{Name: "to", Label: kit.Msg("web.time.to"), Required: true, Hidden: only(otherDays), Validate: func(string, func(string) string) kit.Text {
			if d := model.Peek(); d.To.Before(d.From) {
				return kit.Msg("web.time.order")
			}
			return kit.Text{}
		}}, func(d timeDraft) time.Time { return d.To }, func(d *timeDraft, v time.Time) { d.To = v }),
	}
	if o.Against {
		against := choicesOf("web.time.against.", "auto", AgainstBefore, AgainstYear, AgainstNone)
		against[0].Value = ""
		fields = append(fields, TextInput(model, widgets.Field{Name: "against", Kind: widgets.FieldSelect, Label: kit.Msg("web.time.against"), Options: against,
			Hidden: func(t *rx.Track, _ func(string) string) bool { return model.Value(t).Choice == everything }},
			func(d timeDraft) string { return d.Against }, func(d *timeDraft, v string) { d.Against = v }))
	}
	return fields
}

// choicesOf returns options whose labels are messages: the prefix and the value.
func choicesOf(prefix string, values ...string) []kit.Option {
	options := make([]kit.Option, len(values))
	for i, value := range values {
		options[i] = kit.Option{Value: value, Label: kit.Msg(prefix + value)}
	}
	return options
}

// months lists the months from today back to the first record, newest first, and chosen if it is
// not among them.
func (o RangeOpts) months(ctx context.Context, chosen string, today time.Time) []kit.Option {
	language := i18n.Locale(ctx)
	first := today.AddDate(-2, 0, 0)
	if o.First != nil {
		if day := o.First(rx.Untracked()); !day.IsZero() {
			first = day
		}
	}
	var options []kit.Option
	add := func(month time.Time) {
		m := month
		options = append(options, kit.Option{Value: m.Format(monthLayout), Label: kit.Fn(func(t *rx.Track) string {
			language(t)
			return Month(m)
		})})
	}
	for month := monthOf(today); !month.Before(monthOf(first)); month = month.AddDate(0, -1, 0) {
		add(month)
	}
	if month, err := time.Parse(monthLayout, chosen); err == nil && !slices.ContainsFunc(options, func(o kit.Option) bool { return o.Value == chosen }) {
		add(month)
	}
	return options
}

// draftOf fills the drawer in with the time that is shown. The fields that are out of sight hold
// something sensible for the person who turns to them.
func draftOf(now Range, today time.Time) timeDraft {
	month := monthOf(today)
	d := timeDraft{Choice: asNow, Month: month.Format(monthLayout), From: month, To: today, Against: now.Against}
	if from, to, ok := now.days(today); ok {
		d.Month, d.From, d.To = from.Format(monthLayout), from, to
	}
	switch {
	case now.Month == month.Format(monthLayout), now.Months == 1:
		d.Choice = thisMonth
	case now.Month == month.AddDate(0, -1, 0).Format(monthLayout):
		d.Choice = lastMonth
	case now.Month != "":
		d.Choice = oneMonth
	case now.Year == today.Format(yearLayout):
		d.Choice = thisYear
	case now.Year == month.AddDate(-1, 0, 0).Format(yearLayout):
		d.Choice = lastYear
	case now.Months == 12:
		d.Choice = lastTwelve
	case !now.From.IsZero():
		d.Choice = otherDays
	case now.Year == "" && now.Months == 0:
		d.Choice = everything
	}
	return d
}

// shown is the time the drawer asks for.
func (d timeDraft) shown(now Range, today time.Time) Range {
	month := monthOf(today)
	var r Range
	switch d.Choice {
	case thisMonth:
		r.Months = 1
	case lastMonth:
		r.Month = month.AddDate(0, -1, 0).Format(monthLayout)
	case lastTwelve:
		r.Months = 12
	case thisYear:
		r.Year = today.Format(yearLayout)
	case lastYear:
		r.Year = month.AddDate(-1, 0, 0).Format(yearLayout)
	case everything:
		r.All = true
	case oneMonth:
		r.Month = d.Month
	case otherDays:
		r.From, r.To = d.From, d.To
	default:
		r = now
	}
	r.Against = d.Against
	return r
}
