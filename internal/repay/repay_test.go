// SPDX-License-Identifier: MIT

package repay

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func loan(apr float64, payment int64) domain.Account {
	return domain.Account{
		ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-1, "USD"), InterestRateAPR: &apr, MinPayment: money.New(payment, "USD"), DueDayOfMonth: 15,
	}
}

// vectors calls check with the numbers of each line of a file written by formal/lean/generate.
func vectors(t *testing.T, name string, fields int, check func(v []int64)) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", name))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if len(lines) < 1000 {
		t.Fatalf("%s has only %d lines", name, len(lines))
	}
	for i, line := range lines {
		parts := strings.Split(strings.TrimSpace(line), "\t")
		if len(parts) != fields {
			t.Fatalf("%s line %d has %d fields, want %d", name, i+1, len(parts), fields)
		}
		v := make([]int64, fields)
		for j, part := range parts {
			if v[j], err = strconv.ParseInt(part, 10, 64); err != nil {
				t.Fatal(err)
			}
		}
		check(v)
	}
}

func TestInterestMatchesTheProvedModel(t *testing.T) {
	vectors(t, "loan-interest.tsv", 4, func(v []int64) {
		if got, err := Interest(v[0], float64(v[1])/100, int(v[2])); err != nil || got != v[3] {
			t.Errorf("%v: %d, %v", v, got, err)
		}
	})
	if got, err := Interest(-5, 6, 1); got != 0 || err != nil {
		t.Errorf("nothing owed: %d, %v", got, err)
	}
	if _, err := Interest(100, math.NaN(), 1); err == nil {
		t.Error("a rate that is no number was taken")
	}
	if _, err := Interest(math.MaxInt64, 5000, 12); err == nil {
		t.Error("interest that does not fit was taken")
	}
}

func TestRatedRecalcMatchesTheProvedModel(t *testing.T) {
	vectors(t, "loan-rated-recalc.tsv", 19, func(v []int64) {
		opening := v[0]
		type step struct {
			month         int
			paid, rate    int64
			corr, wantInt int64
			since         int // the month with which the rate begins
		}
		steps := []step{
			{int(v[1]), v[2], v[3], v[4], v[15], 0},
			{int(v[5]), v[6], v[7], v[8], v[16], int(v[13])},
			{int(v[9]), v[10], v[11], v[12], v[17], int(v[14])},
		}
		wantBal := v[18]

		firstAPR := float64(steps[0].rate) / 100
		acct := domain.Account{
			ID: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
			LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-opening, "USD"),
			InterestRateAPR: &firstAPR,
		}
		for _, s := range steps[1:] {
			apr := float64(s.rate) / 100
			if prev, _ := acct.RateAPROn(day(2026, time.Month(s.since), 1)); prev != apr {
				acct = acct.WithRateChange(apr, day(2026, time.Month(s.since), 1))
			}
		}

		var rows []domain.Transaction
		for idx, s := range steps {
			d := day(2026, time.Month(s.month), 5)
			pay := domain.Transaction{
				ID: "p" + strconv.Itoa(idx), AccountID: "loan", TransferAccountID: "chk",
				Date: d, Amount: money.New(s.paid, "USD"),
			}
			rows = append(rows, pay)
			b := NewBook(acct, rows, day(2026, 12, 31))
			var gotInt int64
			if s.corr >= 0 {
				gotInt = s.corr
			} else {
				var err error
				gotInt, err = b.Interest(pay)
				if err != nil {
					t.Fatalf("v=%v step=%d: %v", v, idx, err)
				}
			}
			if gotInt != s.wantInt {
				t.Fatalf("v=%v step=%d: interest=%d, want %d", v, idx, gotInt, s.wantInt)
			}
			rows = append(rows, domain.Transaction{
				ID: ShareID(InterestPrefix, "loan", d), AccountID: "loan",
				Date: d, Amount: money.New(-gotInt, "USD"),
			})
		}
		bal, err := ledger.BalanceThrough(acct, rows, day(2026, 12, 31))
		if err != nil {
			t.Fatalf("v=%v balance: %v", v, err)
		}
		if gotOwed := -bal.Amount; gotOwed != wantBal {
			t.Fatalf("v=%v closing owed=%d, want %d", v, gotOwed, wantBal)
		}
	})
}

