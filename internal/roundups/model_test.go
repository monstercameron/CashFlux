// SPDX-License-Identifier: MIT

package roundups

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parseCSVInt64(t *testing.T, text string) []int64 {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]int64, len(parts))
	for i, part := range parts {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", part, err)
		}
		out[i] = n
	}
	return out
}

func currencyForStep(step int64) (string, bool) {
	switch step {
	case 1:
		return "JPY", true
	case 100:
		return "USD", true
	case 1000:
		return "KWD", true
	default:
		return "", false
	}
}

// TestRoundUpsMatchTheProvedModel verifies internal/roundups against the
// vectors produced by formal/lean/generate/RoundUps.lean (CashFlux.RoundUps).
func TestRoundUpsMatchTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "round-ups.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	since := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)

	deltaRows, accrueRows, rateRows, soonerRows := 0, 0, 0, 0
	scanner := bufio.NewScanner(file)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		fields := strings.Split(strings.TrimSuffix(scanner.Text(), "\r"), "\t")
		switch fields[0] {
		case "delta":
			if len(fields) != 5 {
				t.Fatalf("line %d: delta row has %d fields, want 5", lineNo, len(fields))
			}
			deltaRows++
			amt, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: amount: %v", lineNo, err)
			}
			step, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil {
				t.Fatalf("line %d: step: %v", lineNo, err)
			}
			wantDelta, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				t.Fatalf("line %d: roundUp: %v", lineNo, err)
			}
			wantExpDelta, err := strconv.ParseInt(fields[4], 10, 64)
			if err != nil {
				t.Fatalf("line %d: expenseRoundUp: %v", lineNo, err)
			}

			gotDelta := Delta(amt, step)
			if gotDelta != wantDelta {
				t.Fatalf("line %d: Delta(%d, %d) = %d, want %d", lineNo, amt, step, gotDelta, wantDelta)
			}
			gotExpDelta := ExpenseDelta(amt, step)
			if gotExpDelta != wantExpDelta {
				t.Fatalf("line %d: ExpenseDelta(%d, %d) = %d, want %d", lineNo, amt, step, gotExpDelta, wantExpDelta)
			}
			if step > 0 {
				if gotDelta < 0 || gotDelta >= step {
					t.Fatalf("line %d: Delta(%d, %d) = %d out of [0, %d)", lineNo, amt, step, gotDelta, step)
				}
				mag := new(big.Int).Abs(big.NewInt(amt))
				sum := new(big.Int).Add(mag, big.NewInt(gotDelta))
				rem := new(big.Int).Mod(sum, big.NewInt(step))
				if rem.Sign() != 0 {
					t.Fatalf("line %d: (|%d| + %d) mod %d = %s, want 0", lineNo, amt, gotDelta, step, rem.String())
				}
			}
			if code, ok := currencyForStep(step); ok {
				if gotUp := upToWhole(money.New(amt, code), nil).Amount; gotUp != wantDelta {
					t.Fatalf("line %d: upToWhole(%d %s) = %d, want %d", lineNo, amt, code, gotUp, wantDelta)
				}
			}

		case "accrue":
			if len(fields) != 5 {
				t.Fatalf("line %d: accrue row has %d fields, want 5", lineNo, len(fields))
			}
			accrueRows++
			step, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: step: %v", lineNo, err)
			}
			wantTotal, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				t.Fatalf("line %d: total: %v", lineNo, err)
			}
			wantContribs := parseCSVInt64(t, fields[4])

			cur := "USD"
			if code, ok := currencyForStep(step); ok {
				cur = code
			}
			var txns []domain.Transaction
			if fields[2] != "" {
				for idx, raw := range strings.Split(fields[2], ",") {
					parts := strings.Split(raw, ":")
					if len(parts) != 2 {
						t.Fatalf("line %d: malformed txn %q", lineNo, raw)
					}
					amt, err := strconv.ParseInt(parts[0], 10, 64)
					if err != nil {
						t.Fatalf("line %d: txn amount: %v", lineNo, err)
					}
					acct := "chk"
					if parts[1] == "0" {
						acct = "other"
					}
					txns = append(txns, domain.Transaction{
						ID:        fmt.Sprintf("t%d", idx),
						AccountID: acct,
						Payee:     "Shop",
						Amount:    money.New(amt, cur),
						Date:      day,
					})
				}
			}

			participating := map[string]bool{"chk": true}
			got, err := AccrueStep(txns, step, participating, nil, since, now)
			if err != nil {
				t.Fatalf("line %d: AccrueStep(%d) error: %v", lineNo, step, err)
			}
			if got.TotalCents != wantTotal {
				t.Fatalf("line %d: AccrueStep total = %d, want %d", lineNo, got.TotalCents, wantTotal)
			}
			var gotContribs []int64
			var sumContribs int64
			for _, c := range got.Contributions {
				gotContribs = append(gotContribs, c.RoundCents)
				sumContribs += c.RoundCents
			}
			if !slices.Equal(gotContribs, wantContribs) {
				t.Fatalf("line %d: AccrueStep contributions = %v, want %v", lineNo, gotContribs, wantContribs)
			}
			if sumContribs != got.TotalCents {
				t.Fatalf("line %d: sum(contributions) = %d != TotalCents %d", lineNo, sumContribs, got.TotalCents)
			}

			if step == DollarMinor {
				acc := Accrue(txns, participating, nil, since, now)
				if acc.TotalCents != wantTotal || len(acc.Contributions) != len(wantContribs) {
					t.Fatalf("line %d: Accrue = (%d, %d), want (%d, %d)",
						lineNo, acc.TotalCents, len(acc.Contributions), wantTotal, len(wantContribs))
				}
			}
			if _, ok := currencyForStep(step); ok {
				rule := Rule{Enabled: true, AccountIDs: []string{"chk"}}.Starting(since)
				change, _ := rule.Waiting(txns, nil, now, nil)
				var gotRule []int64
				for _, m := range change {
					gotRule = append(gotRule, m.Amount)
				}
				if !slices.Equal(gotRule, wantContribs) {
					t.Fatalf("line %d: Rule.Waiting contributions = %v, want %v", lineNo, gotRule, wantContribs)
				}
			}

		case "rate":
			if len(fields) != 5 {
				t.Fatalf("line %d: rate row has %d fields, want 5", lineNo, len(fields))
			}
			rateRows++
			total, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: total: %v", lineNo, err)
			}
			count, err := strconv.Atoi(fields[2])
			if err != nil {
				t.Fatalf("line %d: count: %v", lineNo, err)
			}
			days, err := strconv.Atoi(fields[3])
			if err != nil {
				t.Fatalf("line %d: days: %v", lineNo, err)
			}
			wantRate, err := strconv.ParseInt(fields[4], 10, 64)
			if err != nil {
				t.Fatalf("line %d: monthlyRate: %v", lineNo, err)
			}

			acc := Accrual{
				TotalCents:    total,
				Contributions: make([]Contribution, count),
				Currency:      "USD",
			}
			gotRate, ok := acc.MonthlyRateCents(days)
			wantOK := days >= MinRateDays && total > 0 && count >= MinRateDays/10
			if ok != wantOK || gotRate != wantRate {
				t.Fatalf("line %d: MonthlyRateCents(total=%d, count=%d, days=%d) = (%d, %v), want (%d, %v)",
					lineNo, total, count, days, gotRate, ok, wantRate, wantOK)
			}

		case "sooner":
			if len(fields) != 5 {
				t.Fatalf("line %d: sooner row has %d fields, want 5", lineNo, len(fields))
			}
			soonerRows++
			rem, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				t.Fatalf("line %d: remaining: %v", lineNo, err)
			}
			mon, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil {
				t.Fatalf("line %d: monthly: %v", lineNo, err)
			}
			rate, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				t.Fatalf("line %d: rate: %v", lineNo, err)
			}
			wantSooner, err := strconv.ParseInt(fields[4], 10, 64)
			if err != nil {
				t.Fatalf("line %d: monthsSooner: %v", lineNo, err)
			}

			gotSooner, ok := MonthsSooner(rem, mon, rate)
			wantOK := wantSooner > 0
			if ok != wantOK || int64(gotSooner) != wantSooner {
				t.Fatalf("line %d: MonthsSooner(%d, %d, %d) = (%d, %v), want (%d, %v)",
					lineNo, rem, mon, rate, gotSooner, ok, wantSooner, wantOK)
			}
		default:
			t.Fatalf("line %d: unknown vector kind %q", lineNo, fields[0])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if deltaRows < 400 || accrueRows < 200 || rateRows < 150 || soonerRows < 150 {
		t.Fatalf("too few vectors checked: delta=%d accrue=%d rate=%d sooner=%d",
			deltaRows, accrueRows, rateRows, soonerRows)
	}
}

