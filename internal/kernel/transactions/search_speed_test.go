// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestSearchAllocationsAndParity ensures typing a search query scans the ledger once and does not
// allocate per-transaction slices or lowercase strings for every row, while preserving exact match
// and Elsewhere counts across ASCII, Unicode, tags, transfers, splits, notes, and custom fields.
func TestSearchAllocationsAndParity(t *testing.T) {
	f := kerneltest.New(t)
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Joint Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "sav", Name: "Savings Vault", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "gro", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "caf", Name: "Café & Dining", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.PayeeAliases,
		domain.PayeeAlias{ID: "pa1", RawPayee: "MKT #42", Display: "Fresh Market"},
	)

	const total = 3000
	rows := make([]domain.Transaction, 0, total+10)
	for i := range total {
		day := today.AddDate(0, 0, -(i % 3650))
		rows = append(rows, domain.Transaction{
			ID:         fmt.Sprintf("tx-%05d", i),
			AccountID:  "chk",
			CategoryID: "gro",
			Date:       day,
			Payee:      fmt.Sprintf("Neighborhood Shop %d", i%40),
			Desc:       "Weekly supplies",
			Tags:       []string{"household", "essentials"},
			Amount:     money.New(-int64(1000+i%500), "USD"),
			Cleared:    true,
		})
	}
	// Edge-case records in this month and earlier months.
	rows = append(rows,
		domain.Transaction{
			ID: "u-accent", AccountID: "chk", CategoryID: "caf", Date: today.AddDate(0, 0, -1),
			Payee: "Boulangerie Étoile", Desc: "Croissant", Amount: money.New(-650, "USD"),
		},
		domain.Transaction{
			ID: "u-alias-in", AccountID: "chk", CategoryID: "gro", Date: today.AddDate(0, 0, -2),
			Payee: "MKT #42", Desc: "MKT #42", Amount: money.New(-2200, "USD"),
		},
		domain.Transaction{
			ID: "u-alias-old", AccountID: "chk", CategoryID: "gro", Date: today.AddDate(0, -3, 0),
			Payee: "MKT #42", Desc: "MKT #42", Amount: money.New(-3300, "USD"),
		},
		domain.Transaction{
			ID: "u-note-old", AccountID: "chk", CategoryID: "gro", Date: today.AddDate(0, -2, 0),
			Payee: "Hardware", Note: "Kitchen sink valve", Amount: money.New(-1400, "USD"),
		},
		domain.Transaction{
			ID: "u-custom-in", AccountID: "chk", CategoryID: "gro", Date: today.AddDate(0, 0, -3),
			Payee: "Depot", Custom: map[string]any{"project": "DeckRebuild"}, Amount: money.New(-4500, "USD"),
		},
		// Transfer pair outside the current month: Elsewhere must deduplicate both sides to 1.
		domain.Transaction{
			ID: "u-xfer-out", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "u-xfer",
			Date: today.AddDate(0, -4, 0), Payee: "Savings Vault", Amount: money.New(-50000, "USD"),
		},
		domain.Transaction{
			ID: "u-xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "u-xfer",
			Date: today.AddDate(0, -4, 0), Payee: "Savings Vault", Amount: money.New(50000, "USD"),
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions, rows...)

	svc := New(f.Kernel).(service)
	ctx := t.Context()

	// Verify exact match and Elsewhere parity across cases.
	cases := []struct {
		name          string
		view          View
		wantCount     int
		wantElsewhere int
	}{
		{"unicode accent in payee", View{Search: "étoile"}, 1, 0},
		{"unicode accent in category", View{Search: "café"}, 1, 0},
		{"resolved alias across months", View{Search: "Fresh Market"}, 1, 1},
		{"note outside current month", View{Search: "sink valve"}, 0, 1},
		{"custom field value", View{Search: "deckrebuild"}, 1, 0},
		{"transfer pair deduplicated in Elsewhere", View{Search: "Savings Vault"}, 0, 1},
		{"AllDays has zero Elsewhere", View{Search: "Fresh Market", Time: Time{Kind: AllDays}}, 2, 0},
	}
	for _, tc := range cases {
		p, err := svc.Page(ctx, tc.view)
		if err != nil {
			t.Fatalf("%s: Page: %v", tc.name, err)
		}
		if p.Count != tc.wantCount || p.Elsewhere != tc.wantElsewhere {
			t.Errorf("%s: Page got count=%d elsewhere=%d, want count=%d elsewhere=%d",
				tc.name, p.Count, p.Elsewhere, tc.wantCount, tc.wantElsewhere)
		}
		// Also verify PageWithStrip agrees when withStrip=true.
		ps, _, err := svc.PageWithStrip(ctx, tc.view, true, true)
		if err != nil {
			t.Fatalf("%s: PageWithStrip: %v", tc.name, err)
		}
		if ps.Count != tc.wantCount || ps.Elsewhere != tc.wantElsewhere {
			t.Errorf("%s: PageWithStrip got count=%d elsewhere=%d, want count=%d elsewhere=%d",
				tc.name, ps.Count, ps.Elsewhere, tc.wantCount, tc.wantElsewhere)
		}
	}

	// Warm caches once before counting search allocations.
	if _, err := svc.Page(ctx, View{Flow: In}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Page(ctx, View{Search: "zzzznomatch"}); err != nil {
		t.Fatal(err)
	}
	// Compare search against a single-pass non-search filter (View{Flow: In} matches 0 rows here).
	// Before the fix, searching 3,000 transactions scanned the table twice and allocated per-row
	// slices and lowercase strings (~5x baseline on kerneltest, ~24x on apphost).
	baseAllocs := testing.AllocsPerRun(5, func() {
		p, err := svc.Page(ctx, View{Flow: In})
		if err != nil || p.Count != 0 {
			t.Fatalf("unexpected base result: count=%d err=%v", p.Count, err)
		}
	})
	searchAllocs := testing.AllocsPerRun(5, func() {
		p, err := svc.Page(ctx, View{Search: "zzzznomatch"})
		if err != nil || p.Count != 0 || p.Elsewhere != 0 {
			t.Fatalf("unexpected search result: count=%d elsewhere=%d err=%v", p.Count, p.Elsewhere, err)
		}
	})
	t.Logf("3000-txn baseAllocs=%.0f searchAllocs=%.0f (ratio=%.2fx)", baseAllocs, searchAllocs, searchAllocs/max(baseAllocs, 1))
	if searchAllocs > baseAllocs*1.25+500 {
		t.Fatalf("search over %d transactions did %.0f allocations vs %.0f baseline (expected <= 1.25x)", total, searchAllocs, baseAllocs)
	}
}

// TestAllDaysDoesNotCopyTheLedgerOverAndOver counts how much memory the whole ledger takes to list. It is
// what a tap on "All days" costs: one list as it is read, one in order, and little more.
func TestAllDaysDoesNotCopyTheLedgerOverAndOver(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	today := time.Date(2026, time.December, 20, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(today)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	const total = 3000
	rows := make([]domain.Transaction, total)
	for i := range rows {
		rows[i] = domain.Transaction{ID: fmt.Sprintf("tx-%05d", i), AccountID: "chk", Date: today.AddDate(0, 0, 3-i/4), Payee: "Shop", Amount: money.New(-int64(1000+i), "USD")}
	}
	kerneltest.Seed(t, f, kernel.Transactions, rows...)
	api := New(f.Kernel)
	view := View{Time: Time{Kind: AllDays}}
	page, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	if page.Count != total || page.Groups[0].ID != GroupLater || page.Groups[0].Count != 12 || page.Groups[1].Count != 4 {
		t.Fatalf("%d payments, first groups %+v and %+v", page.Count, page.Groups[0], page.Groups[1])
	}
	taken := func(do func() error) uint64 {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if err := do(); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	copied := taken(func() error {
		_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
		return err
	})
	listed := taken(func() error { _, err := api.Page(t.Context(), view); return err })
	if times := float64(listed) / float64(copied); times > 5 {
		t.Errorf("listing all days took as much memory as %.1f copies of the ledger, want at most 5", times)
	} else {
		t.Logf("as much as %.1f copies of the ledger", times)
	}
}
