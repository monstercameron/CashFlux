// SPDX-License-Identifier: MIT

package apphost_test

import (
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
)

// TestAccountsSayWhatEveryOtherPageSays makes households that do something at random again and again, and after each
// change holds the page of accounts, its drawers and every other page with the same figures against a second way to work
// them out. Each change is undone and done again, and at the end all of them are undone. The store is the same byte for
// byte each time.
//
// CASHFLUX_ACCOUNTS_SEEDS says how many households to make and CASHFLUX_ACCOUNTS_FIRST with which seed to begin.
func TestAccountsSayWhatEveryOtherPageSays(t *testing.T) {
	number := func(name string, otherwise int) int {
		if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
			return n
		}
		return otherwise
	}
	first, count := number("CASHFLUX_ACCOUNTS_FIRST", 1), number("CASHFLUX_ACCOUNTS_SEEDS", 24)
	var together sync.Mutex
	seen := map[string]int{}
	t.Run("households", func(t *testing.T) {
		for seed := first; seed < first+count; seed++ {
			t.Run(fmt.Sprint("seed_", seed), func(t *testing.T) {
				t.Parallel()
				h := newAMHome(t, uint64(seed), map[string]int{})
				for range 30 {
					h.move()
					h.compare()
					if t.Failed() {
						t.Fatalf("the last change: %s", h.steps[len(h.steps)-1].what)
					}
				}
				h.backAndForth()
				together.Lock()
				defer together.Unlock()
				for what, times := range h.seen {
					seen[what] += times
				}
			})
		}
	})
	t.Log(seen)
	if count < 24 || t.Failed() {
		return
	}
	for _, what := range []string{"account", "group", "payment", "transfer", "correction", "edit", "removal", "statement", "tick", "finish", "rate", "take a rate away",
		"archive", "leave out", "set aside", "sweep rule", "sweep", "split", "health, worth", "health, reserve", "asked", "refused"} {
		if seen[what] == 0 {
			t.Errorf("no household did this: %s", what)
		}
	}
	if seen["compared"] < 200_000 {
		t.Errorf("only %d figures were compared", seen["compared"])
	}
}

func (h *amHome) compare() {
	h.Helper()
	b := h.books()
	if len(b.inUse("")) == 0 {
		return
	}
	for _, viewer := range []string{"", amOne(h, h.people...)} {
		h.thePage(b, viewer)
		h.home(b, viewer)
		h.netWorth(b, viewer)
		h.debts(b, viewer)
		h.lists(b, viewer)
	}
	h.household(b)
	h.places(b)
	h.ahead(b)
	h.asked(b)
	a := h.someAccount()
	h.ledger(b, a)
	h.theDrawer(b, a)
	h.forms(b, a)
}
