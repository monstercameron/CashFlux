// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseDaysAheadI64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return n
}

// TestSameDayOrderMatchesTheProvedModel compares OnTheirDays on a single day (autopost bill,
// arriving transfer, and manual bill sharing the day) with CashFlux.DaysAhead.sameDay.
func TestSameDayOrderMatchesTheProvedModel(t *testing.T) {
	due := time.Date(2026, time.April, 15, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)
	checked := 0
	for i, line := range leanvectors.Lines(t, "days-ahead.tsv") {
		f := strings.Split(line, "\t")
		if len(f) == 0 || f[0] != "0" {
			continue
		}
		if len(f) != 8 {
			t.Fatalf("line %d: got %d fields, want 8", i+1, len(f))
		}
		owed, autoAsk, xfer, manAsk := parseDaysAheadI64(t, f[1]), parseDaysAheadI64(t, f[2]), parseDaysAheadI64(t, f[3]), parseDaysAheadI64(t, f[4])
		wantAuto, wantMan := parseDaysAheadI64(t, f[5]), parseDaysAheadI64(t, f[6])
		card := domain.Account{
			ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
			Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
			MinPayment: money.New(manAsk, "USD"), DueDayOfMonth: 15,
		}
		opening := domain.Transaction{ID: "open", AccountID: "visa", Date: today.AddDate(-1, 0, 0), Amount: money.New(-owed, "USD")}
		h := Household{
			Accounts: []domain.Account{card, {ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}},
			Rows:     func(string) []domain.Transaction { return []domain.Transaction{opening} },
			Stated:   func(domain.Account) (int64, bool) { return -owed, true },
			Dealt:    func(string, time.Time) (bool, error) { return false, nil },
			Today:    today, Rates: currency.Rates{Base: "USD"},
		}
		var open []bills.Bill
		autoIdx := -1
		if autoAsk > 0 {
			autoIdx = len(open)
			open = append(open, bills.Bill{AccountID: bills.RecurringBill("auto"), Amount: money.New(autoAsk, "USD"), DueDate: due})
			h.Items = append(h.Items, domain.Recurring{
				ID: "auto", Label: "Auto", Amount: money.New(-autoAsk, "USD"),
				Cadence: domain.CadenceYearly, NextDue: due, AccountID: "chk", PaysAccountID: "visa", Autopost: true,
			})
		}
		manIdx := len(open)
		open = append(open, bills.Bill{AccountID: "visa", Amount: money.New(manAsk, "USD"), DueDate: due})
		var added []domain.Transaction
		if xfer > 0 {
			added = append(added, domain.Transaction{
				ID: "wf", AccountID: "visa", TransferAccountID: "chk", Date: due, Amount: money.New(xfer, "USD"),
			})
		}
		rest, err := h.OnTheirDays(card, open, added)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		gotAuto := int64(0)
		if autoIdx >= 0 {
			gotAuto = rest[autoIdx].Amount
		}
		gotMan := rest[manIdx].Amount
		if gotAuto != wantAuto || gotMan != wantMan {
			t.Errorf("line %d (owed=%d auto=%d xfer=%d man=%d): got auto=%d man=%d, proved auto=%d man=%d",
				i+1, owed, autoAsk, xfer, manAsk, gotAuto, gotMan, wantAuto, wantMan)
		}
		checked++
	}
	if checked < 100 {
		t.Fatalf("checked only %d same-day vectors", checked)
	}
}

// TestLoanInterestAheadMatchesTheProvedModel compares OnTheirDays on an interest-bearing loan
// across multiple months (with optional transfers earlier in the month) against CashFlux.DaysAhead.loanRun.
func TestLoanInterestAheadMatchesTheProvedModel(t *testing.T) {
	anchor := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)
	checked := 0
	for i, line := range leanvectors.Lines(t, "days-ahead.tsv") {
		f := strings.Split(line, "\t")
		if len(f) == 0 || f[0] != "1" {
			continue
		}
		if len(f) != 7 {
			t.Fatalf("line %d: got %d fields, want 7", i+1, len(f))
		}
		owed, rate := parseDaysAheadI64(t, f[1]), parseDaysAheadI64(t, f[2])
		apr := float64(rate) / 100
		specs := strings.Fields(f[3])
		firstParts := strings.Split(specs[0], ":")
		ask := parseDaysAheadI64(t, firstParts[2])
		auto := firstParts[3] == "1"
		loan := domain.Account{
			ID: "loan", Name: "Loan", Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", LiabilitySign: domain.LiabilityNegativeOwed,
			InterestRateAPR: &apr, BalanceAsOf: anchor,
			MinPayment: money.New(ask, "USD"), DueDayOfMonth: 15,
		}
		opening := domain.Transaction{ID: "open", AccountID: "loan", Date: anchor, Amount: money.New(-owed, "USD")}
		activeDays := map[time.Time]bool{}
		var open []bills.Bill
		var added []domain.Transaction
		billID := "loan"
		if auto {
			billID = bills.RecurringBill("loan-auto")
		}
		for k, spec := range specs {
			parts := strings.Split(spec, ":")
			m := int(parseDaysAheadI64(t, parts[0]))
			xfer := parseDaysAheadI64(t, parts[1])
			billDay := anchor.AddDate(0, m, 0)
			activeDays[billDay] = true
			open = append(open, bills.Bill{AccountID: billID, Amount: money.New(ask, "USD"), DueDate: billDay})
			if xfer > 0 {
				added = append(added, domain.Transaction{
					ID: fmt.Sprintf("x%d", k), AccountID: "loan", TransferAccountID: "chk",
					Date:   time.Date(billDay.Year(), billDay.Month(), 5, 0, 0, 0, 0, time.UTC),
					Amount: money.New(xfer, "USD"),
				})
			}
		}
		h := Household{
			Accounts: []domain.Account{loan, {ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}},
			Rows:     func(string) []domain.Transaction { return []domain.Transaction{opening} },
			Stated:   func(domain.Account) (int64, bool) { return -owed, true },
			Dealt: func(_ string, due time.Time) (bool, error) {
				return !activeDays[due], nil
			},
			Today: today, Rates: currency.Rates{Base: "USD"},
		}
		if auto {
			h.Items = []domain.Recurring{{
				ID: "loan-auto", Label: "Loan", Amount: money.New(-ask, "USD"),
				Cadence: domain.CadenceMonthly, NextDue: anchor.AddDate(0, 1, 0),
				AccountID: "chk", PaysAccountID: "loan", Autopost: true,
			}}
		}
		rest, err := h.OnTheirDays(loan, open, added)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		got := make([]string, len(rest))
		for k, m := range rest {
			got[k] = fmt.Sprint(m.Amount)
		}
		if strings.Join(got, " ") != f[4] {
			t.Errorf("line %d (owed=%d rate=%d %s): got %s, proved %s",
				i+1, owed, rate, f[3], strings.Join(got, " "), f[4])
		}
		checked++
	}
	if checked < 100 {
		t.Fatalf("checked only %d loan-ahead vectors", checked)
	}
}
