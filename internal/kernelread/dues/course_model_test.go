// SPDX-License-Identifier: MIT

package dues_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestTheCourseOfAnAccountMatchesTheProvedModel compares the balances that an account is expected to have with
// CashFlux.AccountCourse: accounts that hold money and debts, with entries for later days, bills, what is overdue, what
// moves another account, what has no exchange rate, and income that did not come on its day, which is not waited for.
func TestTheCourseOfAnAccountMatchesTheProvedModel(t *testing.T) {
	entered, short := 0, 0
	for i, line := range leanvectors.Lines(t, "account-course.tsv") {
		f := strings.Split(line, "\t")
		if len(f) != 6 {
			t.Fatalf("line %d has %d fields", i+1, len(f))
		}
		fx := home(t)
		of := account("solo", domain.TypeChecking, usd(parseComingI64(t, f[1])))
		if f[0] == "1" {
			of.Class, of.Type, of.LiabilitySign = domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityPositiveOwed
		}
		kerneltest.Seed(t, fx, kernel.Accounts, of)
		moves, missing := false, false
		for k, text := range strings.Fields(f[2]) {
			e := strings.Split(text, ":")
			on, amount, where := day(3, 18).AddDate(0, 0, int(parseComingI64(t, e[0]))), usd(parseComingI64(t, e[1])), "chk"
			if e[2] == "1" {
				where = "solo"
			}
			if e[4] == "0" {
				amount = money.New(amount.Amount, "JPY")
			}
			if id := fmt.Sprint("d", k); e[3] == "1" {
				kerneltest.Seed(t, fx, kernel.Transactions, spend(id, where, on, amount))
				entered++
			} else {
				kerneltest.Seed(t, fx, kernel.Recurring, item(id, amount, domain.CadenceYearly, on, where))
			}
			inTime := !on.After(day(3, 18).AddDate(0, 0, strings.Count(f[3], ","))) && !(on.Before(day(3, 18)) && amount.IsPositive())
			moves, missing = moves || where == "solo" && inTime, missing || where == "solo" && inTime && e[4] == "0"
		}
		got := with(t, fx, func(b dues.Book) (dues.Forecast, error) {
			course, known, err := b.AccountForecast("solo", day(3, 18).AddDate(0, 0, strings.Count(f[3], ",")))
			if err == nil && known != moves {
				t.Errorf("line %d: something moves the account: %v, want %v", i+1, known, moves)
			}
			return course, err
		})
		days := make([]string, len(got.Days))
		for k, at := range got.Days {
			days[k] = fmt.Sprint(at.Amount.Amount)
		}
		if says := strings.Join(days, ","); says != f[3] {
			t.Errorf("line %d: %s, proved %s", i+1, says, f[3])
		}
		if low := day(3, 18).AddDate(0, 0, int(parseComingI64(t, f[4]))); !got.Low.Day.Equal(low) || fmt.Sprint(got.Low.Amount.Amount) != f[5] {
			t.Errorf("line %d: the lowest day is %v, proved %s on %v", i+1, got.Low, f[5], low)
		}
		if says := len(got.In.Missing)+len(got.Out.Missing) > 0; says != missing {
			t.Errorf("line %d: names a currency without a rate: %v, want %v", i+1, says, missing)
		}
		if got.Low.Amount.Amount < 0 {
			short++
		}
	}
	if entered < 200 || short < 50 {
		t.Errorf("only %d entries for later days, and %d accounts that run short", entered, short)
	}
}
