// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reviewqueue"
)

func TestBookedPaymentCategory(t *testing.T) {
	unfiledManual := bill("gym", day(3, 15))
	unfiledAuto := bill("water", day(3, 16))
	unfiledAuto.Label, unfiledAuto.Autopost = "Water", true

	filedManual := bill("stream", day(3, 15))
	filedManual.Label, filedManual.CategoryID = "Streaming", "tv"
	filedAuto := bill("music", day(3, 16))
	filedAuto.Label, filedAuto.CategoryID, filedAuto.Autopost = "Music", "tv", true

	f, api := setup(t, unfiledManual, unfiledAuto, filedManual, filedAuto)
	byDesc := func(desc string) domain.Transaction {
		t.Helper()
		for _, row := range booked(t, f) {
			if row.Desc == desc {
				return row
			}
		}
		t.Fatalf("missing booked payment %q", desc)
		return domain.Transaction{}
	}
	waiting := func() int {
		return reviewqueue.CountOpen(booked(t, f), nil, day(3, 18))
	}

	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)}); err != nil {
		t.Fatal(err)
	}
	gym := byDesc("Gym")
	if gym.CategoryID != "" || gym.Reviewed || !gym.CountsInReports() ||
		!reviewqueue.Needs(gym) || reviewqueue.ReasonFor(gym) != reviewqueue.ReasonUncategorized || waiting() != 1 {
		t.Fatalf("booked without category (Pay): %+v, waiting=%d", gym, waiting())
	}

	if _, err := api.Pay(t.Context(), Payment{ID: "stream", Due: day(3, 15)}); err != nil {
		t.Fatal(err)
	}
	stream := byDesc("Streaming")
	if stream.CategoryID != "tv" || !stream.CountsInReports() || reviewqueue.Needs(stream) || waiting() != 1 {
		t.Fatalf("booked with category (Pay): %+v, waiting=%d", stream, waiting())
	}

	posted, err := api.PostDue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if posted.Count != 2 {
		t.Fatalf("posted = %d, want 2", posted.Count)
	}
	water := byDesc("Water")
	if water.CategoryID != "" || water.Reviewed || !water.CountsInReports() ||
		!reviewqueue.Needs(water) || reviewqueue.ReasonFor(water) != reviewqueue.ReasonUncategorized || waiting() != 2 {
		t.Fatalf("booked without category (PostDue): %+v, waiting=%d", water, waiting())
	}
	music := byDesc("Music")
	if music.CategoryID != "tv" || !music.CountsInReports() || reviewqueue.Needs(music) || waiting() != 2 {
		t.Fatalf("booked with category (PostDue): %+v, waiting=%d", music, waiting())
	}
}
