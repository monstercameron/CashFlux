// SPDX-License-Identifier: MIT

package transactions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// Regression test for R7-specialist-9-3: filtering by BillID returns payments joined to a bill
// by link, booking or match, even when the payee differs from the bill name.
func TestBillFilterMatchesLinkedBookedAndMatchedPayments(t *testing.T) {
	ctx := t.Context()
	f := kerneltest.New(t)
	now := time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC)
	f.Clock.Set(now)

	oct12 := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	nov12 := time.Date(2026, time.November, 12, 0, 0, 0, 0, time.UTC)
	dec15 := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "tax", Name: "Property tax", Kind: domain.KindExpense},
		domain.Category{ID: "subs", Name: "Streaming", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Recurring,
		domain.Recurring{
			ID: "rec-proptax-fall", Label: "Property tax (fall installment)", Amount: money.New(-150000, "USD"),
			Cadence: domain.CadenceYearly, NextDue: oct12, AccountID: "chk", CategoryID: "tax",
		},
		domain.Recurring{
			ID: "rec-stream", Label: "Streaming & apps", Amount: money.New(-2500, "USD"),
			Cadence: domain.CadenceMonthly, NextDue: dec15, AccountID: "chk", CategoryID: "subs",
		},
	)
	bookedID := transfer.RowID(bills.BookingID("rec-stream", dec15), "transaction")
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "tx-tax-linked", AccountID: "chk", CategoryID: "tax", Date: oct12,
			Payee: "County Tax Collector", Desc: "County Tax Collector", Amount: money.New(-150000, "USD"),
		},
		domain.Transaction{
			ID: bookedID, AccountID: "chk", CategoryID: "subs", Date: dec15,
			Desc: "Streaming & apps", Amount: money.New(-2500, "USD"), Source: domain.TxnSourceRecurring,
		},
		domain.Transaction{
			ID: "tx-unrelated", AccountID: "chk", CategoryID: "tax", Date: nov12,
			Payee: "Corner Coffee", Amount: money.New(-500, "USD"),
		},
	)
	// Join tx-tax-linked to rec-proptax-fall via TxnLinkBillMatch (link/match).
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("rec-proptax-fall", oct12, "tx-tax-linked", oct12))
	// Record booking mark in bills.PaidKey for rec-stream on dec15.
	paidRaw, err := bills.MarkPaid("", bills.RecurringBill("rec-stream"), dec15, now)
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", bills.PaidKey, paidRaw)

	api := transactions.New(f.Kernel)

	// 1. Property tax bill lists the linked County Tax Collector payment and sets AboutBill.
	taxPage, err := api.Page(ctx, transactions.View{
		Time:   transactions.Time{Kind: transactions.AllDays},
		BillID: "rec-proptax-fall",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(taxPage.IDs, []string{"tx-tax-linked"}) {
		t.Fatalf("proptax IDs = %v, want [tx-tax-linked]", taxPage.IDs)
	}
	if taxPage.About == nil || taxPage.About.Kind != transactions.AboutBill || taxPage.About.ID != "rec-proptax-fall" || taxPage.About.Name != "Property tax (fall installment)" {
		t.Fatalf("proptax About = %+v, want AboutBill for rec-proptax-fall", taxPage.About)
	}
	if taxPage.Answer.Spent.Amount.Amount != 150000 {
		t.Fatalf("proptax spent = %v, want $1,500.00", taxPage.Answer.Spent)
	}

	// 2. Streaming bill lists its booked payment.
	streamPage, err := api.Page(ctx, transactions.View{
		Time:   transactions.Time{Kind: transactions.AllDays},
		BillID: "rec-stream",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(streamPage.IDs, []string{bookedID}) {
		t.Fatalf("stream IDs = %v, want [%s]", streamPage.IDs, bookedID)
	}
	if streamPage.About == nil || streamPage.About.Kind != transactions.AboutBill || streamPage.About.ID != "rec-stream" {
		t.Fatalf("stream About = %+v", streamPage.About)
	}

	// 3. Prefix recurring:<id> is also accepted.
	prefixed, err := api.Page(ctx, transactions.View{
		Time:   transactions.Time{Kind: transactions.AllDays},
		BillID: bills.RecurringBill("rec-proptax-fall"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(prefixed.IDs, []string{"tx-tax-linked"}) {
		t.Fatalf("prefixed bill IDs = %v, want [tx-tax-linked]", prefixed.IDs)
	}

	// 4. Choices.Bills offers both bills sorted by label.
	if len(taxPage.Choices.Bills) != 2 || taxPage.Choices.Bills[0].ID != "rec-proptax-fall" || taxPage.Choices.Bills[1].ID != "rec-stream" {
		t.Fatalf("Choices.Bills = %+v, want [rec-proptax-fall rec-stream]", taxPage.Choices.Bills)
	}

	// 5. Saved view preserves BillID.
	if _, err := api.SaveView(ctx, "sv-tax", "Fall tax", transactions.View{
		Time:   transactions.Time{Kind: transactions.AllDays},
		BillID: "rec-proptax-fall",
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := api.Page(ctx, transactions.View{
		Time:   transactions.Time{Kind: transactions.AllDays},
		BillID: "rec-proptax-fall",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ActiveViewID != "sv-tax" {
		t.Fatalf("ActiveViewID = %q, want sv-tax (views=%+v)", reloaded.ActiveViewID, reloaded.Views)
	}
}
