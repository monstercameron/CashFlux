// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// travellers have a wallet in yen, two accounts in euros and shops in more than one currency.
func travellers(t testing.TB) (*kerneltest.Fixture, transactions.API) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("yen", "Tokyo Cash", domain.TypeCash, "JPY"), account("berlin", "Berlin", domain.TypeChecking, "EUR"),
		account("house", "House", domain.TypeProperty, "GBP"))
	paid := func(id, payee, account, category string, d int, amount money.Money) domain.Transaction {
		out := spent(id, payee, category, day(d), 0)
		out.AccountID, out.Amount = account, amount
		return out
	}
	kerneltest.Seed(t, f, kernel.Transactions,
		paid("m1", "Fresh Market", "checking", "food", 9, usd(-20_00)), paid("m2", "Fresh Market", "berlin", "food", 4, money.New(-9_00, "EUR")),
		paid("t1", "Tokyo Metro", "yen", "fun", 6, money.New(-400, "JPY")), paid("e1", "Kaufhaus", "euro", "food", 8, money.New(-5_00, "EUR")))
	return f, api
}

// Every line is booked in the money that was typed, or it is not booked and says what is missing.
func TestALineIsBookedAsTyped(t *testing.T) {
	for line, want := range map[string]string{
		"¥5000 Fresh Market":                 "yen -5000 JPY",
		"€12 Fresh Market":                   "berlin -1200 EUR", // where this shop was paid in euros
		"€12 Whole Foods":                    "euro -1200 EUR",   // the account in euros that was used last
		"$20 Tokyo Metro":                    "checking -2000 USD",
		"20 Tokyo Metro":                     "yen -20 JPY", // without a sign as ever
		"20 Fresh Market":                    "checking -2000 USD",
		"1,234.50 Fresh Mark":                "problem.category",
		"-20 Fresh Market":                   "checking -2000 USD",
		"12+8.50 Fresh Market":               "checking -2050 USD",
		"£20 Fresh Market":                   "problem.noAccountIn £", // a house is no place to pay from
		"kr 20 Fresh Market":                 "problem.noAccountIn kr",
		"€20 USD Fresh Market":               "problem.twoCurrencies € USD",
		"12,50 Fresh Market":                 "checking -1250 USD",
		"12,5,0 Fresh Market":                "problem.commas",
		"12.345 Fresh Market":                "problem.decimals 2 USD",
		"¥12.50 Fresh Market":                "problem.whole JPY",
		"5 - 8 Fresh Market":                 "problem.amount",
		"0 Fresh Market":                     "problem.amount",
		"99999999999999999999 Fresh Market":  "problem.tooLarge",
		"42 Forever 21":                      "problem.amounts USD",
		"12.50 Fresh Market on 4.3.":         "problem.dayOrAmount 4.3.",
		"Transfer 20 from Checking to Euros": "problem.moves",
		"Fresh Market":                       "problem.noAmount",
	} {
		f, api := travellers(t)
		read, err := api.Read(t.Context(), line)
		if err != nil {
			t.Fatal(err)
		}
		if (read.Problem == nil) != (read.Amount != nil) {
			t.Errorf("%q: read %+v", line, read)
		}
		_, err = api.AddLine(t.Context(), "new", line, false)
		got := outcome(t, f, err)
		if got != want {
			t.Errorf("%q: %s, want %s", line, got, want)
		}
		if read.Problem != nil && said(*read.Problem) != got {
			t.Errorf("%q: the preview says %s and the button %s", line, said(*read.Problem), got)
		}
	}
	// A plus is money in.
	f, api := travellers(t)
	read, err := api.Read(t.Context(), "+20 Fresh Market")
	if err != nil || !read.ComesIn || *read.Amount != usd(20_00) {
		t.Errorf("read %+v, %v", read, err)
	}
	_, err = api.AddLine(t.Context(), "new", "+20 Fresh Market", false)
	same(t, "money in goes to no category for spending", outcome(t, f, err), "problem.category")
	form, err := api.Form(t.Context(), "", transactions.Seed{Line: "£20 Fresh Market"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the full form asks for the amount", []any{form.Amount == nil, form.Payee}, []any{true, "Fresh Market"})
}

func said(p kernel.Problem) string {
	args := ""
	for _, a := range p.Args {
		args += fmt.Sprint(" ", a)
	}
	return strings.TrimPrefix(p.Code, "transactions.") + args
}

func outcome(t testing.TB, f *kerneltest.Fixture, err error) string {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) {
		return said(invalid.Problems[0])
	}
	if err != nil {
		t.Fatal(err)
	}
	txn := record(t, f, kernel.Transactions, "new")
	return fmt.Sprint(txn.AccountID, " ", txn.Amount.Amount, " ", txn.Amount.Currency)
}

func TestASignOfTwoCurrenciesHereAsks(t *testing.T) {
	f, api := travellers(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("toronto", "Toronto", domain.TypeChecking, "CAD"))
	_, err := api.AddLine(t.Context(), "new", "$20 Fresh Market", false)
	same(t, "a dollar sign", outcome(t, f, err), "problem.sign $ CAD, USD CAD")
	_, err = api.AddLine(t.Context(), "new", "20 CAD Fresh Market", false)
	same(t, "its code", outcome(t, f, err), "toronto -2000 CAD")
}

// typed is one line made at random, with what it says.
type typed struct {
	line  string
	codes []string // what the mark can mean; nil without one
	size  int64    // in hundredths
	way   int      // -1 out, 1 in, 0 unsaid
	cents bool
	shop  string
	ago   int // days
}

// marks are ways to write a currency, and the currencies that a person can mean by it.
var marks = map[string][]string{
	"$": {"USD", "CAD", "AUD", "MXN"}, "€": {"EUR"}, "£": {"GBP"}, "¥": {"JPY", "CNY"}, "CA$": {"CAD"}, "USD": {"USD"}, "EUR": {"EUR"}, "jpy": {"JPY"}, "CHF": {"CHF"}, "kr": {"SEK"},
	"euros": {"EUR"}, "yen": {"JPY"}, "dollars": {"USD", "CAD", "AUD"}, "pounds": {"GBP"}, "francs": {"CHF"}, "krona": {"SEK"},
}

func randomLine(r *rand.Rand, shops []string) typed {
	out := typed{size: 1 + r.Int64N(9999_99), shop: oneOf(r, shops...), cents: r.IntN(2) == 0}
	if !out.cents {
		out.size -= out.size % 100
		out.size += 100
	}
	number := fmt.Sprint(out.size / 100)
	if out.cents {
		number += fmt.Sprintf(".%02d", out.size%100)
	}
	if r.IntN(2) == 0 {
		number = money.Group(number)
	}
	if r.IntN(3) > 0 {
		names := slices.Sorted(func(yield func(string) bool) {
			for name := range marks {
				if !yield(name) {
					return
				}
			}
		})
		mark := oneOf(r, names...)
		out.codes = marks[mark]
		space := oneOf(r, "", " ")
		if len(mark) > 3 || mark == "yen" {
			number += " " + mark
		} else if r.IntN(2) == 0 {
			number = mark + space + number
		} else {
			number += space + mark
		}
	}
	switch r.IntN(4) {
	case 0:
		number, out.way = "+"+number, 1
	case 1:
		number, out.way = oneOf(r, "-", "\u2212")+number, -1
	}
	when := ""
	if r.IntN(3) == 0 {
		when, out.ago = " yesterday", 1
	}
	out.line = oneOf(r, number+" "+out.shop+when, number+" at "+out.shop+when, out.shop+" "+number+when, "spent "+number+" at "+out.shop+when)
	if out.way != 0 && strings.HasPrefix(out.line, "spent") {
		out.line = number + " " + out.shop + when
	}
	return out
}

// In households with accounts in any currencies, every line that is booked has the currency, the sign, the
// amount, the shop and the day that were typed. One that is not booked has a reason.
func TestRandomLinesAreBookedAsTyped(t *testing.T) {
	const households, lines = 40, 60
	booked, asked := 0, map[string]int{}
	for seed := range uint64(households) {
		r := rand.New(rand.NewPCG(seed, 6))
		f, api := household(t)
		codes := []string{"USD", "EUR", "CHF"} // of the household that every test here has
		var accounts []domain.Account
		var history []domain.Transaction
		shops := []string{"Fresh Market", "Corner Shop", "Blue Bistro", "Kiosk"}
		for i, code := range []string{"EUR", "JPY", "CAD", "GBP", "CHF", "CNY", "SEK", "USD"} {
			if r.IntN(3) > 0 {
				continue
			}
			codes = append(codes, code)
			a := account(fmt.Sprint("a", i), "Account "+code, oneOf(r, domain.TypeChecking, domain.TypeSavings, domain.TypeCash, domain.TypeCreditCard), code)
			accounts = append(accounts, a)
			for j := range r.IntN(4) {
				one := spent(fmt.Sprint("h", i, "-", j), oneOf(r, shops...), "food", day(1+r.IntN(17)), 0)
				one.AccountID, one.Amount = a.ID, money.New(-1-r.Int64N(5000), code)
				history = append(history, one)
			}
		}
		for i, shop := range shops {
			history = append(history, spent(fmt.Sprint("out", i), shop, "food", day(1+r.IntN(17)), 1_00), spent(fmt.Sprint("in", i), shop, "pay", day(1+r.IntN(17)), -1_00))
		}
		kerneltest.Seed(t, f, kernel.Accounts, accounts...)
		kerneltest.Seed(t, f, kernel.Transactions, history...)
		for i := range lines {
			one := randomLine(r, shops)
			id := fmt.Sprint("new", i)
			read, err := api.Read(t.Context(), one.line)
			if err != nil {
				t.Fatal(err)
			}
			_, err = api.AddLine(t.Context(), id, one.line, false)
			here := slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(codes))), func(code string) bool { return !slices.Contains(one.codes, code) })
			var invalid *kernel.InvalidError
			switch {
			case errors.As(err, &invalid):
				reason := strings.TrimPrefix(invalid.Problems[0].Code, "transactions.problem.")
				asked[reason]++
				if fair := map[string]bool{"sign": len(here) > 1, "noAccountIn": one.codes != nil && len(here) == 0, "whole": one.cents}; !fair[reason] {
					t.Errorf("household %d (%v): %q is refused with %s", seed, codes, one.line, reason)
				}
				if read.Problem == nil {
					t.Errorf("household %d: the preview of %q does not say what is wrong", seed, one.line)
				}
			case err != nil:
				t.Fatal(err)
			default:
				booked++
				checkBooked(t, record(t, f, kernel.Transactions, id), one, here, read)
			}
			if t.Failed() {
				t.Fatalf("household %d (%v), line %q", seed, codes, one.line)
			}
		}
	}
	if booked < households*lines/3 || asked["sign"] < 20 || asked["noAccountIn"] < 100 || asked["whole"] < 20 {
		t.Errorf("only %d were booked, and refused were %v", booked, asked)
	}
}

