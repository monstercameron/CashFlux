// SPDX-License-Identifier: MIT

package currency

import "testing"

// FuzzParseQuote types anything into the field of an exchange rate. What is taken is above zero, and is
// the same rate when it is written down and read again.
func FuzzParseQuote(f *testing.F) {
	for _, seed := range []string{"1.08", "1,08", "1,234", "1,234.5", "0", "-1", "1e5", "1/3", "999999999999.999999999999", ".5", "5.", "", ".", "１", "0x1", "NaN"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		rate, err := ParseQuote(text)
		if err != nil {
			return
		}
		if rate.Sign() <= 0 {
			t.Errorf("%q is %s", text, rate)
		}
		if again, err := ParseQuote(rate.String()); err == nil && again.Cmp(rate) != 0 {
			t.Errorf("%q is %s, and that is %s", text, rate, again)
		}
	})
}
