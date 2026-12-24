// SPDX-License-Identifier: MIT

package quantity

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func must(t *testing.T, text string) Decimal {
	t.Helper()
	d, err := Parse(text)
	if err != nil {
		t.Fatalf("Parse(%q): %v", text, err)
	}
	return d
}

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		text  string
		want  Decimal
		shown string
	}{
		{"19.6", 1_960_000_000, "19.6"},
		{" 0.00012 ", 12_000, "0.00012"},
		{".5", 50_000_000, "0.5"},
		{"5.", 500_000_000, "5"},
		{"-0.00000001", -1, "-0.00000001"},
		{"+3", 300_000_000, "3"},
		{"1.500000000000", 150_000_000, "1.5"},
		{"0", 0, "0"},
		{"92233720368.54775807", math.MaxInt64, "92233720368.54775807"},
	} {
		got, err := Parse(tt.text)
		if err != nil || got != tt.want || got.String() != tt.shown {
			t.Errorf("Parse(%q) = %d (%s), %v; want %d (%s)", tt.text, got, got, err, tt.want, tt.shown)
		}
	}
	for text, want := range map[string]error{
		"": ErrInvalid, ".": ErrInvalid, "-": ErrInvalid, "1,5": ErrInvalid, "1e3": ErrInvalid,
		"--1": ErrInvalid, "1.2.3": ErrInvalid, "0.000000001": ErrTooFine, "92233720369": ErrRange,
	} {
		if got, err := Parse(text); !errors.Is(err, want) {
			t.Errorf("Parse(%q) = %d, %v; want %v", text, got, err, want)
		}
	}
	if got := Decimal(math.MinInt64).String(); got != "-92233720368.54775808" {
		t.Errorf("smallest number: %s", got)
	}
}

func TestStoredNumbersComeBackAsTyped(t *testing.T) {
	for _, tt := range []struct {
		stored float64
		want   string
	}{
		{412.6, "412.6"}, {0.1 + 0.2, "0.3"}, {0.000023, "0.000023"}, {-1.005, "-1.005"},
		{67_108_863.12345678, "67108863.12345678"},
	} {
		d, err := FromFloat(tt.stored)
		if err != nil || d.String() != tt.want {
			t.Errorf("FromFloat(%v) = %s, %v; want %s", tt.stored, d, err, tt.want)
		}
		if back, err := d.Float(); err != nil || back != must(t, tt.want).mustFloat(t) {
			t.Errorf("%s is stored as %v, %v", d, back, err)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), 1e12} {
		if d, err := FromFloat(v); err == nil {
			t.Errorf("FromFloat(%v) = %s", v, d)
		}
	}
	// Two neighbours that one float64 stands for are refused, not mixed up.
	if v, err := must(t, "92233720368.54775807").Float(); !errors.Is(err, ErrRange) {
		t.Errorf("stored as %v, %v", v, err)
	}
}

