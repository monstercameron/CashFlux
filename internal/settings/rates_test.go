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
	if err := s.CheckRates(); err == nil || !strings.Contains(err.Error(), "CHF") || !strings.Contains(err.Error(), "one point one") {
		t.Errorf("the refusal names no rate: %v", err)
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
	} {
		var s Settings
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			t.Fatal(err)
		}
		if s.CheckRates() != nil {
			t.Error(s.CheckRates())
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
