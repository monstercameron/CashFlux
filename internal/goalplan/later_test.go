// SPDX-License-Identifier: MIT

package goalplan

import (
	"math/rand"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// A fund wants $1,200.00 by the end of December and had $600.00 when March began: ten months of $60.00.
// A repair takes $400.00 on 18 March. The page said $60.00 a month and July 2027 beside each other (#753).
func TestAPurchaseIsSpreadOverTheMonthsAfterIt(t *testing.T) {
	today := date(2026, time.March, 18)
	fund := domain.Goal{ID: "repairs", TargetAmount: usd(120000), CurrentAmount: usd(20000), TargetDate: date(2026, time.December, 31),
		Moves: []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: today, Amount: usd(40000)}}}
	g := of(t, fund, today)
	// $200.00 and the $60.00 of March leave $940.00 for nine months: $104.45.
	if g.Part.Amount != 6000 || g.Needs.Amount != 6000 || g.Later == nil || *g.Later != usd(10445) {
		t.Fatalf("it asks for %v, now %v, later %v", g.Part, g.Needs, g.Later)
	}
	saver, err := g.Saver(g.Part.Amount)
	if err != nil {
		t.Fatal(err)
	}
	if way, reached, err := Path(saver); err != nil || !reached || len(way) != 10 || way[0] != 26000 {
		t.Errorf("it is reached after %d months, want December: %v, %v", len(way), way, err)
	}
	// Another amount is what somebody tries out. It counts for every month.
	if saver, err = g.Saver(7000); err != nil || saver.Monthly != 7000 || saver.First != 7000 {
		t.Errorf("trying $70.00 gives %+v, %v", saver, err)
	}

	fund.CurrentAmount = usd(26000)
	fund.Contributions = []domain.GoalContribution{{Amount: usd(6000), At: today}}
	if g = of(t, fund, today); !g.Needs.IsZero() || *g.Later != usd(10445) {
		t.Errorf("with the part of March set aside it asks for %v, later %v", g.Needs, g.Later)
	}
	if april := of(t, fund, date(2026, time.April, 1)); april.Part.Amount != 10445 || april.Later != nil {
		t.Errorf("April asks for %v, later %v", april.Part, april.Later)
	}

	fund.Moves = append(fund.Moves, domain.GoalMove{Kind: domain.GoalMoveBack, Day: today, Amount: usd(40000)})
	fund.CurrentAmount = usd(66000)
	if g = of(t, fund, today); g.Later != nil {
		t.Errorf("all of it came back, and it asks for %v later", g.Later)
	}
	fund.Moves, fund.MonthlyContribution = fund.Moves[:1], usd(5000)
	if g = of(t, fund, today); g.Later != nil {
		t.Errorf("a person set $50.00 a month, and it asks for %v later", g.Later)
	}
}

// What is said for the months after this one is what the next month asks for, when this month's part is
// set aside.
func TestTheNextMonthAsksForWhatWasSaid(t *testing.T) {
	source := rand.New(rand.NewSource(753))
	said := 0
	for range 2000 {
		today := date(2026, time.Month(1+source.Intn(12)), 1+source.Intn(28))
		had, spent := source.Int63n(500000), int64(0)
		if had > 0 {
			spent = source.Int63n(had + 1)
		}
		goal := domain.Goal{ID: "g", TargetAmount: usd(1 + source.Int63n(1000000)), CurrentAmount: usd(had - spent), TargetDate: today.AddDate(0, source.Intn(40), source.Intn(28)),
			ExpectedReturnBips: source.Intn(2) * source.Intn(900), Moves: []domain.GoalMove{{Kind: domain.GoalMoveSpent, Day: today, Amount: usd(spent)}}}
		g := of(t, goal, today)
		if g.Later == nil {
			continue
		}
		said++
		saver, err := g.Saver(g.Part.Amount)
		if err != nil {
			t.Fatal(err)
		}
		there, err := grown(saver.Have+saver.First, saver.Growth)
		if err != nil {
			t.Fatal(err)
		}
		goal.CurrentAmount = usd(there)
		next := of(t, goal, dateutil.AddMonths(dateutil.MonthStart(today), 1))
		if next.Part == nil || *next.Part != *g.Later {
			t.Fatalf("%+v on %v says %v for later, and the next month asks for %v", goal, today, g.Later, next.Part)
		}
		way, reached, err := Path(saver)
		if last := MonthsLeft(today, goal.TargetDate); err != nil || !reached || int64(len(way)) > max(last, 2) {
			t.Fatalf("%+v on %v is reached after %d months of %d (%v)", goal, today, len(way), last, err)
		}
	}
	if said < 500 {
		t.Errorf("only %d goals of 2000 were spent from", said)
	}
}
