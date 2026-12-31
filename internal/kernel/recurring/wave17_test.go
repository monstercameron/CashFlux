// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestStillChargingPreservesItemID(t *testing.T) {
	subA := called("sub-a", "CloudBox", usd(-1000), day(4, 1))
	subB := called("sub-b", "CloudBox", usd(-2000), day(4, 1))
	f, api := setup(t, subA, subB)

	kerneltest.Seed(t, f, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "cancelled:item:sub-a", ItemID: "sub-a", SubName: "CloudBox", CancelledOn: day(1, 10)},
		domain.SubscriptionCancellation{ID: "cancelled:item:sub-b", ItemID: "sub-b", SubName: "CloudBox", CancelledOn: day(1, 20)},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("cb1", "CloudBox", day(2, 10), usd(-1000)),
		spend("cb2", "CloudBox", day(3, 10), usd(-1000)),
	)

	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rev.Charging) != 2 {
		t.Fatalf("expected 2 StillCharging entries, got %+v", rev.Charging)
	}
	byID := map[string]StillCharging{}
	for _, c := range rev.Charging {
		byID[c.ItemID] = c
	}
	if _, ok := byID["sub-a"]; !ok {
		t.Errorf("missing StillCharging with ItemID sub-a: %+v", rev.Charging)
	}
	if _, ok := byID["sub-b"]; !ok {
		t.Errorf("missing StillCharging with ItemID sub-b: %+v", rev.Charging)
	}

	page := pageOf(t, api, View{})
	var needIDs []string
	for _, n := range page.Needs {
		if n.Kind == ChargingAgain {
			needIDs = append(needIDs, n.ID)
		}
	}
	slices.Sort(needIDs)
	if !slices.Equal(needIDs, []string{"sub-a", "sub-b"}) {
		t.Errorf("ChargingAgain Need IDs = %v, want [sub-a sub-b]", needIDs)
	}

	dA, err := api.Item(t.Context(), "sub-a")
	if err != nil || dA.Charging == nil || dA.Charging.ItemID != "sub-a" || !dA.Charging.CancelledOn.Equal(day(1, 10)) {
		t.Errorf("sub-a Detail.Charging = %+v (err=%v), want sub-a cancelled 2026-01-10", dA.Charging, err)
	}
}

func TestUncancelHandlesLegacyAndSiblingCancellations(t *testing.T) {
	t.Run("item ID clears legacy name-only cancellation without touching sibling item cancel", func(t *testing.T) {
		subA := called("sub-a", "StreamPlus", usd(-1000), day(4, 1))
		subB := called("sub-b", "StreamPlus", usd(-2000), day(4, 1))
		f, api := setup(t, subA, subB)
		kerneltest.Seed(t, f, kernel.Cancellations,
			domain.SubscriptionCancellation{ID: "legacy-streamplus", SubName: "StreamPlus", CancelledOn: day(2, 1)},
			domain.SubscriptionCancellation{ID: "cancelled:item:sub-b", ItemID: "sub-b", SubName: "StreamPlus", CancelledOn: day(2, 15)},
		)

		if _, err := api.Uncancel(t.Context(), "sub-a"); err != nil {
			t.Fatal(err)
		}
		left := kerneltest.All(t, f, kernel.Cancellations)
		if len(left) != 1 || left[0].ItemID != "sub-b" {
			t.Fatalf("after Uncancel(sub-a), cancellations = %+v, want only sub-b", left)
		}
	})

	t.Run("item ID never deletes sibling item-scoped cancellation when no legacy exists", func(t *testing.T) {
		subA := called("sub-a", "StreamPlus", usd(-1000), day(4, 1))
		subB := called("sub-b", "StreamPlus", usd(-2000), day(4, 1))
		f, api := setup(t, subA, subB)
		kerneltest.Seed(t, f, kernel.Cancellations,
			domain.SubscriptionCancellation{ID: "cancelled:item:sub-b", ItemID: "sub-b", SubName: "StreamPlus", CancelledOn: day(2, 15)},
		)

		if _, err := api.Uncancel(t.Context(), "sub-a"); err != nil {
			t.Fatal(err)
		}
		left := kerneltest.All(t, f, kernel.Cancellations)
		if len(left) != 1 || left[0].ItemID != "sub-b" {
			t.Fatalf("Uncancel(sub-a) deleted sibling sub-b: %+v", left)
		}
	})

	t.Run("plain name clears legacy only and never deletes multiple item-scoped siblings", func(t *testing.T) {
		subA := called("sub-a", "StreamPlus", usd(-1000), day(4, 1))
		subB := called("sub-b", "StreamPlus", usd(-2000), day(4, 1))
		f, api := setup(t, subA, subB)
		kerneltest.Seed(t, f, kernel.Cancellations,
			domain.SubscriptionCancellation{ID: "legacy-streamplus", SubName: "StreamPlus", CancelledOn: day(2, 1)},
			domain.SubscriptionCancellation{ID: "cancelled:item:sub-a", ItemID: "sub-a", SubName: "StreamPlus", CancelledOn: day(2, 10)},
			domain.SubscriptionCancellation{ID: "cancelled:item:sub-b", ItemID: "sub-b", SubName: "StreamPlus", CancelledOn: day(2, 15)},
		)

		if _, err := api.Uncancel(t.Context(), "StreamPlus"); err != nil {
			t.Fatal(err)
		}
		left := kerneltest.All(t, f, kernel.Cancellations)
		if len(left) != 2 {
			t.Fatalf("expected legacy cleared and both item-scoped cancellations preserved, got %+v", left)
		}

		if _, err := api.Uncancel(t.Context(), "StreamPlus"); err != nil {
			t.Fatal(err)
		}
		left = kerneltest.All(t, f, kernel.Cancellations)
		if len(left) != 2 {
			t.Fatalf("plain name call must not delete multiple item-scoped siblings, got %+v", left)
		}
	})

	t.Run("plain name deletes single item-scoped cancellation when no legacy exists", func(t *testing.T) {
		subA := called("sub-a", "SoloSub", usd(-1000), day(4, 1))
		f, api := setup(t, subA)
		kerneltest.Seed(t, f, kernel.Cancellations,
			domain.SubscriptionCancellation{ID: "cancelled:item:sub-a", ItemID: "sub-a", SubName: "SoloSub", CancelledOn: day(2, 10)},
		)

		if _, err := api.Uncancel(t.Context(), "SoloSub"); err != nil {
			t.Fatal(err)
		}
		if left := kerneltest.All(t, f, kernel.Cancellations); len(left) != 0 {
			t.Fatalf("expected single item-scoped cancellation deleted by name, got %+v", left)
		}
	})
}

