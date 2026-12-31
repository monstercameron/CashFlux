// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func seedSavingsWhyFixture(t *testing.T, now time.Time, txns ...domain.Transaction) (*kerneltest.Fixture, budgets.API) {
	t.Helper()
	b := domain.Budget{
		ID: "save", Name: "Emergency fund", CategoryID: "savings", TrackedTags: []string{"emergency"}, Direction: domain.DirectionSave,
		Scope: domain.ScopeShared, OwnerID: budgets.Shared, Period: domain.PeriodMonthly,
		Limit: usd(50000), EffectiveFrom: date(time.January, 1),
	}
	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := budgets.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "savings", Name: "Savings", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: budgets.Shared},
		domain.Account{ID: "ally", Name: "Ally Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", OwnerID: budgets.Shared},
	)
	kerneltest.Seed(t, f, kernel.Budgets, b)
	if len(txns) > 0 {
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
	}
	return f, api
}

func TestWhyHasTransactions(t *testing.T) {
	now := date(time.March, 20)
	day := date(time.March, 5)
	cases := []struct {
		name      string
		txns      []domain.Transaction
		links     []domain.TxnLink
		wantHas   bool
		wantShops int
	}{
		{
			name:    "empty period",
			wantHas: false,
		},
		{
			name: "only excluded transaction and plain income",
			txns: []domain.Transaction{
				{ID: "ex", AccountID: "checking", CategoryID: "food", Date: day, Payee: "FreshMart", Amount: usd(-5000), ExcludeFromReports: true},
				{ID: "inc", AccountID: "checking", CategoryID: "food", Date: day, Payee: "FreshMart", Amount: usd(5000)},
			},
			wantHas: false,
		},
		{
			name: "unlinked purchase and money-back refund net to zero",
			txns: []domain.Transaction{
				{ID: "buy", AccountID: "checking", CategoryID: "food", Date: day, Payee: "FreshMart", Amount: usd(-5000)},
				{ID: "back", AccountID: "checking", CategoryID: "food", Date: date(time.March, 7), Payee: "FreshMart", Amount: usd(5000), MoneyBack: true},
			},
			wantHas:   true,
			wantShops: 0,
		},
		{
			name: "linked refund pair nets to zero",
			txns: []domain.Transaction{
				{ID: "buy", AccountID: "checking", CategoryID: "food", Date: day, Payee: "FreshMart", Amount: usd(-5000)},
				{ID: "back", AccountID: "checking", CategoryID: "food", Date: date(time.March, 7), Payee: "FreshMart", Amount: usd(5000), MoneyBack: true},
			},
			links:     []domain.TxnLink{{ID: "lnk-1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy", "back"}}},
			wantHas:   true,
			wantShops: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := limit("food", 40000)
			b.EffectiveFrom = date(time.January, 1)
			f, api := small(t, b)
			f.Clock.Set(now)
			if len(tc.txns) > 0 {
				kerneltest.Seed(t, f, kernel.Transactions, tc.txns...)
			}
			if len(tc.links) > 0 {
				kerneltest.Seed(t, f, kernel.TxnLinks, tc.links...)
			}
			why, err := api.Why(t.Context(), "food", now)
			if err != nil {
				t.Fatalf("Why: %v", err)
			}
			if why.HasTransactions != tc.wantHas {
				t.Errorf("HasTransactions = %v, want %v", why.HasTransactions, tc.wantHas)
			}
			if len(why.Shops) != tc.wantShops {
				t.Errorf("len(Shops) = %d, want %d (%+v)", len(why.Shops), tc.wantShops, why.Shops)
			}
		})
	}
}

