// SPDX-License-Identifier: MIT

package billmatches_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/billmatches"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(month time.Month, n int) time.Time { return time.Date(2026, month, n, 0, 0, 0, 0, time.UTC) }

// household has a payment that is matched to two due dates of one bill and to one of another, as two devices or an
// older version can leave it, and a payment that is matched once.
func household(t *testing.T) *kerneltest.Fixture {
	f := kerneltest.New(t)
	f.Broken("the payment is matched to more than one due date", integrity.CheckPaysTwoDates)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "chk", Name: "Checking", Currency: "USD", Class: domain.ClassAsset,
		Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(0)})
	for _, id := range []string{"gym", "rent"} {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: id, Label: id, Amount: usd(-3000), Cadence: domain.CadenceMonthly, NextDue: day(4, 15), AccountID: "chk"})
	}
	for _, id := range []string{"paid", "other"} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: id, AccountID: "chk", Date: day(3, 14), Payee: id, Amount: usd(-3000)})
	}
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.BillLink("gym", day(2, 15), "paid", kerneltest.Now), domain.BillLink("gym", day(3, 15), "paid", kerneltest.Now),
		domain.BillLink("rent", day(3, 15), "paid", kerneltest.Now), domain.BillLink("rent", day(2, 15), "other", kerneltest.Now),
		domain.EventLink("trip", "paid", kerneltest.Now))
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Trip"})
	return f
}

func TestTakeApart(t *testing.T) {
	feb, march, rent, other := "gym|2026-02-15", "gym|2026-03-15", "rent|2026-03-15", "rent|2026-02-15"
	for name, c := range map[string]struct {
		match billmatches.Match
		gone  []string
	}{
		"one day of a bill":           {billmatches.Match{TransactionID: "paid", ItemID: "gym", Due: day(3, 15)}, []string{march}},
		"the hour does not count":     {billmatches.Match{TransactionID: "paid", ItemID: "gym", Due: day(3, 15).Add(9 * time.Hour)}, []string{march}},
		"all days of a bill":          {billmatches.Match{TransactionID: "paid", ItemID: "gym"}, []string{feb, march}},
		"one day of all bills":        {billmatches.Match{TransactionID: "paid", Due: day(3, 15)}, []string{march, rent}},
		"everything":                  {billmatches.Match{TransactionID: "paid"}, []string{feb, march, rent}},
		"everything of the other one": {billmatches.Match{TransactionID: "other"}, []string{other}},
		"a day on which it pays none": {billmatches.Match{TransactionID: "paid", ItemID: "gym", Due: day(4, 15)}, nil},
		"a bill that it does not pay": {billmatches.Match{TransactionID: "other", ItemID: "gym"}, nil},
		"a payment that is not known": {billmatches.Match{TransactionID: "nobody"}, nil},
		"a payment that is not named": {billmatches.Match{}, nil},
		"a day that another one pays": {billmatches.Match{TransactionID: "paid", ItemID: "rent", Due: day(2, 15)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := household(t)
			before := f.Store.Dump()
			receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.unmatch", Needs: kernel.EditRecords,
				Plan: func(tx *kernel.Tx) error { return billmatches.TakeApart(tx, c.match) }})
			if len(c.gone) == 0 {
				var invalid *kernel.InvalidError
				if !errors.As(err, &invalid) || invalid.Problems[0].Code != billmatches.ProblemNone || !reflect.DeepEqual(f.Store.Dump(), before) {
					t.Fatalf("it did not say that there is nothing to take apart: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			left := []string{"billmatch-" + feb, "billmatch-" + march, "billmatch-" + rent, "billmatch-" + other, "event-trip-paid"}
			var refused string
			for _, pair := range c.gone {
				left = slices.DeleteFunc(left, func(id string) bool { return id == "billmatch-"+pair })
				if refused != "" {
					refused += ","
				}
				refused += `\"` + pair + "|" + c.match.TransactionID + `\"`
			}
			var got []string
			for _, link := range kerneltest.All(t, f, kernel.TxnLinks) {
				got = append(got, link.ID)
			}
			slices.Sort(left)
			slices.Sort(got)
			if !slices.Equal(got, left) {
				t.Errorf("left are %v, want %v", got, left)
			}
			if saved := f.Store.Dump()["appkv"][billmatch.RefusedKey]; saved != `"[`+refused+`]"` {
				t.Errorf("remembered %s, want %s", saved, refused)
			}
			// More than one is said, with how many.
			var want []kernel.Notice
			if len(c.gone) > 1 {
				want = []kernel.Notice{{Code: billmatches.NoticeSeveral, Args: []any{len(c.gone)}}}
			}
			if !reflect.DeepEqual(receipt.Notices, want) {
				t.Errorf("it says %+v, want %+v", receipt.Notices, want)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("the undo does not bring back what was there")
			}
		})
	}
}

func TestTakeApartKeepsWhatItCannotRead(t *testing.T) {
	f := household(t)
	f.Store.Write(t, "appkv", billmatch.RefusedKey, "{")
	before := f.Store.Dump()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.unmatch", Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error { return billmatches.TakeApart(tx, billmatches.Match{TransactionID: "paid"}) }}); err == nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("it lost what was taken apart before: %v", err)
	}
}
