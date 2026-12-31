// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
)

func TestCashEverydayShortfallOpening(t *testing.T) {
	t.Run("temporary dip before payday leads with conditional warning", func(t *testing.T) {
		b := household(t)
		b.cash = func(c *planning.Cash) {
			c.State = planning.CashLasts
			c.Low = planning.DayAmount{Day: day(2027, 2, 3), Amount: usd(800_00)}
			out := planning.DayAmount{Day: day(2027, 2, 1), Amount: usd(100_00)}
			low := planning.DayAmount{Day: day(2027, 2, 3), Amount: usd(-500_00)}
			end := usd(400_00)
			c.EverydayRunsOut = &out
			c.LowWithEveryday = &low
			c.WithEveryday = &end
		}
		s := b.open(t, "/planning")
		says(t, s,
			"At your usual spending, cash may run short on Feb 1, 2027.",
			"Before everyday spending, your cash stays above about $800 until Feb 20, 2027.",
			"With your usual $1,380 a month, cash would dip to about $500 short on Feb 3, 2027, and about $400 would be left on Feb 20, 2027.",
		)
		answers := s.QueryAll("[data-answer]")
		if len(answers) != 1 {
			t.Fatalf("expected 1 answer block, got %d", len(answers))
		}
		answer := strings.ReplaceAll(answers[0].Text(), "\u00a0", " ")
		lead := strings.Index(answer, "At your usual spending, cash may run short on Feb 1, 2027.")
		sched := strings.Index(answer, "Before everyday spending, your cash stays above about $800 until Feb 20, 2027.")
		if lead < 0 || sched <= lead {
			t.Fatalf("expected conditional warning before scheduled summary, got %q", answer)
		}
		if len(s.QueryAll(`[data-answer] [data-tone="bad"]`)) > 0 {
			t.Fatalf("hypothetical usual-spending shortfall must not use bad tone: %q", answer)
		}
		if len(s.QueryAll(`[data-answer] [data-tone="watch"]`)) == 0 {
			t.Fatalf("expected watch tone on conditional warning: %q", answer)
		}
	})

	t.Run("negative end balance leads with conditional warning", func(t *testing.T) {
		b := household(t)
		b.cash = func(c *planning.Cash) {
			c.State = planning.CashLasts
			c.Low = planning.DayAmount{Day: day(2027, 2, 3), Amount: usd(800_00)}
			out := planning.DayAmount{Day: day(2027, 2, 2), Amount: usd(200_00)}
			low := planning.DayAmount{Day: day(2027, 2, 20), Amount: usd(-600_00)}
			end := usd(-600_00)
			c.EverydayRunsOut = &out
			c.LowWithEveryday = &low
			c.WithEveryday = &end
		}
		s := b.open(t, "/planning")
		says(t, s,
			"At your usual spending, cash may run short on Feb 2, 2027.",
			"Before everyday spending, your cash stays above about $800 until Feb 20, 2027.",
			"With your usual $1,380 a month, you would be about $600 short on Feb 20, 2027.",
		)
	})

	t.Run("confirmed bill shortfall leads ahead of everyday spending", func(t *testing.T) {
		s := household(t).open(t, "/planning?days=90")
		says(t, s, "You would be $2,596 short on Mar 2, 2027.")
		answers := s.QueryAll("[data-answer]")
		if len(answers) != 1 {
			t.Fatalf("expected 1 answer block, got %d", len(answers))
		}
		answer := strings.ReplaceAll(answers[0].Text(), "\u00a0", " ")
		if strings.Contains(answer, "At your usual spending, cash may run short") {
			t.Fatalf("confirmed CashRunsOut must not lead with conditional warning: %q", answer)
		}
		if len(s.QueryAll(`[data-answer] [data-tone="bad"]`)) == 0 {
			t.Fatalf("expected bad tone for confirmed bill shortfall: %q", answer)
		}
	})

	t.Run("no spending history shows single scheduled series only", func(t *testing.T) {
		b := household(t)
		b.cash = func(c *planning.Cash) {
			c.Everyday = nil
			c.WithEveryday = nil
			c.DaysWithEveryday = nil
			c.LowWithEveryday = nil
			c.EverydayRunsOut = nil
		}
		s := b.open(t, "/planning?days=30")
		says(t, s, "Before everyday spending, your cash stays above about $3,832 until Jan 21, 2027.")
		if text := s.Text(); strings.Contains(text, "At your usual spending") || strings.Contains(text, "With your usual") {
			t.Fatalf("unexpected usual-spending copy without history: %s", text)
		}
		readsList := s.QueryAll("[data-reads]")
		if len(readsList) != 1 {
			t.Fatalf("expected 1 chart readout, got %d", len(readsList))
		}
		reads := readsList[0].Text()
		if strings.Contains(reads, "before everyday spending") || strings.Contains(reads, "with everyday spending") {
			t.Fatalf("single-series readout should not label dual series: %q", reads)
		}
	})

	t.Run("missing currency rate all accounts", func(t *testing.T) {
		b := household(t)
		b.cash = func(c *planning.Cash) {
			*c = planning.Cash{State: planning.CashNoAccount, CanEdit: true, Missing: []string{"CHF"}}
		}
		s := b.open(t, "/planning")
		says(t, s, "Your accounts are in CHF, and there is no exchange rate.")
		if strings.Contains(s.Text(), "At your usual spending") {
			t.Fatalf("missing rate state must not warn about usual spending: %s", s.Text())
		}
	})

	t.Run("missing currency rate partial with usual shortfall", func(t *testing.T) {
		b := household(t)
		b.cash = func(c *planning.Cash) {
			c.Missing = []string{"CHF"}
		}
		s := b.open(t, "/planning")
		says(t, s,
			"At your usual spending, cash may run short on Feb 3, 2027.",
			"That leaves out amounts in CHF, which have no exchange rate.",
		)
	})
}

func TestCashChartDualSeriesReadout(t *testing.T) {
	s := household(t).open(t, "/planning")
	says(t, s, "At your usual spending, cash may run short on Feb 3, 2027.")

	sliders := s.QueryAll(`[role="slider"]`)
	if len(sliders) != 1 {
		t.Fatalf("expected 1 chart slider, got %d", len(sliders))
	}
	slider := sliders[0]
	readText := func() string {
		reads := s.QueryAll("[data-reads]")
		if len(reads) != 1 {
			t.Fatalf("expected 1 chart readout, got %d", len(reads))
		}
		return reads[0].Text()
	}
	checkDual := func(label string) {
		t.Helper()
		reads := readText()
		valueText, _ := slider.Attr("aria-valuetext")
		for _, text := range []string{reads, valueText} {
			if !strings.Contains(text, "before everyday spending") || !strings.Contains(text, "with everyday spending") {
				t.Errorf("%s: expected both series labels, got %q", label, text)
			}
		}
	}

	checkDual("resting day (Feb 3)")
	reads := strings.ReplaceAll(readText(), "\u2060", "")
	if !strings.Contains(reads, "$753.55") || !strings.Contains(reads, "−$1,224.45") {
		t.Errorf("resting readout missing expected scheduled/usual balances: %q", reads)
	}

	slider.KeyDown("ArrowRight")
	s.WaitFor("moved to Feb 4", func() bool {
		return strings.Contains(readText(), "Thu, Feb 4")
	})
	checkDual("inspected day (Feb 4)")

	slider.KeyDown("Home")
	s.WaitFor("moved to today", func() bool {
		return strings.Contains(readText(), "At the end of today")
	})
	checkDual("today")
}