func TestPayingEveryTwoWeeksMatchesTheProvedModel(t *testing.T) {
	vectors(t, "loan-weeks.tsv", 4, func(v []int64) {
		want := TwoWeeks{Half: v[1], MoreAYear: v[2], Extra: v[3]}
		if got, err := EveryTwoWeeks(v[0]); err != nil || got != want {
			t.Errorf("%v: %+v, %v", v, got, err)
		}
	})
	if _, err := EveryTwoWeeks(math.MaxInt64 / 4); err == nil {
		t.Error("26 halves that do not fit were taken")
	}
}

// Table 8.4 of OpenStax, Principles of Finance, 8.3: $32,000 at 6% for 36 months, $973.50 a month.
// The book pays parts of a cent as well, a fifth of a cent more each month, so the balances of its later
// rows are up to ten cents lower than those of a lender.
func TestPublishedSchedule(t *testing.T) {
	account := loan(6, 97350)
	terms, err := Of(account, -3200000, 0, day(2026, 1, 15), 15)
	if err != nil || terms.Standing != Ends || terms.Owed != 3200000 {
		t.Fatalf("%+v, %v", terms, err)
	}
	plan, err := terms.With(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Rows) != 36 && len(plan.Rows) != 37 {
		t.Fatalf("%d payments", len(plan.Rows))
	}
	for _, want := range []struct {
		no                int
		interest, balance int64
	}{{1, 16000, 3118650}, {2, 15593, 3036893}, {3, 15184, 2954727}, {33, 1923, 289154}, {34, 1446, 193250}, {35, 966, 96866}} {
		row := plan.Rows[want.no-1]
		if near(row.InterestMinor, want.interest) > 2 || near(row.BalanceMinor, want.balance) > 10 {
			t.Errorf("payment %d: interest %d, balance %d; the book has %d, %d", want.no, row.InterestMinor, row.BalanceMinor, want.interest, want.balance)
		}
	}
	if near(plan.Interest, 304608) > 3 {
		t.Errorf("interest %d; the book has 304608", plan.Interest)
	}
	payment, err := payoff.LevelPayment(3200000, 6, 36)
	if err != nil || payment != 97350 {
		t.Errorf("level payment %d, %v", payment, err)
	}
}

func near(a, b int64) int64 { return max(a-b, b-a) }

// The example loan of CFPB form H-25(B): $162,000 at 3.875% for 30 years, $761.78 a month.
// The first is the loan of the Consumer Financial Protection Bureau's sample closing disclosure, and the
// others are the examples of docs/port/pages/loans.md. A lender rounds to the cent.
func TestWorkOut(t *testing.T) {
	for _, c := range []struct {
		owed   int64
		apr    float64
		months int
		want   int64
	}{
		{162000_00, 3.875, 360, 761_78},
		{24000_00, 7.4, 72, 413_80},
		{24000_00, 7.4, 33, 806_01},
		{5600_00, 0, 28, 200_00},
		{0, 5, 12, 0},
		{100, 5, 0, 0},
	} {
		if got, err := WorkOut(c.owed, c.apr, c.months); got != c.want || err != nil {
			t.Errorf("%+v: %d, %v", c, got, err)
		}
	}
	if _, err := WorkOut(100, math.Inf(1), 12); err == nil {
		t.Error("an endless rate was taken")
	}
	most, err := WorkOut(100_00, 5, payoff.MaxPaymentMonths)
	if more, errMore := WorkOut(100_00, 5, payoff.MaxPaymentMonths+1); more != most || errors.Join(err, errMore) != nil {
		t.Errorf("a term above the longest: %d, not %d", more, most)
	}
}

