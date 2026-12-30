// SPDX-License-Identifier: MIT

package assistant

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFindingsCacheDepsAndInvalidation(t *testing.T) {
	h := household(t, func(c *kernel.Config) { c.VerifyReads = true })
	// Seed records that exercise every finding check (duplicates, unpaid, large, dearer, short, fee, unsorted, stale, missing rate).
	card := account("card-c", "Travel card", domain.TypeCreditCard, usd(-10000))
	card.DueDayOfMonth = 15
	card.MinPayment = usd(2500)
	card.BalanceAsOf = day(1, 1)
	yen := account("jpy-a", "Tokyo cash", domain.TypeChecking, money.New(5000, "JPY"))
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, card, yen)
	kerneltest.Seed(t, h.Fixture, kernel.Recurring,
		domain.Recurring{ID: "water", Label: "Water", Amount: usd(-4000), Cadence: domain.CadenceMonthly, NextDue: day(3, 10), AccountID: "chk"},
		domain.Recurring{ID: "card-pay", Label: "Travel card payment", Amount: usd(-2500), Cadence: domain.CadenceMonthly, NextDue: day(3, 15), AccountID: "chk", Autopost: true},
	)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		feastAgain(),
		pay("big-sofa", day(3, 15), "Sofa World", "fun", -150000),
		pay("uncat", day(3, 14), "Kiosk", "", -500),
		pay("fee-1", day(3, 12), "Overdraft fee", "fun", -3500),
	)

	check := func(when string, expectCold bool) found {
		t.Helper()
		var direct found
		got, calls, err := kernel.CheckCachedDeps(t.Context(), h.Kernel, func(r kernel.Reader) (found, error) {
			b, err := readPageBooks(r, h.Kernel.Now())
			if err != nil {
				return found{}, err
			}
			direct, err = b.computeFindings()
			if err != nil {
				return found{}, err
			}
			return cachedFindings(r, h.Kernel.Now())
		})
		if err != nil {
			t.Fatalf("%s: CheckCachedDeps failed: %v (calls=%+v)", when, err, calls)
		}
		if len(calls) == 0 {
			t.Fatalf("%s: expected cachedFindings call", when)
		}
		for _, call := range calls {
			if len(call.Missing) > 0 {
				t.Fatalf("%s: %s missing deps: %v", when, call.Name, call.Missing)
			}
			if call.Name == "assistant.findings" && expectCold && call.Hit {
				t.Fatalf("%s: expected cold cache miss, got hit", when)
			}
			if call.Name == "assistant.findings" && !expectCold && !call.Hit {
				t.Fatalf("%s: expected warm cache hit, got miss", when)
			}
		}
		if !reflect.DeepEqual(got, direct) {
			t.Fatalf("%s: cached findings differ from direct:\ngot:  %+v\nwant: %+v", when, got, direct)
		}
		// Mutate returned slices to verify clone isolation.
		if len(got.list) > 0 {
			got.list[0].ID = "mutated"
			if len(got.list[0].Says.Currencies) > 0 {
				got.list[0].Says.Currencies[0] = "MUT"
			}
		}
		if len(got.unchecked) > 0 {
			got.unchecked[0] = "MUT"
		}
		return direct
	}

	// Cold miss, then warm hit (unaffected by caller mutation).
	initial := check("initial cold", true)
	check("initial warm", false)

	// Changing a finding via Dismiss must invalidate cache; undoing must restore it.
	if len(initial.list) == 0 {
		t.Fatal("expected findings in seeded household")
	}
	targetID := initial.list[0].ID
	receipt, err := h.Dismiss(t.Context(), targetID)
	if err != nil {
		t.Fatal(err)
	}
	afterDismiss := check("after dismiss", true)
	if count(afterDismiss.list) >= count(initial.list) {
		t.Fatalf("expected fewer findings after dismiss: before=%d after=%d", count(initial.list), count(afterDismiss.list))
	}
	check("after dismiss warm", false)

	if _, err := h.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	afterUndo := check("after undo", true)
	if !reflect.DeepEqual(afterUndo, initial) {
		t.Fatalf("after undo findings differ from initial:\ngot:  %+v\nwant: %+v", afterUndo, initial)
	}

	// Member / actor change must not reuse the previous actor's cache entry.
	h.Identity.Become(domain.RoleViewer)
	check("as viewer", true)
	check("as viewer warm", false)
	h.Identity.Become(domain.RoleOwner)

	// Advancing the clock to the next day must change the key and recompute.
	h.Clock.Set(h.Clock.Now().Add(24 * time.Hour))
	check("next day", true)
}
