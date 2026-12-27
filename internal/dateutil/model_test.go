// SPDX-License-Identifier: MIT

package dateutil

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDateutilMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "net-worth-change.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	checked := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		f := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(f) != 16 {
			t.Fatalf("net-worth-change.tsv line has %d fields, want 16", len(f))
		}
		if f[0] != "2" {
			continue
		}
		a, err := ParseDate(f[1])
		if err != nil {
			t.Fatal(err)
		}
		offset, err := strconv.Atoi(f[2])
		if err != nil {
			t.Fatal(err)
		}
		ws, err := strconv.Atoi(f[3])
		if err != nil {
			t.Fatal(err)
		}
		startDay, err := strconv.Atoi(f[4])
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseDate(f[5])
		if err != nil {
			t.Fatal(err)
		}
		wantDays, err := strconv.Atoi(f[10])
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatDate(AddMonthsClamped(a, offset)); got != f[6] {
			t.Fatalf("AddMonthsClamped(%s, %d) = %s, want %s", f[1], offset, got, f[6])
		}
		if got := FormatDate(WeekStart(a, time.Weekday(ws))); got != f[7] {
			t.Fatalf("WeekStart(%s, %d) = %s, want %s", f[1], ws, got, f[7])
		}
		fs, fe := FiscalMonthRange(a, startDay)
		if FormatDate(fs) != f[8] || FormatDate(fe) != f[9] {
			t.Fatalf("FiscalMonthRange(%s, %d) = [%s, %s), want [%s, %s)", f[1], startDay, FormatDate(fs), FormatDate(fe), f[8], f[9])
		}
		if got := DaysBetween(a, b); got != wantDays {
			t.Fatalf("DaysBetween(%s, %s) = %d, want %d", f[1], f[5], got, wantDays)
		}
		if got := FormatDate(NextMonthlyDue(a, startDay)); got != f[11] {
			t.Fatalf("NextMonthlyDue(%s, %d) = %s, want %s", f[1], startDay, got, f[11])
		}
		checked++
	}
	if checked < 400 {
		t.Fatalf("checked only %d dateutil vectors, want >= 400", checked)
	}
}