func checkBooked(t *testing.T, got domain.Transaction, one typed, here []string, read transactions.Reading) {
	t.Helper()
	if one.codes != nil && (len(here) != 1 || got.Amount.Currency != here[0]) {
		t.Errorf("%q was booked in %s", one.line, got.Amount.Currency)
	}
	want := one.size
	if currency.Decimals(got.Amount.Currency) == 0 {
		want /= 100
	}
	if one.way <= 0 {
		want = -want
	}
	if got.Amount.Amount != want {
		t.Errorf("%q was booked as %d %s, want %d", one.line, got.Amount.Amount, got.Amount.Currency, want)
	}
	if got.Payee != one.shop || !got.Date.Equal(day(18-one.ago)) {
		t.Errorf("%q was booked at %q on %s", one.line, got.Payee, got.Date)
	}
	if read.Amount == nil || *read.Amount != got.Amount.Abs() || read.ComesIn != got.Amount.IsPositive() || read.Payee != got.Payee || !read.Day.Equal(got.Date) {
		t.Errorf("%q: the preview says %+v, and %+v was booked", one.line, read, got.Amount)
	}
}

// The search field reads an amount as every amount field does.
func TestSearchForAnAmount(t *testing.T) {
	_, api := travellers(t)
	for search, want := range map[string][]string{
		"$20": {"concert", "m1"}, "20": {"concert", "m1"}, "20.00 usd": {"concert", "m1"}, "-20": {"concert", "m1"}, "+20": nil, "€20": nil, "€9": {"m2"}, "9,00": {"m2"}, "9,0,0": nil, "¥400": {"t1"}, "€400": nil, "4 00": nil,
	} {
		got := rowIDs(page(t, api, transactions.View{Search: search}))
		if !slices.Equal(got, want) {
			t.Errorf("%q found %v, want %v", search, got, want)
		}
	}
}

