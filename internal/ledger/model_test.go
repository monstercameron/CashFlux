// SPDX-License-Identifier: MIT

package ledger

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

func mustInt64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func mustInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func modelDay(d int) time.Time {
	return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
}

func modelRates(t *testing.T) currency.Rates {
	t.Helper()
	eur, err := money.NewRate(1125, 1000)
	if err != nil {
		t.Fatal(err)
	}
	jpy, err := money.NewRate(67, 10000)
	if err != nil {
		t.Fatal(err)
	}
	kwd, err := money.NewRate(325, 100)
	if err != nil {
		t.Fatal(err)
	}
	return currency.Rates{
		Base: "USD",
		Rates: map[string]money.Rate{
			"EUR": eur,
			"JPY": jpy,
			"KWD": kwd,
		},
	}
}

func modelCurrency(code int) string {
	switch code % 4 {
	case 0:
		return "USD"
	case 1:
		return "EUR"
	case 2:
		return "JPY"
	default:
		return "KWD"
	}
}

func checkThroughVector(t *testing.T, f []string) {
	t.Helper()
	acct := domain.Account{ID: "a1", Currency: "USD", OpeningBalance: money.New(mustInt64(t, f[1]), "USD")}
	var cutoff time.Time
	if f[2] == "1" {
		cutoff = modelDay(mustInt(t, f[3]))
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "a1", Date: modelDay(mustInt(t, f[4])), Amount: money.New(mustInt64(t, f[5]), "USD"), Cleared: f[6] == "1"},
		{ID: "tOther", AccountID: "a2", Date: modelDay(mustInt(t, f[4])), Amount: money.New(999999, "USD"), Cleared: true},
		{ID: "t2", AccountID: "a1", Date: modelDay(mustInt(t, f[7])), Amount: money.New(mustInt64(t, f[8]), "USD"), Cleared: f[9] == "1"},
		{ID: "t3", AccountID: "a1", Date: modelDay(mustInt(t, f[10])), Amount: money.New(mustInt64(t, f[11]), "USD"), Cleared: f[12] == "1"},
	}
	bal, err := BalanceThrough(acct, txns, cutoff)
	if err != nil || bal.Amount != mustInt64(t, f[13]) {
		t.Fatalf("BalanceThrough = (%+v, %v), want %s", bal, err, f[13])
	}
	cleared, err := ClearedBalanceThrough(acct, txns, cutoff)
	if err != nil || cleared.Amount != mustInt64(t, f[14]) {
		t.Fatalf("ClearedBalanceThrough = (%+v, %v), want %s", cleared, err, f[14])
	}
}

func checkPeriodTotalsVector(t *testing.T, f []string, rates currency.Rates) {
	t.Helper()
	start := modelDay(mustInt(t, f[1]))
	end := modelDay(mustInt(t, f[2]))
	mkTxn := func(id string, base int) domain.Transaction {
		flags := mustInt(t, f[base+3])
		tx := domain.Transaction{
			ID:                 id,
			AccountID:          "a1",
			Date:               modelDay(mustInt(t, f[base])),
			Amount:             money.New(mustInt64(t, f[base+1]), modelCurrency(mustInt(t, f[base+2]))),
			ExcludeFromReports: (flags/2)%2 == 1,
			MoneyBack:          (flags/4)%2 == 1,
		}
		if flags%2 == 1 {
			tx.TransferAccountID = "a2"
		}
		return tx
	}
	txns := []domain.Transaction{mkTxn("t1", 3), mkTxn("t2", 7), mkTxn("t3", 11)}
	inc, exp, err := PeriodTotals(txns, start, end, rates)
	parts := strings.Split(f[15], ":")
	if err != nil || inc.Amount != mustInt64(t, parts[0]) || exp.Amount != mustInt64(t, parts[1]) {
		t.Fatalf("PeriodTotals = (%+v, %+v, %v), want %s", inc, exp, err, f[15])
	}
}

func checkRatioVector(t *testing.T, f []string) {
	t.Helper()
	inc, exp := mustInt64(t, f[1]), mustInt64(t, f[2])
	if got := SavingsRate(inc, exp); got != mustInt(t, f[3]) {
		t.Fatalf("SavingsRate(%d, %d) = %d, want %s", inc, exp, got, f[3])
	}
	bal, lim := mustInt64(t, f[4]), mustInt64(t, f[5])
	uOK, uWant := f[6] == "1", mustInt(t, f[7])
	gotU, gotUOK := Utilization(bal, lim)
	if gotUOK != uOK || gotU != uWant {
		t.Fatalf("Utilization(%d, %d) = (%d, %v), want (%d, %v)", bal, lim, gotU, gotUOK, uWant, uOK)
	}
}

func TestLedgerCoreMatchesTheProvedModel(t *testing.T) {
	rates := modelRates(t)
	counts := map[string]int{}
	for idx, line := range leanvectors.Lines(t, "ledger-core.tsv") {
		fields := strings.Split(line, "\t")
		if len(fields) != 16 {
			t.Fatalf("ledger-core.tsv line %d has %d fields, want 16", idx+1, len(fields))
		}
		counts[fields[0]]++
		switch fields[0] {
		case "0":
			checkThroughVector(t, fields)
		case "2":
			checkPeriodTotalsVector(t, fields, rates)
		case "3":
			checkRatioVector(t, fields)
		default:
			t.Fatalf("unknown vector kind %q", fields[0])
		}
	}
	for _, kind := range []string{"0", "2", "3"} {
		if counts[kind] < 100 {
			t.Fatalf("kind %s checked only %d vectors, want >= 100", kind, counts[kind])
		}
	}
}

func TestLedgerCoreMissingRateRefused(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{}}
	start, end := modelDay(1), modelDay(10)
	if _, _, err := PeriodTotals([]domain.Transaction{{ID: "x", Date: modelDay(5), Amount: money.New(100, "CHF")}}, start, end, rates); !errors.Is(err, currency.ErrUnknownRate) {
		t.Fatalf("PeriodTotals missing rate err = %v, want ErrUnknownRate", err)
	}
}