func TestWhyShopTransferAndTransactionIDMetadata(t *testing.T) {
	now := date(time.March, 20)
	t.Run("savings budget single transfer", func(t *testing.T) {
		_, api := seedSavingsWhyFixture(t, now,
			domain.Transaction{ID: "tx-save-1", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(time.March, 5), Payee: "Ally Savings", Amount: usd(-25000)},
			domain.Transaction{ID: "tx-save-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(time.March, 5), Payee: "Ally Savings", Amount: usd(25000)},
		)
		why, err := api.Why(t.Context(), "save", now)
		if err != nil {
			t.Fatalf("Why: %v", err)
		}
		if !why.HasTransactions {
			t.Errorf("HasTransactions = false, want true")
		}
		if len(why.Shops) != 1 {
			t.Fatalf("len(Shops) = %d, want 1 (%+v)", len(why.Shops), why.Shops)
		}
		got := why.Shops[0]
		if !got.IsTransfer || got.TransactionID != "tx-save-1" {
			t.Errorf("Shop = %+v, want IsTransfer=true TransactionID=tx-save-1", got)
		}
	})

	t.Run("savings budget multiple transfers merged case-insensitively", func(t *testing.T) {
		_, api := seedSavingsWhyFixture(t, now,
			domain.Transaction{ID: "tx-1", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(time.March, 5), Payee: "Ally Savings", Amount: usd(-20000)},
			domain.Transaction{ID: "tx-1-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(time.March, 5), Payee: "Ally Savings", Amount: usd(20000)},
			domain.Transaction{ID: "tx-2", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(time.March, 12), Payee: "ally savings", Amount: usd(-15000)},
			domain.Transaction{ID: "tx-2-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(time.March, 12), Payee: "ally savings", Amount: usd(15000)},
		)
		why, err := api.Why(t.Context(), "save", now)
		if err != nil {
			t.Fatalf("Why: %v", err)
		}
		if len(why.Shops) != 1 {
			t.Fatalf("len(Shops) = %d, want 1 (%+v)", len(why.Shops), why.Shops)
		}
		got := why.Shops[0]
		if !got.IsTransfer || got.TransactionID != "" {
			t.Errorf("Shop = %+v, want IsTransfer=true TransactionID=\"\"", got)
		}
	})

	t.Run("savings budget alias-collapsed transfers", func(t *testing.T) {
		f, api := seedSavingsWhyFixture(t, now,
			domain.Transaction{ID: "tx-1", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(time.March, 5), Payee: "ALLY XFER 100", Amount: usd(-20000)},
			domain.Transaction{ID: "tx-1-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(time.March, 5), Payee: "ALLY XFER 100", Amount: usd(20000)},
			domain.Transaction{ID: "tx-2", AccountID: "checking", TransferAccountID: "ally", Tags: []string{"emergency"}, Date: date(time.March, 12), Payee: "Ally Savings", Amount: usd(-15000)},
			domain.Transaction{ID: "tx-2-in", AccountID: "ally", TransferAccountID: "checking", Tags: []string{"emergency"}, Date: date(time.March, 12), Payee: "Ally Savings", Amount: usd(15000)},
		)
		kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "pa-1", RawPayee: "ALLY XFER 100", Display: "Ally Savings"})
		why, err := api.Why(t.Context(), "save", now)
		if err != nil {
			t.Fatalf("Why: %v", err)
		}
		if len(why.Shops) != 1 {
			t.Fatalf("len(Shops) = %d, want 1 (%+v)", len(why.Shops), why.Shops)
		}
		got := why.Shops[0]
		if !got.IsTransfer || got.TransactionID != "" {
			t.Errorf("Shop = %+v, want IsTransfer=true TransactionID=\"\"", got)
		}
	})

	t.Run("spending budget single and repeated shops", func(t *testing.T) {
		b := limit("food", 40000)
		b.EffectiveFrom = date(time.January, 1)
		f, api := small(t, b)
		f.Clock.Set(now)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "solo-1", AccountID: "checking", CategoryID: "food", Date: date(time.March, 5), Payee: "SoloCafe", Amount: usd(-1200)},
			domain.Transaction{ID: "rep-1", AccountID: "checking", CategoryID: "food", Date: date(time.March, 6), Payee: "FreshMart", Amount: usd(-4000)},
			domain.Transaction{ID: "rep-2", AccountID: "checking", CategoryID: "food", Date: date(time.March, 10), Payee: "FreshMart", Amount: usd(-3000)},
		)
		why, err := api.Why(t.Context(), "food", now)
		if err != nil {
			t.Fatalf("Why: %v", err)
		}
		if len(why.Shops) != 2 {
			t.Fatalf("len(Shops) = %d, want 2 (%+v)", len(why.Shops), why.Shops)
		}
		// Largest first: FreshMart ($70), SoloCafe ($12).
		if why.Shops[0].IsTransfer || why.Shops[0].TransactionID != "" {
			t.Errorf("FreshMart = %+v, want IsTransfer=false TransactionID=\"\"", why.Shops[0])
		}
		if why.Shops[1].IsTransfer || why.Shops[1].TransactionID != "solo-1" {
			t.Errorf("SoloCafe = %+v, want IsTransfer=false TransactionID=solo-1", why.Shops[1])
		}
	})
}
