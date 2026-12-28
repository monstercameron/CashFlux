// SPDX-License-Identifier: MIT

package quickline

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/duedate"
)

// It is Wednesday, March 18, 2026.
var now = time.Date(2026, 3, 18, 21, 0, 0, 0, time.FixedZone("west", -8*3600))

var known = Household{Codes: []string{"USD", "EUR", "JPY"}, Usual: "USD", Shop: func(name string) bool {
	return slices.Contains([]string{"euro car parts", "dollar tree", "bob evans"}, strings.ToLower(name))
}}

func said(r Reading) string {
	if r.Doubt != "" {
		return strings.TrimSpace("? " + string(r.Doubt) + " " + r.About + " " + strings.Join(r.Codes, ","))
	}
	out := []string{[]string{"", "-", "+"}[r.Way] + r.Number + r.Code, r.Payee}
	if !r.Day.IsZero() {
		out = append(out, r.Day.Format(time.DateOnly))
	}
	return strings.Join(out, " | ")
}

func TestRead(t *testing.T) {
	for line, want := range map[string]string{
		// As before.
		"": "? noAmount", "   ": "? noAmount", "nonsense": "? noAmount", "tomorrow": "? noAmount",
		"42 whole foods yesterday":          "42 | Whole Foods | 2026-03-17",
		"spent 40 at whole foods yesterday": "40 | Whole Foods | 2026-03-17",
		"received 20 from ACME":             "+20 | Received From Acme",
		"40 at Refund Center":               "40 | Refund Center",
		"refund 12.50 Target":               "+12.50 | Refund Target",
		"lunch 9 friday":                    "9 | Lunch | 2026-03-13",
		"5":                                 "5 | ",
		"1,200 rent;":                       "1,200 | Rent",
		"dentist $2,345.67":                 "2,345.67USD | Dentist",
		// A currency is that currency, however it is written.
		"¥5000 Fresh Market": "5000JPY | Fresh Market", "€12 Fresh Market": "12EUR | Fresh Market", "$20 Tokyo Metro": "20USD | Tokyo Metro",
		"12€ Fresh Market": "12EUR | Fresh Market", "12 € Fresh Market": "12EUR | Fresh Market", "€ 12 Fresh Market": "12EUR | Fresh Market",
		"12 EUR Fresh Market": "12EUR | Fresh Market", "12EUR Fresh Market": "12EUR | Fresh Market", "eur 12 Fresh Market": "12EUR | Fresh Market",
		"Fresh Market 12 euros": "12EUR | Fresh Market", "12 euro Fresh Market": "12EUR | Fresh Market", "5000 yen at Fresh Market yesterday": "5000JPY | Fresh Market | 2026-03-17",
		"20 US dollars Fresh Market": "20USD | Fresh Market", "20 bucks Fresh Market": "20USD | Fresh Market", "20 dólares Mercado": "20USD | Mercado",
		"12 Fresh Market EUR": "12EUR | Fresh Market", "12 Fresh Market in euros": "12EUR | Fresh Market", "12 Fresh Market €": "12EUR | Fresh Market",
		"US$20 Fresh Market": "20USD | Fresh Market", "1 dollar gum": "1USD | Gum", "20 dollar": "20USD | ",
		// One that is not here, or not clear, asks.
		"£20 Fresh Market": "? noSuch £", "20 GBP Fresh Market": "? noSuch GBP", "20 pounds Fresh Market": "? noSuch pounds", "CA$20 Cafe": "? noSuch CA$",
		"₹200 Cafe": "? noSuch ₹", "50¢ gum": "? noSuch ¢", "$20 CAD Cafe": "? noSuch $ CAD", "20 Cafe in francs": "? noSuch francs",
		"€20 USD Cafe": "? twoKinds € USD",
		"$5 + €5 Cafe": "? twoKinds $ €",
		// Words that are no currency.
		"20 Dollar Tree": "20 | Dollar Tree", "20 Euro Car Parts": "20 | Euro Car Parts", "20 Bob Evans": "20 | Bob Evans", "20 BOB Evans": "20 | Bob Evans",
		"20 Dollar General": "20 | Dollar General", "20 try thai": "20 | Try Thai", "20 all you can eat": "20 | All You Can Eat", "$20 Autodesk CAD": "20USD | Autodesk Cad",
		"5 won bet": "? noSuch won", "20 Yen Sushi yesterday": "20JPY | Sushi | 2026-03-17", "3 Pound Land": "? noSuch Pound", "6 krona Cafe": "? noSuch krona", "spent kr 5 at Kiosk": "? noSuch kr", "paid euro 5 Kiosk": "5EUR | Kiosk", "Cafe Euro 20": "20 | Cafe Euro", "won 20 at poker": "20 | Won At Poker",
		// The direction.
		"+20 Fresh Market": "+20 | Fresh Market", "-20 Fresh Market": "-20 | Fresh Market", "+€20 Bank": "+20EUR | Bank", "\u2212$20 Shop": "-20USD | Shop", "$-20 Shop": "-20USD | Shop",
		"-5 refund fee": "-5 | Refund Fee", "refund -5": "-5 | Refund", "+ 20 Fresh Market": "+20 | Fresh Market", "-€ 20 Shop": "-20EUR | Shop", "Shop -kr 20": "? noSuch kr", "- €20 Shop": "-20EUR | Shop", "+ Fresh Market 20": "20 | Fresh Market",
		// Numbers as in every amount field, which refuses some of them later.
		"12,50 Cafe": "12,50 | Cafe", "12+8.50 Cafe": "12+8.50 | Cafe", "12 + 8.50 Cafe": "12+8.50 | Cafe", "20 - 3.50 Cafe": "20 - 3.50 | Cafe", "20 - Cafe": "20 | Cafe",
		"1.5k Cafe": "? noAmount", "20kg flour 7": "7 | 20kg Flour",
		// Two numbers.
		"12.50 7 Eleven": "12.50 | 7 Eleven", "7 Eleven 12.50": "12.50 | 7 Eleven", "$12 Forever 21": "12USD | Forever 21", "12.50 Studio 54 yesterday": "12.50 | Studio 54 | 2026-03-17",
		"42 Forever 21": "? amounts", "coffee 4.50, gas 38": "? amounts", "coffee 4.50 gas 3.80": "? amounts", "$1 234.50 Cafe": "? amounts", "1 234 Cafe": "? amounts", "$5 tip $2": "? amounts",
		"12.50 Fresh Market on 4.3.": "? dayOrAmount 4.3.", "$12.50 Fresh Market on 4.3.": "? dayOrAmount 4.3.", "12.50 Fresh Market 4.3": "? dayOrAmount 4.3",
		"12.50 Fresh Market 24.12.2026": "? dayOrAmount 24.12.2026", "12 Cafe 13/3": "? dayOrAmount 13/3", "12 Cafe on 7": "? dayOrAmount 7", "Cafe on 4.3": "? dayOrAmount 4.3", "Cafe 4.3.": "? dayOrAmount 4.3.",
		"20 march 4 Cafe": "? dayOrAmount 20", "20 may deli": "? noAmount", "$20 may deli": "20USD | May Deli", "Cafe 4.30": "4.30 | Cafe",
		"12 Cafe 3/4": "12 | Cafe | 2026-03-04", "12 Cafe 3/14": "12 | Cafe | 2026-03-14", "12 Cafe mar 14 2025": "12 | Cafe | 2025-03-14",
		// Money that only moves.
		"Transfer $100 from Joint Checking to Card": "? moves",
	} {
		if got := said(Read(line, now, false, known)); got != want {
			t.Errorf("%q\n got  %s\n want %s", line, got, want)
		}
	}
}

