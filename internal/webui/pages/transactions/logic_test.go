// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestWordsPreservesReview(t *testing.T) {
	for _, w := range []transactions.Waiting{transactions.AllWaiting, transactions.TransfersOnly} {
		out := words(transactions.View{Review: w})
		if out[reviewKey] != string(w) {
			t.Errorf("words(Review=%q): got review=%q", w, out[reviewKey])
		}
		roundTrip := lookOf(out, false).view()
		if roundTrip.Review != w {
			t.Errorf("round-trip Review=%q: got %q", w, roundTrip.Review)
		}
	}
}

func TestSumTextUsesAnswerCase(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	usd := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }

	cases := []struct {
		name string
		ans  transactions.Answer
		want string
	}{
		{"both", transactions.Answer{Case: transactions.SpentAndIn, Spent: usd(25_00), In: usd(100_00)}, "$25.00 spent, $100.00 came in"},
		{"found out", transactions.Answer{Case: transactions.FoundSpent, Spent: usd(10_00)}, "$10.00 spent"},
		{"only in", transactions.Answer{Case: transactions.OnlyIn, In: usd(40_00)}, "$40.00 came in"},
		{"back", transactions.Answer{Case: transactions.CameBack, Back: usd(12_00)}, "$12.00 came back"},
		{"moved", transactions.Answer{Case: transactions.OnlyMoved, Moved: usd(50_00)}, "$50.00 moved"},
		{"account out and in", transactions.Answer{Case: transactions.OneAccount, Out: usd(30_00), In: usd(80_00)}, "$30.00 spent, $80.00 came in"},
		{"missing rate", transactions.Answer{Case: transactions.OnlySpent, Spent: usd(10_00), Missing: []string{"CHF"}}, "$10.00 spent, without CHF"},
		{"spent with uncounted", transactions.Answer{Case: transactions.OnlySpent, Spent: usd(12_00), Uncounted: 2}, "$12.00 spent, 2 not counted"},
		{"uncounted chosen", transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 2}, "none counts as spending"},
		{"uncounted", transactions.Answer{Case: transactions.Uncounted, Spent: usd(99_00)}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sumText(ctx, tc.ans); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if tc.name == "uncounted" && strings.Contains(sumText(ctx, tc.ans), "99") {
				t.Errorf("uncounted should not print amount based on non-zero Spent")
			}
		})
	}
}

