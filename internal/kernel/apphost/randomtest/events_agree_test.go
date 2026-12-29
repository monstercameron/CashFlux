// SPDX-License-Identifier: MIT

package randomtest

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

var eventAgreeToday = time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

func eventAgreeDay(m time.Month, d int) time.Time {
	return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC)
}

func newEventAgreeHost(t *testing.T, rates map[string]money.Rate, seed func(tx *kernel.Tx) error) *apphost.Host {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return eventAgreeToday.Add(12 * time.Hour) })
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = rates
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		err := errors.Join(
			kernel.Put(tx, kernel.Accounts, domain.Account{ID: "usd", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", OpeningBalance: money.New(100000, "USD")}),
			kernel.Put(tx, kernel.Accounts, domain.Account{ID: "eur", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "EUR", OpeningBalance: money.New(50000, "EUR")}),
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}),
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense}),
		)
		return errors.Join(err, seed(tx))
	}}); err != nil {
		t.Fatal(err)
	}
	return host
}

func eventTxn(id, account string, d time.Time, minor int64, cat string) domain.Transaction {
	cur := "USD"
	if account == "eur" {
		cur = "EUR"
	}
	return domain.Transaction{
		ID: id, AccountID: account, Payee: "P " + id, Desc: "P " + id, Date: d,
		Amount: money.New(minor, cur), CategoryID: cat, Source: domain.TxnSourceManual, Reviewed: true,
	}
}

func tagEvent(tx *kernel.Tx, eventID string, txnIDs ...string) error {
	var err error
	for _, id := range txnIDs {
		err = errors.Join(err, kernel.Put(tx, kernel.TxnLinks, domain.EventLink(eventID, id, eventAgreeToday)))
	}
	return err
}