func TestAccrueMinInt64AndBalanceCheckpoint(t *testing.T) {
	since := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)

	checkpoint := domain.Transaction{
		ID:                  "chkpt",
		AccountID:           "chk",
		Amount:              money.New(-347, "USD"),
		Date:                day,
		BalanceCheckpointAt: day,
	}
	minTxn := domain.Transaction{
		ID:        "min",
		AccountID: "chk",
		Amount:    money.New(math.MinInt64, "USD"),
		Date:      day,
	}
	got := Accrue([]domain.Transaction{checkpoint, minTxn}, nil, nil, since, now)
	if got.TotalCents != 92 {
		t.Fatalf("TotalCents = %d, want 92 (MinInt64 delta=92, checkpoint skipped)", got.TotalCents)
	}
	if len(got.Contributions) != 1 || got.Contributions[0].RoundCents != 92 || got.Contributions[0].SpendCents <= 0 {
		t.Fatalf("Contributions = %+v, want single positive-spend contribution with RoundCents=92", got.Contributions)
	}
}

func TestAccrueStepOverflowAndCurrencyMismatch(t *testing.T) {
	since := time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.July, 31, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, time.July, 15, 0, 0, 0, 0, time.UTC)

	huge := []domain.Transaction{
		{ID: "a", AccountID: "chk", Amount: money.New(-1, "USD"), Date: day},
		{ID: "b", AccountID: "chk", Amount: money.New(-1, "USD"), Date: day},
	}
	if _, err := AccrueStep(huge, math.MaxInt64, nil, nil, since, now); !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("AccrueStep overflow err = %v, want money.ErrOverflow", err)
	}

	mixed := []domain.Transaction{
		{ID: "usd", AccountID: "chk", Amount: money.New(-347, "USD"), Date: day},
		{ID: "eur", AccountID: "chk", Amount: money.New(-210, "EUR"), Date: day},
	}
	if _, err := AccrueStep(mixed, DollarMinor, nil, nil, since, now); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("AccrueStep mixed currency err = %v, want money.ErrCurrencyMismatch", err)
	}
	acc := Accrue(mixed, nil, nil, since, now)
	if acc.TotalCents != 53 || acc.Currency != "USD" || len(acc.Contributions) != 1 {
		t.Fatalf("Accrue mixed currencies = %+v, want 53 USD only", acc)
	}
}

