// SPDX-License-Identifier: MIT

package currency

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Going to another main currency and back gives the same rates, to the last digit.
func TestThereAndBack(t *testing.T) {
	rates := make(map[string]money.Rate)
	for code, text := range map[string]string{"EUR": "1.08", "GBP": "1.27", "JPY": "0.0066", "XXA": "123456789012.123456789012", "XXB": "0.000000000001"} {
		rate, err := money.ParseRate(text)
		if err != nil {
			t.Fatal(err)
		}
		rates[code] = rate
	}
	for code, worth := range rates {
		then, err := Rebase("USD", rates, code, worth)
		if err != nil {
			t.Fatal(err)
		}
		if _, itself := then[code]; itself || len(then) != len(rates) {
			t.Errorf("%s: the rates are %v", code, then)
		}
		back, err := Rebase(code, then, "USD", then["USD"])
		if err != nil || len(back) != len(rates) {
			t.Fatalf("%v, %v", back, err)
		}
		for each, after := range back {
			if was := rates[each]; after.Cmp(was) != 0 || after.String() != was.String() {
				t.Errorf("by way of %s, %s went from %v to %v", code, each, was, after)
			}
		}
	}
}

func TestRebaseWithoutRates(t *testing.T) {
	two, err := money.NewRate(2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Rebase("USD", nil, "EUR", two); err != nil || len(got) != 1 || got["USD"].String() != "0.5" {
		t.Errorf("%v, %v", got, err)
	}
	if _, err := Rebase("USD", nil, "EUR", money.Rate{}); !errors.Is(err, money.ErrDivisionByZero) {
		t.Errorf("a currency worth nothing: %v", err)
	}
}

// The file is written by formal/lean/generate/MainCurrency.lean, whose definitions are the ones the
// properties are proved about.
func TestRebaseMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "main-currency.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 600 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, line := range lines {
		var rates [4]money.Rate
		for i, text := range strings.Split(strings.TrimRight(line, "\r"), "\t") {
			if rates[i], err = money.ParseRate(text); err != nil {
				t.Fatalf("%s: %v", text, err)
			}
		}
		got, err := Rebase("AAA", map[string]money.Rate{"BBB": rates[0], "CCC": rates[1]}, "CCC", rates[1])
		if err != nil || len(got) != 2 {
			t.Fatalf("%s: %v, %v", line, got, err)
		}
		if got["AAA"].Cmp(rates[3]) != 0 || got["BBB"].Cmp(rates[2]) != 0 {
			t.Errorf("%s: got %v and %v", line, got["BBB"], got["AAA"])
		}
	}
}
