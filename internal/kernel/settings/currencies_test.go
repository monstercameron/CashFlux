// SPDX-License-Identifier: MIT

package settings_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
)

func parse(t *testing.T, text string) money.Rate {
	t.Helper()
	rate, err := money.ParseRate(text)
	if err != nil {
		t.Fatal(err)
	}
	return rate
}

func TestCurrencies(t *testing.T) {
	f, api, h := household(t)
	page := must(t, api.Currencies)
	var got []string
	for _, rate := range page.Rates {
		text := rate.Code + " none"
		if rate.Worth != nil {
			text = rate.Code + " " + rate.Worth.String() + " " + rate.Day.Format(time.DateOnly)
		}
		if rate.Old {
			text += " old"
		}
		got = append(got, text)
	}
	// The stored zero for CAD says nothing, and the francs are only in an archived account.
	if want := []string{"JPY none", "EUR 1.08 2026-03-10", "GBP 1.27 2026-01-02 old"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if page.Rates[1].Accounts != 2 || page.Rates[2].Accounts != 0 {
		t.Errorf("accounts: %+v", page.Rates)
	}
	if page.Base != "USD" || !page.CanEdit || !page.CanLookUp || !page.Today.Equal(today) {
		t.Errorf("got %+v", page)
	}
	// Those in use come first, and then every other one there is.
	if first := page.Choices[:3]; !reflect.DeepEqual(first, []string{"JPY", "EUR", "GBP"}) || len(page.Choices) != len(currency.Codes())-1 || slices.Contains(page.Choices, "USD") {
		t.Errorf("choices %q", page.Choices)
	}
	h.mode = settings.AIOff
	if must(t, api.Currencies).CanLookUp {
		t.Error("AI is off")
	}
	h.mode = settings.AIKey
	f.Identity.Become(domain.RoleViewer)
	if page := must(t, api.Currencies); page.CanEdit || page.CanLookUp {
		t.Error("a viewer cannot look up")
	}
}

// A comma can stand before the decimals. "1,234" can be two rates, a thousandfold apart, and is refused.
func TestARateIsReadAsTyped(t *testing.T) {
	_, api, _ := household(t)
	for text, want := range map[string]string{
		"1.08": "1.08", "1,08": "1.08", "1,1234": "1.1234", "0,125": "0.125", "1.234,5": "1234.5", "1,234": "", "1.2,3": "", " 1,234.5 ": "1234.5", " 1 234.5 ": "", " 1 234 .5": "", "1,2 34": "", "1\u00a0000": "", ".5": "0.5", "2.": "2", "0.000000000001": "0.000000000001",
		"123456789012": "123456789012",
		"":             "", ".": "", "0": "", "0,00": "", "-1": "", "+1": "", "1.2.3": "", "1e5": "", "127/108": "", "1.08 USD": "", "١": "",
		"1234567890123": "", "0.0000000000001": "", "NaN": "",
	} {
		effect, err := api.PreviewRate(t.Context(), settings.RateDraft{Code: "GBP", Worth: text, Day: today})
		if want == "" {
			expect(t, text, err, "worth: "+settings.ProblemRate)
			continue
		}
		one := parse(t, "1")
		inverse, _ := one.Div(parse(t, want))
		if err != nil || effect.Inverse.Cmp(inverse) != 0 {
			t.Errorf("%q: 1 of the main currency is %v, want 1/%s (%v)", text, effect.Inverse, want, err)
		}
	}
}

func TestPreviewRateCountsWhatIsThere(t *testing.T) {
	_, api, _ := household(t)
	effect, err := api.PreviewRate(t.Context(), settings.RateDraft{Code: "EUR", Worth: "1.10", Day: today})
	if err != nil {
		t.Fatal(err)
	}
	// 1,000.00 in the account and 200.00 owed on the card.
	if effect.Held != money.New(80000, "EUR") || effect.Counts != money.New(88000, "USD") || effect.Accounts != 2 {
		t.Errorf("got %+v", effect)
	}
	effect, err = api.PreviewRate(t.Context(), settings.RateDraft{Code: "JPY", Worth: "0.0066", Day: today})
	if err != nil || effect.Held != money.New(7000, "JPY") || effect.Counts != money.New(4620, "USD") {
		t.Errorf("yen have no cents: got %+v, %v", effect, err)
	}
}

func TestRateProblems(t *testing.T) {
	_, api, _ := household(t)
	bad := settings.RateEdit{RateDraft: settings.RateDraft{Code: "XXQ", Worth: "x", Day: day(time.March, 19)}}
	_, err := api.SetRate(t.Context(), bad)
	expect(t, "all wrong", err, "code: "+settings.ProblemCurrency, "worth: "+settings.ProblemRate, "day: "+settings.ProblemDay)
	_, err = api.SetRate(t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: "usd", Worth: "1"}})
	expect(t, "the main currency on no day", err, "code: "+settings.ProblemCurrency, "day: "+settings.ProblemDay)
	_, err = api.SaveProposals(t.Context(), []settings.Proposal{{Code: "USD", Base: "USD"}})
	expect(t, "a proposal that says nothing", err, "code: "+settings.ProblemCurrency, "worth: "+settings.ProblemRate, "day: "+settings.ProblemDay)
	_, err = api.SaveProposals(t.Context(), []settings.Proposal{{Code: "QQQ", Worth: rateFrom(t, 1), Base: "USD", Day: today}})
	expect(t, "a proposal for a currency that there is not", err, "code: "+settings.ProblemCurrency)
	_, err = api.SaveProposals(t.Context(), []settings.Proposal{{Code: "EUR", Worth: rateFrom(t, 1_000_000_000_000_000), Base: "USD", Day: today}})
	expect(t, "a proposal that cannot be right", err, "worth: "+settings.ProblemRate)
	if rate := rateOf(t, api, "EUR"); rate.Worth.String() != "1.08" {
		t.Error("a refused rate replaced the old one")
	}
}

