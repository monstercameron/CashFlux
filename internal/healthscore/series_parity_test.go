// SPDX-License-Identifier: MIT

package healthscore_test

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/money"
)

func oldTracksAnyTag(b domain.Budget, txnTags []string) bool {
	set := b.TrackedTagSet()
	if len(set) == 0 {
		return false
	}
	for _, t := range txnTags {
		if set[strings.ToLower(strings.TrimSpace(t))] {
			return true
		}
	}
	return false
}

func TestTracksAnyTagMatchesSetReference(t *testing.T) {
	budgets := []domain.Budget{
		{},
		{TrackedTags: []string{"  ", ""}},
		{TrackedTags: []string{"Splurge", " vacation ", "DATE-NIGHT", "splurge"}},
		{TrackedTags: []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8"}},
		{TrackedTags: []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "T9", "CAFÉ"}},
	}
	tagLists := [][]string{
		nil,
		{},
		{"", "   "},
		{"other"},
		{"  splurge  "},
		{"date-night", "other"},
		{"T9"},
		{"café"},
		{"other", "VACATION"},
	}
	for bi, b := range budgets {
		for ti, tags := range tagLists {
			got := b.TracksAnyTag(tags)
			want := oldTracksAnyTag(b, tags)
			if got != want {
				t.Errorf("budget %d tags %d: got %v, want %v", bi, ti, got, want)
			}
		}
	}
}

