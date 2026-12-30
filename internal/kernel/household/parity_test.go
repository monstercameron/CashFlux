// SPDX-License-Identifier: MIT

package household_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func TestBoundedCountingMatchesFullLookback(t *testing.T) {
	h := open(t)
	today := h.Today()
	nowPeriod := lookback.Month(today).Until(today)
	lastPeriod := lookback.Month(nowPeriod.From.AddDate(0, 0, -1))
	oldDay := today.AddDate(-2, 0, 0)

	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	h.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: rates.Rates})

	accounts := []domain.Account{
		{ID: "chk-ana", Name: "Ana Checking", OwnerID: "ana", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "chk-ben", Name: "Ben Checking", OwnerID: "ben", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
		{ID: "chk-gbp", Name: "Shared GBP", OwnerID: "ana", OwnershipShares: map[string]int{"ana": 50, "ben": 50}, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "GBP"},
		{ID: "arch-ana", Name: "Old Checking", OwnerID: "ana", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", Archived: true},
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, accounts...)

	txns := []domain.Transaction{
		// Old purchase + cross-period refund in this month.
		{ID: "old-buy", AccountID: "chk-ana", MemberID: "ana", Date: oldDay, Amount: usd(-10_000), Source: domain.TxnSourceManual},
		{ID: "refund-now", AccountID: "chk-ana", MemberID: "ana", Date: nowPeriod.From, Amount: usd(4_000), Source: domain.TxnSourceManual},
		// Equal dates, rated EUR and unrated GBP.
		{ID: "spend-eur", AccountID: "chk-ben", MemberID: "ben", Date: lastPeriod.From.AddDate(0, 0, 5), Amount: eur(-1_500), Source: domain.TxnSourceManual},
		{ID: "income-eur", AccountID: "chk-ben", MemberID: "ben", Date: lastPeriod.From.AddDate(0, 0, 5), Amount: eur(3_000), Source: domain.TxnSourceManual},
		{ID: "spend-gbp", AccountID: "chk-gbp", MemberID: "ana", Date: nowPeriod.From, Amount: money.New(-700, "GBP"), Source: domain.TxnSourceManual},
		// Split transaction.
		{ID: "split-now", AccountID: "chk-ana", MemberID: "ana", Date: today, Amount: usd(-5_000), Source: domain.TxnSourceManual, Splits: []domain.CategorySplit{
			{CategoryID: "a", Amount: usd(-3_000)},
			{CategoryID: "b", Amount: usd(-2_000)},
		}},
		// Transfer between accounts.
		{ID: "xfer-out", AccountID: "chk-ana", TransferAccountID: "arch-ana", TransferGroupID: "g1", Date: today, Amount: usd(-1_200), Source: domain.TxnSourceManual},
		{ID: "xfer-in", AccountID: "arch-ana", TransferAccountID: "chk-ana", TransferGroupID: "g1", Date: today, Amount: usd(1_200), Source: domain.TxnSourceManual},
		// Unassigned payments on solo active and archived accounts belong to the account's sole owner.
		{ID: "solo-unassigned-now", AccountID: "chk-ana", Date: today, Amount: usd(-2_500), Source: domain.TxnSourceManual},
		{ID: "arch-unassigned-last", AccountID: "arch-ana", Date: lastPeriod.From.AddDate(0, 0, 2), Amount: usd(-1_100), Source: domain.TxnSourceManual},
		// Unassigned payment on co-owned account stays unassigned (household).
		{ID: "coowned-unassigned-now", AccountID: "chk-gbp", Date: today, Amount: money.New(-400, "GBP"), Source: domain.TxnSourceManual},
		// Unassigned (unknown member) in last month.
		{ID: "unassigned-now", AccountID: "chk-ana", MemberID: "ghost", Date: today, Amount: usd(-800), Source: domain.TxnSourceManual},
		// Future date (must be ignored in flows/course).
		{ID: "future", AccountID: "chk-ana", MemberID: "ana", Date: today.AddDate(0, 0, 5), Amount: usd(-900), Source: domain.TxnSourceManual},
		// Damaged record (zero date and amount on a valid account so VerifyReads still passes).
		{ID: "damaged-zero-date", AccountID: "chk-ana", Date: time.Time{}, Amount: usd(0), Source: domain.TxnSourceManual},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"old-buy", "refund-now"}}}
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, txns...)
	kerneltest.Seed(t, h.Fixture, kernel.TxnLinks, links...)
	// Unclear shared expense (damaged deal record).
	kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: "bad-cost", PayerID: "", Date: today})

	fullBook, err := lookback.New(txns, links, rates, today, lookback.Asked{})
	if err != nil {
		t.Fatal(err)
	}
	acctsByID := make(map[string]domain.Account, len(accounts))
	for _, a := range accounts {
		acctsByID[a.ID] = a
	}
	known := map[string]bool{"ana": true, "ben": true, "cleo": true}
	peopleBy := lookback.ByPerson(acctsByID, nil)
	by := func(txn domain.Transaction, line counted.Line) []lookback.Part {
		parts := slices.Clone(peopleBy(txn, line))
		for i := range parts {
			if !known[parts[i].Key] {
				parts[i].Key = ""
			}
		}
		return parts
	}
	refFlow := func(p lookback.Period, person string) household.Flow {
		var out household.Flow
		for _, side := range []lookback.Side{lookback.Out, lookback.In} {
			rows, err := fullBook.Rows(p, side, by)
			if err != nil {
				t.Fatal(err)
			}
			amount := usd(0)
			hasAny := false
			missing := map[string]bool{}
			for _, row := range rows {
				if row.Key == person && row.NoRate == "" {
					amount = row.Amount
				}
			}
			for _, entry := range fullBook.Entries(p, side) {
				matched := false
				for _, line := range entry.Lines {
					for _, part := range by(entry.Transaction, line) {
						if part.Key == person && !line.Own.IsZero() {
							matched = true
						}
					}
				}
				if matched {
					hasAny = true
					if entry.NoRate {
						missing[entry.Own.Currency] = true
					}
				}
			}
			if !hasAny {
				continue
			}
			total := &kernel.Total{Amount: amount, Missing: slices.Sorted(maps.Keys(missing))}
			if side == lookback.Out {
				out.Spent = total
			} else {
				out.Income = total
			}
		}
		return out
	}

	page := h.page(t)
	for _, p := range page.People {
		want := refFlow(nowPeriod, p.ID)
		if !reflect.DeepEqual(p.Month, want) {
			t.Errorf("page person %s Month:\ngot:  %+v\nwant: %+v", p.ID, p.Month, want)
		}
	}
	wantUnassigned := refFlow(nowPeriod, "")
	if page.Unassigned == nil || !reflect.DeepEqual(page.Unassigned.Flow, wantUnassigned) {
		t.Errorf("page Unassigned:\ngot:  %+v\nwant: %+v", page.Unassigned, wantUnassigned)
	}
	if len(page.Unclear) != 1 || page.Unclear[0].ID != "bad-cost" {
		t.Errorf("page Unclear: got %+v, want [bad-cost]", page.Unclear)
	}

	details, err := h.Open(t.Context(), "ben")
	if err != nil {
		t.Fatal(err)
	}
	if details.Person == nil {
		t.Fatal("expected person details")
	}
	if want := refFlow(nowPeriod, "ben"); !reflect.DeepEqual(details.Person.Month, want) {
		t.Errorf("open(ben) Month:\ngot:  %+v\nwant: %+v", details.Person.Month, want)
	}
	if want := refFlow(lastPeriod, "ben"); !reflect.DeepEqual(details.Person.LastMonth, want) {
		t.Errorf("open(ben) LastMonth:\ngot:  %+v\nwant: %+v", details.Person.LastMonth, want)
	}
	anaDetails, err := h.Open(t.Context(), "ana")
	if err != nil {
		t.Fatal(err)
	}
	if anaDetails.Person == nil {
		t.Fatal("expected ana person details")
	}
	if want := refFlow(nowPeriod, "ana"); !reflect.DeepEqual(anaDetails.Person.Month, want) {
		t.Errorf("open(ana) Month:\ngot:  %+v\nwant: %+v", anaDetails.Person.Month, want)
	}
	if want := refFlow(lastPeriod, "ana"); !reflect.DeepEqual(anaDetails.Person.LastMonth, want) {
		t.Errorf("open(ana) LastMonth:\ngot:  %+v\nwant: %+v", anaDetails.Person.LastMonth, want)
	}
	first, ok := cashflow.FirstDay(txns)
	var wantLastFrom time.Time
	if ok && first.After(lastPeriod.From) && first.Before(nowPeriod.From) {
		wantLastFrom = first
	}
	if !details.Person.LastFrom.Equal(wantLastFrom) {
		t.Errorf("open(ben) LastFrom: got %v, want %v", details.Person.LastFrom, wantLastFrom)
	}
}
