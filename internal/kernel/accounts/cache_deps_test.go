// SPDX-License-Identifier: MIT

package accounts

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPageBaseCacheDepsAndZoneKey(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, time.April, 15, 23, 0, 0, 0, time.FixedZone("", 0))
	f := kerneltest.New(t)
	f.Clock.Set(now)
	svc := New(f.Kernel).(service)

	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "m1", Name: "Alex"},
	)
	kerneltest.Seed(t, f, kernel.Institutions,
		domain.Institution{ID: "b1", Name: "North Bank"},
	)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", InstitutionID: "b1", OwnerID: "m1",
			OpeningBalance: money.New(100_000, "USD"), BalanceAsOf: now,
		},
		domain.Account{
			ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "USD", InstitutionID: "b1", OwnerID: domain.GroupOwnerID,
			OpeningBalance: money.New(50_000, "USD"),
		},
		domain.Account{
			ID: "old", Name: "Archived Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", Archived: true, OpeningBalance: money.New(10_000, "USD"),
		},
	)
	kerneltest.Seed(t, f, kernel.AccountGroups,
		domain.AccountGroup{ID: "g1", Name: "Daily", AccountIDs: []string{"chk", "sav"}},
	)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{
			ID: "goal1", Name: "Trip", TargetAmount: money.New(20_000, "USD"),
			Allocations: []domain.GoalAllocation{{AccountID: "chk", Amount: money.New(5_000, "USD")}},
		},
	)
	kerneltest.Seed(t, f, kernel.Earmarks,
		domain.Earmark{ID: "em1", DestinationID: "chk", Note: "Tax", Amount: money.New(2_000, "USD"), Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.SweepRules,
		domain.SweepRule{
			ID: "sr1", Enabled: true, SourceAccountID: "chk", DestAccountID: "sav",
			KeepMinor: 50_000, Cadence: domain.SweepMonthly,
		},
	)
	// Seed a recurring bill whose past scheduled day exercises TakenBack's lazy History read.
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "rent", Label: "Rent", Amount: money.New(-120_000, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC),
			AccountID: "chk", Autopost: true,
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "chk", Date: time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-5_000, "USD")},
	)

	_, calls, err := kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (*books, error) {
		return readPageBooks(r, f.Clock.Now(), f.Today())
	})
	if err != nil {
		t.Fatalf("CheckCachedDeps failed: %v (calls=%+v)", err, calls)
	}
	if len(calls) != 1 || calls[0].Name != "accounts.pageBase" || calls[0].Hit {
		t.Fatalf("expected 1 cold accounts.pageBase call, got %+v", calls)
	}
	if _, calls, err = kernel.CheckCachedDeps(ctx, f.Kernel, func(r kernel.Reader) (map[string]outlook, error) {
		return readOutlooks(r, f.Clock.Now(), f.Today())
	}); err != nil || len(calls) != 1 || calls[0].Name != "accounts.outlooks" || calls[0].Hit {
		t.Fatalf("expected 1 cold accounts.outlooks call, got %+v, %v", calls, err)
	}

	// Verify exact parity between cached Page and uncached readBooks across views.
	for _, view := range []View{
		{},
		{By: ByBank},
		{By: ByGroup},
		{Search: "check"},
		{MemberID: "m1"},
		{Archived: true},
	} {
		got, err := svc.Page(ctx, view)
		if err != nil {
			t.Fatalf("cached Page(%+v): %v", view, err)
		}
		want, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (Page, error) {
			b, err := readBooks(r, f.Clock.Now(), f.Today())
			if err != nil {
				return Page{}, err
			}
			return b.page(view, svc.k.Allows(kernel.EditRecords))
		})
		if err != nil {
			t.Fatalf("uncached Page(%+v): %v", view, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Page(%+v) cached != uncached:\ngot:  %+v\nwant: %+v", view, got, want)
		}
	}

	// Verify same-day unnamed timezone offset shift produces a distinct cache key and updated Checked day.
	pUTC, err := svc.Page(ctx, View{})
	if err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(time.Date(2026, time.April, 15, 23, 0, 0, 0, time.FixedZone("", 2*3600)))
	pPlus2, err := svc.Page(ctx, View{})
	if err != nil {
		t.Fatal(err)
	}
	var chkUTC, chkPlus2 time.Time
	for _, s := range pUTC.Sides {
		for _, g := range s.Groups {
			for _, row := range g.Rows {
				if row.AccountID == "chk" {
					chkUTC = row.Checked
				}
			}
		}
	}
	for _, s := range pPlus2.Sides {
		for _, g := range s.Groups {
			for _, row := range g.Rows {
				if row.AccountID == "chk" {
					chkPlus2 = row.Checked
				}
			}
		}
	}
	if chkUTC.Equal(chkPlus2) {
		t.Fatalf("expected Checked day to reflect timezone shift: utc=%v plus2=%v", chkUTC, chkPlus2)
	}
}

