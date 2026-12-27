// SPDX-License-Identifier: MIT

package ledger

import (
	"bufio"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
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
		TwoDecimals: nil,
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
	hasCutoff := f[2] == "1"
	var cutoff time.Time
	if hasCutoff {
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
	fut, cnt, err := FutureNet(acct, txns, cutoff)
	if err != nil || fut.Amount != mustInt64(t, f[15]) || cnt != mustInt(t, f[16]) {
		t.Fatalf("FutureNet = (%+v, %d, %v), want (%s, %s)", fut, cnt, err, f[15], f[16])
	}
	full, err := Balance(acct, txns)
	if err != nil || bal.Amount+fut.Amount != full.Amount {
		t.Fatalf("conservation failed: %d + %d != %d (err=%v)", bal.Amount, fut.Amount, full.Amount, err)
	}
	run, err := RunningBalances(acct, txns)
	wantRun := strings.Split(f[17], ",")
	if err != nil || len(run) != len(wantRun) {
		t.Fatalf("RunningBalances = (%v, %v), want len %d", run, err, len(wantRun))
	}
	for i, s := range wantRun {
		if run[i].Amount != mustInt64(t, s) {
			t.Fatalf("RunningBalances[%d] = %d, want %s", i, run[i].Amount, s)
		}
	}
}

func checkAdjustmentVector(t *testing.T, f []string) {
	t.Helper()
	cur := money.New(mustInt64(t, f[1]), "USD")
	tgt := mustInt64(t, f[2])
	wantOK := f[3] == "1"
	wantDelta := mustInt64(t, f[4])
	got, ok := AdjustmentToTarget(cur, tgt)
	if ok != wantOK || (ok && got.Amount != wantDelta) || (!ok && got != (money.Money{})) {
		t.Fatalf("AdjustmentToTarget(%d, %d) = (%+v, %v), want (%d, %v)", cur.Amount, tgt, got, ok, wantDelta, wantOK)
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
		}
		if flags%2 == 1 {
			tx.TransferAccountID = "a2"
		}
		return tx
	}
	txns := []domain.Transaction{mkTxn("t1", 3), mkTxn("t2", 7), mkTxn("t3", 11)}
	inc, exp, err := PeriodTotals(txns, start, end, rates)
	if err != nil || inc.Amount != mustInt64(t, f[15]) || exp.Amount != mustInt64(t, f[16]) {
		t.Fatalf("PeriodTotals = (%+v, %+v, %v), want (%s, %s)", inc, exp, err, f[15], f[16])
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
	curr, prev := mustInt64(t, f[8]), mustInt64(t, f[9])
	pcOK, pcWant := f[10] == "1", mustInt64(t, f[11])
	gotPC, gotPCOK := PercentChange(curr, prev)
	if gotPCOK != pcOK || gotPC != pcWant {
		t.Fatalf("PercentChange(%d, %d) = (%d, %v), want (%d, %v)", curr, prev, gotPC, gotPCOK, pcWant, pcOK)
	}
}

func checkSplitVector(t *testing.T, f []string) {
	t.Helper()
	amt := mustInt64(t, f[1])
	shares := map[string]int{
		"alice": mustInt(t, f[2]),
		"bob":   mustInt(t, f[3]),
		"carol": mustInt(t, f[4]),
	}
	wantOK := f[5] == "1"
	got, err := SplitBySharesChecked(amt, shares)
	if !wantOK {
		if !errors.Is(err, money.ErrInvalidWeights) || got != nil {
			t.Fatalf("SplitBySharesChecked(%d, %v) = (%v, %v), want ErrInvalidWeights", amt, shares, got, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("SplitBySharesChecked(%d, %v) unexpected err: %v", amt, shares, err)
	}
	if got["alice"] != mustInt64(t, f[6]) || got["bob"] != mustInt64(t, f[7]) || got["carol"] != mustInt64(t, f[8]) {
		t.Fatalf("SplitBySharesChecked(%d, %v) = %v, want (%s, %s, %s)", amt, shares, got, f[6], f[7], f[8])
	}
}

func checkOwnerVector(t *testing.T, f []string, rates currency.Rates) {
	t.Helper()
	c1 := modelCurrency(mustInt(t, f[2]))
	c2 := modelCurrency(mustInt(t, f[5]))
	c3 := modelCurrency(mustInt(t, f[9]))
	liabSign := domain.LiabilityNegativeOwed
	if f[6] == "1" {
		liabSign = domain.LiabilityPositiveOwed
	}
	acc1 := domain.Account{
		ID: "a1", Class: domain.ClassAsset, Currency: c1, OwnerID: "alice",
		OpeningBalance: money.New(mustInt64(t, f[1]), c1),
		Archived:       f[3] == "1",
	}
	acc2 := domain.Account{
		ID: "a2", Class: domain.ClassLiability, LiabilitySign: liabSign, Currency: c2, OwnerID: "bob",
		OpeningBalance: money.New(mustInt64(t, f[4]), c2),
	}
	if f[7] == "1" {
		acc2.OwnershipShares = map[string]int{"alice": 60, "bob": 40}
	}
	acc3 := domain.Account{
		ID: "a3", Class: domain.ClassAsset, Currency: c3, OwnerID: "carol",
		OpeningBalance:  money.New(mustInt64(t, f[8]), c3),
		OwnershipShares: map[string]int{"alice": mustInt(t, f[10]), "bob": mustInt(t, f[11]), "carol": mustInt(t, f[12])},
	}
	accounts := []domain.Account{acc1, acc2, acc3}
	got, err := NetByOwner(accounts, nil, rates)
	if err != nil {
		t.Fatalf("NetByOwner unexpected err: %v", err)
	}
	if got["alice"].Amount != mustInt64(t, f[13]) || got["bob"].Amount != mustInt64(t, f[14]) || got["carol"].Amount != mustInt64(t, f[15]) {
		t.Fatalf("NetByOwner = %v, want alice=%s bob=%s carol=%s", got, f[13], f[14], f[15])
	}
	nw, _, _, err := NetWorth(accounts, nil, rates)
	if err != nil || nw.Amount != mustInt64(t, f[16]) {
		t.Fatalf("NetWorth = (%+v, %v), want %s", nw, err, f[16])
	}
}

func TestLedgerCoreMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "ledger-core.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	rates := modelRates(t)
	counts := map[string]int{}
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 18 {
			t.Fatalf("ledger-core.tsv line has %d fields, want 18", len(fields))
		}
		counts[fields[0]]++
		switch fields[0] {
		case "0":
			checkThroughVector(t, fields)
		case "1":
			checkAdjustmentVector(t, fields)
		case "2":
			checkPeriodTotalsVector(t, fields, rates)
		case "3":
			checkRatioVector(t, fields)
		case "4":
			checkSplitVector(t, fields)
		case "5":
			checkOwnerVector(t, fields, rates)
		default:
			t.Fatalf("unknown vector kind %q", fields[0])
		}
	}
	for _, kind := range []string{"0", "1", "2", "3", "4", "5"} {
		if counts[kind] < 100 {
			t.Fatalf("kind %s checked only %d vectors, want >= 100", kind, counts[kind])
		}
	}
}

func TestLedgerCoreMissingRatesAndOverflow(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{}, TwoDecimals: nil}
	start, end := modelDay(1), modelDay(10)
	if _, _, err := PeriodTotals([]domain.Transaction{{ID: "x", Date: modelDay(5), Amount: money.New(100, "CHF")}}, start, end, rates); !errors.Is(err, currency.ErrUnknownRate) {
		t.Fatalf("PeriodTotals missing rate err = %v, want ErrUnknownRate", err)
	}
	if _, err := NetByOwner([]domain.Account{{ID: "x", OwnerID: "alice", Currency: "CHF", OpeningBalance: money.New(100, "CHF")}}, nil, rates); !errors.Is(err, currency.ErrUnknownRate) {
		t.Fatalf("NetByOwner missing rate err = %v, want ErrUnknownRate", err)
	}
	if adj, ok := AdjustmentToTarget(money.New(math.MinInt64, "USD"), 1); ok || adj != (money.Money{}) {
		t.Fatalf("AdjustmentToTarget overflow = (%v, %v), want rejected", adj, ok)
	}
	if adj, ok := AdjustmentToTarget(money.New(1, "USD"), math.MinInt64); ok || adj != (money.Money{}) {
		t.Fatalf("AdjustmentToTarget underflow = (%v, %v), want rejected", adj, ok)
	}
}