// A debt whose payment is worked out ends with its term, and what is paid is what was owed and the
// interest. Where rounding does not explain the last payment, that is said.
func TestTheLastPayment(t *testing.T) {
	even := 0
	for _, owed := range []int64{1, 7, 100, 99999, 24000_00, 162000_00} {
		for _, apr := range []float64{0, 0.01, 6, 29.99} {
			for _, months := range []int{1, 2, 36, 360, 1200, 1300} {
				payment, err := WorkOut(owed, apr, months)
				terms := Terms{Standing: Ends, Owed: owed, APR: apr, HasRate: true, Payment: payment, WorkedOut: true, First: day(2026, 1, 15), Day: 15, Left: months}
				plan, errPlan := terms.With(0)
				why, errWhy := terms.Last(plan)
				most, errMost := payoff.RoundingAtMost(apr, terms.Term())
				if err = errors.Join(err, errPlan, errWhy, errMost); err != nil {
					t.Fatal(err)
				}
				rows := plan.Rows
				last := rows[len(rows)-1].PaymentMinor
				if !plan.Clears || len(rows) > months || plan.Paid != owed+plan.Interest || int64(len(rows)-1)*payment+last != plan.Paid {
					t.Errorf("%d at %v in %d: %d payments of %d, the last %d, %d in all", owed, apr, months, len(rows), payment, last, plan.Paid)
				}
				full := len(rows) == terms.Term()
				switch why {
				case SameAsOthers:
					if last != payment || !full {
						t.Errorf("%d at %v in %d: the last payment is %d of %d", owed, apr, months, last, payment)
					}
				case Rounding:
					if last == payment || !full || max(last-payment, payment-last) > most {
						t.Errorf("%d at %v in %d: the last payment is %d of %d, and rounding explains %d", owed, apr, months, last, payment, most)
					}
				case Uneven:
					if full && max(last-payment, payment-last) <= most {
						t.Errorf("%d at %v in %d comes out", owed, apr, months)
					}
				default:
					t.Errorf("%d at %v in %d: %q", owed, apr, months, why)
				}
				if why != Uneven {
					even++
				}
				if payment > most && why == Uneven && apr != 0 {
					if level, err := payoff.MinimumPayment(owed, apr); err != nil || payment != level {
						t.Errorf("%d at %v in %d should come out: %d a month, rounding explains %d", owed, apr, months, payment, most)
					}
				}
			}
		}
	}
	if even < 40 {
		t.Errorf("only %d terms come out", even)
	}
}

func TestTheLastOfARecordedPayment(t *testing.T) {
	for payment, want := range map[int64]LastPayment{50_00: SameAsOthers, 30_00: WhatIsLeft} {
		terms := Terms{Standing: Ends, Owed: 100_00, HasRate: true, Payment: payment, First: day(2026, 1, 15), Day: 15}
		plan, err := terms.With(0)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := terms.Last(plan); got != want || err != nil {
			t.Errorf("%d a month: %q, %v", payment, got, err)
		}
	}
	if got, err := (Terms{WorkedOut: true}).Last(payoff.Schedule{}); got != SameAsOthers || err != nil {
		t.Errorf("no payments: %q, %v", got, err)
	}
	if _, err := (Terms{WorkedOut: true, APR: math.NaN(), Left: 1}).Last(payoff.Schedule{Rows: []payoff.AmortRow{{}}}); err == nil {
		t.Error("a rate that is no number was taken")
	}
}