func TestAccountsCacheReusedAcrossChecksAndViewSwitches(t *testing.T) {
	ctx := t.Context()
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f := kerneltest.New(t)
	f.Clock.Set(today)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Joint Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		domain.Account{ID: "sav", Name: "Savings Vault", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OpeningBalance: money.New(200_000, "USD")},
	)
	rows := make([]domain.Transaction, 3000)
	for i := range rows {
		acct := "chk"
		if i%2 == 1 {
			acct = "sav"
		}
		rows[i] = domain.Transaction{
			ID:        fmt.Sprintf("tx-%05d", i),
			AccountID: acct,
			Date:      today.AddDate(0, 0, -(i % 3650)),
			Amount:    money.New(-1000, "USD"),
		}
	}
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	svc := New(f.Kernel).(service)

	// Warm the cache with Page.
	if _, err := svc.Page(ctx, View{}); err != nil {
		t.Fatal(err)
	}
	// Baseline cost of reading Transactions once.
	listAllocs := testing.AllocsPerRun(3, func() {
		_, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (int, error) {
			all, err := kernel.List(r, kernel.Transactions)
			return len(all), err
		})
		if err != nil {
			t.Fatal(err)
		}
	})
	// Checks, ByBank grouping switch, Search and the form for a transfer must all hit accounts.pageBase without reading
	// the 3,000-row Transactions table again.
	checksAllocs := testing.AllocsPerRun(5, func() {
		if _, err := svc.Checks(ctx); err != nil {
			t.Fatal(err)
		}
	})
	switchAllocs := testing.AllocsPerRun(5, func() {
		if _, err := svc.Page(ctx, View{By: ByBank}); err != nil {
			t.Fatal(err)
		}
	})
	searchAllocs := testing.AllocsPerRun(5, func() {
		if _, err := svc.Page(ctx, View{Search: "Checking"}); err != nil {
			t.Fatal(err)
		}
	})
	transferAllocs := testing.AllocsPerRun(5, func() {
		if _, err := svc.TransferForm(ctx, "chk", "sav"); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("listAllocs=%.0f checks=%.0f byBank=%.0f search=%.0f transfer=%.0f", listAllocs, checksAllocs, switchAllocs, searchAllocs, transferAllocs)
	limit := listAllocs * 0.25
	for name, got := range map[string]float64{"Checks": checksAllocs, "ByBank": switchAllocs, "Search": searchAllocs, "TransferForm": transferAllocs} {
		if got > limit {
			t.Fatalf("%s did %.0f allocations (limit %.0f; Transactions list=%.0f)", name, got, limit, listAllocs)
		}
	}
}

// Whoever gets the bill of a debt can change it without changing it for the next one who asks.
func TestTheBillOfATransferIsACopy(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, time.April, 15, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD",
			OpeningBalance: money.New(90_000, "USD"), MinPayment: money.New(3_500, "USD"), DueDayOfMonth: 20},
	)
	svc := New(f.Kernel)
	for range 2 {
		form, err := svc.TransferForm(t.Context(), "chk", "card")
		if err != nil || form.Bill == nil || form.Bill.Amount != money.New(3_500, "USD") {
			t.Fatalf("the bill is %+v, %v", form.Bill, err)
		}
		form.Bill.Amount = money.Zero("USD")
	}
}
