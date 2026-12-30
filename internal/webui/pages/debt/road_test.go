// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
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

func TestAnotherAmountDebouncesAndSavesLatest(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt?extra=300")
	says(t, s, triedResult)

	asked := b.queries.Load()
	field := s.Field("Another amount a month ($)")
	field.Input("10")
	field.Input("20")
	field.Input("75")
	if got := b.queries.Load() - asked; got != 0 {
		t.Fatalf("typing immediately queried %d times, want 0", got)
	}

	says(t, s, "With $75 extra a month")
	if got := b.queries.Load() - asked; got != 1 {
		t.Fatalf("rapid typing ran %d queries, want 1", got)
	}

	// Typing a new amount and saving before debounce completes must save the latest typed amount.
	field = s.Field("Another amount a month ($)")
	field.Input("95")
	s.Press("button", "Keep this plan")
	says(t, s, "Plan saved")

	saved, err := kernel.Query(t.Context(), b.app.Kernel, func(r kernel.Reader) (string, error) {
		v, _, err := kernel.Value(r, kernel.Values, "extra")
		return v, err
	})
	if err != nil {
		t.Fatalf("read saved extra: %v", err)
	}
	if saved != "95.00" {
		t.Fatalf("saved extra = %q, want %q", saved, "95.00")
	}
}

func TestAnotherAmountReadsACommaAndRefusesWhatIsUnclear(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt?extra=300")
	says(t, s, triedResult)

	asked := b.queries.Load()
	field := s.Field("Another amount a month ($)")
	field.Input("51,6,7")
	time.Sleep(450 * time.Millisecond)
	if got := b.queries.Load() - asked; got != 0 {
		t.Fatalf("an unclear amount triggered %d queries, want 0", got)
	}
	s.WaitFor("stale savings result cleared on invalid amount", func() bool {
		return !strings.Contains(s.Text(), triedResult)
	})

	field = s.Field("Another amount a month ($)")
	field.Input("1,234.50")
	says(t, s, "With $1,234.50 extra a month")

	// The comma of a phone keypad stands before the decimals, also when the field is left.
	for text, want := range map[string]string{"51,67": "With $51.67 extra a month", "0,5": "With $0.50 extra a month"} {
		field = s.Field("Another amount a month ($)")
		field.Input(text)
		field.Change(text)
		says(t, s, want)
	}
}

func TestAnotherAmountSaysMonthlyAndLinksAllocate(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt")
	says(t, s, "Another amount a month ($)")
	link := s.Find("link", "Only once? See Allocate")
	if link == nil {
		t.Fatal("missing one-time link to Allocate")
	}
	if href, _ := link.Attr("href"); href != "/allocate" {
		t.Errorf("one-time link goes to %q, want /allocate", href)
	}
	// It is a link in words like the others, not a button without a border beside the field. Only buttons
	// have a size.
	if _, button := link.Attr("data-size"); button {
		t.Error("the one-time link looks like a button")
	}
}

func TestAnotherAmountRejectsOversizedAmount(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt")
	says(t, s, savedResult)

	asked := b.queries.Load()
	field := s.Field("Another amount a month ($)")
	field.Input("99999999999999")
	field.Change("99999999999999")
	s.WaitFor("oversized extra marks field invalid", func() bool {
		invalid, _ := s.Field("Another amount a month ($)").Attr("aria-invalid")
		return invalid == "true"
	})
	time.Sleep(450 * time.Millisecond)
	if got := b.queries.Load() - asked; got != 0 {
		t.Fatalf("oversized extra triggered %d queries, want 0", got)
	}
}

func TestDebtPrintHidesInteractiveControls(t *testing.T) {
	b := household(t)
	s := b.open(t, "/debt")
	says(t, s, savedResult)
	for name, selector := range map[string]string{
		"another amount input": `[data-screen] input#amount`,
		"allocate link":        `[data-screen] a[href="/allocate"]`,
		"order panel":          `#orders[data-screen]`,
		"order radio group":    `[data-screen] [role="radiogroup"]`,
		"slider input":         `[data-showpiece="road"] input[type="range"]`,
	} {
		if got := len(s.QueryAll(selector)); got != 1 {
			t.Errorf("%s (%s): got %d matches, want 1", name, selector, got)
		}
	}
	if len(s.QueryAll(`[data-showpiece="road"] div > div > input[type="range"]`)) != 1 {
		t.Errorf("slider nesting changed; HTML=%s", s.HTML())
	}
}