func TestOpeningShortfallOnOrAfterUnratedEventIsNotProven(t *testing.T) {
	t.Run("unrated paycheck before projected shortfall", func(t *testing.T) {
		pay := called("jpy-pay", "Tokyo Pay", money.New(500000, "JPY"), day(3, 20))
		pay.AccountID = ""
		rent := called("rent", "Rent", usd(-150000), day(3, 25))
		f, api := setup(t, pay, rent)
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(100000)))

		op := pageOf(t, api, View{}).Opening
		if op.Case == CaseRunsOut {
			t.Errorf("shortfall on Mar 25 after unrated JPY paycheck on Mar 20 must not be CaseRunsOut: %+v", op)
		}
		if !op.StopsOn.Equal(day(3, 20)) || !op.Until.Equal(day(3, 20)) {
			t.Errorf("StopsOn=%v Until=%v, want both 2026-03-20", op.StopsOn, op.Until)
		}
	})

	t.Run("unrated bill on same day as projected shortfall", func(t *testing.T) {
		jpy := called("jpy-in", "Tokyo Bonus", money.New(500000, "JPY"), day(3, 25))
		jpy.AccountID = ""
		rent := called("rent", "Rent", usd(-150000), day(3, 25))
		f, api := setup(t, jpy, rent)
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(3, 1), usd(100000)))

		op := pageOf(t, api, View{}).Opening
		if op.Case == CaseRunsOut {
			t.Errorf("shortfall on Mar 25 on same day as unrated JPY event must not be CaseRunsOut: %+v", op)
		}
		if !op.StopsOn.Equal(day(3, 25)) || !op.Until.Equal(day(3, 25)) {
			t.Errorf("StopsOn=%v Until=%v, want both 2026-03-25", op.StopsOn, op.Until)
		}
	})
}

func TestDetailComingExcludesSettledAndSkipped(t *testing.T) {
	rent := called("rent", "Rent", usd(-100000), day(3, 10))
	_, api := setup(t, rent)
	if _, err := api.Skip(t.Context(), "rent", day(3, 10)); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Pay(t.Context(), Payment{ID: "rent", Due: day(4, 10)}); err != nil {
		t.Fatal(err)
	}

	for name, dueDay := range map[string]time.Time{
		"skipped": day(3, 10),
		"settled": day(4, 10),
	} {
		d, err := api.ItemOn(t.Context(), "rent", dueDay)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range d.Coming() {
			if c.State == Settled || c.State == Skipped {
				t.Errorf("%s: Coming() included %+v", name, c)
			}
		}
	}

	d := Detail{
		Bill:  &Due{},
		Ahead: []Due{},
	}
	d.Bill.State = Settled
	d.Ahead = []Due{{}}
	d.Ahead[0].State = Skipped
	if got := d.Coming(); len(got) != 0 {
		t.Errorf("Coming() with settled bill and skipped ahead = %+v, want empty", got)
	}
}

