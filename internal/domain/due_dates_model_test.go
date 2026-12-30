// SPDX-License-Identifier: MIT

package domain

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestDueDatesMatchTheProvedModel verifies Recurring.DueDates, Recurring.Advance, and split-period
// equality against every kind-3 vector generated from formal/lean/CashFlux/Coming.lean.
func TestDueDatesMatchTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "coming.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	parseDay := func(s string) time.Time {
		t.Helper()
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatalf("parse date %q: %v", s, err)
		}
		return d
	}

	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if f[0] != "3" {
			continue
		}
		if len(f) != 13 {
			t.Fatalf("line %d: got %d fields, want 13", lineNo, len(f))
		}
		cad := RecurringCadence(f[1])
		nextDue := parseDay(f[2])
		dueDay, err := strconv.Atoi(f[3])
		if err != nil {
			t.Fatalf("line %d: dueDay: %v", lineNo, err)
		}
		from, mid, until := parseDay(f[4]), parseDay(f[5]), parseDay(f[6])
		wantAdv1 := parseDay(f[7])
		wantAdv1DD, err := strconv.Atoi(f[8])
		if err != nil {
			t.Fatalf("line %d: wantAdv1DD: %v", lineNo, err)
		}
		wantAdv2 := parseDay(f[9])
		var wantDates []time.Time
		if f[10] != "" {
			for _, ds := range strings.Split(f[10], ",") {
				wantDates = append(wantDates, parseDay(ds))
			}
		}

		var days MonthDays
		for i, text := range f[11:] {
			if days[i], err = strconv.Atoi(text); err != nil {
				t.Fatalf("line %d: monthDays: %v", lineNo, err)
			}
		}

		r := Recurring{ID: "r", Cadence: cad, NextDue: nextDue, DueDay: dueDay, MonthDays: days}
		a1 := r.Advance()
		a2 := a1.Advance()
		if !a1.NextDue.Equal(wantAdv1) || a1.DueDay != wantAdv1DD || !a2.NextDue.Equal(wantAdv2) {
			t.Fatalf("line %d (%s from %s dd=%d): adv1=(%s, dd=%d) adv2=%s, want (%s, dd=%d) %s",
				lineNo, cad, f[2], dueDay,
				a1.NextDue.Format("2006-01-02"), a1.DueDay, a2.NextDue.Format("2006-01-02"),
				f[7], wantAdv1DD, f[9])
		}

		got := r.DueDates(from, until)
		if !slices.EqualFunc(got, wantDates, time.Time.Equal) {
			t.Fatalf("line %d (%s %s..%s): DueDates = %v, want %v", lineNo, cad, f[4], f[6], got, wantDates)
		}

		// Two halves of a period give the exact same due dates as the whole.
		firstHalf := r.DueDates(from, mid)
		secondHalf := r.DueDates(mid.AddDate(0, 0, 1), until)
		joined := append(slices.Clone(firstHalf), secondHalf...)
		if !slices.EqualFunc(joined, got, time.Time.Equal) {
			t.Fatalf("line %d (%s): split at %s gave %v, whole gave %v", lineNo, cad, f[5], joined, got)
		}
		checked++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 200 {
		t.Fatalf("checked only %d due-date vectors, want >= 200", checked)
	}
}
