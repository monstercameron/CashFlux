// SPDX-License-Identifier: MIT

package bills

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func loanOf(id, name string, least int64, day int) domain.Account {
	return domain.Account{ID: id, Name: name, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", MinPayment: money.New(least, "USD"), DueDayOfMonth: day}
}

func billOf(id string, amount int64, next time.Time, pays string) domain.Recurring {
	return domain.Recurring{ID: id, Label: "Bill " + id, Amount: money.New(-amount, "USD"), Cadence: domain.CadenceMonthly, NextDue: next, AccountID: "checking", PaysAccountID: pays}
}

func listed(list []Bill) string {
	var out []string
	for _, b := range list {
		out = append(out, fmt.Sprint(b.AccountID, " ", b.DueDate.Format("01-02"), " ", b.Amount.Amount))
	}
	return strings.Join(out, ", ")
}

func TestABillWithALinkReplacesTheLineOfItsDebt(t *testing.T) {
	car, boat := loanOf("car", "Car loan", 62000, 15), loanOf("boat", "Boat loan", 62000, 15)
	twice := billOf("b", 31000, on(3, 6), "car")
	twice.Cadence = domain.CadenceBiweekly
	yearly := billOf("b", 100000, on(3, 12), "car")
	yearly.Cadence = domain.CadenceYearly
	paused, euro := billOf("b", 70000, on(3, 12), "car"), billOf("b", 70000, on(3, 12), "car")
	paused.Paused, euro.Amount = true, money.New(-65000, "EUR")
	none := billOf("b", 62000, on(3, 15), "")
	none.PaysNoDebt = true
	later := billOf("b", 70000, on(4, 12), "car")
	for name, c := range map[string]struct {
		bills []domain.Recurring
		want  string
	}{
		"more, on another day":             {[]domain.Recurring{billOf("b", 70000, on(3, 12), "car")}, "recurring:b 03-12 70000, boat 03-15 62000"},
		"never the other loan":             {[]domain.Recurring{billOf("b", 62000, on(3, 15), "boat")}, "car 03-15 62000, recurring:b 03-15 62000"},
		"less is extra":                    {[]domain.Recurring{billOf("b", 10000, on(3, 12), "car")}, "recurring:b 03-12 10000, boat 03-15 62000, car 03-15 62000"},
		"two that add up":                  {[]domain.Recurring{billOf("b", 31000, on(3, 1), "car"), billOf("c", 31000, on(3, 20), "car")}, "recurring:b 03-01 31000, boat 03-15 62000, recurring:c 03-20 31000"},
		"every two weeks":                  {[]domain.Recurring{twice}, "recurring:b 03-06 31000, boat 03-15 62000, recurring:b 03-20 31000"},
		"once a year is extra":             {[]domain.Recurring{yearly}, "recurring:b 03-12 100000, boat 03-15 62000, car 03-15 62000"},
		"a paused one pays nothing":        {[]domain.Recurring{paused}, "boat 03-15 62000, car 03-15 62000"},
		"in another currency":              {[]domain.Recurring{euro}, "recurring:b 03-12 65000, boat 03-15 62000"},
		"it pays none":                     {[]domain.Recurring{none}, "boat 03-15 62000, car 03-15 62000, recurring:b 03-15 62000"},
		"it begins next month":             {[]domain.Recurring{later}, "boat 03-15 62000, car 03-15 62000"},
		"two loans alike, and one is said": {[]domain.Recurring{billOf("a", 62000, on(3, 15), ""), billOf("b", 62000, on(3, 15), "boat")}, "recurring:a 03-15 62000, recurring:b 03-15 62000"},
	} {
		if got := listed(OccurrencesWithin([]domain.Account{car, boat}, c.bills, on(3, 1), on(3, 31), currency.Rates{})); got != c.want {
			t.Errorf("%s:\n  %s\n  %s", name, got, c.want)
		}
	}
	list := OccurrencesWithin([]domain.Account{car, boat}, []domain.Recurring{billOf("b", 70000, on(3, 12), "car")}, on(3, 1), on(3, 31), currency.Rates{})
	if b := list[0]; b.TransferAccountID != "car" || b.TransferAccountName != "Car loan" || b.AnchorAccountID != "car" {
		t.Errorf("the bill says %+v", b)
	}
	if got := LiabilityAnchors([]domain.Account{car, boat}, []domain.Recurring{yearly}, on(3, 1), on(3, 31), currency.Rates{}); got["b"] != "car" {
		t.Errorf("a yearly bill pays %q", got["b"])
	}
}

// bill-debt.tsv is what formal/lean/generate/BillDebt.lean wrote from paidBy and covered, of which
// BillDebt.lean proves that a link decides whatever the amount, that nobody guesses between two debts, that
// no bill takes the place of a debt it does not pay, that paying more never brings the minimum back, that neither an
// exchange rate nor a higher payment makes something extra of a bill that was the payment when it was saved, and that a
// bill in another currency does what one that is worth as much does.
func TestWhichBillPaysWhichDebtMatchesTheProvedModel(t *testing.T) {
	cadences := map[int64]domain.RecurringCadence{52: domain.CadenceWeekly, 26: domain.CadenceBiweekly, 12: domain.CadenceMonthly, 4: domain.CadenceQuarterly, 1: domain.CadenceYearly}
	words := [2]string{"alpha", "beta"}
	for i, line := range leanvectors.Lines(t, "bill-debt.tsv") {
		var v []int64
		for _, text := range strings.Split(line, "\t") {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			v = append(v, n)
		}
		if len(v) != 36 {
			t.Fatalf("line %d has %d fields", i+1, len(v))
		}
		var debts []domain.Account
		for d := range 2 {
			account := loanOf(strconv.Itoa(d+1), words[d]+" loan", v[2*d], 28)
			account.Archived = v[2*d+1] == 0
			if then := v[27+d]; then != v[2*d] { // it changed on March 1, after the bills were saved
				account.PastPayments = []domain.PastPayment{{Until: on(2, 28), Amount: money.New(then, "USD")}}
			}
			debts = append(debts, account)
		}
		var bills []domain.Recurring
		for b := range 3 {
			in := v[4+7*b:]
			item := billOf(fmt.Sprint("b", b), in[0], on(3, 3+b), "")
			item.CreatedAt = on(2, 1)
			item.Cadence, item.PaysNoDebt, item.Label = cadences[in[1]], in[3] == 1, "monthly"
			if in[2] > 0 {
				item.PaysAccountID = strconv.FormatInt(in[2], 10)
			}
			for d := range 2 {
				if in[4+d] == 1 {
					item.Label += " " + words[d]
				}
			}
			if in[6] == 1 {
				item.Amount.Currency = "EUR"
			}
			bills = append(bills, item)
		}
		rates := currency.Rates{Base: "USD"}
		if v[25] > 0 {
			euro, err := money.NewRate(v[25], 100)
			if err != nil {
				t.Fatal(err)
			}
			rates.Rates = map[string]money.Rate{"EUR": euro}
		}
		then := currency.Past{Until: on(2, 28), Base: "USD"}
		if v[26] > 0 {
			euro, err := money.NewRate(v[26], 100)
			if err != nil {
				t.Fatal(err)
			}
			then.Rates = map[string]money.Rate{"EUR": euro}
		}
		rates.Past = []currency.Past{then}
		payers := PayersOf(debts, bills, rates)
		for b, item := range bills {
			debt, _ := payers.Debt(item.ID)
			if want := v[29+b]; debt.ID != strings.TrimPrefix(strconv.FormatInt(want, 10), "0") {
				t.Fatalf("line %d: bill %d pays %q, the model says %d: %v", i+1, b, debt.ID, want, v)
			}
		}
		list := OccurrencesWithin(debts, bills, on(3, 1), on(3, 31), rates)
		for d, debt := range debts {
			if got := payers.Covered(debt.ID); got != (v[32+d] == 1) {
				t.Fatalf("line %d: debt %s covered %v, the model says %d: %v", i+1, debt.ID, got, v[32+d], v)
			}
			if want := v[34+d]; want > 0 {
				if got, err := payers.EachMonth(debt.ID, "USD", rates); err != nil || got != money.New(want, "USD") {
					t.Fatalf("line %d: the bills of debt %s come to %v (%v) each month, the model says %d: %v", i+1, debt.ID, got, err, want, v)
				}
			}
			if payers.Covered(debt.ID) && strings.Contains(listed(list), debt.ID+" 03-28") {
				t.Fatalf("line %d: debt %s still has a line: %s", i+1, debt.ID, listed(list))
			}
			if !debt.Archived && !payers.Covered(debt.ID) && !strings.Contains(listed(list), debt.ID+" 03-28") {
				t.Fatalf("line %d: debt %s has no line: %s", i+1, debt.ID, listed(list))
			}
		}
	}
}
