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
)

func answerText(t *testing.T, s sheet) string {
	t.Helper()
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", Copy)
	ctx := i18n.WithBundle(context.Background(), bundle)
	var out []string
	for _, sent := range answer(ctx, s) {
		var args []i18n.Arg
		for _, p := range sent.Parts {
			args = append(args, i18n.Str(p.Name, p.Text))
		}
		if sent.Plural {
			out = append(out, i18n.Plural(ctx, sent.Key, float64(sent.Count), args...))
		} else {
			out = append(out, i18n.T(ctx, sent.Key, args...))
		}
	}
	return strings.Join(out, " ")
}

func TestAnswerAlsoWording(t *testing.T) {
	usd := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)

	t.Run("search with future entry says of them", func(t *testing.T) {
		s := sheet{Page: transactions.Page{Today: today, Answer: transactions.Answer{
			Case: transactions.FoundSpent, Count: 2, Spent: usd(10_00), Also: transactions.AlsoLater, AlsoCount: 1,
		}}}
		got := answerText(t, s)
		if !strings.Contains(got, "1 of them is dated later and not counted yet.") {
			t.Errorf("got %q, want '1 of them is dated later and not counted yet.'", got)
		}
	})

	t.Run("search with left-out entry says of them", func(t *testing.T) {
		s := sheet{Page: transactions.Page{Today: today, Answer: transactions.Answer{
			Case: transactions.FoundSpent, Count: 14, Spent: usd(30_00), Also: transactions.AlsoLeftOut, AlsoCount: 2,
		}}}
		got := answerText(t, s)
		if !strings.Contains(got, "2 of them are listed but left out of your reports.") {
			t.Errorf("got %q, want '2 of them are listed but left out of your reports.'", got)
		}
	})

	t.Run("one budget subtracts AlsoCount and keeps more", func(t *testing.T) {
		s := sheet{Page: transactions.Page{
			Today: today,
			About: &transactions.About{Kind: transactions.AboutBudget, Name: "Fun"},
			Answer: transactions.Answer{
				Case: transactions.OneBudget, Count: 5, Uncounted: 1, Spent: usd(40_00), Also: transactions.AlsoLater, AlsoCount: 1,
			},
		}}
		got := answerText(t, s)
		if !strings.Contains(got, "4 transactions count toward Fun") || !strings.Contains(got, "1 more is dated later") {
			t.Errorf("got %q, want 4 counted + 1 more later", got)
		}
	})

	t.Run("month without count keeps more", func(t *testing.T) {
		s := sheet{Page: transactions.Page{Today: today, Answer: transactions.Answer{
			Case: transactions.OnlySpent, Span: transactions.SoFar, From: time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC),
			Count: 3, Spent: usd(50_00), Also: transactions.AlsoLater, AlsoCount: 1,
		}}}
		got := answerText(t, s)
		if !strings.Contains(got, "1 more is dated later and not counted yet.") {
			t.Errorf("got %q, want '1 more is dated later and not counted yet.'", got)
		}
	})

	t.Run("income with missing spending rate says nothing about spending", func(t *testing.T) {
		s := sheet{Page: transactions.Page{Today: today, Answer: transactions.Answer{
			Case: transactions.OnlyInKnown, Span: transactions.OneMonth, From: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
			Count: 2, In: usd(100_00), Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"CHF"}},
			Also: transactions.AlsoNoRate, Missing: []string{"CHF"},
		}}}
		got := answerText(t, s)
		if strings.Contains(got, "nothing") {
			t.Errorf("got %q, must not claim nothing was spent", got)
		}
		if !strings.Contains(got, "In January, $100 came in.") {
			t.Errorf("got %q, want 'In January, $100 came in.'", got)
		}
	})

	t.Run("one account standing wording matches Accounts", func(t *testing.T) {
		bal := func(minor int64) *money.Money { m := money.New(minor, "USD"); return &m }
		cases := []struct {
			name string
			ans  transactions.Answer
			want string
		}{
			{"overdrawn", transactions.Answer{Case: transactions.OneAccount, Balance: bal(96_00), Overdrawn: true, In: usd(0), Out: usd(10_00)}, "Alps is overdrawn by $96 today. In this time $0 went in and $10 went out."},
			{"worth", transactions.Answer{Case: transactions.OneAccount, Balance: bal(299_970_00), Worth: true, In: usd(0), Out: usd(30_00)}, "Alps is worth $299,970 today. In this time $0 went in and $30 went out."},
			{"zero debt", transactions.Answer{Case: transactions.OneAccount, Balance: bal(0), Owed: true, In: usd(10_00), Out: usd(10_00)}, "You owe $0 on Alps today. In this time $10 went in and $10 went out."},
		}
		for _, tc := range cases {
			got := answerText(t, sheet{Page: transactions.Page{Today: today, About: &transactions.About{Kind: transactions.AboutAccount, Name: "Alps"}, Answer: tc.ans}})
			if got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
			}
		}
	})

	t.Run("event back and unrated budget or event omit zero in all", func(t *testing.T) {
		evBack := sheet{Page: transactions.Page{
			Today: today, About: &transactions.About{Kind: transactions.AboutEvent, Name: "Trip"},
			Answer: transactions.Answer{Case: transactions.OneEvent, Count: 2, Spent: usd(0), Back: usd(30_00)},
		}}
		if got := answerText(t, evBack); got != "2 transactions belong to Trip. More came back than you spent, $30 in all." {
			t.Errorf("event back: got %q", got)
		}
		evNoRate := sheet{Page: transactions.Page{
			Today: today, About: &transactions.About{Kind: transactions.AboutEvent, Name: "Trip"},
			Answer: transactions.Answer{Case: transactions.OneEvent, Count: 2, Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"EUR"}}, Also: transactions.AlsoNoRate, Missing: []string{"EUR"}},
		}}
		if got := answerText(t, evNoRate); !strings.HasPrefix(got, "2 transactions belong to Trip.") || strings.Contains(got, "$0 in all") {
			t.Errorf("event unrated: got %q", got)
		}
		budNoRate := sheet{Page: transactions.Page{
			Today: today, About: &transactions.About{Kind: transactions.AboutBudget, Name: "Groceries"},
			Answer: transactions.Answer{Case: transactions.OneBudget, Count: 2, Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"EUR"}}, Also: transactions.AlsoNoRate, Missing: []string{"EUR"}},
		}}
		if got := answerText(t, budNoRate); !strings.HasPrefix(got, "2 transactions count toward Groceries.") || strings.Contains(got, "$0 in all") {
			t.Errorf("budget unrated: got %q", got)
		}
	})
}

