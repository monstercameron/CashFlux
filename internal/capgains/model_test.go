// SPDX-License-Identifier: MIT

package capgains

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGatherMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "capgains_gather.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	testBooks := Books{
		Rates: currency.Rates{
			Base: "USD",
			Rates: currency.Quotes(map[string]float64{
				"EUR": 1.5,
				"GBP": 1.27,
				"JPY": 0.007,
				"KWD": 3.25,
			}),
		},
		Accounts: map[string]string{
			"dollars": "USD",
			"euros":   "EUR",
		},
	}
	from, until := year2026()
	baseDay := d(2026, time.June, 15)

	checked := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		checked++
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 10 {
			t.Fatalf("line %d: got %d fields, want 10", checked, len(fields))
		}
		var raws []domain.RealizedSale
		if fields[0] != "" {
			for i, item := range strings.Split(fields[0], ";") {
				p := strings.Split(item, ":")
				if len(p) != 6 {
					t.Fatalf("line %d: bad raw sale %q", checked, item)
				}
				known := p[0] == "1"
				cur := p[1]
				costUnk := p[2] == "1"
				proc := cgI64(t, p[3])
				gain := cgI64(t, p[4])
				longG := cgI64(t, p[5])
				// Use same date with ascending IDs ("s00", "s01", ...) so Gather's sort preserves order.
				rs := domain.RealizedSale{
					ID:                 fmt.Sprintf("s%02d", i),
					AccountID:          "dollars",
					Date:               baseDay,
					Currency:           cur,
					CostUnknown:        costUnk,
					ProceedsMinor:      proc,
					BasisMinor:         proc - gain,
					GainMinor:          gain,
					LongTermGainMinor:  longG,
					ShortTermGainMinor: gain - longG,
				}
				if !known {
					// Empty sale currency on a foreign-currency account yields CurrencyUnclear.
					rs.Currency = ""
					rs.AccountID = "euros"
				}
				raws = append(raws, rs)
			}
		}

		got, err := Gather(raws, testBooks, from, until)
		if err != nil {
			t.Fatalf("line %d: Gather: %v", checked, err)
		}
		wantShort := cgI64(t, fields[1])
		wantLong := cgI64(t, fields[2])
		wantNet := cgI64(t, fields[3])
		wantProc := cgI64(t, fields[4])
		wantBasis := cgI64(t, fields[5])
		wantNoCost := cgInt(t, fields[6])
		wantUnclear := cgInt(t, fields[7])
		var wantMissing []string
		if fields[8] != "" {
			wantMissing = strings.Split(fields[8], ",")
		}
		if got.ShortTermMinor != wantShort || got.LongTermMinor != wantLong ||
			got.NetMinor != wantNet || got.ProceedsMinor != wantProc ||
			got.BasisMinor != wantBasis || got.NoCost != wantNoCost ||
			got.Unclear != wantUnclear || !slices.Equal(got.Missing, wantMissing) {
			t.Fatalf("line %d: Gather summary = %+v, want short=%d long=%d net=%d proc=%d basis=%d noCost=%d unclear=%d missing=%v",
				checked, got, wantShort, wantLong, wantNet, wantProc, wantBasis, wantNoCost, wantUnclear, wantMissing)
		}
		if got.ShortTermMinor+got.LongTermMinor != got.NetMinor {
			t.Fatalf("line %d: short+long != net (%d+%d != %d)", checked, got.ShortTermMinor, got.LongTermMinor, got.NetMinor)
		}
		if got.ProceedsMinor-got.BasisMinor != got.NetMinor {
			t.Fatalf("line %d: proceeds-basis != net (%d-%d != %d)", checked, got.ProceedsMinor, got.BasisMinor, got.NetMinor)
		}

		var wantSales []string
		if fields[9] != "" {
			wantSales = strings.Split(fields[9], ";")
		}
		if len(got.Sales) != len(wantSales) {
			t.Fatalf("line %d: len(Sales)=%d, want %d", checked, len(got.Sales), len(wantSales))
		}
		for i, ws := range wantSales {
			p := strings.Split(ws, ":")
			s := got.Sales[i]
			cur := p[1]
			if string(s.Left) != p[0] || s.Currency != cur ||
				s.Received != money.New(cgI64(t, p[2]), cur) ||
				s.Cost != money.New(cgI64(t, p[3]), cur) ||
				s.Gain != money.New(cgI64(t, p[4]), cur) ||
				s.Short != money.New(cgI64(t, p[5]), cur) ||
				s.Long != money.New(cgI64(t, p[6]), cur) {
				t.Fatalf("line %d: sale[%d] = %+v, want %s", checked, i, s, ws)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 500 {
		t.Fatalf("checked only %d capgains vectors, want >= 500", checked)
	}
}

func cgI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func cgInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}
