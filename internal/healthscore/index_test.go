// SPDX-License-Identifier: MIT

package healthscore_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPrepareIndexMatchesUnindexedAcrossRandomMultiCurrencyRefundsAndFuture(t *testing.T) {
	rng := rand.New(rand.NewPCG(379, 379))
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	eurRate, err := money.ParseRate("1.10")
	if err != nil {
		t.Fatal(err)
	}
	jpyRate, err := money.ParseRate("0.007")
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": eurRate, "JPY": jpyRate}}
	currencies := []string{"USD", "EUR", "JPY"}
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500000, "USD")},
		{ID: "eur", Name: "Euro Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(200000, "EUR")},
		{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", CreditLimit: money.New(300000, "USD")},
	}
	budgets := []domain.Budget{
		{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(60000, "USD"), EffectiveFrom: today.AddDate(-1, 0, 0)},
		{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(25000, "USD")},
		{ID: "future", Name: "Future", CategoryID: "travel", Period: domain.PeriodMonthly, Limit: money.New(100000, "USD"), EffectiveFrom: today.AddDate(0, 2, 0)},
	}
	txns := make([]domain.Transaction, 400)
	cats := []string{"food", "fun", "travel", "salary"}
	for i := range txns {
		acct := accounts[rng.IntN(len(accounts))]
		cur := currencies[0]
		if acct.ID == "eur" {
			cur = "EUR"
		}
		// Include past 2 years and future-dated entries up to +45 days.
		dayOffset := rng.IntN(730) - 685
		amt := money.New(-int64(500+rng.IntN(15000)), cur)
		cat := cats[rng.IntN(3)]
		if i%12 == 0 {
			amt = money.New(250000, cur)
			cat = "salary"
		}
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("tx-%04d", i), AccountID: acct.ID, CategoryID: cat,
			Date: today.AddDate(0, 0, dayOffset), Amount: amt, Cleared: true, Source: domain.TxnSourceManual,
		}
	}
	// Linked refunds: one in the same month and one dated in a later month than the original expense,
	// so dropping refund netting in either the indexed or fallback branch changes budget results.
	prevMonth := dateutil.AddMonths(dateutil.MonthStart(today), -1).AddDate(0, 0, 5)
	twoMonthsAgo := dateutil.AddMonths(dateutil.MonthStart(today), -2).AddDate(0, 0, 10)
	refundLaterMonth := prevMonth.AddDate(0, 0, 15)
	// Expense in twoMonthsAgo (-500 USD) exceeds Fun budget (250 USD) unless the cross-month refund (+400 USD) nets it to -100 USD.
	txns = append(txns,
		domain.Transaction{ID: "exp-cross", AccountID: "chk", CategoryID: "fun", Date: twoMonthsAgo, Amount: money.New(-50000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		domain.Transaction{ID: "ref-cross", AccountID: "chk", CategoryID: "fun", Date: refundLaterMonth, Amount: money.New(40000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		domain.Transaction{ID: "exp-same", AccountID: "chk", CategoryID: "food", Date: prevMonth, Amount: money.New(-35000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		domain.Transaction{ID: "ref-same", AccountID: "chk", CategoryID: "food", Date: prevMonth.AddDate(0, 0, 2), Amount: money.New(30000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
		// Unrated currency transaction to confirm Missing stays identical.
		domain.Transaction{ID: "unrated", AccountID: "chk", CategoryID: "food", Date: today.AddDate(0, -1, 0), Amount: money.New(-4200, "GBP"), Cleared: true, Source: domain.TxnSourceManual},
	)
	links := []domain.TxnLink{
		{ID: "lnk-cross", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp-cross", "ref-cross"}},
		{ID: "lnk-same", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp-same", "ref-same"}},
	}
	netted := budgeting.NewNettedLedgerWithLater(txns, links)
	base := healthscore.Records{
		Accounts: accounts,
		Budgets:  budgets,
		View: budgeting.ViewInput{
			Base: "USD", Rates: rates, Transactions: txns, Ledger: &netted,
			Categories: []domain.Category{{ID: "food", Name: "Food"}, {ID: "fun", Name: "Fun"}, {ID: "travel", Name: "Travel"}},
		},
	}
	// Index only the last 6 months so months -7..-11 exercise the fallback branch (start < since).
	partialIndexed := base
	partialIndexed.PrepareIndex(dateutil.AddMonths(dateutil.MonthStart(today), -6))

	fullIndexed := base
	fullIndexed.PrepareIndex(dateutil.AddMonths(dateutil.MonthStart(today), -18))

	// First verify directly that a cross-month linked refund is netted identically in BOTH
	// unindexed and indexed paths (regression check for raw View.Transactions bug).
	refundOnlyBase := healthscore.Records{
		Accounts: accounts,
		Budgets:  []domain.Budget{{ID: "fun", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: money.New(25000, "USD")}},
		View: budgeting.ViewInput{
			Base: "USD", Rates: rates,
			Transactions: []domain.Transaction{
				{ID: "exp-cross", AccountID: "chk", CategoryID: "fun", Date: twoMonthsAgo, Amount: money.New(-50000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
				{ID: "ref-cross", AccountID: "chk", CategoryID: "fun", Date: refundLaterMonth, Amount: money.New(40000, "USD"), Cleared: true, Source: domain.TxnSourceManual},
			},
			Categories: []domain.Category{{ID: "fun", Name: "Fun"}},
		},
	}
	refNetted := budgeting.NewNettedLedgerWithLater(refundOnlyBase.View.Transactions, []domain.TxnLink{
		{ID: "lnk-cross", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"exp-cross", "ref-cross"}},
	})
	refundOnlyBase.View.Ledger = &refNetted

	// Unindexed (no PrepareIndex) MUST net the later-month refund so Fun ($100 net <= $250) holds.
	unidxRefund := healthscore.MeasureOn(refundOnlyBase, twoMonthsAgo, true)
	if unidxRefund.Held != 1 || unidxRefund.Limited != 1 || len(unidxRefund.Over) != 0 {
		t.Fatalf("unindexed dropped cross-month refund netting: Held=%d Limited=%d Over=%+v", unidxRefund.Held, unidxRefund.Limited, unidxRefund.Over)
	}
	// Fallback branch with start < since MUST also net the later-month refund.
	fallbackRefund := refundOnlyBase
	fallbackRefund.PrepareIndex(prevMonth)
	fbRefund := healthscore.MeasureOn(fallbackRefund, twoMonthsAgo, true)
	if !reflect.DeepEqual(unidxRefund, fbRefund) {
		t.Fatalf("fallback (start < since) differs from unindexed on cross-month refund\nunidx: %+v\nfb:    %+v", unidxRefund, fbRefund)
	}
	// Full indexed MUST also match identically.
	fullRefund := refundOnlyBase
	fullRefund.PrepareIndex(twoMonthsAgo)
	fiRefund := healthscore.MeasureOn(fullRefund, twoMonthsAgo, true)
	if !reflect.DeepEqual(unidxRefund, fiRefund) {
		t.Fatalf("indexed differs from unindexed on cross-month refund\nunidx: %+v\nidx:   %+v", unidxRefund, fiRefund)
	}

	// Verify all 12 months match across unindexed, partial-indexed (exercises both branches), and full-indexed.
	for back := 0; back < 12; back++ {
		day := today.AddDate(0, -back, 0)
		want := healthscore.MeasureOn(base, day, back > 0)
		gotFull := healthscore.MeasureOn(fullIndexed, day, back > 0)
		gotPartial := healthscore.MeasureOn(partialIndexed, day, back > 0)
		if !reflect.DeepEqual(want, gotFull) {
			t.Fatalf("month -%d (%s): full indexed differs from unindexed\nwant: %+v\ngot:  %+v", back, day.Format("2006-01-02"), want, gotFull)
		}
		if !reflect.DeepEqual(want, gotPartial) {
			t.Fatalf("month -%d (%s): partial indexed differs from unindexed\nwant: %+v\ngot:  %+v", back, day.Format("2006-01-02"), want, gotPartial)
		}
	}
}