func TestMeasureSeriesMatchesMeasureOnRandomHouseholds(t *testing.T) {
	today := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	month := dateutil.MonthStart(today)
	points := make([]healthscore.DayPoint, 0, 12)
	for back := 10; back >= 0; back-- {
		points = append(points, healthscore.DayPoint{Day: dateutil.AddMonths(month, -back).AddDate(0, 0, -1), Closed: true})
	}
	points = append(points, healthscore.DayPoint{Day: today})

	for seed := uint64(1); seed <= 20; seed++ {
		rng := rand.New(rand.NewPCG(seed, seed^0x517cc1b727220a95))
		rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.12})}
		if seed%4 == 0 {
			rates.Rates = nil
		}
		accts := []domain.Account{
			{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(400_000, "USD")},
			{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(150_000, "EUR")},
			{ID: "old", Name: "Archived", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "USD", OpeningBalance: money.New(50_000, "USD"), Archived: true},
			{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", CreditLimit: money.New(300_000, "USD"), MinPayment: money.New(5_000, "USD")},
			{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-900_000, "USD"), MinPayment: money.New(30_000, "USD")},
		}
		if seed%5 == 0 {
			accts = append(accts, domain.Account{
				ID: "chf", Name: "CHF Cash", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "CHF", OpeningBalance: money.New(20_000, "CHF"),
			})
		}
		budgets := []domain.Budget{
			{ID: "b-mon", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(40_000, "USD")},
			{ID: "b-wk", Name: "Fun", CategoryID: "fun", Period: domain.PeriodWeekly, Limit: money.New(10_000, "USD")},
			{ID: "b-qtr", Name: "Travel", CategoryID: "travel", Period: domain.PeriodQuarterly, Limit: money.New(80_000, "USD")},
			{ID: "b-yr", Name: "Splurge", TrackedTags: []string{"splurge", "vacation", "DATE-NIGHT"}, Period: domain.PeriodYearly, Limit: money.New(150_000, "USD")},
			{ID: "b-roll", Name: "Roll", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(45_000, "USD"), Rollover: true, RolloverStart: today.AddDate(0, -3, 0)},
		}
		var txns []domain.Transaction
		var links []domain.TxnLink
		cats := []string{"food", "fun", "travel", "salary"}
		tags := []string{"splurge", "Vacation", "date-night", "other"}
		for i := range 220 {
			a := accts[rng.IntN(len(accts))]
			dayOff := rng.IntN(600) - 560 // includes past 18 months + future ~40 days
			// Cluster dates to hit equal-date ties.
			d := today.AddDate(0, 0, dayOff-(dayOff%3))
			amt := money.New(-int64(500+rng.IntN(20_000)), a.Currency)
			cat := cats[rng.IntN(3)]
			tx := domain.Transaction{
				ID: fmt.Sprintf("t%d", i), AccountID: a.ID, CategoryID: cat,
				Date: d, Amount: amt, Cleared: true, Source: domain.TxnSourceManual,
			}
			switch rng.IntN(10) {
			case 0:
				tx.Amount = money.New(180_000, a.Currency)
				tx.CategoryID = "salary"
			case 1:
				tx.CategoryID = ""
				tx.TransferAccountID = "loan"
				tx.Amount = money.New(-25_000, a.Currency)
			case 2:
				half := amt.Amount / 2
				tx.Splits = []domain.CategorySplit{
					{CategoryID: "food", Amount: money.New(half, a.Currency)},
					{CategoryID: "fun", Amount: money.New(amt.Amount-half, a.Currency)},
				}
			case 3:
				tx.Tags = []string{tags[rng.IntN(len(tags))]}
			}
			txns = append(txns, tx)
			if i > 0 && rng.IntN(18) == 0 && tx.AccountID == txns[i-1].AccountID && tx.TransferAccountID == "" {
				links = append(links, domain.TxnLink{ID: fmt.Sprintf("l%d", i), Kind: domain.TxnLinkRefundPair, TxnIDs: []string{txns[i-1].ID, tx.ID}})
			}
		}
		if seed%6 == 0 {
			// Inject a damaged currency-mismatch transaction on an unrated/active account.
			txns = append(txns, domain.Transaction{
				ID: "bad-curr", AccountID: "chk", CategoryID: "food", Date: today.AddDate(0, -1, 0), Amount: money.New(-100, "GBP"),
			})
		}
		netted := budgeting.NewNettedLedgerWithLater(txns, links)
		rec := healthscore.Records{
			Accounts: accts,
			Budgets:  budgets,
			View: budgeting.ViewInput{
				Base: "USD", Rates: rates, Transactions: txns, Ledger: &netted,
				Categories: []domain.Category{{ID: "food", Name: "Food"}, {ID: "fun", Name: "Fun"}, {ID: "travel", Name: "Travel"}},
			},
		}
		rec.PrepareIndex(dateutil.AddMonths(month, -18))

		got := healthscore.MeasureSeries(rec, points)
		if len(got) != len(points) {
			t.Fatalf("seed %d: len=%d want %d", seed, len(got), len(points))
		}
		for i, pt := range points {
			want := healthscore.MeasureOn(rec, pt.Day, pt.Closed)
			if !reflect.DeepEqual(got[i], want) {
				t.Errorf("seed %d point %d (%s closed=%v):\n  got:  %+v\n  want: %+v", seed, i, pt.Day.Format(time.DateOnly), pt.Closed, got[i], want)
			}
		}
		// Also check unindexed MeasureSeries matches MeasureOn.
		unidx := rec
		unidx.View.Ledger = &netted
		gotUnidx := healthscore.MeasureSeries(healthscore.Records{Accounts: accts, Budgets: budgets, View: unidx.View}, points)
		for i, pt := range points {
			want := healthscore.MeasureOn(healthscore.Records{Accounts: accts, Budgets: budgets, View: unidx.View}, pt.Day, pt.Closed)
			if !reflect.DeepEqual(gotUnidx[i], want) {
				t.Errorf("seed %d unindexed point %d: mismatch", seed, i)
			}
		}
		// Also verify cashflow.MonthSummary + AverageMonths matches cashflow.Typical directly.
		end := dateutil.MonthStart(today)
		start := dateutil.AddMonths(end, -3)
		wantTyp, wantErr := cashflow.Typical(netted, accts, rates, today, 3, cashflow.Cards{})
		if wantErr == nil {
			first, ok := cashflow.FirstWholeMonth(netted)
			if ok && first.After(start) {
				start = first
			}
			var flows []cashflow.MonthFlow
			var miss []string
			if ok && first.Before(end) {
				for m := start; m.Before(end); m = dateutil.AddMonths(m, 1) {
					fl, ms, err := cashflow.MonthSummary(netted, accts, rates, m)
					if err != nil {
						t.Fatalf("seed %d MonthSummary: %v", seed, err)
					}
					flows = append(flows, fl)
					miss = append(miss, ms...)
				}
			}
			off, err := cashflow.PaidOffCards(netted, accts, rates, start, end, cashflow.Cards{})
			if err != nil {
				t.Fatalf("seed %d PaidOffCards: %v", seed, err)
			}
			if len(flows) == 0 {
				off = cashflow.PaidOff{}
			}
			gotTyp, err := cashflow.AverageMonths(flows, miss, off, rates.Base)
			if err != nil || !reflect.DeepEqual(gotTyp, wantTyp) {
				t.Errorf("seed %d Typical mismatch: got %+v (%v) want %+v", seed, gotTyp, err, wantTyp)
			}
		}
	}
}

