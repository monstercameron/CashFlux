// SPDX-License-Identifier: MIT

package fixstep_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestReadFromMatchesReadVariedHouseholds(t *testing.T) {
	now := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	u := func(minor int64) money.Money { return money.New(minor, "USD") }
	eur := func(minor int64) money.Money { return money.New(minor, "EUR") }
	chf := func(minor int64) money.Money { return money.New(minor, "CHF") }

	cases := []struct {
		name     string
		accounts []domain.Account
		goals    []domain.Goal
		txns     []domain.Transaction
		links    []domain.TxnLink
	}{
		{
			name: "empty",
		},
		{
			name: "too_soon_no_whole_month",
			accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(500_00)},
			},
			txns: []domain.Transaction{
				{ID: "t1", AccountID: "chk", Date: time.Date(2026, 7, 5, 0, 0, 0, 0, time.UTC), Amount: u(-100_00)},
			},
		},
		{
			name: "transfers_splits_refunds_multicurrency_missing_rate_archived_loan",
			accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(4000_00)},
				{ID: "sav", Name: "Euro Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: eur(1500_00)},
				{ID: "chf", Name: "Swiss Cash", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "CHF", OpeningBalance: chf(500_00)},
				{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-1500_00), InterestRateAPR: domain.APR(22.0), MinPayment: u(50_00)},
				{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(-10000_00), InterestRateAPR: domain.APR(6.0), MinPayment: u(300_00)},
				{ID: "old-loan", Name: "Old loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: u(0), Archived: true},
			},
			goals: []domain.Goal{
				{ID: "g-ef", Name: "Emergency", AccountID: "chk", TargetAmount: u(12000_00), EssentialBasisMinor: 3000_00},
			},
			txns: []domain.Transaction{
				{ID: "in-4", AccountID: "chk", Date: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: u(5000_00)},
				{ID: "in-5", AccountID: "chk", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Amount: u(5000_00)},
				{ID: "in-6", AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Amount: u(5000_00)},
				{ID: "sp-5", AccountID: "chk", Date: time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC), Amount: u(-400_00), Splits: []domain.CategorySplit{
					{CategoryID: "food", Amount: u(-250_00)},
					{CategoryID: "fun", Amount: u(-150_00)},
				}},
				{ID: "buy-6", AccountID: "card", Date: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), Amount: u(-200_00)},
				{ID: "ref-6", AccountID: "card", Date: time.Date(2026, 6, 8, 0, 0, 0, 0, time.UTC), Amount: u(80_00)},
				{ID: "tr-loan-6", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "tg1", Date: time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC), Amount: u(-300_00)},
				{ID: "tr-loan-6-to", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "tg1", Date: time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC), Amount: u(300_00)},
				{ID: "tr-old-6", AccountID: "chk", TransferAccountID: "old-loan", TransferGroupID: "tg2", Date: time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC), Amount: u(-100_00)},
				{ID: "tr-old-6-to", AccountID: "old-loan", TransferAccountID: "chk", TransferGroupID: "tg2", Date: time.Date(2026, 6, 14, 0, 0, 0, 0, time.UTC), Amount: u(100_00)},
				{ID: "chf-6", AccountID: "chf", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: chf(-50_00)},
			},
			links: []domain.TxnLink{
				{ID: "lnk1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"buy-6", "ref-6"}},
			},
		},
		{
			name: "active_no_archived_loan_reuses_typical",
			accounts: []domain.Account{
				{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(2500_00)},
				{ID: "card", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: u(-800_00), InterestRateAPR: domain.APR(19.99), MinPayment: u(35_00)},
				{ID: "old-chk", Name: "Old checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: u(0), Archived: true},
			},
			txns: []domain.Transaction{
				{ID: "in-4", AccountID: "chk", Date: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Amount: u(4500_00)},
				{ID: "out-4", AccountID: "chk", Date: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Amount: u(-1800_00)},
				{ID: "in-5", AccountID: "chk", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Amount: u(4500_00)},
				{ID: "out-5", AccountID: "chk", Date: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), Amount: u(-1900_00)},
				{ID: "in-6", AccountID: "chk", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Amount: u(4500_00)},
				{ID: "out-6", AccountID: "chk", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), Amount: u(-2100_00)},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(now)
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.PutSettings(tx, settings.Settings{
					BaseCurrency: "USD",
					FXRates:      currency.Quotes(map[string]float64{"EUR": 1.1}),
				})
			}}); err != nil {
				t.Fatal(err)
			}
			kerneltest.Seed(t, f, kernel.Accounts, tc.accounts...)
			kerneltest.Seed(t, f, kernel.Goals, tc.goals...)
			kerneltest.Seed(t, f, kernel.Transactions, tc.txns...)
			kerneltest.Seed(t, f, kernel.TxnLinks, tc.links...)

			if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
				want, err := fixstep.Read(r, now)
				if err != nil {
					t.Fatalf("Read: %v", err)
				}
				accts, _ := kernel.List(r, kernel.Accounts)
				txns, _ := kernel.List(r, kernel.Transactions)
				goals, _ := kernel.List(r, kernel.Goals)
				links, _ := kernel.List(r, kernel.TxnLinks)
				s, _ := kernel.Settings(r)
				rates := s.RatesIn(s.BaseCurrency)
				netted := budgeting.NewNettedLedgerWithLater(txns, links)
				typical, err := cashflow.Typical(netted, accts, rates, dateutil.DayStart(now), 3, cashflow.Cards{})
				if err != nil {
					t.Fatalf("Typical: %v", err)
				}
				got, err := fixstep.ReadFrom(r, now, fixstep.Shared{
					HasLists:     true,
					Accounts:     accts,
					Transactions: txns,
					Goals:        goals,
					Typical:      &typical,
				})
				if err != nil {
					t.Fatalf("ReadFrom: %v", err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("ReadFrom mismatch:\ngot =%+v\nwant=%+v", got, want)
				}
				return 0, nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
