// SPDX-License-Identifier: MIT

package money

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestARateIsWrittenAndReadExactly(t *testing.T) {
	cases := map[string]string{ // what is read, and how it is written
		"1.08": "1.08", "1.080": "1.08", "2": "2", "0": "0", "-0.5": "-0.5", "0.0066": "0.0066",
		"6.6e-05": "0.000066", "1E+2": "100", "127/108": "127/108", "254/216": "127/108", "3/8": "0.375",
		"0.1": "0.1", "1.00000000000000000001": "1.00000000000000000001",
	}
	for text, want := range cases {
		rate, err := ParseRate(text)
		if err != nil || rate.String() != want {
			t.Errorf("%s: got %s, %v", text, rate, err)
			continue
		}
		data, err := json.Marshal(rate)
		if err != nil {
			t.Fatal(err)
		}
		if quoted := strings.HasPrefix(string(data), `"`); quoted != strings.Contains(want, "/") {
			t.Errorf("%s is stored as %s", text, data)
		}
		var again Rate
		if err := json.Unmarshal(data, &again); err != nil || !reflect.DeepEqual(again, rate) {
			t.Errorf("%s came back as %s, %v", data, again, err)
		}
	}
}

func TestATextThatIsNoRate(t *testing.T) {
	for _, text := range []string{"", " ", "1.0.9", "1,08", "abc", "1/0", "0x10", "1_000", "1p4", "NaN", "Inf", "1e401", "1e-401", "1e", "1e999999999999999999999", strings.Repeat("9", 401)} {
		if rate, err := ParseRate(text); !errors.Is(err, ErrInvalidRate) {
			t.Errorf("%.20q: got %v, %v", text, rate, err)
		}
	}
	kept, _ := NewRate(3, 2)
	for _, data := range []string{`"x"`, `true`, `{}`, `"\x"`} {
		if err := kept.UnmarshalJSON([]byte(data)); err == nil {
			t.Errorf("%s was read as a rate", data)
		}
	}
	if err := json.Unmarshal([]byte("null"), &kept); err != nil || kept.String() != "1.5" {
		t.Errorf("got %s, %v", kept, err)
	}
}

func TestARateForAPerson(t *testing.T) {
	cases := []struct {
		text   string
		places int
		want   string
	}{
		{"127/108", 4, "1.1759"}, {"1.08", 4, "1.08"}, {"2", 4, "2"}, {"100", 0, "100"}, {"0.5", 0, "1"},
		{"-0.00001", 4, "0"}, {"0.00005", 4, "0.0001"}, {"0", 2, "0"},
	}
	for _, c := range cases {
		rate, err := ParseRate(c.text)
		if err != nil {
			t.Fatal(err)
		}
		if got := rate.Decimal(c.places); got != c.want {
			t.Errorf("%s with %d decimals: got %s, want %s", c.text, c.places, got, c.want)
		}
	}
}

func TestRatesCompareByValue(t *testing.T) {
	half, _ := NewRate(1, 2)
	same, _ := NewRate(2, 4)
	third, _ := NewRate(1, 3)
	if half.Cmp(same) != 0 || half.Cmp(third) != 1 || third.Cmp(half) != -1 || (Rate{}).Cmp(third) != -1 {
		t.Error("rates compare by value")
	}
}

func FuzzParseRate(f *testing.F) {
	for _, text := range []string{"1.08", "127/108", "-3e-7", "1/3", "0"} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		rate, err := ParseRate(text)
		if err != nil {
			return
		}
		data, err := json.Marshal(rate)
		if err != nil {
			t.Fatal(err)
		}
		var again Rate
		if err := json.Unmarshal(data, &again); err != nil || again.Cmp(rate) != 0 {
			t.Errorf("%q: %s came back as %s, %v", text, data, again, err)
		}
	})
}
