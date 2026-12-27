// SPDX-License-Identifier: MIT

package amountmath

import (
	"math"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestRead(t *testing.T) {
	const refused = math.MinInt64 + 1 // not an amount in any case below
	for _, tt := range []struct {
		text     string
		decimals int
		want     int64
	}{
		{"12.50", 2, 1250},
		{"12,50", 2, 1250},
		{"12,5", 2, 1250},
		{",50", 2, 50},
		{"12.", 2, 1200},
		{"1,234.56", 2, 123456},
		{"1.234,56", 2, 123456},
		{"1.234.567,89", 2, 123456789},
		{"1,234", 2, 123400},
		{"1,234,567", 2, 123456700},
		{"12,34,567.00", 2, 123456700},
		{"1 234,56", 2, 123456},
		{"1\u202f234,56 €", 2, 123456},
		{"1'234.50", 2, 123450},
		{"$1,234.50", 2, 123450},
		{"-$12.50", 2, -1250},
		{"$-12.50", 2, -1250},
		{"\u221212.50", 2, -1250},
		{"\u2212\u2060$12.50", 2, -1250},
		{"12.50-", 2, -1250},
		{"(12.50)", 2, -1250},
		{"($12,50)", 2, -1250},
		{"-12.50 DR", 2, -1250},
		{"12.50 cr", 2, 1250},
		{"-0.00", 2, 0},

		{"1,234", 0, 1234},
		{"1234.00", 0, 1234},
		{"12,500", 3, 12500000},
		{"0,500", 3, 500},
		{"12.500", 3, 12500},
		{"12,50", 3, 12500},
		{"1 234,500", 3, 1234500},
		{"1\u00a0234,500", 3, 1234500},
		{"1\u202f234,500", 3, 1234500},
		{"1'234,500", 3, 1234500},
		{"1\u2019234,500", 3, 1234500},
		{"\u2212\u20601 234,500", 3, -1234500},
		{"1 234,500", 2, refused},
		{"1'234,500", 2, refused},
		{"1 234,000", 0, refused},
		{"12 34,500", 3, refused},
		{"1.00", -1, refused},

		{"92233720368547758.07", 2, math.MaxInt64},
		{"-92233720368547758.08", 2, math.MinInt64},
		{"92233720368547758.08", 2, refused},
		{"1.234", 2, refused}, // a thousand, or too many decimals
		{"1.000", 2, refused},
		{"1,2,3", 2, refused},
		{"0,125", 2, refused},
		{"1.234.56", 2, refused},
		{"1,234 567", 2, refused},
		{"1234,567", 2, refused},
		{"12.345", 2, refused},
		{"--5", 2, refused},
		{"(-5)", 2, refused},
		{"5- CR", 2, refused},
		{"+5 DR", 2, refused},
		{"5-3", 2, refused},
		{"", 2, refused},
		{"$", 2, refused},
		{".", 2, refused},
		{"1e3", 2, refused},
		{"NaN", 2, refused},
		{strings.Repeat("1", 200), 2, refused},
	} {
		got, err := Read(tt.text, tt.decimals, Separators{})
		if tt.want == refused {
			if err == nil {
				t.Errorf("%q was read as %d", tt.text, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("%q with %d decimals = %d (%v), want %d", tt.text, tt.decimals, got, err, tt.want)
		}
	}
}

// A file that uses a decimal point does not turn 12,50 into 1250.
func TestReadWithKnownSeparators(t *testing.T) {
	dot, comma := Separators{Decimal: '.', Group: ','}, Separators{Decimal: ',', Group: '.'}
	for _, tt := range []struct {
		text string
		sep  Separators
		want int64 // -1 when refused
	}{
		{"1,234.50", dot, 123450},
		{"1,234", dot, 123400},
		{"12,50", dot, -1},
		{"1.234,50", dot, -1},
		{"1.234", comma, 123400},
		{"1.234,50", comma, 123450},
		{"12,50", comma, 1250},
		{"12.50", comma, -1},
		{"1 234,50", comma, 123450},
	} {
		got, err := Read(tt.text, 2, tt.sep)
		if tt.want < 0 && err == nil || tt.want >= 0 && (err != nil || got != tt.want) {
			t.Errorf("%q = %d (%v), want %d", tt.text, got, err, tt.want)
		}
	}
}

// What the app writes, Read reads back, in every currency precision and style.
func FuzzReadBackWhatIsWritten(f *testing.F) {
	f.Add(int64(0), 2)
	f.Add(int64(-1), 0)
	f.Add(int64(123456789), 3)
	f.Add(int64(math.MinInt64), 2)
	f.Fuzz(func(t *testing.T, amount int64, decimals int) {
		decimals = ((decimals % 4) + 4) % 4
		plain := money.FormatMinor(amount, decimals)
		grouped := money.Group(plain)
		swapped := strings.NewReplacer(",", ".", ".", ",").Replace(grouped)
		for text, sep := range map[string]Separators{
			plain:   {Decimal: '.', Group: ','},
			grouped: {Decimal: '.', Group: ','},
			swapped: {Decimal: ',', Group: '.'},
		} {
			if got, err := Read(text, decimals, sep); err != nil || got != amount {
				t.Fatalf("%q = %d (%v), want %d", text, got, err, amount)
			}
		}
	})
}
