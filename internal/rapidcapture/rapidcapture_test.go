// SPDX-License-Identifier: MIT

package rapidcapture

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	got := Parse("coffee 4.50, gas 38, costco 122 split with priya")
	if len(got) != 3 {
		t.Fatalf("want 3 drafts, got %d: %+v", len(got), got)
	}
	if got[0].Label != "coffee" || got[0].MajorString != "4.50" || got[0].Split {
		t.Errorf("draft 0 = %+v", got[0])
	}
	if got[1].Label != "gas" || got[1].MajorString != "38" {
		t.Errorf("draft 1 = %+v", got[1])
	}
	if got[2].Label != "costco" || got[2].MajorString != "122" || !got[2].Split || got[2].SplitWith != "priya" {
		t.Errorf("draft 2 = %+v", got[2])
	}
}

func TestParseAmountForms(t *testing.T) {
	for word, want := range map[string]string{
		"$4.50": "4.50", "1,000": "1000", "38": "38", "12.34": "12.34", "12,50": "12.50", "-3": "-3", "1.234,56": "1234.56",
		"coffee": "", "": "", "nan": "", "inf": "", "1e5": "", "1,2,3": "",
	} {
		if got, ok := parseAmount(word); got != want || ok != (want != "") {
			t.Errorf("parseAmount(%q) = %q, %v, want %q", word, got, ok, want)
		}
	}
}

func TestACommaInsideAnAmountDoesNotSplitIt(t *testing.T) {
	for line, want := range map[string][]string{
		"rent 1,200, gas 38":       {"rent 1200", "gas 38"},
		"lunch 12,50, taxi 8,20":   {"lunch 12.50", "taxi 8.20"},
		"coffee 4,gas 38":          {"coffee 4", "gas 38"},
		"1,200 rent; 38 gas":       {"rent 1200", "gas 38"},
		"dentist $2,345.67\nbus 3": {"dentist 2345.67", "bus 3"},
	} {
		var got []string
		for _, d := range Parse(line) {
			got = append(got, d.Label+" "+d.MajorString)
		}
		if !slices.Equal(got, want) {
			t.Errorf("Parse(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestParseSplitVariants(t *testing.T) {
	// "split" alone flags the draft with no named counterpart.
	d := Parse("dinner 60 split")
	if len(d) != 1 || !d[0].Split || d[0].SplitWith != "" || d[0].Label != "dinner" {
		t.Fatalf("split-alone = %+v", d)
	}
	// Multiple names join with a comma.
	d = Parse("rent 1800 split with priya and sam")
	if len(d) != 1 || d[0].SplitWith != "priya, sam" {
		t.Fatalf("split-names = %+v", d)
	}
	// Amount before the label still parses; a clause with no amount is dropped.
	d = Parse("just a note, taxi 15")
	if len(d) != 1 || d[0].Label != "taxi" || d[0].MajorString != "15" {
		t.Fatalf("mixed = %+v", d)
	}
}

func TestParseEmpty(t *testing.T) {
	if got := Parse("   "); got != nil {
		t.Errorf("want nil, got %+v", got)
	}
}

func TestAmountFollowsTheCurrency(t *testing.T) {
	for _, tt := range []struct {
		written, code string
		want          int64
	}{{"12.5", "USD", 1250}, {"-0.07", "EUR", -7}, {"1200", "JPY", 1200}} {
		if got, err := (Draft{MajorString: tt.written}).Amount(tt.code, nil); err != nil || got != tt.want {
			t.Errorf("%s %s: %d, %v, want %d", tt.written, tt.code, got, err, tt.want)
		}
	}
	if got, err := (Draft{MajorString: "12.5"}).Amount("JPY", nil); err == nil {
		t.Errorf("half a yen was read as %d", got)
	}
}
