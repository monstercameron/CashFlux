// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions

import (
	"context"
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
		return i18n.Plural(ctx, s.Key, float64(changed), args...)
	}
	if got := say(1, 1); got != "1 of 1 changes." {
		t.Errorf("plural 1: got %q", got)
	}
	if got := say(2, 3); got != "2 of 3 change." {
		t.Errorf("plural 2: got %q", got)
	}
}

func TestOwnValueFormatting(t *testing.T) {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	if got := ownValue(ctx, money.New(12_50, "USD")); got != "$12.50" {
		t.Errorf("money: got %q", got)
	}
	if got := ownValue(ctx, time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)); got != "Dec\u00a022,\u00a02026" {
		t.Errorf("date: got %q", got)
	}
	if got := ownValue(ctx, []string{"a", "b"}); got != "a, b" {
		t.Errorf("slice: got %q", got)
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
