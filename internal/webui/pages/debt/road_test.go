// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

func TestTheTitleKeepsRoomForTheLongestOne(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		done := time.Date(2031, time.February, 15, 0, 0, 0, 0, time.UTC)
		p.Plan.Stops[len(p.Plan.Stops)-1].Road.Debts = []debt.RoadDebt{
			{AccountID: "one", Name: "The car loan of the one", Done: done}, {AccountID: "two", Name: "The car loan of the other", Done: done},
			{AccountID: "three", Name: "The last", Done: done.AddDate(1, 0, 0)},
		}
	}
	s := b.open(t, "/debt")
	says(t, s, "Everyday Card is gone first, in November 2027")
	title := s.QueryAll(`[data-showpiece="road"] h2 > span > span`)
	if len(title) != 2 {
		for _, part := range title {
			t.Log(part.Text())
		}
		t.Fatalf("the title has %d parts, not itself and the room it keeps", len(title))
	}
	if now := title[0].Text(); now != "Everyday Card is gone first, in November 2027" {
		t.Errorf("the title is %q", now)
	}
	if room := title[1].Text(); room != "The car loan of the one and The car loan of the other are gone first, in February 2031" {
		t.Errorf("it keeps the room for %q", room)
	}
}