func (d Decimal) mustFloat(t *testing.T) float64 {
	t.Helper()
	v, err := d.Float()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func FuzzFloat(f *testing.F) {
	for _, n := range []int64{0, 1, -1, 1_960_000_000, math.MaxInt64, math.MinInt64} {
		f.Add(n)
	}
	f.Fuzz(func(t *testing.T, n int64) {
		d := Decimal(n)
		back, err := Parse(d.String())
		if err != nil || back != d {
			t.Fatalf("%d is written %s and read %d, %v", n, d, back, err)
		}
		v, err := d.Float()
		if err != nil {
			return
		}
		if again, err := FromFloat(v); err != nil || again != d {
			t.Fatalf("%s is stored as %v and comes back as %s, %v", d, v, again, err)
		}
	})
}

func TestJSON(t *testing.T) {
	type record struct {
		Shares Decimal  `json:"shares"`
		Price  *Decimal `json:"price,omitempty"`
	}
	raw, err := json.Marshal(record{Shares: must(t, "19.6")})
	if err != nil || string(raw) != `{"shares":19.6}` {
		t.Fatalf("%s, %v", raw, err)
	}
	for text, want := range map[string]string{
		`{"shares":19.6}`: "19.6", `{"shares":1e-7}`: "0.0000001", `{"shares":0.30000000000000004}`: "0.3", `{"shares":null}`: "0",
	} {
		var r record
		if err := json.Unmarshal([]byte(text), &r); err != nil || r.Shares.String() != want {
			t.Errorf("%s is read as %s, %v", text, r.Shares, err)
		}
	}
	for _, text := range []string{`{"shares":"x"}`, `{"shares":1e300}`, `{"shares":92233720369}`} {
		var r record
		if err := json.Unmarshal([]byte(text), &r); err == nil {
			t.Errorf("%s is read as %s", text, r.Shares)
		}
	}
}

// The examples of #626.
func TestValue(t *testing.T) {
	for _, tt := range []struct {
		shares, price string
		decimals      int
		want          int64
	}{
		{"100", "19.99", 2, 199_900},       // $1,998.00 before
		{"1000", "12.3456", 2, 1_234_560},  // $12,340.00 before
		{"0.145", "1", 2, 15},              // $0.14 before
		{"1000000", "0.000023", 2, 2_300},  // $0.00 before
		{"412.6", "41.2", 2, 1_699_912},    // the sample household
		{"3", "1500", 0, 4_500},            // yen
		{"2.5", "1.2345", 3, 3_086},        // dinars, 3.08625
		{"-2", "0.0025", 2, -1},            // half a cent goes away from zero
		{"0.00000001", "0.00000001", 2, 0}, // far below a cent
	} {
		got, err := Value(must(t, tt.shares), must(t, tt.price), tt.decimals)
		if err != nil || got != tt.want {
			t.Errorf("%s at %s = %d, %v; want %d", tt.shares, tt.price, got, err, tt.want)
		}
	}
	if got, err := Value(math.MaxInt64, math.MaxInt64, 2); !errors.Is(err, ErrRange) {
		t.Errorf("a value beyond int64 is %d, %v", got, err)
	}
	if _, err := Value(1, 1, 9); !errors.Is(err, ErrRange) {
		t.Errorf("nine decimals: %v", err)
	}
}

func TestMinor(t *testing.T) {
	for _, tt := range []struct {
		minor    int64
		decimals int
		text     string
	}{{1999, 2, "19.99"}, {-5, 3, "-0.005"}, {700, 0, "700"}} {
		d, err := FromMinor(tt.minor, tt.decimals)
		if err != nil || d.String() != tt.text {
			t.Errorf("FromMinor(%d) = %s, %v", tt.minor, d, err)
		}
		if back, err := d.Minor(tt.decimals); err != nil || back != tt.minor {
			t.Errorf("%s back to %d, %v", d, back, err)
		}
	}
	if got, err := must(t, "0.125").Minor(2); err != nil || got != 13 {
		t.Errorf("0.125 is %d cents, %v", got, err)
	}
	if _, err := FromMinor(1, -1); !errors.Is(err, ErrRange) {
		t.Error("negative decimals are accepted")
	}
	if _, err := FromMinor(math.MaxInt64, 0); !errors.Is(err, ErrRange) {
		t.Error("a price beyond the range is accepted")
	}
	if _, err := One.Minor(-1); !errors.Is(err, ErrRange) {
		t.Error("negative decimals are accepted")
	}
}

func TestSums(t *testing.T) {
	if got, err := Sum(must(t, "0.1"), must(t, "0.2")); err != nil || got.String() != "0.3" {
		t.Errorf("0.1 + 0.2 = %s, %v", got, err)
	}
	if got, err := must(t, "0.3").Sub(must(t, "0.1")); err != nil || got.String() != "0.2" {
		t.Errorf("0.3 - 0.1 = %s, %v", got, err)
	}
	if _, err := Sum(math.MaxInt64, 1); !errors.Is(err, ErrRange) {
		t.Error("a sum beyond the range is accepted")
	}
	if _, err := Decimal(math.MinInt64).Sub(1); !errors.Is(err, ErrRange) {
		t.Error("a difference beyond the range is accepted")
	}
}

func TestNearest(t *testing.T) {
	for text, want := range map[string]string{
		"1.5": "1.5", "0.123456784999": "0.12345678", "0.123456785": "0.12345679", "-0.123456785": "-0.12345679",
		" 2.999999999999999999": "3", "0.000000001": "0",
	} {
		if got, err := Nearest(text); err != nil || got.String() != want {
			t.Errorf("%s: %s, %v; want %s", text, got, err, want)
		}
	}
	if _, err := Nearest("one"); !errors.Is(err, ErrInvalid) {
		t.Errorf("read a word: %v", err)
	}
}