// TestEventCostMatchesTransactions verifies that Events (Page, Choosing, Course, Cost)
// and Transactions agree on what an event costs across linked refunds, excluded entries,
// future-dated entries, oversized refunds, split purchases, foreign-currency refunds,
// cross-event refunds, and excluded purchases with non-excluded refunds.
func TestEventCostMatchesTransactions(t *testing.T) {
	eurRate, err := money.NewRate(11, 10)
	if err != nil {
		t.Fatal(err)
	}
	eurRates := map[string]money.Rate{"EUR": eurRate}
	plan100 := money.New(10000, "USD")

	cases := []struct {
		name        string
		rates       map[string]money.Rate
		txns        func() []domain.Transaction
		extraLinks  []domain.TxnLink
		tagged      map[string][]string // eventID -> txnIDs
		wantCost    map[string]int64    // eventID -> base minor cost (-net)
		wantMissing map[string][]string
	}{
		{
			name: "purchase tagged refund not tagged",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund", "usd", eventAgreeDay(3, 10), 3000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes"}},
			wantCost:   map[string]int64{"away": 7000},
		},
		{
			name: "purchase and refund both tagged",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund", "usd", eventAgreeDay(3, 10), 3000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes", "refund"}},
			wantCost:   map[string]int64{"away": 7000},
		},
		{
			name: "dinner with entry left out of reports",
			txns: func() []domain.Transaction {
				out := eventTxn("out", "usd", eventAgreeDay(3, 13), -1500, "food")
				out.ExcludeFromReports = true
				return []domain.Transaction{eventTxn("dinner", "usd", eventAgreeDay(3, 2), -8000, "fun"), out}
			},
			tagged:   map[string][]string{"away": {"dinner", "out"}},
			wantCost: map[string]int64{"away": 8000},
		},
		{
			name: "dinner with payment dated later",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("dinner", "usd", eventAgreeDay(3, 2), -8000, "fun"),
					eventTxn("later", "usd", eventAgreeDay(3, 25), -2000, "fun"),
				}
			},
			tagged:   map[string][]string{"away": {"dinner", "later"}},
			wantCost: map[string]int64{"away": 8000},
		},
		{
			name: "refund larger than purchase only purchase tagged",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund", "usd", eventAgreeDay(3, 10), 13000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes"}},
			wantCost:   map[string]int64{"away": 0},
		},
		{
			name: "refund larger than purchase both tagged",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund", "usd", eventAgreeDay(3, 10), 13000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes", "refund"}},
			wantCost:   map[string]int64{"away": -3000},
		},
		{
			name: "refund of split purchase",
			txns: func() []domain.Transaction {
				split := eventTxn("split", "usd", eventAgreeDay(3, 1), -10000, "")
				split.Splits = []domain.CategorySplit{
					{CategoryID: "food", Amount: money.New(-6000, "USD")},
					{CategoryID: "fun", Amount: money.New(-4000, "USD")},
				}
				return []domain.Transaction{split, eventTxn("refund", "usd", eventAgreeDay(3, 10), 2500, "food")}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("split", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"split"}},
			wantCost:   map[string]int64{"away": 7500},
		},
		{
			name:  "foreign currency refund only purchase tagged",
			rates: eurRates,
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund-eur", "eur", eventAgreeDay(3, 10), 3000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund-eur", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes"}},
			wantCost:   map[string]int64{"away": 10000},
		},
		{
			name:  "foreign currency refund both tagged with rate",
			rates: eurRates,
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund-eur", "eur", eventAgreeDay(3, 10), 3000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund-eur", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes", "refund-eur"}},
			wantCost:   map[string]int64{"away": 6700},
		},
		{
			name: "foreign currency refund both tagged without rate",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund-eur", "eur", eventAgreeDay(3, 10), 3000, "fun"),
				}
			},
			extraLinks:  []domain.TxnLink{domain.RefundLink("shoes", "refund-eur", eventAgreeToday)},
			tagged:      map[string][]string{"away": {"shoes", "refund-eur"}},
			wantCost:    map[string]int64{"away": 10000},
			wantMissing: map[string][]string{"away": {"EUR"}},
		},
		{
			name: "refund tagged with another event than purchase",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund", "usd", eventAgreeDay(3, 10), 3000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"trip-a": {"shoes"}, "trip-b": {"refund"}},
			wantCost:   map[string]int64{"trip-a": 7000, "trip-b": 0},
		},
		{
			name: "purchase left out of reports with counted refund",
			txns: func() []domain.Transaction {
				p := eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun")
				p.ExcludeFromReports = true
				return []domain.Transaction{p, eventTxn("refund", "usd", eventAgreeDay(3, 10), 3000, "fun")}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes", "refund"}},
			wantCost:   map[string]int64{"away": -3000},
		},
		{
			name: "future-dated refund linked to past purchase",
			txns: func() []domain.Transaction {
				return []domain.Transaction{
					eventTxn("shoes", "usd", eventAgreeDay(2, 20), -10000, "fun"),
					eventTxn("refund", "usd", eventAgreeDay(3, 25), 3000, "fun"),
				}
			},
			extraLinks: []domain.TxnLink{domain.RefundLink("shoes", "refund", eventAgreeToday)},
			tagged:     map[string][]string{"away": {"shoes", "refund"}},
			wantCost:   map[string]int64{"away": 10000},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := newEventAgreeHost(t, tc.rates, func(tx *kernel.Tx) error {
				var err error
				for _, tr := range tc.txns() {
					err = errors.Join(err, kernel.Put(tx, kernel.Transactions, tr))
				}
				for _, l := range tc.extraLinks {
					err = errors.Join(err, kernel.Put(tx, kernel.TxnLinks, l))
				}
				for evID, ids := range tc.tagged {
					err = errors.Join(err, kernel.Put(tx, kernel.Events, domain.Event{
						ID: evID, Name: evID, Start: eventAgreeDay(2, 1), End: eventAgreeDay(3, 31), Planned: &plan100,
					}))
					err = errors.Join(err, tagEvent(tx, evID, ids...))
				}
				return err
			})

			ctx := t.Context()
			evs, err := host.Events.Page(ctx)
			if err != nil {
				t.Fatal(err)
			}
			recs, err := kernel.Query(ctx, host.Kernel, func(r kernel.Reader) (engineenv.Data, error) {
				got, err := kernelread.Records(r, eventAgreeToday)
				return got.Data, err
			})
			if err != nil {
				t.Fatal(err)
			}
			vars := engineenv.Vars(recs)
			prefixByID := make(map[string]string, len(recs.Events))
			for _, base := range engineenv.EventVarBases(recs.Events) {
				prefixByID[base.Event.ID] = base.Prefix
			}
			for evID, wantCost := range tc.wantCost {
				idx := slices.IndexFunc(evs.Events, func(r events.Row) bool { return r.ID == evID })
				if idx < 0 {
					t.Fatalf("event %s missing", evID)
				}
				row := evs.Events[idx]
				txPage, err := host.Transactions.Page(ctx, transactions.View{EventID: evID, Time: transactions.Time{Kind: transactions.AllDays}})
				if err != nil {
					t.Fatal(err)
				}
				txCost := txPage.Answer.Spent.Amount.Amount - txPage.Answer.Back.Amount.Amount - txPage.Answer.In.Amount.Amount
				evCost := -row.Net.Amount.Amount
				if evCost != wantCost {
					t.Errorf("%s: Events cost = %d, want %d", evID, evCost, wantCost)
				}
				if evCost != txCost {
					t.Errorf("%s: Events cost = %d, Transactions cost = %d", evID, evCost, txCost)
				}
				wantMiss := tc.wantMissing[evID]
				prefix := prefixByID[evID]
				gotTotal, hasTotal := vars[prefix+"total"]
				gotSpend, hasSpend := vars[prefix+"spend"]
				if len(wantMiss) > 0 {
					if hasTotal || hasSpend {
						t.Errorf("%s: engineenv total=%v(%v) spend=%v(%v), want omitted (missing %v)", evID, gotTotal, hasTotal, gotSpend, hasSpend, wantMiss)
					}
				} else {
					wantTotal := float64(-wantCost) / 100
					wantSpend := float64(max(wantCost, 0)) / 100
					if !hasTotal || gotTotal != wantTotal || !hasSpend || gotSpend != wantSpend {
						t.Errorf("%s: engineenv total=%v(%v) spend=%v(%v), want total=%v spend=%v", evID, gotTotal, hasTotal, gotSpend, hasSpend, wantTotal, wantSpend)
					}
				}
				if !slices.Equal(row.Net.Missing, wantMiss) {
					t.Errorf("%s: Events missing = %v, want %v", evID, row.Net.Missing, wantMiss)
				}
				// Plan remainder must stay consistent with cost.
				if row.Left == nil || row.Left.Amount.Amount != plan100.Amount-wantCost {
					t.Errorf("%s: Left = %+v, want %d", evID, row.Left, plan100.Amount-wantCost)
				}
				// Choosing must match Page.
				ch, err := host.Events.Choosing(ctx, evID)
				if err != nil {
					t.Fatal(err)
				}
				if ch.Event.Net.Amount != row.Net.Amount || !slices.Equal(ch.Event.Net.Missing, row.Net.Missing) {
					t.Errorf("%s: Choosing.Event.Net = %+v, want %+v", evID, ch.Event.Net, row.Net)
				}
				// Cost must match Page.
				gotCost, err := host.Events.Cost(ctx, tc.tagged[evID])
				if err != nil {
					t.Fatal(err)
				}
				if gotCost.Amount != row.Net.Amount || !slices.Equal(gotCost.Missing, row.Net.Missing) {
					t.Errorf("%s: Cost = %+v, want %+v", evID, gotCost, row.Net)
				}
				// Course must sum to and end at cost.
				course, err := host.Events.Course(ctx, evID)
				if err != nil {
					t.Fatal(err)
				}
				var sumDays int64
				for _, d := range course.Days {
					sumDays += d.Cost.Amount.Amount
				}
				last := course.Days[len(course.Days)-1]
				if sumDays != wantCost || last.Total.Amount.Amount != wantCost || !slices.Equal(last.Total.Missing, wantMiss) {
					t.Errorf("%s: Course sum=%d last=%+v, want %d missing %v", evID, sumDays, last.Total, wantCost, wantMiss)
				}
			}
		})
	}
}
