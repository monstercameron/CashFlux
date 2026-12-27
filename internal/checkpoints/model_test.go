// SPDX-License-Identifier: MIT

package checkpoints

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func mustCPInt64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func mustCPInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func cpDay(d int) time.Time {
	return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
}

// TestNetWorthMinorAtRespectsNegativeOwedDebt guards ADR 0002 Rule 1:
// a liability stored as a negative balance (LiabilityNegativeOwed, or unset
// LiabilitySign with a negative opening balance) must subtract from net worth,
// not have its sign flipped into an asset.
func TestNetWorthMinorAtRespectsNegativeOwedDebt(t *testing.T) {
	asset := domain.Account{ID: "a1", Currency: "USD", Class: domain.ClassAsset}
	negDebt := domain.Account{
		ID:            "l1",
		Currency:      "USD",
		Class:         domain.ClassLiability,
		LiabilitySign: domain.LiabilityNegativeOwed,
	}
	cps := []domain.BalanceSnapshot{
		{AccountID: "a1", AsOf: day(2026, 1, 1), BalanceMinor: 8000_00},
		{AccountID: "l1", AsOf: day(2026, 1, 1), BalanceMinor: -3000_00},
	}
	if got := NetWorthMinorAt([]domain.Account{asset, negDebt}, nil, cps, day(2026, 1, 10)); got != 5000_00 {
		t.Fatalf("NetWorthMinorAt(negative-owed debt) = %d, want 500000", got)
	}
}

func checkSeriesVector(t *testing.T, f []string) {
	t.Helper()
	acc := domain.Account{ID: "a1", Currency: "USD", OpeningBalance: money.New(mustCPInt64(t, f[1]), "USD")}
	hasCP := mustCPInt(t, f[2])
	var rawSnaps []domain.BalanceSnapshot
	if hasCP >= 1 {
		rawSnaps = append(rawSnaps, domain.BalanceSnapshot{
			ID: "c1", AccountID: "a1", AsOf: cpDay(mustCPInt(t, f[3])), BalanceMinor: mustCPInt64(t, f[4]),
		})
	}
	if hasCP >= 2 {
		rawSnaps = append(rawSnaps, domain.BalanceSnapshot{
			ID: "c2", AccountID: "a1", AsOf: cpDay(mustCPInt(t, f[5])), BalanceMinor: mustCPInt64(t, f[6]),
		})
	}
	anchors := ForAccount(rawSnaps, "a1")
	txns := []domain.Transaction{
		{AccountID: "a1", Date: cpDay(mustCPInt(t, f[7])), Amount: money.New(mustCPInt64(t, f[8]), "USD")},
		{AccountID: "a2", Date: cpDay(mustCPInt(t, f[7])), Amount: money.New(999999, "USD")},
		{AccountID: "a1", Date: cpDay(mustCPInt(t, f[9])), Amount: money.New(mustCPInt64(t, f[10]), "USD")},
		{AccountID: "a1", Date: cpDay(mustCPInt(t, f[11])), Amount: money.New(mustCPInt64(t, f[12]), "USD")},
	}
	start := cpDay(mustCPInt(t, f[13]))
	end := cpDay(mustCPInt(t, f[14]))
	got := Series(acc, txns, anchors, start, end)
	if f[15] == "-" {
		if got != nil {
			t.Fatalf("Series(inverted) = %v, want nil", got)
		}
		return
	}
	wantParts := strings.Split(f[15], ",")
	if len(got) != len(wantParts) {
		t.Fatalf("Series len = %d, want %d", len(got), len(wantParts))
	}
	for i, w := range wantParts {
		want := mustCPInt64(t, w)
		if got[i].BalanceMinor != want {
			t.Fatalf("Series[%d] = %d, want %d", i, got[i].BalanceMinor, want)
		}
		at := BalanceMinorAt(acc, txns, anchors, got[i].Date)
		if at != want {
			t.Fatalf("BalanceMinorAt(day %d) = %d, want %d", i, at, want)
		}
	}
}

func checkNetWorthVector(t *testing.T, f []string) {
	t.Helper()
	var liabSign domain.LiabilitySign
	switch mustCPInt(t, f[6]) {
	case 0:
		liabSign = domain.LiabilityPositiveOwed
	case 1:
		liabSign = domain.LiabilityNegativeOwed
	default:
		liabSign = ""
	}
	accounts := []domain.Account{
		{ID: "a1", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(mustCPInt64(t, f[1]), "USD"), Archived: f[2] == "1"},
		{ID: "l2", Class: domain.ClassLiability, LiabilitySign: liabSign, Currency: "USD", OpeningBalance: money.New(mustCPInt64(t, f[5]), "USD")},
		{ID: "l3", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: money.New(mustCPInt64(t, f[9]), "USD")},
	}
	cpD := cpDay(mustCPInt(t, f[11]))
	txnD := cpDay(mustCPInt(t, f[12]))
	qD := cpDay(mustCPInt(t, f[13]))
	snaps := []domain.BalanceSnapshot{
		{ID: "s1", AccountID: "a1", AsOf: cpD, BalanceMinor: mustCPInt64(t, f[3])},
		{ID: "s2", AccountID: "l2", AsOf: cpD, BalanceMinor: mustCPInt64(t, f[7])},
	}
	txns := []domain.Transaction{
		{AccountID: "a1", Date: txnD, Amount: money.New(mustCPInt64(t, f[4]), "USD")},
		{AccountID: "l2", Date: txnD, Amount: money.New(mustCPInt64(t, f[8]), "USD")},
		{AccountID: "l3", Date: txnD, Amount: money.New(mustCPInt64(t, f[10]), "USD")},
	}
	want := mustCPInt64(t, f[14])
	if got := NetWorthMinorAt(accounts, txns, snaps, qD); got != want {
		t.Fatalf("NetWorthMinorAt = %d, want %d (fields=%v)", got, want, f)
	}
}

func TestCheckpointsMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "checkpoints.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	counts := map[string]int{}
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 16 {
			t.Fatalf("checkpoints.tsv line has %d fields, want 16", len(fields))
		}
		counts[fields[0]]++
		switch fields[0] {
		case "0":
			checkSeriesVector(t, fields)
		case "1":
			checkNetWorthVector(t, fields)
		default:
			t.Fatalf("unknown kind %q", fields[0])
		}
	}
	if counts["0"] < 300 || counts["1"] < 300 {
		t.Fatalf("insufficient vector counts: %v", counts)
	}
}
