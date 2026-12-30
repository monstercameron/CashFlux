// SPDX-License-Identifier: MIT

package nwchange

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func mustNWInt64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func mustNWInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func mustNWDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := dateutil.ParseDate(s)
	if err != nil {
		t.Fatalf("parse date %q: %v", s, err)
	}
	return d
}

func checkChangeVector(t *testing.T, f []string) {
	t.Helper()
	c := Change{
		Known:      f[1] == "1",
		StartMinor: mustNWInt64(t, f[2]),
		EndMinor:   mustNWInt64(t, f[3]),
	}
	wantDeltaOK := f[4] == "1"
	wantDelta := mustNWInt64(t, f[5])
	gotDelta, err := c.DeltaMinorChecked()
	if !wantDeltaOK {
		if !errors.Is(err, ErrUnknownChange) {
			t.Fatalf("DeltaMinorChecked(%+v) err = %v, want ErrUnknownChange", c, err)
		}
	} else if err != nil || gotDelta != wantDelta {
		t.Fatalf("DeltaMinorChecked(%+v) = (%d, %v), want (%d, nil)", c, gotDelta, err, wantDelta)
	}

	wantPCErr := f[6] == "1"
	wantPCOK := f[7] == "1"
	wantPC := mustNWInt64(t, f[8])
	gotPC, gotOK, err := c.PercentChangeChecked()
	if wantPCErr {
		if !errors.Is(err, ErrUnknownChange) || gotOK {
			t.Fatalf("PercentChangeChecked(%+v) = (%d, %v, %v), want ErrUnknownChange", c, gotPC, gotOK, err)
		}
		return
	}
	if err != nil || gotOK != wantPCOK || gotPC != wantPC {
		t.Fatalf("PercentChangeChecked(%+v) = (%d, %v, %v), want (%d, %v, nil)", c, gotPC, gotOK, err, wantPC, wantPCOK)
	}
}

func checkWindowVector(t *testing.T, f []string) {
	t.Helper()
	now := mustNWDate(t, f[1])
	n := mustNWInt(t, f[2])
	mtd := MonthToDate(now)
	if dateutil.FormatDate(mtd.Since) != f[3] || dateutil.FormatDate(mtd.Until) != f[4] {
		t.Fatalf("MonthToDate(%s) = [%s, %s), want [%s, %s)", f[1], dateutil.FormatDate(mtd.Since), dateutil.FormatDate(mtd.Until), f[3], f[4])
	}
	pm := PriorMonth(now)
	if dateutil.FormatDate(pm.Since) != f[5] || dateutil.FormatDate(pm.Until) != f[6] {
		t.Fatalf("PriorMonth(%s) = [%s, %s), want [%s, %s)", f[1], dateutil.FormatDate(pm.Since), dateutil.FormatDate(pm.Until), f[5], f[6])
	}
	mn := Months(now, n)
	if dateutil.FormatDate(mn.Since) != f[7] || dateutil.FormatDate(mn.Until) != f[8] {
		t.Fatalf("Months(%s, %d) = [%s, %s), want [%s, %s)", f[1], n, dateutil.FormatDate(mn.Since), dateutil.FormatDate(mn.Until), f[7], f[8])
	}
}

func TestNWChangeMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "net-worth-change.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	counts := map[string]int{}
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 16 {
			t.Fatalf("net-worth-change.tsv line has %d fields, want 16", len(fields))
		}
		counts[fields[0]]++
		switch fields[0] {
		case "0":
			checkChangeVector(t, fields)
		case "1":
			checkWindowVector(t, fields)
		}
	}
	if counts["0"] < 300 || counts["1"] < 300 {
		t.Fatalf("insufficient nwchange vector counts: %v", counts)
	}
}

func TestComputeTelescopesAndRejectsMissingRate(t *testing.T) {
	eur, err := money.NewRate(1125, 1000)
	if err != nil {
		t.Fatal(err)
	}
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{"EUR": eur}, TwoDecimals: nil}
	accounts := []domain.Account{
		{ID: "usd", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(100_00, "USD")},
		{ID: "eur", Class: domain.ClassAsset, Currency: "EUR", OpeningBalance: money.New(100_00, "EUR")},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "usd", Date: mustNWDate(t, "2026-05-15"), Amount: money.New(25_00, "USD")},
		{ID: "t2", AccountID: "eur", Date: mustNWDate(t, "2026-06-10"), Amount: money.New(-40_00, "EUR")},
	}
	now := mustNWDate(t, "2026-06-15")
	pm, err := Compute(accounts, txns, rates, PriorMonth(now))
	if err != nil {
		t.Fatal(err)
	}
	mtd, err := MonthToDateChange(accounts, txns, rates, now)
	if err != nil {
		t.Fatal(err)
	}
	two, err := Compute(accounts, txns, rates, Months(now, 2))
	if err != nil {
		t.Fatal(err)
	}
	dPM, err := pm.DeltaMinorChecked()
	if err != nil {
		t.Fatal(err)
	}
	dMTD, err := mtd.DeltaMinorChecked()
	if err != nil {
		t.Fatal(err)
	}
	dTwo, err := two.DeltaMinorChecked()
	if err != nil {
		t.Fatal(err)
	}
	if dPM+dMTD != dTwo {
		t.Fatalf("PriorMonth(%d) + MonthToDate(%d) != Months(2)(%d)", dPM, dMTD, dTwo)
	}
	missingRates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{}, TwoDecimals: nil}
	if ch, err := Compute(accounts, txns, missingRates, MonthToDate(now)); !errors.Is(err, currency.ErrUnknownRate) || ch.Known {
		t.Fatalf("missing rate = (%+v, %v), want Known=false and ErrUnknownRate", ch, err)
	}
}
