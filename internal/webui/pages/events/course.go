// SPDX-License-Identifier: MIT

package events

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// showKey is the word of the address for the event in the picture.
const showKey = "show"

// drawn is the course of an event, with the event it was loaded for.
type drawn struct {
	id string
	events.Course
}

// timeline is the picture of the page: how the cost of one event grew day by day, against what was
// planned. It begins with the event of the answer. While no event has a payment there is none.
type timeline struct {
	page rx.Getter[events.Page]
	data *design.Data[drawn]
	// id is the event to draw, "" for none.
	id rx.Getter[string]
	rc *router.Context
}

func picture(ctx context.Context, rc *router.Context, area events.API, page rx.Getter[events.Page]) h.Node {
	asked := rx.At(rc.Query, showKey)
	l := &timeline{page: page, rc: rc, id: func(t *rx.Track) string { return shown(page(t), asked(t)) }}
	l.data = design.ReadBy(ctx, l.id, func(ctx context.Context, id string) (drawn, error) {
		if id == "" {
			return drawn{}, nil
		}
		course, err := area.Course(ctx, id)
		if errors.Is(err, kernel.ErrNotFound) { // it was removed; the page is about to say so
			return drawn{}, nil
		}
		return drawn{id, course}, err
	})
	there := func(t *rx.Track) bool {
		if l.id(t) == "" {
			return false
		}
		now, ok := l.data.Get(t)
		return !ok || now.id != ""
	}
	return h.If(there, l.draw)
}

// shown is the event to draw: the one asked for, else the one of the answer, else the latest. One
// without payments has no picture.
func shown(page events.Page, asked string) string {
	paid := withPayments(page)
	if page.Focus != nil {
		for _, id := range []string{asked, page.Focus.ID} {
			if slices.ContainsFunc(paid, func(e events.Row) bool { return e.ID == id }) {
				return id
			}
		}
	}
	if len(paid) == 0 {
		return ""
	}
	return paid[0].ID
}

func withPayments(page events.Page) []events.Row {
	return slices.DeleteFunc(slices.Clone(page.Events), func(e events.Row) bool { return e.Transactions == 0 })
}

func (l *timeline) course(t *rx.Track) drawn { now, _ := l.data.Get(t); return now }

// event is the one whose course has loaded, falling back to the chosen event while its course is on
// the way so the picture keeps its room and title from the first frame.
func (l *timeline) event(t *rx.Track) events.Row {
	id, all := cmp.Or(l.course(t).id, l.id(t)), l.page(t).Events
	if i := slices.IndexFunc(all, func(e events.Row) bool { return e.ID == id }); i >= 0 {
		return all[i]
	}
	return events.Row{}
}

func (l *timeline) draw(ctx context.Context) h.Node {
	line := design.LineOpts{
		Line: func(t *rx.Track) []design.DayAmount {
			return amounts(l.course(t).Days, func(d events.CourseDay) money.Money { return d.Total.Amount })
		},
		Name: kit.Msg("web.events.course.cost"), OtherName: kit.Msg("web.events.course.planned"),
		Other: func(t *rx.Track) []design.DayAmount {
			course := l.course(t)
			if course.Planned == nil {
				return nil
			}
			return amounts(course.Days, func(events.CourseDay) money.Money { return *course.Planned })
		},
		Says:  func(t *rx.Track, day time.Time) string { return says(ctx, l.course(t).Days, day) },
		Today: func(t *rx.Track) time.Time { return l.page(t).Today },
	}
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "course", Title: kit.Fn(func(t *rx.Track) string { return courseTitle(ctx, l.event(t)) }),
		Control: l.pick, Picture: design.LinePicture(line),
		Choose:      func(string) { goTo(l.rc, chooseKey, l.course(rx.Untracked()).id) },
		ChooseLabel: kit.Msg("web.events.course.payments"),
		Note: func(t *rx.Track) []design.Sentence {
			ev := l.event(t)
			return append(leftOut(ctx, ev.Net), notCounted(ctx, ev.LeftOut, ev.Later)...)
		},
		Empty:   &widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.events.course.oneDay"), Text: kit.Msg("web.events.course.oneDay.text")},
		IsEmpty: func(t *rx.Track) bool { c := l.course(t); return c.id != "" && len(c.Days) < 2 },
		Waits:   func(t *rx.Track) bool { return l.course(t).id != l.id(t) },
	})
}

func amounts(days []events.CourseDay, pick func(events.CourseDay) money.Money) []design.DayAmount {
	out := make([]design.DayAmount, len(days))
	for i, day := range days {
		out[i] = design.DayAmount{Day: day.Day, Amount: pick(day)}
	}
	return out
}

// says is what happened on a day: "2 payments, $310.00". A day without one says nothing.
func says(ctx context.Context, days []events.CourseDay, on time.Time) string {
	i := slices.IndexFunc(days, func(d events.CourseDay) bool { return d.Day.Equal(on) })
	if i < 0 || days[i].Payments == 0 {
		return ""
	}
	day := days[i]
	return design.Plural(ctx, "web.events.course.day", day.Payments, i18n.Str("amount", design.FullAmount(day.Cost.Amount)))
}

// courseTitle is the message of the picture.
func courseTitle(ctx context.Context, event events.Row) string {
	name := design.Named("event", event.Name)
	if event.Left == nil {
		return i18n.T(ctx, "web.events.course.title", name)
	}
	left := i18n.Str("amount", absText(event.Left.Amount))
	switch {
	case event.Left.Amount.IsNegative():
		return i18n.T(ctx, "web.events.course.title.over", name, left)
	case event.Left.Amount.IsZero():
		return i18n.T(ctx, "web.events.course.title.even", name)
	}
	return i18n.T(ctx, "web.events.course.title.left", name, left)
}

// pick chooses the event in the picture. With a single one there is nothing to choose.
func (l *timeline) pick(context.Context) h.Node {
	return h.If(func(t *rx.Track) bool { return len(withPayments(l.page(t))) > 1 }, func(ctx context.Context) h.Node {
		chosen := rx.New("")
		rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(l.id(t)) })
		return kit.Select(ctx, kit.SelectOpts{
			Common: kit.Common{ID: "event"}, Label: kit.Msg("web.events.course.pick"), Value: chosen,
			OptionsFn: func(t *rx.Track) []kit.Option {
				var out []kit.Option
				for _, event := range withPayments(l.page(t)) {
					out = append(out, kit.Option{Value: event.ID, Label: kit.Lit(event.Name)})
				}
				return out
			},
			OnChange: l.show,
		})
	})
}

// show draws another event. What is open beside the page stays.
func (l *timeline) show(id string) {
	at := l.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Set(showKey, id)
	l.rc.Navigate(at.Path+"?"+query.Encode(), router.WithScroll(false))
}
