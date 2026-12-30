// SPDX-License-Identifier: MIT

package apphost_test

import (
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBillFilterAgreesWithBillsOnSampleAndRandom checks that for every bill of the sample
// household and several random households, Transactions' BillID filter includes every payment
// that Bills (Recurring.Item.Past and repay.Household.Given) shows as paid.
func TestBillFilterAgreesWithBillsOnSampleAndRandom(t *testing.T) {
	t.Run("sample", func(t *testing.T) {
		state, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := state.LoadSample(); err != nil {
			t.Fatal(err)
		}
		host, err := apphost.New(state, apphost.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkBillFilterParity(t, host, "before match")
		if _, err := host.Recurring.Match(t.Context()); err != nil {
			t.Fatal(err)
		}
		checkBillFilterParity(t, host, "after match")
		carPage, err := host.Transactions.Page(t.Context(), transactions.View{
			Time:   transactions.Time{Kind: transactions.AllDays},
			BillID: "rec-carpay-m",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(carPage.IDs) < 6 {
			t.Fatalf("sample rec-carpay-m returned %d rows, want at least 6", len(carPage.IDs))
		}
		t.Logf("sample rec-carpay-m matched %d transfers", len(carPage.IDs))
	})

	for seed := uint64(1); seed <= 5; seed++ {
		t.Run("random", func(t *testing.T) {
			host := randomBillHousehold(t, seed)
			checkBillFilterParity(t, host, "before match")
			if _, err := host.Recurring.Match(t.Context()); err != nil {
				t.Fatal(err)
			}
			checkBillFilterParity(t, host, "after match")
			for id, want := range map[string]int{"b-plain": 1, "b-loan": 3, "b-card": 2} {
				p, err := host.Transactions.Page(t.Context(), transactions.View{
					Time:   transactions.Time{Kind: transactions.AllDays},
					BillID: id,
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(p.IDs) != want {
					t.Errorf("random %s returned %d rows (%v), want %d", id, len(p.IDs), p.IDs, want)
				}
			}
		})
	}
}

func checkBillFilterParity(t *testing.T, host *apphost.Host, phase string) {
	t.Helper()
	ctx := t.Context()
	items, err := kernel.Query(ctx, host.Kernel, func(r kernel.Reader) ([]domain.Recurring, error) {
		return kernel.List(r, kernel.Recurring)
	})
	if err != nil {
		t.Fatal(err)
	}
	given, err := kernel.Query(ctx, host.Kernel, func(r kernel.Reader) (map[string]map[string]bool, error) {
		debts, err := kernelread.ReadDebts(r, host.Kernel.Now())
		if err != nil {
			return nil, err
		}
		all, err := debts.Payable().Given()
		if err != nil {
			return nil, err
		}
		out := map[string]map[string]bool{}
		for leftID, g := range all {
			for billID, amt := range g.Bills {
				if amt > 0 {
					if out[billID] == nil {
						out[billID] = map[string]bool{}
					}
					out[billID][leftID] = true
				}
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		detail, err := host.Recurring.Item(ctx, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		page, err := host.Transactions.Page(ctx, transactions.View{
			Time:   transactions.Time{Kind: transactions.AllDays},
			BillID: item.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, id := range page.IDs {
			got[id] = true
		}
		for _, past := range detail.Past {
			if past.TransactionID != "" && !got[past.TransactionID] {
				t.Errorf("%s %s: Recurring.Item.Past has %s, missing from Transactions filter %v", phase, item.ID, past.TransactionID, page.IDs)
			}
		}
		for leftID := range given[item.ID] {
			if !got[leftID] {
				t.Errorf("%s %s: repay.Given has transfer %s, missing from Transactions filter %v", phase, item.ID, leftID, page.IDs)
			}
		}
		// Check prefixed ID agrees too.
		prefixed, err := host.Transactions.Page(ctx, transactions.View{
			Time:   transactions.Time{Kind: transactions.AllDays},
			BillID: bills.RecurringBill(item.ID),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(page.IDs, prefixed.IDs) {
			t.Errorf("%s %s: prefixed BillID IDs = %v, plain = %v", phase, item.ID, prefixed.IDs, page.IDs)
		}
		if detail.Payments != len(page.IDs) {
			t.Errorf("%s %s: Recurring.Item.Payments = %d, Transactions filter returned %d rows (%v)", phase, item.ID, detail.Payments, len(page.IDs), page.IDs)
		}
	}
}

func randomBillHousehold(t *testing.T, seed uint64) *apphost.Host {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed*7+1))
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, time.December, 15, 12, 0, 0, 0, time.UTC)
	state.SetClock(func() time.Time { return today })
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(50_000_00, "USD")}
	loan := domain.Account{ID: "loan", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-15_000_00, "USD"), DueDayOfMonth: 10, MinPayment: money.New(400_00, "USD")}
	card := domain.Account{ID: "card", Name: "Visa Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-1_000_00, "USD"), DueDayOfMonth: 20, MinPayment: money.New(200_00, "USD")}
	for _, a := range []domain.Account{chk, loan, card} {
		if err := state.Store().PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	recs := []domain.Recurring{
		{ID: "b-plain", Label: "Power Co", Amount: money.New(-100_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC), AccountID: "chk"},
		{ID: "b-loan", Label: "Car payment", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan"},
		{ID: "b-card", Label: "Card bill", Amount: money.New(-200_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "card"},
	}
	for _, r := range recs {
		if err := state.Store().PutRecurring(r); err != nil {
			t.Fatal(err)
		}
	}
	var txns []domain.Transaction
	txns = append(txns, domain.Transaction{ID: "p-plain", AccountID: "chk", Date: time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC), Payee: "Power Co", Amount: money.New(-100_00, "USD")})
	for m := 0; m < 3; m++ {
		amt := int64(400_00)
		if rng.IntN(2) == 0 {
			amt += int64(rng.IntN(50)) * 100
		}
		d := time.Date(2026, time.Month(10+m), 10, 0, 0, 0, 0, time.UTC)
		gid := "lg-" + string(rune('a'+m))
		txns = append(txns,
			domain.Transaction{ID: gid + "-out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: gid, Date: d, Amount: money.New(-amt, "USD")},
			domain.Transaction{ID: gid + "-in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: gid, Date: d, Amount: money.New(amt, "USD")},
		)
		cd := time.Date(2026, time.Month(10+m), 20, 0, 0, 0, 0, time.UTC)
		cgid := "cg-" + string(rune('a'+m))
		txns = append(txns,
			domain.Transaction{ID: cgid + "-out", AccountID: "chk", TransferAccountID: "card", TransferGroupID: cgid, Date: cd, Amount: money.New(-200_00, "USD")},
			domain.Transaction{ID: cgid + "-in", AccountID: "card", TransferAccountID: "chk", TransferGroupID: cgid, Date: cd, Amount: money.New(200_00, "USD")},
		)
	}
	if err := state.Store().PutTransactionsAtomic(txns); err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return host
}

// TestBillFilterLoanExpenseAndTwoBillsForOneDebt checks that a loan bill paid by a linked expense
// and two bills sharing one debt agree between Bills (Recurring.Item.Payments) and Transactions
// (BillID filter and payment drawer).
func TestBillFilterLoanExpenseAndTwoBillsForOneDebt(t *testing.T) {
	ctx := t.Context()
	today := time.Date(2026, time.December, 15, 12, 0, 0, 0, time.UTC)

	t.Run("loan bill paid by linked expense", func(t *testing.T) {
		state, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		state.SetClock(func() time.Time { return today })
		for _, a := range []domain.Account{
			{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000_00, "USD")},
			{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-10_000_00, "USD"), DueDayOfMonth: 10, MinPayment: money.New(300_00, "USD")},
		} {
			if err := state.Store().PutAccount(a); err != nil {
				t.Fatal(err)
			}
		}
		if err := state.Store().PutRecurring(domain.Recurring{
			ID: "b-auto", Label: "Auto loan", Amount: money.New(-300_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan",
		}); err != nil {
			t.Fatal(err)
		}
		if err := state.Store().PutTransactionsAtomic([]domain.Transaction{
			{ID: "exp-auto", AccountID: "chk", BillAccountID: "loan", Date: time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC), Payee: "Auto Loan", Amount: money.New(-300_00, "USD")},
		}); err != nil {
			t.Fatal(err)
		}
		host, err := apphost.New(state, apphost.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkBillFilterParity(t, host, "loan expense")
		p, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, BillID: "b-auto"})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.IDs, []string{"exp-auto"}) {
			t.Errorf("BillID filter returned %v, want [exp-auto]", p.IDs)
		}
		d, err := host.Transactions.Transaction(ctx, "exp-auto")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(d.Belongs, func(b transactions.Belongs) bool { return b.Kind == transactions.LinkBill && b.RecordID == "b-auto" }) {
			t.Errorf("drawer Belongs = %+v, want LinkBill b-auto", d.Belongs)
		}
	})

	t.Run("two bills for one debt", func(t *testing.T) {
		state, err := appstate.New(io.Discard, false)
		if err != nil {
			t.Fatal(err)
		}
		state.SetClock(func() time.Time { return today })
		for _, a := range []domain.Account{
			{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000_00, "USD")},
			{ID: "loan", Name: "Home Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-20_000_00, "USD"), DueDayOfMonth: 15, MinPayment: money.New(600_00, "USD")},
		} {
			if err := state.Store().PutAccount(a); err != nil {
				t.Fatal(err)
			}
		}
		for _, r := range []domain.Recurring{
			{ID: "b-main", Label: "Home loan main", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan"},
			{ID: "b-repair", Label: "Home loan repair", Amount: money.New(-200_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan"},
		} {
			if err := state.Store().PutRecurring(r); err != nil {
				t.Fatal(err)
			}
		}
		if err := state.Store().PutTransactionsAtomic([]domain.Transaction{
			{ID: "m-out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "gm", Date: time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(-400_00, "USD")},
			{ID: "m-in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "gm", Date: time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC), Amount: money.New(400_00, "USD")},
			{ID: "r-out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "gr", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(-200_00, "USD")},
			{ID: "r-in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "gr", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Amount: money.New(200_00, "USD")},
		}); err != nil {
			t.Fatal(err)
		}
		host, err := apphost.New(state, apphost.Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkBillFilterParity(t, host, "two bills")
		for billID, wantID := range map[string]string{"b-main": "m-out", "b-repair": "r-out"} {
			p, err := host.Transactions.Page(ctx, transactions.View{Time: transactions.Time{Kind: transactions.AllDays}, BillID: billID})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(p.IDs, []string{wantID}) {
				t.Errorf("%s: BillID filter returned %v, want [%s]", billID, p.IDs, wantID)
			}
		}
	})
}
