// SPDX-License-Identifier: MIT

package design

import (
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/currency"
)

func TestReadAmount(t *testing.T) {
	for _, c := range []struct {
		text, code string
		want       int64
	}{
		{"1,234.5", "USD", 123450}, {"1234.50", "USD", 123450}, {" $1,234.50 ", "USD", 123450}, {"$ 5", "USD", 500},
		{"USD 5", "USD", 500}, {".5", "USD", 50}, {"5.", "USD", 500}, {"0", "USD", 0}, {"-12", "USD", -1200},
		{"\u221212.5", "USD", -1250}, {"\u2212\u2060$1,234.50", "USD", -123450}, {"-$12", "USD", -1200}, {"$-12", "USD", -1200}, {"1,234,567", "USD", 123456700},
		{"5000", "JPY", 5000}, {"¥5,000", "JPY", 5000}, {"$5", "CAD", 500}, {"CA$5", "CAD", 500}, {"CHF 5", "CHF", 500},
		{"12+8.50", "USD", 2050}, {"$20 - $3.50", "USD", 1650}, {"5 - 8", "USD", -300}, {"+5", "USD", 500}, {"1,000 + 1 + 2", "JPY", 1003},
		{"92233720368547758.07 - 92233720368547758.08", "USD", -1},
		{"1,5", "USD", 150}, {"1,50", "USD", 150}, {"1.234,50", "USD", 123450}, {"-0,5", "USD", -50}, {"1+1,5", "USD", 250}, {"$12,50", "USD", 1250},
		{"0,500", "KWD", 500}, {"1,234", "KWD", 1234000}, {"01,234", "KWD", 1234}, {"1,234", "JPY", 1234}, {"1,234", "USD", 123400},
	} {
		if got, wrong := readAmount(c.text, c.code); !wrong.Zero() || got != c.want {
			t.Errorf("%q in %s: got %d %+v, want %d", c.text, c.code, got, wrong, c.want)
		}
	}
}

// What could mean two amounts must not be guessed at without a word.
func TestReadAmountRefuses(t *testing.T) {
	const number, commas, decimals, whole, large = "web.form.number", "web.form.commas", "web.form.decimals", "web.form.whole", "web.form.tooLarge"
	for _, c := range []struct{ text, code, want string }{
		{"12.34,50", "USD", commas}, {"1,2,3", "USD", commas}, {"12,34,567", "USD", commas},
		{",500", "USD", commas}, {"1234,567", "USD", decimals}, {"1,234,", "USD", commas}, {"1.234", "USD", decimals},
		{"1.2.3", "USD", number}, {"12.5", "JPY", whole}, {"abc", "USD", number}, {"1.abc", "USD", number}, {"€5", "USD", number},
		{"--5", "USD", number}, {"-", "USD", number}, {"1e5", "USD", number}, {"$", "USD", number}, {"99999999999999999999", "USD", large},
		{"92233720368547758.07+0.01", "USD", large}, {"12+", "USD", number}, {"++5", "USD", number}, {"2026-03-01", "USD", number}, {"1,5", "JPY", whole},
		{"0,125", "USD", decimals}, {"-0,125", "USD", decimals}, {"01,234", "USD", decimals}, {"10 + 0,125", "USD", decimals}, {"10 - 0,125", "USD", decimals},
	} {
		if _, wrong := readAmount(c.text, c.code); !reflect.DeepEqual(wrong, kit.Msg(c.want, argsOf(c.want, currency.Decimals(c.code))...)) {
			t.Errorf("%q in %s: got %+v, want %s", c.text, c.code, wrong, c.want)
		}
	}
}

func argsOf(key string, decimals int) []i18n.Arg {
	switch key {
	case "web.form.number", "web.form.commas":
		return []i18n.Arg{example(decimals)}
	case "web.form.decimals":
		return []i18n.Arg{i18n.Int("count", decimals)}
	}
	return nil
}

func TestPercentAndWhole(t *testing.T) {
	for text, want := range map[string]int64{"4.25": 425, "4.25%": 425, "5": 500, " 0.5 % ": 50, "-10": -1000} {
		if got, wrong := readPercent(text); !wrong.Zero() || got != want {
			t.Errorf("%q: got %d %+v, want %d", text, got, wrong, want)
		}
	}
	for number, want := range map[int64]string{425: "4.25", 500: "5", 50: "0.5", 10000: "100", 0: "0", -5: "-0.05"} {
		if got := writePercent(number); got != want {
			t.Errorf("%d: got %q, want %q", number, got, want)
		}
	}
	if _, wrong := readPercent("0,125%"); !reflect.DeepEqual(wrong, kit.Msg("web.form.decimals", i18n.Int("count", 2))) {
		t.Errorf("readPercent(0,125%%): got %+v, want web.form.decimals", wrong)
	}
	if _, wrong := readWhole("1.5"); wrong.Zero() {
		t.Error("1.5 is not a whole number")
	}
	if _, wrong := readWhole("0,125"); !reflect.DeepEqual(wrong, kit.Msg("web.form.whole")) {
		t.Errorf("readWhole(0,125): got %+v, want web.form.whole", wrong)
	}
}

