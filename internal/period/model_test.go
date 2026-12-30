// SPDX-License-Identifier: MIT

package period

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

func modelResolution(code int) Resolution {
	switch code {
	case 0:
		return Week
	case 1:
		return Month
	case 2:
		return Quarter
	default:
		return Year
	}
}

func TestPeriodMatchesTheProvedModel(t *testing.T) {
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
		if f[0] != "3" {
			continue
		}
		rc, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatal(err)
		}
		ws, err := strconv.Atoi(f[2])
		if err != nil {
			t.Fatal(err)
		}
		fromDate, err := dateutil.ParseDate(f[3])
		if err != nil {
			t.Fatal(err)
		}
		toDate, err := dateutil.ParseDate(f[4])
		if err != nil {
			t.Fatal(err)
		}
		delta, err := strconv.Atoi(f[5])
		if err != nil {
			t.Fatal(err)
		}
		res := modelResolution(rc)
		wday := time.Weekday(ws)

		tr := Truncate(res, fromDate, wday)
		if dateutil.FormatDate(tr) != f[6] {
			t.Fatalf("Truncate(%s, %s, %d) = %s, want %s", res, f[3], ws, dateutil.FormatDate(tr), f[6])
		}
		st := Step(res, tr, delta)
		if dateutil.FormatDate(st) != f[7] {
			t.Fatalf("Step(%s, %s, %d) = %s, want %s", res, f[6], delta, dateutil.FormatDate(st), f[7])
		}
		rs, re := Range(res, fromDate, toDate, wday)
		if dateutil.FormatDate(rs) != f[8] || dateutil.FormatDate(re) != f[9] {
			t.Fatalf("Range(%s, %s, %s, %d) = [%s, %s), want [%s, %s)", res, f[3], f[4], ws, dateutil.FormatDate(rs), dateutil.FormatDate(re), f[8], f[9])
		}
		checked++
	}
	if checked < 400 {
		t.Fatalf("checked only %d period vectors, want >= 400", checked)
	}
}
