// SPDX-License-Identifier: MIT

package domain

import (
	"testing"
	"time"
)

func TestRecurringPastCategoryAndAccount(t *testing.T) {
	day := func(m time.Month, d int) time.Time {
		return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC)
	}
	base := Recurring{
		ID:         "rec-1",
		CategoryID: "transport",
		AccountID:  "alice-chk",
		CreatedAt:  day(time.January, 1),
	}

	// Move transport -> home on March 18 (held through March 17).
	moved := base
	moved.CategoryID = "home"
	moved = moved.KeepCategory(base, day(time.March, 17))
	if got := moved.CategoryOn(day(time.March, 17)); got != "transport" {
		t.Fatalf("CategoryOn(Mar 17) = %q, want transport", got)
	}
	if got := moved.CategoryOn(day(time.March, 18)); got != "home" {
		t.Fatalf("CategoryOn(Mar 18) = %q, want home", got)
	}

	// Change again on the same day: home -> food keeps transport through March 17.
	again := moved
	again.CategoryID = "food"
	again = again.KeepCategory(moved, day(time.March, 17))
	if len(again.PastCategories) != 1 || again.CategoryOn(day(time.March, 17)) != "transport" {
		t.Fatalf("same-day edit got %+v", again.PastCategories)
	}

	// Revert on the same day: food -> transport clears the entry.
	reverted := again
	reverted.CategoryID = "transport"
	reverted = reverted.KeepCategory(again, day(time.March, 17))
	if len(reverted.PastCategories) != 0 {
		t.Fatalf("same-day revert kept %+v", reverted.PastCategories)
	}

	// Account change works identically.
	acc := base
	acc.AccountID = "bob-chk"
	acc = acc.KeepAccount(base, day(time.March, 17))
	if got := acc.AccountOn(day(time.February, 10)); got != "alice-chk" {
		t.Fatalf("AccountOn(Feb 10) = %q, want alice-chk", got)
	}
	if got := acc.AccountOn(day(time.March, 18)); got != "bob-chk" {
		t.Fatalf("AccountOn(Mar 18) = %q, want bob-chk", got)
	}

	// Editing on CreatedAt itself records nothing before creation.
	fresh := Recurring{ID: "rec-2", CategoryID: "home", CreatedAt: day(time.March, 18)}
	beforeFresh := Recurring{ID: "rec-2", CategoryID: "transport", CreatedAt: day(time.March, 18)}
	if got := fresh.KeepCategory(beforeFresh, day(time.March, 17)); len(got.PastCategories) != 0 {
		t.Fatalf("edit before CreatedAt recorded %+v", got.PastCategories)
	}

	// Legacy record without CreatedAt still records past values.
	legacy := Recurring{ID: "rec-3", CategoryID: "transport", NextDue: day(time.March, 10)}
	legacyMoved := legacy
	legacyMoved.CategoryID = "home"
	legacyMoved = legacyMoved.KeepCategory(legacy, day(time.March, 17))
	if got := legacyMoved.CategoryOn(day(time.February, 10)); got != "transport" {
		t.Fatalf("legacy CategoryOn(Feb 10) = %q, want transport", got)
	}
}
