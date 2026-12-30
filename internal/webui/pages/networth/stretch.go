// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// days is a stretch of the time shown, as the address says it, and whose accounts it is about. Without a day it
// means all of the time.
type days struct{ from, to, member string }

func (w *worth) askedDays(t *rx.Track) days {
	return days{w.rc.Query(t, "from"), w.rc.Query(t, "to"), w.member(t)}
}

// chooseDays shows what changed between two points of the picture. Zero times show all of it again.
func (w *worth) chooseDays(from, to time.Time) {
	at := w.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	set := func(key string, day time.Time) {
		if day.IsZero() {
			query.Del(key)
		} else {
			query.Set(key, day.Format(time.DateOnly))
		}
	}
	set("from", from)
	set("to", to)
	w.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}

// explain returns the query for a stretch. It answers nil for all of the time shown, and for days
// that are none or lie outside the history: the page then shows all of it.
func (w *worth) explain(words context.Context) func(context.Context, days) (*networth.Change, error) {
	return func(ctx context.Context, asked days) (*networth.Change, error) {
		from, badFrom := time.Parse(time.DateOnly, asked.from)
		to, badTo := time.Parse(time.DateOnly, asked.to)
		if badFrom != nil || badTo != nil {
			return nil, nil
		}
		change, err := w.area.Between(ctx, networth.Stretch{From: from, To: to, MemberID: asked.member, Adjustment: i18n.T(words, "web.networth.adjustment")})
		var invalid *kernel.InvalidError
		if errors.As(err, &invalid) {
			return nil, nil
		}
		return &change, err
	}
}

// stretch is the part of the time shown that somebody chose, with zero days when none is.
func (w *worth) stretch(t *rx.Track) networth.Change {
	if part, _ := w.part.Get(t); part != nil {
		return *part
	}
	return networth.Change{}
}

// change is what the steps and the accounts below the picture are about.
func (w *worth) change(t *rx.Track) shownChange {
	page, _ := w.data.Get(t)
	if part, _ := w.part.Get(t); part != nil {
		return shownChange{Change: *part, part: true}
	}
	return shownChange{Change: networth.Change{
		From: page.Window.From, To: page.Window.To, LastDay: page.Window.To, Way: page.Answer.Way, Start: page.Start, End: page.Net.Amount, Missing: page.Missing, Steps: page.Steps, Movers: page.Movers,
	}}
}

// shownChange is a change, and whether it is only a part of the time shown.
type shownChange struct {
	networth.Change
	part bool
}

// time says which time a change is about, as a sentence of its own.
func (c shownChange) time(ctx context.Context, today time.Time) design.Sentence {
	from, to := design.Word("from", design.Day(ctx, c.From, today)), design.Word("to", design.Day(ctx, c.To, today))
	if c.part {
		return design.Say("web.networth.time.part", from, to)
	}
	return design.Say("web.networth.time.since", from)
}
