// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// score is a dial of three parts with 60 points, of which 5 are taken off. With tried, saving has 15
// more.
func score(tried *rx.Signal[bool]) design.Picture {
	saved := func(t *rx.Track) int {
		if tried.Get(t) {
			return 35
		}
		return 20
	}
	return design.ScorePicture(design.ScoreOpts{
		Score: func(t *rx.Track) int { return saved(t) + 35 }, Today: rx.Const(55), Chosen: rx.Const("saved"), Marks: []int{60},
		Parts: func(t *rx.Track) []design.ScorePart {
			return []design.ScorePart{
				{ID: "saved", Name: "Money you keep", Short: "Kept", Value: map[int]string{20: "20 of 50", 35: "35 of 50"}[saved(t)], Note: "8% of what comes in", Points: saved(t), Of: 50, Today: 20},
				{ID: "debts", Name: "Debt payments", Value: "30 of 30", Points: 30, Of: 30, Today: 30},
				{ID: "cards", Name: "Card limits in use", Value: "10 of 20", Points: 10, Of: 20, Today: 10},
			}
		},
		Off: rx.Const(design.ScorePart{ID: "off", Name: "More out than in", Value: "\u22125", Points: 5}),
		Months: rx.Const([]design.ScoreReading{
			{Day: time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC), Name: "Oct", Points: 48}, {Day: time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC), Name: "Nov", Points: 51},
			{Day: time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC), Name: "Now", Points: 55},
		}),
	})
}

func TestScoreReadsOutItsPartsAndItsMonths(t *testing.T) {
	var chosen []string
	s := showpiece(t, design.ShowpieceOpts{Picture: score(rx.New(false)), Choose: func(id string) { chosen = append(chosen, id) }})
	says := func(name string) string { text, _ := s.Find("slider", name).Attr("aria-valuetext"); return text }
	press := func(name, key string) { s.Find("slider", name).KeyDown(key); s.Flush() }
	const dial, months = "Rent takes most of it", "Your score month by month"
	if got := says(dial); got != "Money you keep: 20 of 50, 8% of what comes in" {
		t.Errorf("at rest it says %q", got)
	}
	press(dial, "ArrowRight")
	press(dial, "Enter")
	if got := says(dial); got != "Debt payments: 30 of 30" || len(chosen) != 1 || chosen[0] != "debts" {
		t.Errorf("the next part says %q, chosen %v", got, chosen)
	}
	press(dial, "End")
	if got := says(dial); got != "More out than in: \u22125" {
		t.Errorf("the last one says %q", got)
	}
	if got := says(months); got != "Now: 55" {
		t.Errorf("the months rest at %q", got)
	}
	press(months, "Home")
	if got := says(months); got != "Oct: 48" {
		t.Errorf("the first month says %q", got)
	}
}

// Beside the ring the part that is read out is marked, because on a phone only that has its name there.
func TestScoreNamesItsParts(t *testing.T) {
	s := showpiece(t, design.ShowpieceOpts{Picture: score(rx.New(false))})
	marked := func() string {
		var out []string
		for _, word := range s.QueryAll(`[data-dial] [data-now="true"]`) {
			out = append(out, word.Text())
		}
		return strings.Join(out, ", ")
	}
	if got := marked(); got != "Kept20/50, Kept" {
		t.Fatalf("marks %q, want the chosen part and its name", got)
	}
	// The next part has no short name, so only its points are marked.
	s.Find("slider", "Rent takes most of it").KeyDown("ArrowRight")
	s.Flush()
	if got := marked(); got != "30/30" {
		t.Errorf("marks %q when the next part is read out", got)
	}
}

func TestScoreShowsWhatAChangeAdds(t *testing.T) {
	tried := rx.New(false)
	s := showpiece(t, design.ShowpieceOpts{Picture: score(tried)})
	pencils := func() int { return len(s.QueryAll(`[data-dial] [data-tried="true"]`)) }
	if strings.Contains(s.Text(), "today") || pencils() != 0 {
		t.Errorf("shows a change nobody tried: %q", s.Text())
	}
	tried.Set(true)
	s.Flush()
	for _, want := range []string{"70", "55 today", "35/50"} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("%q is missing in %q", want, s.Text())
		}
	}
	if pencils() != 2 {
		t.Errorf("%d figures in pencil, want the part and the score", pencils())
	}
}

func TestScoreWithoutMonths(t *testing.T) {
	for _, months := range [][]design.ScoreReading{nil, {{Name: "Now", Points: 100}}} {
		s := showpiece(t, design.ShowpieceOpts{Picture: design.ScorePicture(design.ScoreOpts{
			Score: rx.Const(100), Today: rx.Const(100), Chosen: rx.Const(""), Months: rx.Const(months), Off: rx.Const(design.ScorePart{}),
			Parts: rx.Const([]design.ScorePart{{ID: "all", Name: "Everything", Value: "100 of 100", Points: 100, Of: 100, Today: 100}}),
		})})
		if len(s.QueryAll(`[data-months]`)) != 0 || len(s.QueryAll(`[data-dial]`)) != 1 {
			t.Error("draws months that are not there, or no dial")
		}
	}
}

// Over more than a year two months have the same name.
func TestScoreOverMoreThanAYear(t *testing.T) {
	for _, count := range []int{13, 14} {
		var months []design.ScoreReading
		for i := range count {
			day := time.Date(2025, time.November+time.Month(i)+1, 0, 0, 0, 0, 0, time.UTC)
			months = append(months, design.ScoreReading{Day: day, Name: day.Format("Jan"), Points: 50 + i})
		}
		s := showpiece(t, design.ShowpieceOpts{Picture: design.ScorePicture(design.ScoreOpts{
			Score: rx.Const(70), Today: rx.Const(70), Chosen: rx.Const(""), Months: rx.Const(months), Off: rx.Const(design.ScorePart{}),
			Parts: rx.Const([]design.ScorePart{{ID: "all", Name: "Everything", Value: "70 of 100", Points: 70, Of: 100, Today: 70}}),
		})})
		press := s.Find("slider", "Your score month by month")
		press.KeyDown("Home")
		s.Flush()
		if got, _ := press.Attr("aria-valuetext"); got != "Nov: 50" || !strings.Contains(s.Text(), "Nov") {
			t.Errorf("%d months start with %q", count, got)
		}
	}
}