// The day of a line is read in the order in which the app writes days: with 03/04/2026 for April 3, "3/4" was
// booked on March 4. It is March 18, so that both have been.
func TestALineReadsTheDayAsTheAppWritesIt(t *testing.T) {
	for _, c := range []struct{ style, language, line, want string }{
		{"long", "", "12.50 Fresh Market 3/1", "2026-03-01"},
		{"us", "es", "12.50 Fresh Market 3/1", "2026-03-01"},
		{"eu", "", "12.50 Fresh Market 3/1", "2026-01-03"},
		{"eu", "es", "12.50 Fresh Market 15/3", "2026-03-15"},
		{"eu", "", "12.50 Fresh Market 3/15", "problem.dayOrAmount 3/15"},
		{"long", "es", "12.50 Fresh Market 3/1", "problem.dayOrAmount 3/1"},
		{"long", "es", "12.50 Fresh Market 15/3", "2026-03-15"},
		{"long", "es", "12.50 Fresh Market ayer", "2026-03-17"}, // was today, at a shop called Fresh Market Ayer
		{"long", "es", "12.50 Fresh Market el 4 de marzo", "2026-03-04"},
	} {
		f, api := travellers(t)
		f.Store.Write(t, "settingskv", kernelread.PreferencesKey, `{"dateStyle":"`+c.style+`"}`)
		f.Store.Write(t, "settingskv", kernelread.LanguageKey, c.language)
		read, err := api.Read(t.Context(), c.line)
		if err != nil {
			t.Fatal(err)
		}
		got := read.Day.Format("2006-01-02")
		if read.Problem != nil {
			got = said(*read.Problem)
		}
		if got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

// "12,50" is the amount that is booked and found, in both languages.
func TestAnAmountWithAComma(t *testing.T) {
	for _, c := range []struct{ language, line, booked, search string }{
		{"es", "12,50 Fresh Market", "checking -1250 USD", "12,50"},
		{"es", "1.234,56 Fresh Market", "checking -123456 USD", "1234,56"},
		{"es", "1,234 Fresh Market", "checking -123400 USD", "1,234"},
		{"es", "1.234 Fresh Market", "problem.decimals 2 USD", ""},
		{"en", "12,50 Fresh Market", "checking -1250 USD", "12,50"},
		{"en", "1,234 Fresh Market", "checking -123400 USD", "1,234"},
		{"en", "12,5,0 Fresh Market", "problem.commas", ""},
	} {
		f, api := travellers(t)
		f.Store.Write(t, "settingskv", kernelread.LanguageKey, c.language)
		_, err := api.AddLine(t.Context(), "new", c.line, false)
		if got := outcome(t, f, err); got != c.booked {
			t.Errorf("%+v: %s", c, got)
		}
		if c.search != "" {
			same(t, c.search, rowIDs(page(t, api, transactions.View{Search: c.search})), []string{"new"})
		}
	}
}
