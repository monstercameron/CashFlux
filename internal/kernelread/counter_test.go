// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCounterMatchesReadCounter(t *testing.T) {
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	check := func(name string, txns []domain.Transaction, links []domain.TxnLink) {
		t.Helper()
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts,
			domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
			domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		)
		kerneltest.Seed(t, f, kernel.Transactions, txns...)
		kerneltest.Seed(t, f, kernel.TxnLinks, links...)
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
			settings, err := kernel.Settings(r)
			if err != nil {
				return struct{}{}, err
			}
			fromMem := kernelread.Counter(txns, links, kernelread.Rates(settings), today)
			fromRead, err := kernelread.ReadCounter(r, today)
			if err != nil {
				return struct{}{}, err
			}
			for _, tx := range txns {
				e1, err1 := fromMem.Count(tx)
				e2, err2 := fromRead.Count(tx)
				if (err1 != nil) != (err2 != nil) || e1.Kind != e2.Kind || e1.Own != e2.Own || e1.Value != e2.Value || e1.NoRate != e2.NoRate {
					t.Errorf("%s/%s: Counter=(%+v,%v) ReadCounter=(%+v,%v)", name, tx.ID, e1, err1, e2, err2)
				}
			}
			return struct{}{}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	sampleTxns := []domain.Transaction{
		{ID: "buy", AccountID: "chk", CategoryID: "fun", Date: today.AddDate(0, 0, -5), Amount: money.New(-100_00, "USD")},
		{ID: "back", AccountID: "chk", CategoryID: "fun", Date: today.AddDate(0, 0, -2), Amount: money.New(40_00, "USD")},
		{ID: "later", AccountID: "chk", CategoryID: "fun", Date: today.AddDate(0, 0, 3), Amount: money.New(-20_00, "USD")},
		{ID: "plain", AccountID: "chk", CategoryID: "food", Date: today.AddDate(0, 0, -1), Amount: money.New(-15_00, "USD")},
		{ID: "xfer", AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "xg1", Date: today.AddDate(0, 0, -1), Amount: money.New(-50_00, "USD")},
		{ID: "xfer-in", AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "xg1", Date: today.AddDate(0, 0, -1), Amount: money.New(50_00, "USD")},
	}
	sampleLinks := []domain.TxnLink{
		domain.RefundLink("buy", "back", today.AddDate(0, 0, -2)),
		domain.EventLink("trip", "plain", today),
	}
	check("sample", sampleTxns, sampleLinks)

	rng := rand.New(rand.NewPCG(42, 99))
	for trial := range 25 {
		var txns []domain.Transaction
		var links []domain.TxnLink
		n := 2 + rng.IntN(12)
		for i := range n {
			amt := int64((1 + rng.IntN(20)) * 500)
			if rng.IntN(2) == 0 {
				amt = -amt
			}
			txns = append(txns, domain.Transaction{
				ID:         fmt.Sprintf("t%d", i),
				AccountID:  "chk",
				CategoryID: "fun",
				Date:       today.AddDate(0, 0, rng.IntN(15)-10),
				Amount:     money.New(amt, "USD"),
				MoneyBack:  amt > 0 && rng.IntN(3) == 0,
			})
		}
		for i := range n - 1 {
			if txns[i].Amount.IsNegative() && txns[i+1].Amount.IsPositive() && rng.IntN(2) == 0 {
				links = append(links, domain.RefundLink(txns[i].ID, txns[i+1].ID, today))
			}
		}
		check(fmt.Sprintf("random-%d", trial), txns, links)
	}
}