func TestPreviewAndSetRateRejectMistypedYearOnDayField(t *testing.T) {
	_, api, _ := household(t)
	for _, badDay := range []time.Time{
		time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC),
		time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC),
	} {
		draft := settings.RateDraft{Code: "EUR", Worth: "1.10", Day: badDay}
		_, err := api.PreviewRate(t.Context(), draft)
		expect(t, "PreviewRate "+badDay.Format(time.DateOnly), err, "day: "+kernel.ProblemDay)
		_, err = api.SetRate(t.Context(), settings.RateEdit{RateDraft: draft})
		expect(t, "SetRate "+badDay.Format(time.DateOnly), err, "day: "+kernel.ProblemDay)
		_, err = api.SaveProposals(t.Context(), []settings.Proposal{{Code: "EUR", Worth: parse(t, "1.10"), Base: "USD", Day: badDay}})
		expect(t, "SaveProposals "+badDay.Format(time.DateOnly), err, "day: "+kernel.ProblemDay)
	}
}

func TestACurrencyWithoutRateNeedsNoStamp(t *testing.T) {
	_, api, _ := household(t)
	_, err := api.SetRate(t.Context(), settings.RateEdit{RateDraft: settings.RateDraft{Code: "CHF", Worth: "1.13", Day: today}})
	if err != nil || rateOf(t, api, "CHF").Worth.String() != "1.13" {
		t.Errorf("got %v", err)
	}
	if rate := rateOf(t, api, "CHF"); !rate.Day.Equal(today) || rate.Old {
		t.Errorf("got %+v", rate)
	}
}

func TestLookUp(t *testing.T) {
	_, api, h := household(t)
	h.answer = `Here you are: {"base":"USD","asOf":"2026-03-17","rates":{"EUR":1.2,"GBP":1.3,"JPY":0.0066,"MXN":0.05}}`
	got, err := api.LookUp(t.Context())
	if err != nil || len(got) != 3 {
		t.Fatalf("got %+v, %v; nobody asked for pesos", got, err)
	}
	for i, want := range []struct {
		code, worth string
		far         bool
	}{{"EUR", "1.2", true}, {"GBP", "1.3", false}, {"JPY", "0.0066", false}} {
		p := got[i]
		if p.Code != want.code || p.Worth.String() != want.worth || p.Far != want.far || p.Base != "USD" || !p.Day.Equal(day(time.March, 17)) {
			t.Errorf("got %+v, want %+v", p, want)
		}
	}
	if got[2].Now != nil || got[0].Now.String() != "1.08" {
		t.Error("the present rates are wrong")
	}
	for _, secret := range []string{"euros", "card", "1000", "Sam"} {
		if strings.Contains(h.question, secret) {
			t.Errorf("the question holds %q", secret)
		}
	}
	if _, err := api.SaveProposals(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if rate := rateOf(t, api, "GBP"); rate.Worth.String() != "1.3" || rate.Old {
		t.Errorf("got %+v", rate)
	}
	h.answer = `{"base":"USD","asOf":"2026-04-01","rates":{"EUR":0.5}}`
	if got, err := api.LookUp(t.Context()); err != nil || !got[0].Day.Equal(today) || !got[0].Far {
		t.Errorf("a day to come counts as today: %+v, %v", got, err)
	}
}

func TestLookUpFails(t *testing.T) {
	f, api, h := household(t)
	for answer, why := range map[string]string{
		"no idea": "no answer",
		`{"base":"EUR","asOf":"2026-03-17","rates":{"GBP":1.17}}`: "another main currency",
		`{"base":"USD","asOf":"2026-03-17","rates":{"MXN":0.05}}`: "a currency nobody asked for",
	} {
		h.answer = answer
		_, err := api.LookUp(t.Context())
		expect(t, why, err, ": "+settings.ProblemAnswer)
	}
	h.refusal = errDevice
	if _, err := api.LookUp(t.Context()); !errors.Is(err, errDevice) {
		t.Errorf("got %v", err)
	}
	h.fails = "service"
	if _, err := api.LookUp(t.Context()); !errors.Is(err, errDevice) {
		t.Errorf("got %v", err)
	}
	h.fails, h.mode = "", settings.AIOff
	_, err := api.LookUp(t.Context())
	expect(t, "off", err, ": "+settings.ProblemOff)
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.LookUp(t.Context()); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer got %v", err)
	}
	empty := settings.NewWithHost(kerneltest.New(t).Kernel, &host{mode: settings.AIKey})
	if got, err := empty.LookUp(t.Context()); got != nil || err != nil {
		t.Errorf("nothing to ask for: %v, %v", got, err)
	}
}