func TestASignThatFitsSeveralAsks(t *testing.T) {
	home := Household{Codes: []string{"USD", "CAD", "CAD", "CNY", "JPY"}}
	for line, want := range map[string]string{
		"$20 Cafe": "? unclear $ CAD,USD", "¥20 Cafe": "? unclear ¥ CNY,JPY", "20 dollars Cafe": "? unclear dollars CAD,USD", "20 Cafe in dollars": "? unclear dollars CAD,USD",
		"$20 CAD Cafe": "20CAD | Cafe", "20 usd Cafe": "20USD | Cafe", "20 canadian dollars Cafe": "20CAD | Cafe", "$20 Cafe CAD": "20CAD | Cafe", "20 Cafe": "20 | Cafe",
	} {
		if got := said(Read(line, now, false, home)); got != want {
			t.Errorf("%q\n got  %s\n want %s", line, got, want)
		}
	}
	home.Usual = "JPY"
	if got := said(Read("20 dollar Cafe", now, false, home)); got != "? unclear dollar CAD,USD" {
		t.Error(got)
	}
	// A currency that is not in any list still works.
	if got := said(Read("20 XYZ Cafe", now, false, Household{Codes: []string{"XYZ"}})); got != "20XYZ | Cafe" {
		t.Error(got)
	}
}

func TestAsTypedKeepsTheWords(t *testing.T) {
	for line, want := range map[string]string{
		"7 Uncle Sam yesterday": "7 / Uncle Sam yesterday", "€7 at the Shop": "7EUR / at the Shop", "transfer 5 fee": "5 / transfer fee", "+7 paid me": "7 / paid me", "7 refund": "7 / refund",
		"12.50 Cafe on 4.3.": "? amounts", "$12.50 Cafe on 7": "12.50USD / Cafe on 7", "£3 Cafe": "? noSuch £",
	} {
		r := Read(line, now, true, known)
		got := said(r)
		if r.Doubt == "" {
			got = r.Number + r.Code + " / " + r.Words
		}
		if got != want || !r.Day.IsZero() {
			t.Errorf("%q: got %s, want %s", line, got, want)
		}
	}
}