func TestPriceRiseIncludesSupportingChargesAndLinkedFlag(t *testing.T) {
	unlinked := called("unlinked", "StreamMax", usd(-1500), day(4, 10))
	linked := called("linked", "FiberNet", usd(-5000), day(4, 12))
	f, api := setup(t, unlinked, linked)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "u1", AccountID: "chk", Date: day(1, 5), Payee: "StreamMax", Amount: usd(-1500)},
		domain.Transaction{ID: "u2", AccountID: "chk", Date: day(2, 5), Payee: "", Desc: "StreamMax Monthly", Amount: usd(-1800)},
		domain.Transaction{ID: "u3", AccountID: "chk", Date: day(3, 5), Payee: "StreamMax", Amount: usd(-1800)},
		domain.Transaction{ID: "l1", AccountID: "chk", Date: day(1, 7), Payee: "FiberNet", Amount: usd(-5000), BillAccountID: "recurring:linked"},
		domain.Transaction{ID: "l2", AccountID: "chk", Date: day(2, 7), Payee: "FiberNet", Amount: usd(-5500), BillAccountID: "recurring:linked"},
		domain.Transaction{ID: "l3", AccountID: "chk", Date: day(3, 7), Payee: "FiberNet", Amount: usd(-5500), BillAccountID: "recurring:linked"},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.BillLink("linked", day(1, 12), "l1", day(1, 7)),
		domain.BillLink("linked", day(2, 12), "l2", day(2, 7)),
		domain.BillLink("linked", day(3, 12), "l3", day(3, 7)),
	)

	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]PriceRise{}
	for _, r := range rev.Prices {
		byID[r.ItemID] = r
	}

	uRise, ok := byID["unlinked"]
	if !ok {
		t.Fatalf("missing PriceRise for unlinked: %+v", rev.Prices)
	}
	if uRise.Linked {
		t.Errorf("unlinked PriceRise.Linked = true, want false")
	}
	if len(uRise.Charges) != 2 || uRise.Charges[0].TransactionID != "u2" || uRise.Charges[0].Payee != "StreamMax Monthly" || uRise.Charges[1].TransactionID != "u3" {
		t.Errorf("unlinked PriceRise.Charges = %+v, want [u2 (StreamMax Monthly), u3]", uRise.Charges)
	}

	lRise, ok := byID["linked"]
	if !ok {
		t.Fatalf("missing PriceRise for linked: %+v", rev.Prices)
	}
	if !lRise.Linked {
		t.Errorf("linked PriceRise.Linked = false, want true")
	}
	if len(lRise.Charges) != 2 || lRise.Charges[0].TransactionID != "l2" || lRise.Charges[1].TransactionID != "l3" {
		t.Errorf("linked PriceRise.Charges = %+v, want [l2, l3]", lRise.Charges)
	}
}

func TestPriceRiseUsesDetectorCyclesAndRequiresSupportingChargesLinked(t *testing.T) {
	item := called("cloud", "CloudBox", usd(-2000), day(4, 10))
	f, api := setup(t, item)
	// Older Jan payment is linked, while Feb and Mar increases are unlinked merchant matches;
	// a second higher charge in Mar ("c3extra") must NOT displace Feb's supporting charge ("c2").
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "c1", AccountID: "chk", Date: day(1, 5), Payee: "CloudBox", Amount: usd(-2000), BillAccountID: "recurring:cloud"},
		domain.Transaction{ID: "c2", AccountID: "chk", Date: day(2, 5), Payee: "CloudBox", Amount: usd(-2400)},
		domain.Transaction{ID: "c3", AccountID: "chk", Date: day(3, 5), Payee: "CloudBox", Amount: usd(-2400)},
		domain.Transaction{ID: "c3extra", AccountID: "chk", Date: day(3, 8), Payee: "CloudBox", Amount: usd(-2900)},
	)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.BillLink("cloud", day(1, 10), "c1", day(1, 5)),
	)

	rev, err := api.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rev.Prices) != 1 {
		t.Fatalf("Prices = %+v, want 1", rev.Prices)
	}
	got := rev.Prices[0]
	if got.Linked {
		t.Errorf("PriceRise.Linked = true when supporting increases are unlinked (only older Jan payment linked), want false")
	}
	if len(got.Charges) != 2 || got.Charges[0].TransactionID != "c2" || got.Charges[1].TransactionID != "c3" {
		t.Errorf("PriceRise.Charges = %+v, want [c2 c3] (c3extra must not displace c2)", got.Charges)
	}
}