func TestStandings(t *testing.T) {
	first := day(2026, 1, 15)
	none := loan(6, 50000)
	none.InterestRateAPR = nil
	termed := loan(6, 0)
	termed.TermMonths, termed.OriginationDate = 36, day(2025, 1, 15)
	for name, c := range map[string]struct {
		account  domain.Account
		stated   int64
		includes int64
		want     Standing
	}{
		"ends":             {loan(6, 50000), -1000000, 0, Ends},
		"free of interest": {loan(0, 50000), -1000000, 0, Ends},
		"never":            {loan(12, 10000), -1000000, 0, Never},
		"after taxes":      {loan(12, 20000), -1000000, 10000, Never},
		"no rate":          {none, -1000000, 0, NeedsRate},
		"no payment":       {loan(6, 0), -1000000, 0, NeedsPayment},
		"all taxes":        {loan(6, 100), -1000000, 200, NeedsPayment},
		"worked out":       {termed, -1000000, 0, Ends},
		"paid off":         {loan(6, 50000), 0, 0, PaidOff},
		"in favor":         {loan(6, 50000), 250, 0, InFavor},
	} {
		got, err := Of(c.account, c.stated, c.includes, first, 15)
		if err != nil || got.Standing != c.want {
			t.Errorf("%s: %s, %v; want %s", name, got.Standing, err, c.want)
		}
		if name == "in favor" && (got.Favor != 250 || got.Owed != 0) {
			t.Errorf("%s: %+v", name, got)
		}
		if name == "worked out" && (!got.WorkedOut || got.Left != 24 || !got.TermEnds.Equal(day(2027, 12, 15))) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if _, err := Of(loan(6, 1), math.MinInt64, 0, first, 15); err == nil {
		t.Error("a balance that has no opposite was taken")
	}
	if _, err := Of(loan(math.NaN(), 1), -5, 0, first, 15); err == nil {
		t.Error("a rate that is no number was taken")
	}
	termed.InterestRateAPR = &[]float64{math.NaN()}[0]
	if _, err := Of(termed, -5, 0, first, 15); err == nil {
		t.Error("a payment was worked out from a rate that is no number")
	}
}

func TestLeftAtTerm(t *testing.T) {
	account := loan(6, 30000)
	account.TermMonths, account.OriginationDate = 36, day(2026, 1, 15)
	terms, err := Of(account, -3200000, 0, day(2026, 1, 15), 15)
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := terms.With(0)
	if got := terms.LeftAtTerm(plan); got != plan.Rows[35].BalanceMinor || got <= 0 {
		t.Errorf("%d is left", got)
	}
	enough, _ := terms.With(200000)
	if got := terms.LeftAtTerm(enough); got != 0 {
		t.Errorf("%d is left of a debt that ends", got)
	}
	terms.Left = 0
	if got := terms.LeftAtTerm(plan); got != 0 {
		t.Errorf("%d is left of a term nobody knows", got)
	}
}

func TestNext(t *testing.T) {
	began := domain.Account{OriginationDate: day(2024, 1, 31)}
	later := domain.Account{DueDayOfMonth: 10, OriginationDate: day(2026, 8, 10)}
	due := loan(6, 1)
	due.DueDayOfMonth = 3
	for name, c := range map[string]struct {
		account domain.Account
		want    time.Time
		day     int
	}{
		"payment day":      {loan(6, 1), day(2026, 2, 15), 15},
		"due today":        {due, day(2026, 3, 3), 3},
		"first payment":    {began, day(2026, 2, 28), 31},
		"nobody said":      {domain.Account{}, day(2026, 3, 3), 3},
		"starts in summer": {later, day(2026, 8, 10), 10},
	} {
		got, on := Next(c.account, time.Date(2026, 2, 3, 22, 0, 0, 0, time.UTC))
		if !got.Equal(c.want) || on != c.day {
			t.Errorf("%s: %s, day %d", name, got.Format(time.DateOnly), on)
		}
	}
}

func TestStops(t *testing.T) {
	for _, c := range []struct {
		most     int64
		decimals int
		with     []int64
		want     []int64
	}{
		{0, 2, nil, []int64{0}},
		{50000, 2, nil, []int64{0, 5000, 10000, 15000, 20000, 25000, 30000, 35000, 40000, 45000, 50000}},
		{1000, 2, []int64{250, 0, -3, 250}, []int64{0, 100, 200, 250, 300, 400, 500, 600, 700, 800, 900, 1000}},
		{30000, 0, []int64{1234}, []int64{0, 1234, 5000, 10000, 15000, 20000, 25000, 30000}},
	} {
		if got := Stops(c.most, c.decimals, c.with...); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v", c, got)
		}
	}
	for most := int64(1); most < math.MaxInt64/3; most *= 3 {
		got := Stops(most, 2, 77, most)
		if len(got) > mostStops || got[0] != 0 || !slices.Contains(got, 77) || !slices.Contains(got, most) || !slices.IsSorted(got) {
			t.Errorf("up to %d: %v", most, got)
		}
	}
}

func TestCompare(t *testing.T) {
	at := func(m time.Month, y int, interest int64) Outcome {
		return Outcome{Last: day(y, m, 15), Interest: interest}
	}
	never := Outcome{}
	for name, c := range map[string]struct {
		before, after Outcome
		effect        Effect
		span          Span
		saves         int64
	}{
		"sooner":    {at(3, 2030, 900), at(1, 2028, 400), Sooner, Span{2, 2}, 500},
		"cheaper":   {at(3, 2030, 900), at(3, 2030, 880), Cheaper, Span{}, 20},
		"the same":  {at(3, 2030, 900), at(3, 2030, 900), Same, Span{}, 0},
		"ends now":  {never, at(3, 2030, 900), EndsNow, Span{}, 0},
		"still not": {never, never, Still, Span{}, 0},
	} {
		effect, span, saves, err := Compare(c.before, c.after)
		if effect != c.effect || span != c.span || saves != c.saves || err != nil {
			t.Errorf("%s: %s, %+v, %d, %v", name, effect, span, saves, err)
		}
	}
	if _, _, _, err := Compare(at(1, 2030, math.MinInt64), at(1, 2029, 1)); err == nil {
		t.Error("a difference that does not fit was taken")
	}
	if got := SpanOf(-14); got != (Span{1, 2}) {
		t.Errorf("%+v", got)
	}
}