func TestCapitalMultibyte(t *testing.T) {
	for in, want := range map[string]string{
		"":          "",
		"today":     "Today",
		"é":         "É",
		"ñ":         "Ñ",
		"miércoles": "Miércoles",
	} {
		if got := capital(in); got != want {
			t.Errorf("capital(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChangeSaysPlural(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	say := func(changed, total int) string {
		s := changeSays(transactions.ChangePreview{Changed: changed, Of: total})[0]
		var args []i18n.Arg
		for _, part := range s.Parts {
			args = append(args, i18n.Str(part.Name, part.Text))
		}
		return i18n.Plural(ctx, s.Key, float64(s.Count), args...)
	}
	if got := say(1, 3); got != "1 of 3 changes." {
		t.Errorf("plural 1: got %q", got)
	}
	if got := say(2, 3); got != "2 of 3 change." {
		t.Errorf("plural 2: got %q", got)
	}
}

func TestStripTargetDay(t *testing.T) {
	dec := func(d int) time.Time { return time.Date(2026, time.December, d, 0, 0, 0, 0, time.UTC) }
	days := []design.StripDay{
		{Day: dec(1), Amount: money.New(100_00, "USD")},
		{Day: dec(4), Amount: money.New(1921_30, "USD")},
		{Day: dec(12), Amount: money.New(250_00, "USD")},
	}
	if got := stripTargetDay("", nil); !got.IsZero() {
		t.Errorf("empty days = %v, want zero", got)
	}
	if got := stripTargetDay("", days); !got.Equal(dec(4)) {
		t.Errorf("initial peak day = %v, want %v", got, dec(4))
	}
	if got := stripTargetDay(design.PartOfDay(dec(12)), days); !got.Equal(dec(12)) {
		t.Errorf("pointed day = %v, want %v", got, dec(12))
	}
}

func TestTimeInCombinations(t *testing.T) {
	feb := time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC)
	jan1 := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	jan31 := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
	y2025 := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		query string
		want  transactions.Time
	}{
		{"", transactions.Time{Kind: transactions.ThisMonth}},
		{"bill=b", transactions.Time{Kind: transactions.AllDays}},
		{"event=e", transactions.Time{Kind: transactions.AllDays}},
		{"document=d", transactions.Time{Kind: transactions.AllDays}},
		{"review=all", transactions.Time{Kind: transactions.AllDays}},
		{"bill=b&months=this", transactions.Time{Kind: transactions.ThisMonth}},
		{"event=e&months=this", transactions.Time{Kind: transactions.ThisMonth}},
		{"document=d&months=this", transactions.Time{Kind: transactions.ThisMonth}},
		{"review=all&months=this", transactions.Time{Kind: transactions.ThisMonth}},
		{"bill=b&months=this&month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"bill=b&months=this&year=2025", transactions.Time{Kind: transactions.Year, From: y2025}},
		{"bill=b&months=this&from=2026-01-01&to=2026-01-31", transactions.Time{Kind: transactions.Days, From: jan1, To: jan31}},
		{"event=e&months=this&month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"document=d&months=this&month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"review=all&months=this&month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"months=this&month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"months=this&year=2025", transactions.Time{Kind: transactions.Year, From: y2025}},
		{"months=this&month=bad", transactions.Time{Kind: transactions.ThisMonth}},
		{"months=all&month=2026-02", transactions.Time{Kind: transactions.AllDays}},
		{"months=3&month=2026-02", transactions.Time{Kind: transactions.Months, Months: 3}},
		{"months=bad&month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"month=2026-02", transactions.Time{Kind: transactions.Month, From: feb}},
		{"year=2025", transactions.Time{Kind: transactions.Year, From: y2025}},
		{"bill=b&months=this&month=2026-02&year=2025", transactions.Time{Kind: transactions.Month, From: feb}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			values, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if got := timeIn(values); got != tc.want {
				t.Errorf("timeIn(%q) = %+v, want %+v", tc.query, got, tc.want)
			}
		})
	}
}

func TestSteppedToCurrent(t *testing.T) {
	today := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		prev string
		cur  string
		want bool
	}{
		{"bill prev month to current", "bill=b&month=2026-11", "bill=b", true},
		{"bill next month to current", "bill=b&month=2027-01", "bill=b", true},
		{"event prev month to current", "event=e&month=2026-11", "event=e", true},
		{"import prev month to current", "document=d&month=2026-11", "document=d", true},
		{"review prev month to current", "review=all&month=2026-11", "review=all", true},
		{"bill prev year to current", "bill=b&year=2025", "bill=b", true},
		{"bill next year to current", "bill=b&year=2027", "bill=b", true},
		{"bare bill no prev", "", "bill=b", false},
		{"plain month to current", "month=2026-11", "", false},
		{"far month to bare bill", "bill=b&month=2026-09", "bill=b", false},
		{"other filter changed too", "bill=b&month=2026-11", "bill=b&account=chk", false},
		{"already has months=this", "bill=b&month=2026-11", "bill=b&months=this", false},
		{"explicit date remains", "bill=b&month=2026-11&year=2025", "bill=b&year=2025", false},
		{"from months=3", "bill=b&month=2026-11&months=3", "bill=b", false},
		{"saved view", "bill=b&month=2026-11", "bill=b&saved=s1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prev, _ := url.ParseQuery(tc.prev)
			cur, _ := url.ParseQuery(tc.cur)
			if got := steppedToCurrent(prev, cur, today); got != tc.want {
				t.Errorf("steppedToCurrent(%q, %q) = %v, want %v", tc.prev, tc.cur, got, tc.want)
			}
		})
	}
}
