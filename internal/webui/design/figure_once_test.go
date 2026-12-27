// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/money"
)

// TestPartsOfAPictureAreWorkedOutOnce asks for the active part as often as the days of a month do, and
// shows that new data, another day and another language are noticed.
func TestPartsOfAPictureAreWorkedOutOnce(t *testing.T) {
	month := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	days := rx.NewEqual([]StripDay(nil), nil)
	spent := func(day int, cents int64) StripDay {
		return StripDay{Day: month.AddDate(0, 0, day-1), Amount: money.New(cents, "USD"), Note: strconv.Itoa(day)}
	}
	days.Set([]StripDay{spent(3, 500), spent(9, 1200)})
	built := 0
	strip := &stripPicture{StripOpts: StripOpts{Month: rx.Const(month), Today: rx.Const(month), Days: days.Get}}
	ctx, owner := rx.NewRootContext(context.Background())
	defer owner.Dispose()
	s := (&stage{pointed: rx.New(""), rest: strip.resting, parts: func(t *rx.Track) []PicturePart { built++; return strip.parts(t) }}).once(ctx)
	check := func(wantID string, wantPointed bool, wantBuilt int) {
		t.Helper()
		for range 31 {
			got, pointed := s.active(rx.Untracked())
			parts := strip.parts(rx.Untracked())
			i := slices.IndexFunc(parts, func(p PicturePart) bool { return p.ID == wantID })
			if i < 0 || got != parts[i] || pointed != wantPointed {
				t.Fatalf("active is %+v (pointed %t), want %s", got, pointed, wantID)
			}
		}
		if built != wantBuilt {
			t.Errorf("the parts were worked out %d times, want %d", built, wantBuilt)
		}
	}
	check("20260309", false, 1)
	s.pointed.Set("20260303")
	check("20260303", true, 1)
	days.Set([]StripDay{spent(3, 9900), spent(9, 1200)}) // a change
	check("20260303", true, 2)
	s.pointed.Set("")
	check("20260303", false, 2)
	days.Set([]StripDay{spent(3, 500), spent(9, 1200)}) // its undo
	check("20260309", false, 3)
}
