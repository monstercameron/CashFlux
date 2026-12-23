// SPDX-License-Identifier: MIT

package i18n

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every amount that follows the main currency has words of its own in the list of what will change.
func TestEveryAmountInTheMainCurrencyHasWords(t *testing.T) {
	const start = "settings.baseAmount."
	kind := regexp.MustCompile(`(?m)^\t\w+\s+Kind = "(\w+)"`)
	want := map[string]bool{}
	for _, name := range []string{"mainmoney.go", "records.go"} {
		code, err := os.ReadFile("../mainmoney/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range kind.FindAllStringSubmatch(string(code), -1) {
			want[start+match[1]] = true
		}
	}
	if len(want) < 24 {
		t.Fatalf("found only %d kinds", len(want))
	}
	for key := range want {
		if english[key] == "" {
			t.Errorf("%s has no words", key)
		}
	}
	for key := range baseCurrencyKeys {
		if strings.HasPrefix(key, start) && !want[key] {
			t.Errorf("nothing uses %s", key)
		}
	}
}
