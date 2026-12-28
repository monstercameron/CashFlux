// SPDX-License-Identifier: MIT

package design

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
)

// The rule for commas, for amounts in dollars (2 decimals), dinars (3), yen (0) and for shares (8).
func TestHowACommaIsRead(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en") })
	reads := func(number string) kit.Text { return kit.Msg("web.form.reads", i18n.Str("number", number)) }
	thousand := func(number, other, way string) kit.Text {
		return kit.Msg("web.form.readsThousand", i18n.Str("number", number), i18n.Str("other", other), i18n.Str("way", way))
	}
	for _, c := range []struct {
		text   string
		places int
		as     string // without commas; "" is refused
		note   kit.Text
		es     bool // whether Spanish refuses it
	}{
		{"12,50", 2, "12.5", reads("12.5"), false}, {"0,5", 2, "0.5", reads("0.5"), false}, {"1.234,56", 2, "1234.56", reads("1234.56"), false}, {"1234,56", 2, "1234.56", reads("1234.56"), false},
		{"1,250", 2, "1250", kit.Text{}, false}, {"1,250.75", 2, "1250.75", kit.Text{}, false}, {"1,234,567", 2, "1234567", kit.Text{}, false}, {"1250", 2, "1250", kit.Text{}, false},
		{"0,125", 2, "", kit.Text{}, false}, {"1.250", 2, "", kit.Text{}, false}, {"1,2,3", 2, "", kit.Text{}, false}, {"12.34,56", 2, "", kit.Text{}, false},
		{"1,250", 0, "1250", kit.Text{}, false}, {"12,50", 0, "", kit.Text{}, false},
		{"1,250", 3, "1250", thousand("1250", "1.250", "01,250"), true}, {"01,250", 3, "1.25", reads("1.25"), false}, {"0,125", 3, "0.125", reads("0.125"), false}, {"1.250", 3, "1.25", kit.Text{}, false},
		{"1,250", 8, "1250", thousand("1250", "1.250", "01,250"), true}, {"1,25", 8, "1.25", reads("1.25"), false}, {"1,2345", 8, "1.2345", reads("1.2345"), false}, {"1,250.5", 8, "1250.5", kit.Text{}, false},
	} {
		for _, language := range []string{"en", "es"} {
			SetLanguage(language)
			value, wrong := readDecimal(c.text, c.places)
			if refuse := c.as == "" || language == "es" && c.es; refuse != !wrong.Zero() {
				t.Errorf("%q with %d decimals in %s: %d, %+v", c.text, c.places, language, value, wrong)
			}
			if !wrong.Zero() {
				continue
			}
			as := plain(value, c.places)
			if note := commaNote(c.text, as, c.places); as != c.as || !reflect.DeepEqual(note, c.note) {
				t.Errorf("%q with %d decimals in %s is read as %s with the note %+v, want %s and %+v", c.text, c.places, language, as, note, c.as, c.note)
			}
		}
	}
}

// Whichever way a person writes a number, with a point or a comma before the decimals and with or without
// something between the thousands, it is read as that number, or refused, or the field says how it was read.
func TestNoNumberIsMisreadWithoutAWord(t *testing.T) {
	t.Cleanup(func() { SetLanguage("en") })
	random := rand.New(rand.NewPCG(6, 8))
	refused, noted, wrongly := 0, 0, 0
	for range 40_000 {
		places := []int{0, 2, 3, 8}[random.IntN(4)]
		value := random.Int64N([]int64{100, 10_000, 10_000_000, 1_000_000_000_000}[random.IntN(4)])
		american := plain(value, places)
		if random.IntN(2) == 0 {
			american = money.FormatMinor(value, places)
		}
		if random.IntN(2) == 0 {
			american = money.Group(american)
		}
		trade := strings.NewReplacer(",", ".", ".", ",")
		for _, text := range []string{american, trade.Replace(american)} {
			for _, language := range []string{"en", "es"} {
				SetLanguage(language)
				got, wrong := readDecimal(text, places)
				switch {
				case !wrong.Zero():
					refused++
				case !commaNote(text, plain(got, places), places).Zero():
					if noted++; got != value {
						wrongly++
					}
				case got != value:
					t.Fatalf("%q with %d decimals in %s stands for %s and was read as %s without a word", text, places, language, plain(value, places), plain(got, places))
				}
			}
		}
	}
	if refused < 1000 || noted < 1000 || wrongly == 0 {
		t.Errorf("%d refused, %d with a note, %d of them meant otherwise: the texts are too tame", refused, noted, wrongly)
	}
}

func plain(value int64, places int) string {
	return strings.ReplaceAll(writeDecimal(value, places), ",", "")
}
