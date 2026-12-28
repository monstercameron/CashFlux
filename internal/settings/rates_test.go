// SPDX-License-Identifier: MIT

package settings

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const damaged = `{"baseCurrency":"USD","fxRates":{"CHF":"one point one","EUR":1.08,"GBP":{"bid":1.2,"ask":1.3},"JPY":"1/0","SEK":""},"flexBudget":5}`

func TestARateThatCannotBeReadIsKeptAsItIs(t *testing.T) {
	var s Settings
	if err := json.Unmarshal([]byte(damaged), &s); err != nil {
		t.Fatal(err)
	}
	if s.BaseCurrency != "USD" || s.FlexBudget != 5 || len(s.FXRates) != 1 || s.FXRates["EUR"].String() != "1.08" {
		t.Errorf("the rest was not read: %+v", s)
	}
	for code, want := range map[string]string{"CHF": "one point one", "GBP": `{"bid":1.2,"ask":1.3}`, "JPY": "1/0", "SEK": `""`, "EUR": "", "CAD": ""} {
		if got := s.UnreadRate(code); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
	if got := strings.Join(s.Unreadable(), " "); got != "CHF GBP JPY SEK" {
		t.Errorf("not readable: %s", got)
	}
	saved, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, saved, []byte(damaged)) {
		t.Errorf("saved %s, want %s", saved, damaged)
	}
}

func TestANewRateTakesThePlaceOfOneThatCannotBeRead(t *testing.T) {
	var s Settings
	if err := json.Unmarshal([]byte(damaged), &s); err != nil {
		t.Fatal(err)
	}
	s.FXRates["CHF"] = s.FXRates["EUR"]
	saved, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var again Settings
	if err := json.Unmarshal(saved, &again); err != nil {
		t.Fatal(err)
	}
	if again.FXRates["CHF"].String() != "1.08" || again.UnreadRate("CHF") != "" || again.UnreadRate("JPY") != "1/0" {
		t.Errorf("read %+v", again)
	}
}

func TestSettingsWithoutDamageAreWrittenAsBefore(t *testing.T) {
	for _, text := range []string{
		`{"baseCurrency":"USD"}`,
		`{"baseCurrency":"USD","fxRates":{"EUR":1.08},"fxUpdatedAt":{"EUR":"2026-03-01T00:00:00Z"},"flexBudget":5}`,
		`{"baseCurrency":"USD","fxRates":{"CAD":0.74,"EUR":1.08,"GBP":1.27,"JPY":0.0066}}`, // the sample household
	} {
		var s Settings
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			t.Fatal(err)
		}
		if got := s.Unreadable(); len(got) != 0 {
			t.Errorf("not readable: %v", got)
		}
		if saved, err := json.Marshal(s); err != nil || string(saved) != text {
			t.Errorf("saved %s, %v; want %s", saved, err, text)
		}
	}
	for _, text := range []string{`{"fxRates":7}`, `{"baseCurrency":5}`, `[]`} {
		if err := json.Unmarshal([]byte(text), new(Settings)); err == nil {
			t.Errorf("%s is read", text)
		}
	}
}

func TestALongUnreadableRateIsShownInPart(t *testing.T) {
	s := Settings{UnreadRates: map[string]json.RawMessage{"EUR": json.RawMessage(`"` + strings.Repeat("ä", 100) + `"`)}}
	if got := s.UnreadRate("EUR"); got != strings.Repeat("ä", maxUnread)+"…" {
		t.Errorf("got %q", got)
	}
}

func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

// A rate that no currency has is as unusable as one that is no number, and stays in the file as it is.
func TestARateThatCannotBeRightConvertsNothing(t *testing.T) {
	const stored = `{"baseCurrency":"USD","fxRates":{"CHF":-1,"EUR":1000000000000000,"JPY":0.0067},"pastRates":[{"until":"2026-01-01T00:00:00Z","base":"USD","rates":{"EUR":1000000000000000,"JPY":0.0066}}]}`
	var s Settings
	if err := json.Unmarshal([]byte(stored), &s); err != nil {
		t.Fatal(err)
	}
	if got := s.Unreadable(); strings.Join(got, " ") != "CHF EUR" || len(s.FXRates) != 1 || len(s.PastRates[0].Rates) != 1 {
		t.Errorf("without a rate: %v, with one: %v, before: %v", got, s.FXRates, s.PastRates)
	}
	if got := s.UnreadRate("EUR"); got != "1000000000000000" {
		t.Errorf("EUR is said to have %q", got)
	}
	written, err := json.Marshal(s)
	if err != nil || !strings.Contains(string(written), `"EUR":1000000000000000`) || !strings.Contains(string(written), `"CHF":-1`) {
		t.Errorf("written as %s, %v", written, err)
	}
}
