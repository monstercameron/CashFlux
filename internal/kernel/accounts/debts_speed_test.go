// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// BenchmarkOpenDebts is the check after every saved change, with 10,000 transactions and 5 cards.
func BenchmarkOpenDebts(b *testing.B) {
	for name, state := range map[string]string{"never stored as positive": "fine", "converted": "done", "waiting": "old"} {
		b.Run(name, func(b *testing.B) {
			f := kerneltest.New(b, func(c *kernel.Config) { c.Reactions, c.VerifyReads = accounts.Reactions(), false })
			for i := range 5 {
				sign := domain.LiabilityPositiveOwed
				if state == "fine" {
					sign = domain.LiabilityNegativeOwed
				}
				kerneltest.Seed(b, f, kernel.Accounts, debt(fmt.Sprint("card", i), "Card", domain.TypeCreditCard, sign))
			}
			rows := make([]domain.Transaction, 10_000)
			for i := range rows {
				rows[i] = domain.Transaction{ID: fmt.Sprintf("t%05d", i), AccountID: fmt.Sprint("card", i%6), Date: day(1).AddDate(0, 0, i%1000), Desc: "Shop",
					Payee: "Shop", Amount: usd(-int64(100 + i)), Source: domain.TxnSourceManual}
			}
			kerneltest.Seed(b, f, kernel.Transactions, rows...)
			kerneltest.Seed(b, f, kernel.Accounts, domain.Account{ID: "card5", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
			api := accounts.New(f.Kernel)
			if state == "done" {
				for i := range 5 {
					if _, err := api.RepairDebt(b.Context(), fmt.Sprint("card", i), accounts.DebtRepair{Copy: "c", Reading: accounts.DebtAsTyped}); err != nil {
						b.Fatal(err)
					}
				}
			}
			for b.Loop() {
				if _, err := api.DebtRepairs(b.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