func TestAnotherMainCurrency(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settingskv", "cashflux:notify:ruleconfig", `{"enabled":{},"thresholds":{"default-large":60000,"default-bill-due":7}}`)
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"monthlyIncomeMinor":400000,"budgetPaycheckMinMinor":1,"sweepBufferMinor":10000,"roundUpGranularityMinor":500}`)
	draft := settings.BaseDraft{Code: "eur", Worth: "nonsense, because there is a rate"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	if len(change.Rates) != 2 || change.Rates[0].Code != "GBP" || change.Rates[0].After.String() != "127/108" || change.Rates[1].Code != "USD" || change.Rates[1].After.String() != "25/27" || change.Rates[1].Before != nil {
		t.Errorf("rates %+v", change.Rates)
	}
	if !reflect.DeepEqual(change.Missing, []string{"JPY"}) {
		t.Errorf("missing %v", change.Missing)
	}
	want := map[settings.AmountKind]int64{ // cents divided by 1.08
		mainmoney.Income: 370370, mainmoney.Paycheck: 1, mainmoney.Flexible: 83333, mainmoney.Large: 55556,
		mainmoney.SweepKeep: 9259,
	}
	if len(change.Amounts) != len(want) {
		t.Errorf("amounts %+v", change.Amounts)
	}
	for _, amount := range change.Amounts {
		if amount.After != money.New(want[amount.Kind], "EUR") || amount.Before.Currency != "USD" {
			t.Errorf("%s: %+v, want %d", amount.Kind, amount, want[amount.Kind])
		}
	}
	accounts, budgets := kerneltest.All(t, f, kernel.Accounts), kerneltest.All(t, f, kernel.Budgets)
	if _, err := api.SetBase(t.Context(), draft, change.Stamp); err != nil {
		t.Fatal(err)
	}
	if must(t, api.Currencies).Base != "EUR" || *alertOf(t, api, settings.AlertLarge).Limit != money.New(55556, "EUR") {
		t.Error("the new main currency does not count")
	}
	if !reflect.DeepEqual(accounts, kerneltest.All(t, f, kernel.Accounts)) || !reflect.DeepEqual(budgets, kerneltest.All(t, f, kernel.Budgets)) {
		t.Error("records changed")
	}
	if days := alertOf(t, api, settings.AlertBills).Days; days != 7 {
		t.Errorf("days are no money: %d", days)
	}
	// £100 are €117.59, as in #619.
	if effect, err := api.PreviewRate(t.Context(), settings.RateDraft{Code: "USD", Worth: "0.9", Day: today}); err != nil || effect.Accounts != 1 {
		t.Errorf("dollars are a foreign currency now: %+v, %v", effect, err)
	}
	if rate := rateOf(t, api, "USD"); !rate.Day.Equal(day(time.March, 10)) {
		t.Errorf("the old main currency has the day of the rate: %v", rate.Day)
	} else if text := rate.Worth.String(); text != "25/27" {
		t.Errorf("a dollar is %s euros", text)
	}
}

// Whoever tries another main currency and goes back has the rates that were typed, to the last digit.
func TestTheMainCurrencyThereAndBack(t *testing.T) {
	_, api, _ := household(t)
	before := must(t, api.Currencies).Rates
	for _, code := range []string{"EUR", "GBP", "USD"} {
		mainCurrency(t, api, code)
	}
	for i, rate := range must(t, api.Currencies).Rates {
		if was := before[i]; rate.Code != was.Code || (rate.Worth == nil) != (was.Worth == nil) || rate.Worth != nil && rate.Worth.Cmp(*was.Worth) != 0 {
			t.Errorf("%s was %v and is %v", was.Code, was.Worth, rate.Worth)
		}
	}
}

func mainCurrency(t *testing.T, api settings.API, code string) {
	t.Helper()
	change, err := api.PreviewBase(t.Context(), settings.BaseDraft{Code: code})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetBase(t.Context(), settings.BaseDraft{Code: code}, change.Stamp); err != nil {
		t.Fatal(err)
	}
}

// The rate of the pound is never typed again while the others are, so it grows by a rate with each new
// main currency. It has to stay one that can be read back, and as good as exact.
func TestARateNeverGetsTooLongToRead(t *testing.T) {
	f, api, _ := household(t)
	want, cut := *rateOf(t, api, "GBP").Worth, false
	for i := range 40 {
		code, typed := "EUR", fmt.Sprintf("1.08000000%04d", 2*i+1)
		if i%2 == 1 {
			code, typed = "USD", fmt.Sprintf("0.92000000%04d", 2*i+1)
		}
		draft := settings.RateDraft{Code: code, Worth: typed, Day: today}
		if _, err := api.SetRate(t.Context(), settings.RateEdit{RateDraft: draft, Stamp: rateOf(t, api, code).Stamp}); err != nil {
			t.Fatal(err)
		}
		var err error
		if want, err = want.Div(parse(t, typed)); err != nil {
			t.Fatal(err)
		}
		mainCurrency(t, api, code)
		var stored struct {
			FXRates map[string]json.RawMessage `json:"fxRates"`
		}
		if err := json.Unmarshal([]byte(f.Store.Dump()["settings"]["app"]), &stored); err != nil {
			t.Fatal(err)
		}
		if raw := string(stored.FXRates["GBP"]); len(raw) > 202 {
			t.Fatalf("%d main currencies later the pound is stored with %d characters", i+1, len(raw))
		} else if cut = cut || !strings.Contains(raw, "/"); i < 3 && cut {
			t.Fatalf("the pound is stored as %s", raw)
		}
		pound := rateOf(t, api, "GBP")
		if pound.Worth == nil || pound.Unread != "" || pound.Worth.Decimal(18) != want.Decimal(18) {
			t.Fatalf("%d main currencies later the pound is %+v, want %s", i+1, pound, want.Decimal(18))
		}
	}
	if !cut {
		t.Error("no rate got so long that it had to be cut")
	}
}

// Round-ups count in the currency of the account that pays. Here that is a dollar account, and it goes on
// rounding up to $5 when the euro is the main currency (#784).
func TestTheStepOfRoundUpsStaysWithItsAccount(t *testing.T) {
	f, api, _ := household(t)
	const kept = `{"roundUpEnabled":true,"roundUpFromAccountId":"dollars","roundUpGranularityMinor":500,"sweepBufferMinor":10000}`
	f.Store.Write(t, "settingskv", "cashflux:prefs", kept)
	draft := settings.BaseDraft{Code: "EUR"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	for _, amount := range change.Amounts {
		if amount.Before.Amount == 500 {
			t.Errorf("shown as an amount that changes: %+v", amount)
		}
	}
	receipt, err := api.SetBase(t.Context(), draft, change.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if got := valueOf(t, f, "settingskv", "cashflux:prefs"); !strings.Contains(got, `"roundUpGranularityMinor":500`) || !strings.Contains(got, `"sweepBufferMinor":9259`) {
		t.Errorf("after the change: %s", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := valueOf(t, f, "settingskv", "cashflux:prefs"); got != kept {
		t.Errorf("after undoing: %s", got)
	}
}

func TestAMainCurrencyWithoutARate(t *testing.T) {
	_, api, _ := household(t)
	for draft, want := range map[settings.BaseDraft]string{
		{Code: "USD"}: "code: " + settings.ProblemCurrency, {Code: "nope"}: "code: " + settings.ProblemCurrency,
		{Code: "JPY"}: "worth: " + settings.ProblemRate, {Code: "JPY", Worth: "0"}: "worth: " + settings.ProblemRate,
	} {
		_, err := api.PreviewBase(t.Context(), draft)
		expect(t, draft.Code, err, want)
	}
	draft := settings.BaseDraft{Code: "JPY", Worth: "0.0066"}
	change, err := api.PreviewBase(t.Context(), draft)
	if err != nil {
		t.Fatal(err)
	}
	// $4,000.00 are 606,061 yen, not 60,606,061.
	if change.Amounts[0].After != money.New(606061, "JPY") || change.Missing != nil {
		t.Errorf("got %+v", change)
	}
	if _, err := api.SetBase(t.Context(), draft, change.Stamp); err != nil {
		t.Fatal(err)
	}
	if limit := alertOf(t, api, settings.AlertLarge).Limit; *limit != money.New(50000, "JPY") {
		t.Errorf("the standard limit is %v", limit)
	}
}

func TestARateThatCannotBeRead(t *testing.T) {
	f, api, _ := household(t)
	f.Store.Write(t, "settings", "app", json.RawMessage(`{"baseCurrency":"USD","fxRates":{"JPY":"n/a","EUR":1.08,"GBP":1.27}}`))
	yen := rateOf(t, api, "JPY")
	if yen.Worth != nil || yen.Unread != "n/a" || yen.Accounts != 1 || rateOf(t, api, "EUR").Unread != "" {
		t.Fatalf("got %+v", yen)
	}
	// Another rate changes, and this one stays as it is.
	pound := rateOf(t, api, "GBP")
	edit := settings.RateEdit{RateDraft: settings.RateDraft{Code: "GBP", Worth: "1.3", Day: today}, Stamp: pound.Stamp}
	if _, err := api.SetRate(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := rateOf(t, api, "JPY"); got.Unread != "n/a" {
		t.Errorf("it was overwritten: %+v", got)
	}
	// Nobody can say it in another main currency.
	_, err := api.PreviewBase(t.Context(), settings.BaseDraft{Code: "EUR"})
	expect(t, "another main currency", err, "code: "+settings.ProblemUnread)
	if _, err := api.PreviewBase(t.Context(), settings.BaseDraft{Code: "JPY", Worth: "0.0066"}); err != nil {
		t.Errorf("its own currency becomes the main one: %v", err)
	}
	receipt, err := api.RemoveRate(t.Context(), "JPY", yen.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if got := rateOf(t, api, "JPY"); got.Unread != "" || got.Worth != nil {
		t.Errorf("not removed: %+v", got)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := rateOf(t, api, "JPY"); got.Unread != "n/a" {
		t.Errorf("undo brought back %+v", got)
	}
	edit = settings.RateEdit{RateDraft: settings.RateDraft{Code: "JPY", Worth: "0.0066", Day: today}, Stamp: yen.Stamp}
	if _, err := api.SetRate(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := rateOf(t, api, "JPY"); got.Unread != "" || got.Worth.String() != "0.0066" {
		t.Errorf("not replaced: %+v", got)
	}
}

// A change that is undone brings back a rate with every digit.
func TestUndoKeepsEveryDigitOfARate(t *testing.T) {
	const long = "0.000000006612345678"
	f, api, _ := household(t)
	f.Store.Write(t, "settings", "app", json.RawMessage(`{"baseCurrency":"USD","fxRates":{"JPY":`+long+`}}`))
	receipt, err := api.RemoveRate(t.Context(), "JPY", rateOf(t, api, "JPY").Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := rateOf(t, api, "JPY").Worth; got == nil || got.String() != long {
		t.Errorf("got %v", got)
	}
}

func TestLookUpRespectsMonthlyLimitAndRecordsUnknown(t *testing.T) {
	f, api, h := household(t)
	h.answer = `{"base":"USD","asOf":"2026-03-17","rates":{"EUR":1.2}}`

	// With no limit set, LookUp runs and records an unpriced call (unknown cost).
	if _, err := api.LookUp(t.Context()); err != nil {
		t.Fatalf("LookUp without limit: %v", err)
	}
	svc := must(t, api.Service)
	if svc.SpentUnknown != 1 {
		t.Fatalf("SpentUnknown = %d, want 1", svc.SpentUnknown)
	}

	// With a limit set, LookUp refuses because Host.Ask has no bounded price.
	limit := money.New(500, "USD")
	if _, err := api.SetAILimit(t.Context(), &limit); err != nil {
		t.Fatal(err)
	}
	h.question = ""
	_, err := api.LookUp(t.Context())
	expect(t, "unpriced with limit", err, ": "+settings.ProblemAIPrice)
	if h.question != "" {
		t.Fatalf("LookUp sent request despite limit: %q", h.question)
	}
	_ = f
}

func rateFrom(t *testing.T, worth int64) money.Rate {
	t.Helper()
	rate, err := money.NewRate(worth, 1)
	if err != nil {
		t.Fatal(err)
	}
	return rate
}
