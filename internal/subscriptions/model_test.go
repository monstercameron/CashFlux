// SPDX-License-Identifier: MIT

package subscriptions

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSubscriptionsMatchTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "subscriptions.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	counts := map[string]int{}
	lineNo := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		switch fields[0] {
		case "0":
			checkSingleSubVector(t, lineNo, fields)
		case "1":
			checkShareSubVector(t, lineNo, fields)
		case "2":
			checkSummarySubVector(t, lineNo, fields)
		default:
			t.Fatalf("line %d: unknown vector kind %q", lineNo, fields[0])
		}
		counts[fields[0]]++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"0", "1", "2"} {
		if counts[k] < 180 {
			t.Fatalf("kind %s checked only %d vectors, want >= 180", k, counts[k])
		}
	}
}

func subI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func subInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func checkSingleSubVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 5 {
		t.Fatalf("line %d: kind 0 has %d fields, want 5", lineNo, len(f))
	}
	sub := Subscription{Name: "s", Cadence: Cadence(f[1]), Amount: subI64(t, f[2]), Currency: "USD"}
	gotM, err := sub.MonthlyAmountChecked()
	if err != nil {
		t.Fatalf("line %d: MonthlyAmountChecked(%+v): %v", lineNo, sub, err)
	}
	gotA, err := sub.AnnualAmountChecked()
	if err != nil {
		t.Fatalf("line %d: AnnualAmountChecked(%+v): %v", lineNo, sub, err)
	}
	wantM, wantA := subI64(t, f[3]), subI64(t, f[4])
	if gotM != wantM || gotA != wantA {
		t.Fatalf("line %d: %s(%d) got (monthly=%d, annual=%d), want (%d, %d)",
			lineNo, sub.Cadence, sub.Amount, gotM, gotA, wantM, wantA)
	}
}

func checkShareSubVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 7 {
		t.Fatalf("line %d: kind 1 has %d fields, want 7", lineNo, len(f))
	}
	part, total := subI64(t, f[1]), subI64(t, f[2])
	trailExp, trailMonths := subI64(t, f[3]), subInt(t, f[4])
	wantShare, wantSpend := subI64(t, f[5]), subI64(t, f[6])

	gotShare, err := SharePercentChecked(part, total)
	if err != nil || gotShare != wantShare {
		t.Fatalf("line %d: SharePercentChecked(%d, %d) = (%d, %v), want %d",
			lineNo, part, total, gotShare, err, wantShare)
	}
	gotSpend, err := SpendingSharePercentChecked(part, trailExp, trailMonths)
	if err != nil || gotSpend != wantSpend {
		t.Fatalf("line %d: SpendingSharePercentChecked(%d, %d, %d) = (%d, %v), want %d",
			lineNo, part, trailExp, trailMonths, gotSpend, err, wantSpend)
	}
}

func checkSummarySubVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	if len(f) != 14 {
		t.Fatalf("line %d: kind 2 has %d fields, want 14", lineNo, len(f))
	}
	var active, counted []Subscription
	selected := map[string]bool{}
	if f[1] != "" {
		items := strings.Split(f[1], ";")
		cMask := strings.Split(f[2], ",")
		sMask := strings.Split(f[3], ",")
		for i, item := range items {
			p := strings.Split(item, ":")
			sub := Subscription{Name: p[0], Cadence: Cadence(p[1]), Amount: subI64(t, p[2]), Currency: "USD"}
			active = append(active, sub)
			if cMask[i] == "1" {
				counted = append(counted, sub)
			}
			if sMask[i] == "1" {
				selected[sub.Name] = true
			}
		}
	}
	trailExp, trailMonths := subI64(t, f[4]), subInt(t, f[5])
	wantActiveM, wantCountedM := subI64(t, f[6]), subI64(t, f[7])
	wantCountedA, wantSelA := subI64(t, f[8]), subI64(t, f[9])

	gotActiveM, err := MonthlyTotalChecked(active)
	if err != nil || gotActiveM != wantActiveM {
		t.Fatalf("line %d: MonthlyTotalChecked(active) = (%d, %v), want %d", lineNo, gotActiveM, err, wantActiveM)
	}
	gotCountedM, err := MonthlyTotalChecked(counted)
	if err != nil || gotCountedM != wantCountedM {
		t.Fatalf("line %d: MonthlyTotalChecked(counted) = (%d, %v), want %d", lineNo, gotCountedM, err, wantCountedM)
	}
	gotCountedA, err := AnnualTotalChecked(counted)
	if err != nil || gotCountedA != wantCountedA {
		t.Fatalf("line %d: AnnualTotalChecked(counted) = (%d, %v), want %d", lineNo, gotCountedA, err, wantCountedA)
	}
	gotSelA, err := AnnualSavingsChecked(active, selected)
	if err != nil || gotSelA != wantSelA {
		t.Fatalf("line %d: AnnualSavingsChecked = (%d, %v), want %d", lineNo, gotSelA, err, wantSelA)
	}

	got, err := BuildFinancialSummary(active, counted, selected, trailExp, trailMonths)
	if err != nil {
		t.Fatalf("line %d: BuildFinancialSummary: %v", lineNo, err)
	}
	wantHasSp, wantSpPct := f[12] == "1", subI64(t, f[13])
	if got.ActiveMonthly != wantActiveM || got.CountedMonthly != wantCountedM ||
		got.CountedAnnual != wantCountedA || got.SelectedAnnual != wantSelA ||
		got.HasSpendingShare != wantHasSp || got.SpendingSharePercent != wantSpPct {
		t.Fatalf("line %d: BuildFinancialSummary = %+v, want active=%d counted=%d/%d sel=%d sp=(%v,%d)",
			lineNo, got, wantActiveM, wantCountedM, wantCountedA, wantSelA, wantHasSp, wantSpPct)
	}
	checkSubMap(t, lineNo, "MonthlyByName", got.MonthlyByName, f[10])
	checkSubMap(t, lineNo, "SharePercentByName", got.SharePercentByName, f[11])
}

func checkSubMap(t *testing.T, lineNo int, label string, got map[string]int64, spec string) {
	t.Helper()
	want := map[string]int64{}
	if spec != "" {
		for _, item := range strings.Split(spec, ";") {
			p := strings.Split(item, ":")
			want[p[0]] = subI64(t, p[1])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("line %d: %s len=%d (%v), want %d (%v)", lineNo, label, len(got), got, len(want), want)
	}
	for k, wv := range want {
		if gv, ok := got[k]; !ok || gv != wv {
			t.Fatalf("line %d: %s[%q] = (%d, %v), want %d", lineNo, label, k, gv, ok, wv)
		}
	}
}
