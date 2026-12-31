// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAnswerNetCashFlow(t *testing.T) {
	t.Run("positive negative and even net", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			in      int64
			out     int64
			wantNet int64
		}{
			{"ahead", 3000_00, 1250_00, 1750_00},
			{"behind", 1000_00, 1450_50, -450_50},
			{"even", 800_00, 800_00, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := kerneltest.New(t)
				kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
					ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
				})
				kerneltest.Seed(t, f, kernel.Categories,
					domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome},
					domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
				)
				kerneltest.Seed(t, f, kernel.Transactions,
					domain.Transaction{ID: "in", AccountID: "chk", CategoryID: "pay", Date: day(5), Payee: "Employer", Amount: usd(tc.in), Reviewed: true},
					domain.Transaction{ID: "out", AccountID: "chk", CategoryID: "food", Date: day(6), Payee: "Market", Amount: usd(-tc.out), Reviewed: true},
				)
				api := transactions.New(f.Kernel)
				p := page(t, api, transactions.View{Time: allDays})
				if p.Answer.Net == nil {
					t.Fatalf("Net = nil, want %d", tc.wantNet)
				}
				if p.Answer.Net.Amount != tc.wantNet || p.Answer.Net.Currency != "USD" {
					t.Errorf("Net = %v, want %d USD", *p.Answer.Net, tc.wantNet)
				}
			})
		}
	})

	t.Run("income with net money back computes Net as In plus Back", func(t *testing.T) {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		})
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "pay", Name: "Salary", Kind: domain.KindIncome},
			domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "in", AccountID: "chk", CategoryID: "pay", Date: day(5), Payee: "Employer", Amount: usd(1_000_00), Reviewed: true},
			domain.Transaction{ID: "buy", AccountID: "chk", CategoryID: "shop", Date: day(6), Payee: "Store", Amount: usd(-100_00), Tags: []string{"batch"}, Reviewed: true},
			domain.Transaction{ID: "back", AccountID: "chk", CategoryID: "shop", Date: day(7), Payee: "Store", Amount: usd(300_00), MoneyBack: true, Tags: []string{"batch"}, Reviewed: true},
		)
		api := transactions.New(f.Kernel)
		p := page(t, api, transactions.View{Time: allDays})
		if p.Answer.Case != transactions.InAndBack {
			t.Errorf("Case = %q, want %q", p.Answer.Case, transactions.InAndBack)
		}
		if p.Answer.Net == nil || p.Answer.Net.Amount != 1_200_00 {
			t.Errorf("Net = %v, want 120000 USD", p.Answer.Net)
		}
		// Filtered view picks FoundInBack with the same Net.
		pf := page(t, api, transactions.View{Time: allDays, AccountIDs: []string{"chk"}, Kind: domain.TypeChecking})
		if pf.Answer.Case != transactions.FoundInBack {
			t.Errorf("filtered Case = %q, want %q", pf.Answer.Case, transactions.FoundInBack)
		}
		if pf.Answer.Net == nil || pf.Answer.Net.Amount != 1_200_00 {
			t.Errorf("filtered Net = %v, want 120000 USD", pf.Answer.Net)
		}
	})

	t.Run("nil when only one side or unrated currency", func(t *testing.T) {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
			domain.Account{ID: "chf", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"},
		)
		kerneltest.Seed(t, f, kernel.Categories,
			domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "out", AccountID: "chk", CategoryID: "food", Date: day(6), Payee: "Market", Amount: usd(-50_00), Reviewed: true},
		)
		api := transactions.New(f.Kernel)
		if p := page(t, api, transactions.View{Time: allDays}); p.Answer.Net != nil {
			t.Errorf("only spending Net = %v, want nil", *p.Answer.Net)
		}
		// Add income in USD plus an unrated CHF expense: missing rate must leave Net nil.
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "in", AccountID: "chk", Date: day(7), Payee: "Pay", Amount: usd(200_00), Reviewed: true},
			domain.Transaction{ID: "fx", AccountID: "chf", CategoryID: "food", Date: day(8), Payee: "Zurich", Amount: money.New(-20_00, "CHF"), Reviewed: true},
		)
		if p := page(t, api, transactions.View{Time: allDays}); p.Answer.Net != nil {
			t.Errorf("unrated currency Net = %v, want nil", *p.Answer.Net)
		}
	})
}

