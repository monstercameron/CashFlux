// SPDX-License-Identifier: MIT

package household_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

var threePeople = []string{"ana", "ben", "cleo"}

// checkOwedVector compares what the costs and payments of one line leave open.
func checkOwedVector(t *testing.T, f []string) {
	t.Helper()
	h := open(t)
	date := func(text string) time.Time {
		if text == "0" {
			return time.Time{}
		}
		return day(time.January, int(scParseI64(t, text)))
	}
	for i, raw := range strings.Split(f[1], ";") {
		p := strings.Split(raw, "/")
		currency := []string{"USD", "EUR", "CHF"}[scParseI64(t, p[1])]
		payer := threePeople[scParseI64(t, p[3])]
		// The ids run backwards: what was entered later comes later on the same day.
		id, created := fmt.Sprintf("d%02d", 99-i), day(time.March, 1).Add(time.Duration(i)*time.Minute)
		var shares []domain.SharedExpenseShare
		for person, amount := range scParseCSV(t, p[4]) {
			if amount != 0 {
				shares = append(shares, domain.SharedExpenseShare{MemberID: threePeople[person], Amount: money.New(amount, currency)})
			}
		}
		if p[2] == "1" {
			kerneltest.Seed(t, h.Fixture, kernel.Settlements, domain.Settlement{ID: id, Date: date(p[0]), CreatedAt: created, FromID: payer, ToID: shares[0].MemberID, Amount: shares[0].Amount})
			continue
		}
		kerneltest.Seed(t, h.Fixture, kernel.SharedExpenses, domain.SharedExpense{ID: id, Desc: id, Date: date(p[0]), CreatedAt: created, PayerID: payer, Shares: shares})
	}
	opening := h.page(t).Opening
	same(t, "costs", opening.Costs, int(scParseI64(t, f[2])))
	same(t, "since", opening.Since, date(f[3]))
	for i, id := range threePeople {
		details, err := h.Open(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		way, amount, _ := strings.Cut(f[4+i], ":")
		want := map[string]household.Standing{"0": household.IsEven, "1": household.Owes, "2": household.Owed, "3": household.Mixed}[way]
		same(t, id+" stands", details.Person.Standing, want)
		same(t, id+" has open", details.Person.Open.Amount, scParseI64(t, amount))
	}
}

// checkCourseVector compares the days of a month for everybody.
func checkCourseVector(t *testing.T, f []string) {
	t.Helper()
	h := open(t)
	kerneltest.Seed(t, h.Fixture, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, asset("wallet", domain.GroupOwnerID, usd(0)))
	// Somebody who left counts for nobody, just like no name at all.
	whose := func(person string, i int) string {
		if n := scParseI64(t, person); n < 3 {
			return threePeople[n]
		}
		return []string{"", "gone"}[i%2]
	}
	for i, raw := range strings.Split(f[1], ";") {
		p := strings.Split(raw, "/")
		income := p[1] == "1"
		catID := "food"
		if income {
			catID = "pay"
		}
		txn := domain.Transaction{ID: fmt.Sprintf("t%d", i), Desc: "t", AccountID: "wallet", Date: day(time.March, 1).AddDate(0, 0, int(scParseI64(t, p[0])))}
		var total int64
		lines := strings.Split(p[2], ",")
		if len(lines) == 1 {
			txn.CategoryID = catID
		}
		for _, line := range lines {
			person, text, _ := strings.Cut(line, "=")
			amount := scParseI64(t, text)
			if !income {
				amount = -amount
			}
			total += amount
			if len(lines) == 1 {
				txn.MemberID = whose(person, i)
				continue
			}
			txn.Splits = append(txn.Splits, domain.CategorySplit{CategoryID: catID, Amount: usd(amount), MemberID: whose(person, i)})
		}
		txn.Amount, txn.MoneyBack = usd(total), !income && total > 0
		kerneltest.Seed(t, h.Fixture, kernel.Transactions, txn)
	}
	course := h.page(t).Course
	if course == nil {
		if there := f[2][:1] + f[3][:1] + f[4][:1] + f[5][:1]; there != "0000" {
			t.Errorf("no course, want people %s", there)
		}
		return
	}
	at := 0
	for i, field := range f[2:6] {
		p := strings.Split(field, ":")
		if p[0] == "0" {
			continue
		}
		if at >= len(course.Parts) {
			t.Fatalf("%d parts, want one for person %d", len(course.Parts), i)
		}
		part := course.Parts[at]
		at++
		same(t, "whose", part.Who.ID, append(threePeople[:3:3], "")[i])
		same(t, part.Who.ID+" in", minors(part.In), scParseCSV(t, p[1]))
		same(t, part.Who.ID+" out", minors(part.Out), scParseCSV(t, p[2]))
	}
	same(t, "parts", len(course.Parts), at)
	same(t, "kept", minors(course.Kept), scParseCSV(t, f[6]))
}

func minors(amounts []money.Money) []int64 {
	out := make([]int64, len(amounts))
	for i, amount := range amounts {
		out[i] = amount.Amount
	}
	return out
}

// TestAHouseholdOverTimeMatchesTheProvedModel compares how long debts go back, how each person stands
// and the days of the month with formal/lean/vectors/household-time.tsv (CashFlux.HouseholdTime).
func TestAHouseholdOverTimeMatchesTheProvedModel(t *testing.T) {
	seen := map[string]int{}
	for i, line := range leanvectors.Lines(t, "household-time.tsv") {
		f := strings.Split(line, "\t")
		seen[f[0]]++
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			switch f[0] {
			case "owed":
				checkOwedVector(t, f)
			case "course":
				checkCourseVector(t, f)
			default:
				t.Fatalf("unknown row %q", f[0])
			}
		})
	}
	if seen["owed"] < 80 || seen["course"] < 50 {
		t.Errorf("too few lines: %v", seen)
	}
}
