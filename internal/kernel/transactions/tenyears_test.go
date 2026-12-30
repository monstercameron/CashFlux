// SPDX-License-Identifier: MIT

package transactions

import (
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// lastDay is the last day that TenYears are about.
var lastDay = time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

func inDollars(minor int64) money.Money { return money.New(minor, "USD") }

// TenYears are transactions of ten years up to today with everything a list has to tell apart: splits,
// some of them uneven, refunds, transfers with and without their other side, currencies with and without
// an exchange rate, an archived account, corrections, entries from files that say the same twice, and
// some without a category.
func TenYears(count int) ([]domain.Transaction, []domain.TxnLink) {
	random := rand.New(rand.NewPCG(307, 307))
	shops := []string{"AMZN Mktp US*2K4RT0", "Corner Cafe", "SQ *BLUE BOTTLE 1182", "whole foods 10233", "Shell Oil", "JOES BBQ LLC", "Café Zürich", "PAYPAL *STEAMGAMES", "Rent", "City Power"}
	accounts := []string{"checking", "checking", "checking", "card", "card", "euro", "swiss", "old"}
	codes := map[string]string{"euro": "EUR", "swiss": "CHF"}
	var out []domain.Transaction
	var links []domain.TxnLink
	for i := 0; len(out) < count; i++ {
		id, account := fmt.Sprintf("n%05d", i), accounts[random.IntN(len(accounts))]
		code := "USD"
		if other, ok := codes[account]; ok {
			code = other
		}
		at := lastDay.AddDate(0, 0, -random.IntN(3650))
		minor := int64(100 + random.IntN(20_000))
		shop := fmt.Sprintf("%s %c", shops[random.IntN(len(shops))], 'A'+rune(random.IntN(8)))
		t := domain.Transaction{ID: id, AccountID: account, Date: at, Payee: shop, Desc: shop, CategoryID: []string{"groceries", "fun", "food"}[random.IntN(3)],
			Amount: money.New(-minor, code), Source: domain.TxnSourceImported, Reviewed: true, Cleared: random.IntN(4) > 0}
		switch kind := random.IntN(40); {
		case kind < 2: // split, sometimes uneven
			short := int64(random.IntN(3) / 2)
			t.CategoryID, t.Splits = "", []domain.CategorySplit{{CategoryID: "groceries", Amount: money.New(-minor/3, code)}, {CategoryID: "fun", MemberID: "ben", Amount: money.New(-(minor - minor/3 - short), code)}}
		case kind == 2: // a transfer, sometimes without its other side
			t.AccountID, t.TransferAccountID, t.CategoryID, t.Amount = "checking", "savings", "", inDollars(-minor)
			if random.IntN(3) > 0 {
				back := t
				back.ID, back.AccountID, back.TransferAccountID, back.Amount = id+"b", "savings", "checking", inDollars(minor)
				out = append(out, back)
			}
		case kind == 3: // money back
			back := t
			back.ID, back.Amount, back.Date = id+"r", money.New(minor/2, code), at.AddDate(0, 0, 1)
			if !back.Date.After(lastDay) {
				out = append(out, back)
				links = append(links, domain.RefundLink(t.ID, back.ID, back.Date))
			}
		case kind == 4: // the same payment again, written down by hand
			again := t
			again.ID, again.Source = id+"d", domain.TxnSourceManual
			out = append(out, again)
		case kind == 5:
			t.BalanceCheckpointAt, t.CategoryID, t.ExcludeFromReports = at, "", true
		case kind == 6:
			t.CategoryID, t.Reviewed = "", false
		case kind < 9:
			t.CategoryID, t.Amount = "pay", money.New(minor*20, code)
		case kind == 9:
			t.ExcludeFromReports, t.MemberIDs, t.Tags = true, []string{"ana"}, []string{"Gifts"}
		}
		out = append(out, t)
	}
	return out, links
}
