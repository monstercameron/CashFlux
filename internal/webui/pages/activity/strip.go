// SPDX-License-Identifier: MIT

package activity

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// dayKey is the word of the address for the one day whose changes are listed.
const dayKey = "day"

func (p *history) day(t *rx.Track) time.Time { return viewAt(p.rc)(t).Day }

// strip is the time line above the list: how much was changed on each of the last days. A press on
// a day lists only that day, and a press on it again all of them. Without a change on it there is none.
func (p *history) strip(ctx context.Context, page rx.Getter[activity.Page]) h.Node {
	there := func(t *rx.Track) bool {
		now := page(t)
		return !now.Partial && (!p.day(t).IsZero() || slices.ContainsFunc(now.Lately, func(d activity.DayCount) bool { return d.Count > 0 }))
	}
	edge := func(end func([]activity.DayCount) activity.DayCount) rx.Getter[time.Time] {
		return func(t *rx.Track) time.Time {
			if days := page(t).Lately; len(days) > 0 {
				return end(days).Day
			}
			return page(t).Today
		}
	}
	return h.If(there, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "days", Title: kit.Msg("web.activity.strip"), Pointed: p.pointed,
			Picture: design.StripPicture(design.StripOpts{
				From:   edge(func(days []activity.DayCount) activity.DayCount { return days[0] }),
				To:     edge(func(days []activity.DayCount) activity.DayCount { return days[len(days)-1] }),
				Days:   func(t *rx.Track) []design.StripDay { return inked(ctx, page(t).Lately) },
				Today:  func(t *rx.Track) time.Time { return page(t).Today },
				Chosen: p.day,
			}),
			Choose: p.choose,
			ChooseLabel: kit.Fn(func(t *rx.Track) string {
				if at := p.pointed.Get(t); !p.day(t).IsZero() && (at == "" || at == design.PartOfDay(p.day(t))) {
					return i18n.T(ctx, "web.activity.strip.all")
				}
				now := page(t)
				if day := stripTargetDay(p.pointed.Get(t), now.Lately); !day.IsZero() {
					return i18n.T(ctx, "web.activity.strip.day.one", i18n.Str("day", design.DayAlone(ctx, day, now.Today)))
				}
				return i18n.T(ctx, "web.activity.strip.day")
			}),
		})
	})
}

func stripTargetDay(pointed string, days []activity.DayCount) time.Time {
	if day := design.DayOfPart(pointed); !day.IsZero() {
		return day
	}
	if len(days) == 0 {
		return time.Time{}
	}
	return slices.MaxFunc(days, func(a, b activity.DayCount) int {
		if c := cmp.Compare(a.Count, b.Count); c != 0 {
			return c
		}
		return a.Day.Compare(b.Day)
	}).Day
}

// choose lists one day, or all of them when that day is listed already. A stretch of days that was
// chosen before might leave the day out, so it goes.
func (p *history) choose(part string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	query.Del(daysKey)
	query.Del(showKey)
	query.Del(dayKey)
	if chosen := design.DayOfPart(part); !chosen.Equal(p.day(rx.Untracked())) {
		query.Set(dayKey, chosen.Format(time.DateOnly))
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

func inked(ctx context.Context, days []activity.DayCount) []design.StripDay {
	out := make([]design.StripDay, len(days))
	for i, day := range days {
		out[i] = design.StripDay{Day: day.Day, Count: day.Count, Value: i18n.T(ctx, "web.activity.strip.none")}
		if day.Count > 0 {
			out[i].Value = i18n.Plural(ctx, "web.activity.strip.count", float64(day.Count), i18n.Str("count", design.Decimal(int64(day.Count), 0)))
		}
		if day.Mine > 0 {
			out[i].Note = i18n.Plural(ctx, "web.activity.strip.mine", float64(day.Mine), i18n.Str("count", design.Decimal(int64(day.Mine), 0)))
		}
	}
	return out
}