func TestAmount(t *testing.T) {
	for text, want := range map[string]int64{"12.5": 1250, "1,200": 120000, "12+8.50": 2050, "20 - 3.50": 1650} {
		if got, err := (Reading{Number: text}).Amount(currency.Units(nil), "USD"); err != nil || got != want {
			t.Errorf("%q: %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"12,50", "1.234", "5 - 8", ""} {
		if got, err := (Reading{Number: text}).Amount(currency.Units(nil), "USD"); err == nil || got != 0 {
			t.Errorf("%q: %d", text, got)
		}
	}
}

func FuzzRead(f *testing.F) {
	for _, line := range []string{"spent $40 at Store yesterday", "12 + 8.50 €", "+ - + 5 - 5", "20 US dollars", "in EUR", "· 5", "$ 5 $", "20 march 4", "5 kr. in kr"} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, text string) {
		a, b := Read(text, now, false, known), Read("  "+text+" ", now, false, known)
		if said(a) != said(b) {
			t.Fatalf("%q: spaces make %s of %s", text, said(b), said(a))
		}
		if a.Doubt == "" && !strings.ContainsAny(a.Number, "0123456789") {
			t.Fatalf("%q has the amount %q", text, a.Number)
		}
		Read(text, now, true, known)
	})
}

// The same lines as people write them in Spanish, when the app is in Spanish. "12.50 Café ayer" was booked today, at a
// shop called Café Ayer.
func TestReadSpanish(t *testing.T) {
	home := known
	home.Days = duedate.How{Order: duedate.EitherWay, Spanish: true}
	for line, want := range map[string]string{
		"12.50 Café ayer":                      "12.50 | Café | 2026-03-17",
		"12.50 Café el viernes":                "12.50 | Café | 2026-03-13",
		"12.50 Café el 4 de marzo":             "12.50 | Café | 2026-03-04",
		"12.50 Café 4 mar":                     "12.50 | Café | 2026-03-04",
		"4 de marzo 9 Café":                    "9 | Café | 2026-03-04",
		"gasté 40 en Mercado Central ayer":     "40 | Mercado Central | 2026-03-17",
		"40 de gasolina hoy":                   "40 | Gasolina | 2026-03-18",
		"recibí 20 de ACME":                    "+20 | Recibí De Acme",
		"20 euros en Mercado anteayer":         "20EUR | Mercado | 2026-03-16",
		"20 marzo 4 Café":                      "? dayOrAmount 20",
		"12.50 Café 3/4":                       "? dayOrAmount 3/4",
		"12.50 Café 15/3":                      "12.50 | Café | 2026-03-15",
		"12.50 Café el 7":                      "? dayOrAmount 7",
		"Transferir 100 de Corriente a Ahorro": "? moves",
		"12.50 La Mañana":                      "12.50 | La Mañana",
		"42 whole foods yesterday":             "42 | Whole Foods | 2026-03-17",
	} {
		if got := said(Read(line, now, false, home)); got != want {
			t.Errorf("%q\n got  %s\n want %s", line, got, want)
		}
	}
	for line, want := range map[string]string{"12.50 Café ayer": "12.50 | Café Ayer", "recibí 20 de ACME": "20 | Recibí De Acme"} {
		if got := said(Read(line, now, false, known)); got != want {
			t.Errorf("in English %q: got %s, want %s", line, got, want)
		}
	}
}

// With a comma before the decimals "12,50" is an amount, and what is read as one without it stays the same.
func TestReadDecimalComma(t *testing.T) {
	home := known
	home.DecimalComma = true
	for line, want := range map[string]string{
		"12,50 Cafe": "12.50 | Cafe", "€12,50 Cafe": "12.50EUR | Cafe", "1.234,56 Cafe": "1234.56 | Cafe", "Cafe 12,50.": "12.50. | Cafe", "12,50 + 3,20 Cafe": "12.50+3.20 | Cafe",
		"12.50 Cafe": "12.50 | Cafe", "1,200 rent": "1,200 | Rent", "7 Eleven 12,50": "12.50 | 7 Eleven", "coffee 4,50, gas 3,80": "? amounts", "12,50 Cafe on 4.3.": "? dayOrAmount 4.3.",
	} {
		if got := said(Read(line, now, false, home)); got != want {
			t.Errorf("%q\n got  %s\n want %s", line, got, want)
		}
	}
}
