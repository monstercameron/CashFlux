// SPDX-License-Identifier: MIT

package currency

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestConvertMatchesTheProvedModel(t *testing.T) {
	codes := [5]string{"JPY", "EUR", "GBP", "KWD", "USD"}
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "currency-convert.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 11 {
			t.Fatalf("currency-convert.tsv line %d has %d fields, want 11", lines+1, len(fields))
		}
		var v [11]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}
		fromCode, toCode := codes[v[0]], codes[v[1]]
		fromRate, err := money.NewRate(v[2], v[3])
		if err != nil {
			t.Fatal(err)
		}
		toRate, err := money.NewRate(v[4], v[5])
		if err != nil {
			t.Fatal(err)
		}
		wRate, err := money.NewRate(v[6], v[7])
		if err != nil {
			t.Fatal(err)
		}
		amount, want, wantRebased := v[8], v[9], v[10]

		table := map[string]money.Rate{}
		if fromCode != "USD" {
			table[fromCode] = fromRate
		}
		if toCode != "USD" {
			table[toCode] = toRate
		}
		rates := Rates{Base: "USD", Rates: table}
		got, err := ConvertBetween(amount, fromCode, toCode, rates)
		if err != nil || got != want {
			t.Fatalf("line %d: ConvertBetween(%d, %s, %s) = (%d, %v), want %d", lines+1, amount, fromCode, toCode, got, err, want)
		}

		// Verify base-currency invariance after Rebase to CHF with rate wRate.
		rebasedTable, err := Rebase("USD", table, "CHF", wRate)
		if err != nil {
			t.Fatalf("line %d: Rebase: %v", lines+1, err)
		}
		rebasedRates := Rates{Base: "CHF", Rates: rebasedTable}
		gotRebased, err := ConvertBetween(amount, fromCode, toCode, rebasedRates)
		if err != nil || gotRebased != wantRebased || gotRebased != want {
			t.Fatalf("line %d: rebased ConvertBetween(%d, %s, %s) = (%d, %v), want %d (direct %d)", lines+1, amount, fromCode, toCode, gotRebased, err, wantRebased, want)
		}
	}
	if lines < 1000 {
		t.Fatalf("currency-convert.tsv has only %d lines, want >= 1000", lines)
	}
}
