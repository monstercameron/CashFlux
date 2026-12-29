// SPDX-License-Identifier: MIT

package dues

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestPlannedTransfersPayTheBillsOfTheProvedModel compares what planned transfers leave of the bills for a card with
// CashFlux.CardAhead: bills of several months, some that book themselves, were due before, or are for another debt.
func TestPlannedTransfersPayTheBillsOfTheProvedModel(t *testing.T) {
	book := Book{Rates: currency.Rates{Base: "USD"}}
	start, paid := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC), 0
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i, line := range leanvectors.Lines(t, "card-ahead.tsv") {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			t.Fatalf("line %d has %d fields", i+1, len(f))
		}
		var bills []Due
		for k, text := range strings.Fields(f[1]) {
			e := strings.Split(text, ":")
			due := Due{DebtID: "visa", Day: start.AddDate(0, int(number(e[1])), 1+k), Amount: money.New(-number(e[2]), "USD")}
			switch e[0] {
			case "1":
				due.PostsItself = true
			case "2":
				due.Day = start.AddDate(0, 0, -1-k)
			case "3":
				due.DebtID = "amex"
			}
			bills = append(bills, due)
		}
		for _, amount := range strings.Fields(f[0]) {
			if err := book.payNext(bills, move{day: start, to: "visa", in: money.New(number(amount), "USD")}); err != nil {
				t.Fatal(err)
			}
		}
		left := make([]string, len(bills))
		for k, due := range bills {
			left[k] = fmt.Sprint(-due.Amount.Amount)
			if due.Amount.IsZero() {
				paid++
			}
		}
		if got := strings.Join(left, " "); got != f[2] {
			t.Errorf("line %d: %s leaves %s of %s, want %s", i+1, f[0], got, f[1], f[2])
		}
	}
	if paid < 50 {
		t.Errorf("only %d bills are paid in full", paid)
	}
}