func TestAnswerCountsAndAllReasonsTable(t *testing.T) {
	usd := func(minor int64) kernel.Total { return kernel.Total{Amount: money.New(minor, "USD")} }
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	march1 := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	bal := func(minor int64) *money.Money { m := money.New(minor, "USD"); return &m }
	budget := &transactions.About{Kind: transactions.AboutBudget, Name: "Fun"}
	event := &transactions.About{Kind: transactions.AboutEvent, Name: "Trip"}
	acct := &transactions.About{Kind: transactions.AboutAccount, Name: "Checking"}

	cases := []struct {
		name  string
		about *transactions.About
		ans   transactions.Answer
		want  string
	}{
		{
			name: "no entries",
			ans:  transactions.Answer{Case: transactions.NothingListed},
			want: "",
		},
		{
			name:  "budget one counted",
			about: budget,
			ans:   transactions.Answer{Case: transactions.OneBudget, Count: 1, Spent: usd(10_00)},
			want:  "1 transaction counts toward Fun, $10 in all.",
		},
		{
			name:  "budget split and later",
			about: budget,
			ans:   transactions.Answer{Case: transactions.OneBudget, Count: 3, Uncounted: 1, Later: 1, Spent: usd(70_00), Also: transactions.AlsoParts},
			want:  "2 transactions count toward Fun, $70 in all. Of split payments, only the matching parts are counted. 1 more is dated later and not counted yet.",
		},
		{
			name:  "budget unrated split left and later",
			about: budget,
			ans:   transactions.Answer{Case: transactions.OneBudget, Count: 5, Uncounted: 2, LeftOut: 1, Later: 1, Spent: kernel.Total{Amount: money.New(70_00, "USD"), Missing: []string{"CHF"}}, Also: transactions.AlsoNoRate, Missing: []string{"CHF"}},
			want:  "3 transactions count toward Fun, $70 in all. That leaves out amounts in CHF, which have no exchange rate. 1 more is listed but left out of your reports. 1 more is dated later and not counted yet.",
		},
		{
			name:  "budget all unrated plus later",
			about: budget,
			ans:   transactions.Answer{Case: transactions.OneBudget, Count: 2, Uncounted: 1, Later: 1, Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"CHF"}}, Also: transactions.AlsoNoRate, Missing: []string{"CHF"}},
			want:  "1 transaction counts toward Fun. That leaves out amounts in CHF, which have no exchange rate. 1 more is dated later and not counted yet.",
		},
		{
			name:  "budget only one left out",
			about: budget,
			ans:   transactions.Answer{Case: transactions.OneBudget, Count: 1, Uncounted: 1, LeftOut: 1, Spent: usd(0), Also: transactions.AlsoLeftOut, AlsoCount: 1},
			want:  "1 transaction matches. It is listed but left out of your reports.",
		},
		{
			name:  "budget only one dated later",
			about: budget,
			ans:   transactions.Answer{Case: transactions.OneBudget, Count: 1, Uncounted: 1, Later: 1, Spent: usd(0), Also: transactions.AlsoLater, AlsoCount: 1},
			want:  "1 transaction matches. It is dated later and not counted yet.",
		},
		{
			name:  "event left and later with counted",
			about: event,
			ans:   transactions.Answer{Case: transactions.OneEvent, Count: 4, Uncounted: 2, LeftOut: 1, Later: 1, Spent: usd(110_00), Also: transactions.AlsoLeftOut, AlsoCount: 1},
			want:  "2 transactions belong to Trip, $110 in all. 1 more is listed but left out of your reports. 1 more is dated later and not counted yet.",
		},
		{
			name:  "event left and later nothing counts",
			about: event,
			ans:   transactions.Answer{Case: transactions.OneEvent, Count: 2, Uncounted: 2, LeftOut: 1, Later: 1, Spent: usd(0), Also: transactions.AlsoLeftOut, AlsoCount: 1},
			want:  "2 transactions match. 1 of them is listed but left out of your reports. 1 of them is dated later and not counted yet.",
		},
		{
			name:  "event with balance correction",
			about: event,
			ans:   transactions.Answer{Case: transactions.OneEvent, Count: 2, Uncounted: 1, Spent: usd(50_00)},
			want:  "1 transaction belongs to Trip, $50 in all. 1 more is listed and not counted.",
		},
		{
			name: "month with left out and later",
			ans:  transactions.Answer{Case: transactions.OnlySpent, Span: transactions.SoFar, From: march1, Count: 4, Uncounted: 2, LeftOut: 1, Later: 1, Spent: usd(50_00), Also: transactions.AlsoLeftOut, AlsoCount: 1},
			want: "So far in March, you spent $50. 1 more is listed but left out of your reports. 1 more is dated later and not counted yet.",
		},
		{
			name:  "one account ignores left out uncounted but names later",
			about: acct,
			ans:   transactions.Answer{Case: transactions.OneAccount, Balance: bal(100_00), In: usd(10_00), Out: usd(20_00), Uncounted: 2, Later: 1, Also: transactions.AlsoLater, AlsoCount: 1},
			want:  "Checking holds $100 today. In this time $10 went in and $20 went out. 1 more is dated later and not counted yet.",
		},
		{
			name: "search with uncounted only uses of them",
			ans:  transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 2, LeftOut: 1, Later: 1, Also: transactions.AlsoLeftOut, AlsoCount: 1},
			want: "2 transactions match. 1 of them is listed but left out of your reports. 1 of them is dated later and not counted yet.",
		},
		{
			name: "single uncounted later says it is",
			ans:  transactions.Answer{Case: transactions.Uncounted, Count: 1, Uncounted: 1, Later: 1, Also: transactions.AlsoLater, AlsoCount: 1},
			want: "1 transaction matches. It is dated later and not counted yet.",
		},
		{
			name: "all uncounted later say they are",
			ans:  transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 2, Later: 2, Also: transactions.AlsoLater, AlsoCount: 2},
			want: "2 transactions match. They are dated later and not counted yet.",
		},
		{
			name: "single found left out says it is",
			ans:  transactions.Answer{Case: transactions.Found, Count: 1, LeftOut: 1, Also: transactions.AlsoLeftOut, AlsoCount: 1},
			want: "1 transaction matches. It is listed but left out of your reports.",
		},
		{
			name: "all found left out say they are",
			ans:  transactions.Answer{Case: transactions.Found, Count: 3, LeftOut: 3, Also: transactions.AlsoLeftOut, AlsoCount: 3},
			want: "3 transactions match. They are listed but left out of your reports.",
		},
		{
			name: "all uncounted balance corrections say they are",
			ans:  transactions.Answer{Case: transactions.Uncounted, Count: 2, Uncounted: 2},
			want: "2 transactions match. They are listed and not counted.",
		},
		{
			name: "month income and net money back",
			ans: transactions.Answer{
				Case: transactions.InAndBack, Span: transactions.SoFar, From: march1,
				In: usd(1_000_00), Back: usd(200_00), Net: bal(1_200_00),
			},
			want: "So far in March, $1,000 came in and $200 came back. Net: $1,200 more came in than went out.",
		},
		{
			name: "filtered income and net money back",
			ans: transactions.Answer{
				Case: transactions.FoundInBack, Count: 3,
				In: usd(1_000_00), Back: usd(200_00), Net: bal(1_200_00),
			},
			want: "3 transactions match. $1,000 came in and $200 came back. Net: $1,200 more came in than went out.",
		},
		{
			name: "month money back with missing spending rate",
			ans:  transactions.Answer{Case: transactions.CameBackKnown, Span: transactions.SoFar, From: march1, Back: usd(20_00), Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"CHF"}}, Also: transactions.AlsoNoRate, Missing: []string{"CHF"}},
			want: "So far in March, $20 came back. That leaves out amounts in CHF, which have no exchange rate.",
		},
		{
			name: "search money back with missing spending rate",
			ans:  transactions.Answer{Case: transactions.FoundBackKnown, Count: 2, Back: usd(20_00), Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"CHF"}}, Also: transactions.AlsoNoRate, Missing: []string{"CHF"}},
			want: "2 transactions match. $20 came back. That leaves out amounts in CHF, which have no exchange rate.",
		},
		{
			name:  "event money back with missing spending rate",
			about: event,
			ans:   transactions.Answer{Case: transactions.OneEvent, Count: 2, Back: usd(20_00), Spent: kernel.Total{Amount: money.Zero("USD"), Missing: []string{"CHF"}}, Also: transactions.AlsoNoRate, Missing: []string{"CHF"}},
			want:  "2 transactions belong to Trip. $20 came back. That leaves out amounts in CHF, which have no exchange rate.",
		},
		{
			name:  "event money back with known rates",
			about: event,
			ans:   transactions.Answer{Case: transactions.OneEvent, Count: 2, Back: usd(20_00)},
			want:  "2 transactions belong to Trip. More came back than you spent, $20 in all.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := answerText(t, sheet{Page: transactions.Page{Today: today, About: tc.about, Answer: tc.ans}})
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReviewOpeningSingleReadyWording(t *testing.T) {
	p := &ledger{}
	s := sheet{review: transactions.Review{Count: 1, Ready: 1}}
	got := p.reviewOpening(s)
	if got == nil || len(got.Answer) != 2 {
		t.Fatalf("expected 2 sentences, got %#v", got)
	}
	if got.Answer[1].Key != "web.transactions.review.ready.one" {
		t.Errorf("got key %q, want %q", got.Answer[1].Key, "web.transactions.review.ready.one")
	}
}

func TestAnswerSubjectDropsWhatTheArrowsTurn(t *testing.T) {
	if got := answerSubject(look{words: "month=2026-11"}); got != "" {
		t.Errorf("month only = %q, want empty", got)
	}
	a := answerSubject(look{words: "account=chk&month=2026-11"})
	b := answerSubject(look{words: "account=chk&month=2026-12"})
	if a != b || a != "account=chk" {
		t.Errorf("same account across months = %q vs %q, want account=chk", a, b)
	}
	for _, words := range []string{"account=chk&year=2025", "account=chk&year=2026", "account=chk&months=this"} {
		if got := answerSubject(look{words: words}); got != a {
			t.Errorf("%s = %q, want %q", words, got, a)
		}
	}
	if got := answerSubject(look{words: "account=chk&months=3"}); got == a {
		t.Error("three months have the subject of one")
	}
	if rev := answerSubject(look{words: "review=1"}); rev == "" || rev == a {
		t.Errorf("review subject = %q, want distinct non-empty subject", rev)
	}
}
