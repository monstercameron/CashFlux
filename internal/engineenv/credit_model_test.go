// SPDX-License-Identifier: MIT

package engineenv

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

// TestTheCreditScoreMatchesTheProvedModel builds the cards and their entries, and compares the figures
// about them and the estimate with formal/lean/CashFlux/CreditScore.lean.
func TestTheCreditScoreMatchesTheProvedModel(t *testing.T) {
	number := func(t *testing.T, cell string) int64 {
		t.Helper()
		n, err := strconv.ParseInt(cell, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	date := func(t *testing.T, cell string) time.Time {
		t.Helper()
		at, err := time.Parse("2006-1-2", cell)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	lines := leanvectors.Lines(t, "credit-score.tsv")
	judged := 0
	for i, line := range lines {
		cells := strings.Split(line, "\t")
		if len(cells) != 8 {
			t.Fatalf("line %d has %d columns", i+1, len(cells))
		}
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) {
			d := Data{Rates: currency.Rates{Base: "USD"}, Now: time.Date(2026, time.June, 20, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60)),
				PeriodStart: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC),
				Accounts: []domain.Account{{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.Zero("USD")}}}
			if cells[0] != "-" {
				for n, text := range strings.Split(cells[0], "|") {
					c := strings.Split(text, ":")
					id := fmt.Sprint("card", n)
					account := domain.Account{ID: id, Name: id, Type: domain.TypeCreditCard, Class: domain.ClassLiability, Currency: "USD",
						LiabilitySign: domain.LiabilityNegativeOwed, CreditLimit: money.New(number(t, c[2]), "USD"), DueDayOfMonth: int(number(t, c[3]))}
					sign, balance := int64(1), number(t, c[1])
					if c[0] == "1" {
						account.LiabilitySign, sign = domain.LiabilityPositiveOwed, -1
					}
					buy := domain.Transaction{ID: id + "-buy", AccountID: id, Date: date(t, c[4]), Desc: "Shop", Amount: money.New(-sign*100, "USD")}
					d.Transactions, balance = append(d.Transactions, buy), balance-buy.Amount.Amount
					if c[5] != "-" {
						for k, pay := range strings.Split(c[5], ";") {
							on, amount, _ := strings.Cut(pay, "/")
							in := domain.Transaction{ID: fmt.Sprintf("%s-in%d", id, k), AccountID: id, TransferAccountID: "checking", Date: date(t, on), Desc: "Payment", Amount: money.New(sign*number(t, amount), "USD")}
							out := domain.Transaction{ID: fmt.Sprintf("%s-out%d", id, k), AccountID: "checking", TransferAccountID: id, Date: in.Date, Desc: "Payment", Amount: money.New(-number(t, amount), "USD")}
							d.Transactions = append(d.Transactions, in, out)
							if !in.Date.After(time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)) {
								balance -= in.Amount.Amount
							}
						}
					}
					account.OpeningBalance = money.New(balance, "USD")
					d.Accounts = append(d.Accounts, account)
				}
			}
			reading := NewReading(d)
			vars := reading.Atoms(Credit)
			for name, at := range map[string]int{"credit_util_score": 2, "credit_ontime_score": 5, "credit_age_score": 6} {
				if want := max(number(t, cells[at]), 0); vars[name] != float64(want) {
					t.Errorf("%s = %v, want %d", name, vars[name], want)
				}
			}
			for name, at := range map[string]int{"credit_pay_to_30": 3, "credit_pay_to_10": 4} {
				if want := number(t, cells[at]); vars[name] != float64(want)/100 {
					t.Errorf("%s = %v, want %d cents", name, vars[name], want)
				}
			}
			for name, at := range map[string]int{"credit_ontime_weight": 5, "credit_age_weight": 6} {
				if known := number(t, cells[at]) >= 0; known != (vars[name] > 0) {
					t.Errorf("%s = %v, want it to count %t", name, vars[name], known)
				}
			}
			if number(t, cells[5]) >= 0 {
				judged++
			}
			if score, known := reading.CreditProxy(); !known || int64(score) != number(t, cells[7]) {
				t.Errorf("the estimate is %d (%t), want %s", score, known, cells[7])
			}
		})
	}
	if len(lines) < 110 || judged < 40 {
		t.Errorf("%d lines, and payments are judged in %d", len(lines), judged)
	}
}