func TestPairedTransferWithUnconvertedPositiveOwedDebtDeduplicates(t *testing.T) {
	f := kerneltest.New(t)
	f.Broken("unconverted v1 positive_owed card with flow-signed payment before debt-sign repair", integrity.CheckTransferLegsDisagree)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		domain.Account{ID: "cc", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD"},
	)
	// Legacy v1 card stored flow-signed (+$1,500 payment on a positive_owed card) paired with -$1,500 on Checking:
	// both sides look outgoing until debt-sign conversion runs, yet the transfer must list and count once from Checking.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "chk-leg", AccountID: "chk", TransferAccountID: "cc", TransferGroupID: "tg-cc", Date: day(10), Amount: usd(-1500_00), Reviewed: true},
		domain.Transaction{ID: "cc-leg", AccountID: "cc", TransferAccountID: "chk", TransferGroupID: "tg-cc", Date: day(10), Amount: usd(1500_00), Reviewed: true},
	)
	api := transactions.New(f.Kernel)
	p := page(t, api, transactions.View{Time: allDays, Table: true})
	if p.Count != 1 {
		t.Fatalf("Count = %d, want 1 (deduplicated)", p.Count)
	}
	if p.Answer.Moved.Amount.Amount != 1500_00 {
		t.Errorf("Moved = %v, want $1,500.00 (not double-counted)", p.Answer.Moved.Amount)
	}
	row := p.Groups[0].Rows[0]
	if row.AccountID != "chk" || row.Other != "Card" || row.Arrives {
		t.Errorf("kept row = %+v, want Checking -> Card", row)
	}
}

func TestOneAccountCreditCardTransferWithBillAccountIDShowsCardLeg(t *testing.T) {
	f := kerneltest.New(t)
	f.Broken("legacy v1 transfer leg carries BillAccountID before normalization", integrity.CheckTransferExtras)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5_000_00)},
		domain.Account{ID: "cc", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(-2_000_00)},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
	)
	// Sending checking leg carries BillAccountID pointing at the credit card.
	// Viewing the credit card alone must still return the card's own incoming leg with balance and In sum.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "cc", CategoryID: "shop", Date: day(5), Payee: "Store", Amount: usd(-400_00), Reviewed: true},
		domain.Transaction{ID: "chk-pay", AccountID: "chk", TransferAccountID: "cc", TransferGroupID: "tg-pay", BillAccountID: "cc", Date: day(10), Amount: usd(-1_500_00), Reviewed: true},
		domain.Transaction{ID: "cc-pay", AccountID: "cc", TransferAccountID: "chk", TransferGroupID: "tg-pay", Date: day(10), Amount: usd(1_500_00), Reviewed: true},
	)
	api := transactions.New(f.Kernel)
	p := page(t, api, transactions.View{AccountIDs: []string{"cc"}, Time: allDays, Table: true})
	if p.Answer.In.Amount.Amount != 1_500_00 || p.Answer.Out.Amount.Amount != 400_00 {
		t.Fatalf("OneAccount(cc) In=%v Out=%v, want $1,500 in / $400 out", p.Answer.In.Amount, p.Answer.Out.Amount)
	}
	var foundPay *transactions.Row
	for i := range p.Groups[0].Rows {
		r := &p.Groups[0].Rows[i]
		if r.Flow == transactions.Moved {
			foundPay = r
		}
	}
	if foundPay == nil {
		t.Fatal("missing transfer payment row on OneAccount(cc)")
	}
	if foundPay.AccountID != "cc" || foundPay.Other != "Checking" || !foundPay.Arrives || foundPay.Amount.Amount != 1_500_00 || foundPay.Balance == nil || foundPay.Balance.Amount != -900_00 {
		t.Errorf("card payment row = %+v, want cc leg From Checking +$1,500 with balance -$900", *foundPay)
	}
}