func TestPayoffPlanUsesCurrentAndFutureRateNotPast(t *testing.T) {
	// Loan started at 6%, rose to 7% on Jul 1. A payoff plan starting Nov 5 uses 7%, not 6%.
	pastChange := loan(6, 1_800_00).WithRateChange(7, day(2026, 7, 1))
	flat7 := loan(7, 1_800_00)
	flat6 := loan(6, 1_800_00)

	nov5 := day(2026, 11, 5)
	gotPast, sumPast, err := OfSummary(pastChange, -296_616_25, 0, Open{Due: nov5, Day: 5})
	if err != nil {
		t.Fatal(err)
	}
	want7, sum7, err := OfSummary(flat7, -296_616_25, 0, Open{Due: nov5, Day: 5})
	if err != nil {
		t.Fatal(err)
	}
	_, sum6, err := OfSummary(flat6, -296_616_25, 0, Open{Due: nov5, Day: 5})
	if err != nil {
		t.Fatal(err)
	}
	if gotPast.APR != 7 || sumPast != sum7 || sumPast.Interest == sum6.Interest {
		t.Fatalf("past change payoff used %v%% (%+v), want 7%% (%+v), not 6%% (%+v)", gotPast.APR, sumPast, sum7, sum6)
	}
	_ = want7

	// Future change on Dec 1: on Nov 20 the next payment is Dec 5, so the plan uses 7%.
	futureChange := loan(6, 1_800_00).WithRateChange(7, day(2026, 12, 1))
	futureChange.DueDayOfMonth = 5
	first, dueDay := Next(futureChange, day(2026, 11, 20))
	if !first.Equal(day(2026, 12, 5)) {
		t.Fatalf("Next = %s, want 2026-12-05", first)
	}
	gotFuture, planFuture, err := OfPlan(futureChange, -296_616_25, 0, Open{Due: first, Day: dueDay})
	if err != nil {
		t.Fatal(err)
	}
	_, plan7, err := OfPlan(flat7, -296_616_25, 0, Open{Due: first, Day: dueDay})
	if err != nil {
		t.Fatal(err)
	}
	if gotFuture.APR != 7 || planFuture.Interest != plan7.Interest || len(planFuture.Rows) != len(plan7.Rows) {
		t.Fatalf("future change payoff used %v%% (interest=%d, months=%d), want 7%% (interest=%d, months=%d)",
			gotFuture.APR, planFuture.Interest, len(planFuture.Rows), plan7.Interest, len(plan7.Rows))
	}
}

// More money each month never costs more interest and never takes longer; the proof is
// more_never_costs_more.
func FuzzMoreNeverCostsMore(f *testing.F) {
	f.Add(int64(3200000), uint16(600), int64(97350), int64(100))
	f.Fuzz(func(t *testing.T, owed int64, rate uint16, payment, extra int64) {
		if owed <= 0 || payment <= 0 || extra < 0 || owed > 1<<40 || payment > 1<<40 || extra > 1<<40 {
			t.Skip()
		}
		terms, err := Of(loan(float64(rate%10000)/100, payment), -owed, 0, day(2026, 1, 15), 15)
		if err != nil || terms.Standing != Ends {
			t.Skip()
		}
		before, errA := terms.With(0)
		after, errB := terms.With(extra)
		if errors.Join(errA, errB) != nil {
			t.Skip()
		}
		if !after.Clears || after.Interest > before.Interest || len(after.Rows) > len(before.Rows) {
			t.Errorf("%d more: interest %d after %d, %d payments after %d", extra, after.Interest, before.Interest, len(after.Rows), len(before.Rows))
		}
	})
}
