// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// Opener reads what a page opens with in one go. The area of this package has it; it is apart from API
// so that a stand-in for the area need not.
type Opener interface {
	PageWithStrip(ctx context.Context, view View, withStrip, skipChoices bool) (Page, Calendar, error)
	FilterChoices(ctx context.Context) (Choices, error)
}

var _ Opener = service{}

// PageWithStrip returns Page and (when withStrip is true) the month strip Calendar from one query
// moment, scanning the transactions table once for both the month list and the 42-day calendar grid.
// When skipChoices is true, Page.Choices is omitted so the page can load filter choices lazily via
// FilterChoices when a person filters.
func (s service) PageWithStrip(ctx context.Context, view View, withStrip, skipChoices bool) (Page, Calendar, error) {
	type combined struct {
		page Page
		cal  Calendar
	}
	got, err := query(ctx, s, func(b *books) (combined, error) {
		if !withStrip {
			p, err := b.pageOpts(view, s.canEdit(), skipChoices)
			return combined{page: p}, err
		}
		f, err := b.filterOf(view)
		if err != nil {
			return combined{}, err
		}
		last := f.days.to
		if last.IsZero() {
			last = b.today
		}
		month := monthOf(last)
		prefs, err := kernelread.Preferences(b.r)
		if err != nil {
			return combined{}, err
		}
		starts := prefs.WeekStartWeekday()
		gridStart := dateutil.WeekStart(month.from, starts)
		grid := days{from: gridStart, to: gridStart.AddDate(0, 0, 41)}
		var elsewhereFn func(time.Time) bool
		if f.text != "" && (!f.days.from.IsZero() || !f.days.to.IsZero()) {
			elsewhereFn = func(t time.Time) bool { return !f.days.has(t) }
		}
		hits, gridHits, elsewhere, err := f.findBuckets(f.days.has, grid.has, elsewhereFn) // the list first: what has no rate is counted for it
		if err != nil {
			return combined{}, err
		}
		if err := kernel.Turn(b.r); err != nil {
			return combined{}, err
		}
		cal := Calendar{Month: month.from, WeekStart: starts}
		if cal.Days, err = b.daySums(gridHits, func(t time.Time) time.Time { return t }); err != nil {
			return combined{}, err
		}
		if cal.Weeks, err = b.daySums(gridHits, func(t time.Time) time.Time { return dateutil.WeekStart(t, starts) }); err != nil {
			return combined{}, err
		}
		p, err := b.buildPage(f, hits, elsewhere, s.canEdit(), skipChoices)
		return combined{page: p, cal: cal}, err
	})
	return got.page, got.cal, err
}

// FilterChoices returns the household's filter dropdown choices from the shared derived cache.
func (s service) FilterChoices(ctx context.Context) (Choices, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Choices, error) {
		b := &books{r: r, now: s.k.Now(), today: dateutil.CalendarDayUTC(s.k.Now())}
		return b.choices()
	})
}