func TestMeasureSeriesBudgetsEdgeCasesParity(t *testing.T) {
	today := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	month := dateutil.MonthStart(today)
	points := make([]healthscore.DayPoint, 0, 12)
	for back := 10; back >= 0; back-- {
		points = append(points, healthscore.DayPoint{Day: dateutil.AddMonths(month, -back).AddDate(0, 0, -1), Closed: true})
	}
	points = append(points, healthscore.DayPoint{Day: today})

	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	accts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(500_000, "USD")},
		{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "EUR", OpeningBalance: money.New(100_000, "EUR")},
		{ID: "chf", Name: "Unrated", Class: domain.ClassAsset, Type: domain.TypeCash, Currency: "CHF", OpeningBalance: money.New(20_000, "CHF")},
		{ID: "arch", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(10_000, "USD"), Archived: true},
	}
	cats := []domain.Category{
		{ID: "food", Name: "Food", Kind: domain.KindExpense},
		{ID: "groceries", Name: "Groceries", ParentID: "food", Kind: domain.KindExpense},
		{ID: "organic", Name: "Organic", ParentID: "groceries", Kind: domain.KindExpense},
		{ID: "dining", Name: "Dining", ParentID: "food", Kind: domain.KindExpense},
		{ID: "car", Name: "Car", Kind: domain.KindExpense},
	}
	budgets := []domain.Budget{
		// Parent category with grandchild (organic -> groceries -> food).
		{ID: "b-food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: money.New(60_000, "USD")},
		// Rollover with zero RolloverStart (legacy).
		{ID: "b-roll-zero", Name: "Dining roll", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: money.New(25_000, "USD"), Rollover: true},
		// Rollover starting before PrepareIndex window.
		{ID: "b-roll-old", Name: "Old roll", CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: money.New(30_000, "USD"), Rollover: true, RolloverStart: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
		// Rollover starting within PrepareIndex window.
		{ID: "b-roll-new", Name: "New roll", CategoryID: "car", Period: domain.PeriodMonthly, Limit: money.New(40_000, "USD"), Rollover: true, RolloverStart: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)},
		// Combined category + tag yearly budget.
		{ID: "b-combo", Name: "Combo", CategoryID: "car", TrackedTags: []string{"splurge"}, Period: domain.PeriodYearly, Limit: money.New(200_000, "USD")},
	}
	var txns []domain.Transaction
	var links []domain.TxnLink
	for m := -28; m <= 0; m++ {
		d := dateutil.AddMonths(month, m)
		txns = append(txns,
			domain.Transaction{ID: fmt.Sprintf("inc-%d", m+30), AccountID: "chk", Date: d, Amount: money.New(400_000, "USD")},
			domain.Transaction{ID: fmt.Sprintf("org-%d", m+30), AccountID: "chk", CategoryID: "organic", Date: d.AddDate(0, 0, 2), Amount: money.New(-15_000, "USD")},
			domain.Transaction{ID: fmt.Sprintf("din-%d", m+30), AccountID: "eur", CategoryID: "dining", Date: d.AddDate(0, 0, 5), Amount: money.New(-18_000, "EUR")},
			domain.Transaction{ID: fmt.Sprintf("spl-%d", m+30), AccountID: "chk", Date: d.AddDate(0, 0, 7), Amount: money.New(-20_000, "USD"), Splits: []domain.CategorySplit{
				{CategoryID: "groceries", Amount: money.New(-12_000, "USD")},
				{CategoryID: "car", Amount: money.New(-8_000, "USD")},
			}},
			domain.Transaction{ID: fmt.Sprintf("tag-%d", m+30), AccountID: "chk", CategoryID: "dining", Date: d.AddDate(0, 0, 9), Amount: money.New(-9_000, "USD"), Tags: []string{"SPLURGE"}},
		)
		if m%4 == 0 {
			buy := domain.Transaction{ID: fmt.Sprintf("ref-b-%d", m+30), AccountID: "chk", CategoryID: "dining", Date: d.AddDate(0, 0, 10), Amount: money.New(-10_000, "USD")}
			back := domain.Transaction{ID: fmt.Sprintf("ref-r-%d", m+30), AccountID: "chk", CategoryID: "dining", Date: d.AddDate(0, 0, 11), Amount: money.New(4_000, "USD")}
			txns = append(txns, buy, back)
			links = append(links, domain.TxnLink{ID: fmt.Sprintf("lnk-%d", m+30), Kind: domain.TxnLinkRefundPair, TxnIDs: []string{buy.ID, back.ID}})
		}
	}
	netted := budgeting.NewNettedLedgerWithLater(txns, links)

	for _, withSmoothing := range []bool{false, true} {
		var recurring []domain.Recurring
		if withSmoothing {
			recurring = []domain.Recurring{{
				ID: "r-car", Label: "Insurance", AccountID: "chk", CategoryID: "car",
				Amount: money.New(-60_000, "USD"), Cadence: domain.CadenceYearly,
				NextDue: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), SmoothIntoBudgets: true,
			}}
		}
		rec := healthscore.Records{
			Accounts: accts,
			Budgets:  budgets,
			View: budgeting.ViewInput{
				Base: "USD", Rates: rates, Transactions: txns, Ledger: &netted,
				Categories: cats, Recurring: recurring, PoolRollover: true,
			},
		}
		rec.PrepareIndex(dateutil.AddMonths(month, -18))
		got := healthscore.MeasureSeries(rec, points)
		for i, pt := range points {
			want := healthscore.MeasureOn(rec, pt.Day, pt.Closed)
			if !reflect.DeepEqual(got[i], want) {
				t.Fatalf("smoothing=%v point %d (%s): mismatch\ngot =%+v\nwant=%+v", withSmoothing, i, pt.Day.Format(time.DateOnly), got[i], want)
			}
		}
	}
}
