// SPDX-License-Identifier: MIT

package recurring

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func modelNumber(t *testing.T, cell string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(cell, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func modelDate(t *testing.T, cell string) time.Time {
	t.Helper()
	at, err := time.Parse("2006-01-02", cell)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// TestRecurringPagesMatchTheProvedModel compares the totals and shares of the page, and the due date a
// payment is given to, with formal/lean/CashFlux/RecurringPages.lean.
func TestRecurringPagesMatchTheProvedModel(t *testing.T) {
	kinds := map[string]int{}
	for i, line := range leanvectors.Lines(t, "recurring-pages.tsv") {
		cells := strings.Split(line, "\t")
		kinds[cells[0]]++
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			switch {
			case cells[0] == "0" && len(cells) == 8:
				checkTotals(t, cells[1:])
			case cells[0] == "1" && len(cells) == 5:
				checkPayment(t, cells[1:])
			default:
				t.Fatalf("a line with %d columns of kind %s", len(cells), cells[0])
			}
		})
	}
	if kinds["0"] < 60 || kinds["1"] < 80 {
		t.Errorf("too few lines: %v", kinds)
	}
}

// checkTotals puts the items of a line in a household whose loan has no payment of its own but the first
// item of kind 1.
func checkTotals(t *testing.T, cells []string) {
	f, api := setup(t)
	percent := map[string]int64{}
	shares := strings.Split(cells[1], ",")
	loan := usd(0)
	var cancelled []string
	for i, spec := range strings.Split(cells[0], ",") {
		s := strings.Split(spec, ":")
		size := modelNumber(t, s[1])
		one := bill(fmt.Sprint("item", i), day(3, 22))
		one.Label, one.Cadence, one.Amount = fmt.Sprint("Thing ", i), domain.RecurringCadence(s[2]), usd(-size)
		switch s[0] {
		case "0":
			one.Amount = usd(size)
		case "1":
			one.Label, loan = "Car payment", usd(size)
		case "2":
			one.CategoryID = "tv"
		}
		if s[3] == "0" {
			one.Amount.Currency = "JPY"
		}
		switch s[4] {
		case "1":
			one.Paused = true
		case "2":
			cancelled = append(cancelled, one.Label)
		}
		percent[one.ID] = modelNumber(t, shares[i])
		kerneltest.Seed(t, f, kernel.Recurring, one)
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		car, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		car.MinPayment, car.DueDayOfMonth = loan, 22
		return kernel.Put(tx, kernel.Accounts, car)
	})
	if len(cancelled) > 0 {
		if _, err := api.Cancel(t.Context(), cancelled...); err != nil {
			t.Fatal(err)
		}
	}

	page := pageOf(t, api, View{})
	for _, item := range page.Items {
		if want, ok := percent[item.ID]; !ok || int64(item.Percent) != want {
			t.Errorf("%s (%v) has a share of %d, want %d", item.ID, item.Kind, item.Percent, want)
		}
	}
	regular := func(cell string) (count int, want Regular, missing bool) {
		v := strings.Split(cell, ":")
		want.Year.Amount, want.Month.Amount = usd(modelNumber(t, v[1])), usd(modelNumber(t, v[2]))
		return int(modelNumber(t, v[0])), want, v[3] == "1"
	}
	same := func(what string, got, want Regular, missing bool) {
		t.Helper()
		if got.Year.Amount != want.Year.Amount || got.Month.Amount != want.Month.Amount {
			t.Errorf("%s comes to %v a year and %v a month, want %v and %v", what, got.Year.Amount, got.Month.Amount, want.Year.Amount, want.Month.Amount)
		}
		if (len(got.Year.Missing) > 0) != missing || (len(got.Month.Missing) > 0) != missing {
			t.Errorf("%s leaves out %v and %v, want %t", what, got.Year.Missing, got.Month.Missing, missing)
		}
	}
	_, want, missing := regular(cells[2])
	same("what comes in", page.In, want, missing)
	_, want, missing = regular(cells[3])
	same("what goes out", page.Out, want, missing)

	kinds, groups := map[Kind]KindTotal{}, map[Kind]Regular{}
	for _, k := range page.Kinds {
		kinds[k.Kind] = k
	}
	for _, g := range page.Groups {
		groups[g.Kind] = g.Regular
	}
	for i, kind := range []Kind{Income, DebtPayment, Subscription, Commitment} {
		cell := cells[2]
		if i > 0 {
			cell = cells[3+i]
		}
		count, want, missing := regular(cell)
		got, listed := kinds[kind]
		if got.Count != count || listed != (count > 0) {
			t.Errorf("%v counts %d items, want %d", kind, got.Count, count)
		}
		if listed {
			same(fmt.Sprint(kind), got.Regular, want, missing)
			same(fmt.Sprint("the group ", kind), groups[kind], want, missing)
		}
	}
}

func checkPayment(t *testing.T, cells []string) {
	f, api := setup(t)
	arrive(t, f, "paid", modelDate(t, cells[2]), "IRONWORKS", -3000)
	if _, err := api.Add(t.Context(), Draft{ID: "gym", Name: "Gym", Amount: money.New(-3000, "USD"), Cadence: domain.RecurringCadence(cells[0]),
		NextDue: modelDate(t, cells[1]), AccountID: "chk", PaidWith: "paid"}); err != nil {
		t.Fatal(err)
	}
	if got := links(t, f); len(got) != 1 || got["gym|"+cells[3]] != "paid" {
		t.Errorf("every %s, next on %s, paid on %s: links = %v, want %s", cells[0], cells[1], cells[2], got, cells[3])
	}
}
