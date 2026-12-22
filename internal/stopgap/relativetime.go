// SPDX-License-Identifier: MIT

package stopgap

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/intl"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
)

// RelativeTimeOpts parameterises RelativeTime.
type RelativeTimeOpts struct {
	kit.Common
	At       rx.Getter[time.Time]      // the moment; nothing is shown while it is zero
	Now      func() time.Time          // time.Now when nil
	NowLabel kit.Text                  // text for under a minute, such as "just now"
	Wrap     func(age string) string   // puts the age in a sentence, such as "Updated 4 minutes ago"
	Exact    func(at time.Time) string // the full date and time for the tooltip; RFC 1123 when nil
}

// RelativeTime says how long ago something happened and keeps that true while the
// page stays open. The exact time is in the tooltip and the datetime attribute.
//
// Stands in for monstercameron/GoWebFrameWidgets#185.
func RelativeTime(ctx context.Context, o RelativeTimeOpts) h.Node {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	at := func(t *rx.Track) time.Time {
		if o.At == nil {
			return time.Time{}
		}
		return o.At(t)
	}
	locale, justNow := i18n.Locale(ctx), o.NowLabel.Getter(ctx)
	return h.If(func(t *rx.Track) bool { return !at(t).IsZero() }, func(ctx context.Context) h.Node {
		minute := rx.New(0)
		text := func(t *rx.Track) string {
			minute.Get(t)
			n, unit := age(at(t), now())
			s := justNow(t)
			if n != 0 {
				s = intl.FormatRelativeTime(locale(t), float64(n), unit)
			}
			if o.Wrap != nil {
				s = o.Wrap(s)
			}
			return s
		}
		items := []h.Item{
			h.BindAttr("datetime", func(t *rx.Track) string { return at(t).UTC().Format(time.RFC3339) }),
			h.BindAttr("title", func(t *rx.Track) string {
				if o.Exact != nil {
					return o.Exact(at(t))
				}
				return at(t).Format(time.RFC1123)
			}),
			// Started on mount, so a server render never leaves a timer behind.
			h.OnMount(func(ctx context.Context, _ *h.ElRef) {
				rx.Every(ctx, time.Minute, func() { minute.Update(func(n int) int { return n + 1 }) })
			}),
			h.Text(text),
		}
		if o.ID != "" {
			items = append(items, h.ID(o.ID))
		}
		return h.Time(append(items, o.Attrs...)...)
	})
}

// age is the distance from now to at in the largest unit that fits, rounded
// toward zero: negative for the past, positive for the future. It is 0 for less
// than a minute either way.
func age(at, now time.Time) (int, intl.RelativeTimeUnit) {
	const day = 24 * time.Hour
	d := at.Sub(now)
	size := d.Abs()
	switch {
	case size < time.Minute:
		return 0, intl.UnitMinute
	case size < time.Hour:
		return int(d / time.Minute), intl.UnitMinute
	case size < day:
		return int(d / time.Hour), intl.UnitHour
	case size < 60*day:
		return int(d / day), intl.UnitDay
	case size < 365*day:
		return int(d / (30 * day)), intl.UnitMonth
	}
	return int(d / (365 * day)), intl.UnitYear
}