func FuzzAmountRoundTrip(f *testing.F) {
	f.Add(int64(0), 0)
	f.Add(int64(-1), 1)
	f.Add(int64(math.MinInt64), 2)
	f.Add(int64(math.MaxInt64), 3)
	codes := append(currency.Codes(), "XYZ")
	f.Fuzz(func(t *testing.T, amount int64, pick int) {
		code := codes[uint(pick)%uint(len(codes))]
		text := writeAmount(amount, code)
		for _, typed := range []string{text, currency.Symbol(code) + text, code + " " + text} {
			if got, wrong := readAmount(typed, code); !wrong.Zero() || got != amount {
				t.Errorf("%q in %s: got %d %+v, want %d", typed, code, got, wrong, amount)
			}
		}
		if got, wrong := readPercent(writePercent(amount)); !wrong.Zero() || got != amount {
			t.Errorf("%d hundredths of a percent came back as %d", amount, got)
		}
	})
}

// Whatever is typed, an amount that is accepted is written back as the same amount.
func FuzzReadAmount(f *testing.F) {
	for _, text := range []string{"1,234.5", "$1", "-¥5", "1.234,50", "", "+.5", ",", "CA$CA$1"} {
		f.Add(text, 3)
	}
	codes := currency.Codes()
	f.Fuzz(func(t *testing.T, text string, pick int) {
		code := codes[uint(pick)%uint(len(codes))]
		amount, wrong := readAmount(text, code)
		if !wrong.Zero() {
			return
		}
		if again, wrong := readAmount(writeAmount(amount, code), code); !wrong.Zero() || again != amount {
			t.Errorf("%q was read as %d and then as %d", text, amount, again)
		}
	})
}

// In Spanish a comma can stand before the decimals. What only one amount can be is that amount, in both ways of
// writing, and the rest is refused as in English.
func TestReadAmountInSpanish(t *testing.T) {
	SetLanguage("es")
	t.Cleanup(func() { SetLanguage("en") })
	for text, want := range map[string]int64{
		"12,50": 1250, "12,5": 1250, "1234,56": 123456, "1.234,56": 123456, "$1.234,56": 123456, "\u221212,50": -1250, "12,50+3,20": 1570, "0,125 + 1": -1,
		"1,234.56": 123456, "12.50": 1250, "1,234": 123400, "1,234,567": 123456700, "1.234": -1, "12.34,56": -1, "1,2,3": -1, "12,": -1,
	} {
		got, wrong := readAmount(text, "USD")
		if want == -1 && !wrong.Zero() || wrong.Zero() && got == want {
			continue
		}
		t.Errorf("%q: %d, %+v, want %d", text, got, wrong, want)
	}
	if got, wrong := readPercent("4,25 %"); !wrong.Zero() || got != 425 {
		t.Errorf("a percentage: %d, %+v", got, wrong)
	}
	// A share has eight decimals, so 1,234 can be one and a bit or a thousand.
	if _, wrong := readDecimal("1,234", 8); wrong.Zero() {
		t.Error("1,234 shares were guessed at")
	}
	if got, wrong := readDecimal("1,25", 8); !wrong.Zero() || got != 125_000_000 {
		t.Errorf("1,25 shares: %d, %+v", got, wrong)
	}
	// What a field writes it can read again.
	for _, places := range []int{0, 2, 8} {
		for _, value := range []int64{0, 5, 1234, 123400, 123_400_000_000, 123_456_789_012} {
			if got, wrong := readDecimal(writeDecimal(value, places), places); !wrong.Zero() || got != value {
				t.Errorf("%q with %d decimals is read as %d, %+v", writeDecimal(value, places), places, got, wrong)
			}
		}
	}
	for _, code := range []string{"USD", "JPY", "KWD"} {
		if got, wrong := readAmount(writeAmount(1_234_000, code), code); !wrong.Zero() || got != 1_234_000 {
			t.Errorf("%q is read as %d, %+v", writeAmount(1_234_000, code), got, wrong)
		}
	}
}

func TestExampleCapsTrailingZeros(t *testing.T) {
	for decimals, want := range map[int]string{0: "1234", 1: "1234.5", 2: "1234.50", 3: "1234.50", 6: "1234.50", 8: "1234.50"} {
		if got := example(decimals); !reflect.DeepEqual(got, i18n.Str("example", want)) {
			t.Errorf("example(%d) = %+v, want %q", decimals, got, want)
		}
	}
}