func TestMonthlyRateAndMonthsSoonerOverflowSafety(t *testing.T) {
	a := Accrual{
		TotalCents:    math.MaxInt64,
		Contributions: make([]Contribution, MinRateDays/10),
		Currency:      "USD",
	}
	rate, ok := a.MonthlyRateCents(60)
	if !ok || rate != math.MaxInt64/2 {
		t.Fatalf("MonthlyRateCents(MaxInt64, 60) = (%d, %v), want (%d, true)", rate, ok, int64(math.MaxInt64)/2)
	}

	sooner, ok := MonthsSooner(math.MaxInt64, 1<<62, 1<<62)
	if !ok || sooner != 1 {
		t.Fatalf("MonthsSooner(MaxInt64, 2^62, 2^62) = (%d, %v), want (1, true)", sooner, ok)
	}
	sooner, ok = MonthsSooner(math.MaxInt64, 100, 100)
	want := int((math.MaxInt64/100 + 1) - (math.MaxInt64/200 + 1))
	if !ok || sooner != want {
		t.Fatalf("MonthsSooner(MaxInt64, 100, 100) = (%d, %v), want (%d, true)", sooner, ok, want)
	}
}

func TestRuleWaitingNormalizesTodayAndAllowsNilRefunded(t *testing.T) {
	all := []domain.Transaction{bought("a", 18, -450, "USD")}
	afternoon := time.Date(2026, 3, 18, 15, 30, 0, 0, time.UTC)
	rule := Rule{Enabled: true}.Starting(afternoon)
	change, ofToday := rule.Waiting(all, nil, afternoon, nil)
	if len(change) != 1 || change[0].Amount != 50 || !slices.Equal(ofToday, []string{"a"}) {
		t.Fatalf("got change=%v ofToday=%v, want [50 USD] [a]", change, ofToday)
	}
	rule = rule.Starting(afternoon, ofToday...)
	change, _ = rule.Waiting(all, nil, afternoon, nil)
	if len(change) != 0 {
		t.Fatalf("second sweep on same afternoon double-counted: %v", change)
	}
}
