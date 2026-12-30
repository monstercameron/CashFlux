// SPDX-License-Identifier: MIT

package saving_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Without growth only the goals that have some are worked out anew. That says the same as a book in which no goal
// grows, whoever looks, also with goals for debts, in other currencies, paused and reached ones.
func TestWithoutGrowthIsAHouseholdThatHasNone(t *testing.T) {
	f := home(t, account("chk", domain.TypeChecking, usd(5_000_000)), debt("visa", domain.TypeCreditCard, usd(300_000)))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	read := read(t, f)
	named := 0
	for seed := range uint64(300) {
		random := rand.New(rand.NewPCG(seed, 712))
		var goals []domain.Goal
		for i := range 1 + random.IntN(5) {
			id := fmt.Sprintf("goal %d", i)
			g := dated(id, []string{"ann", "ben"}[random.IntN(2)], int64(1000+random.IntN(90_000)))
			if random.IntN(4) == 0 {
				g = payoff(id, id, "visa", usd(300_000))
				g.TargetDate = day(9, 18)
			}
			g.TargetDate = g.TargetDate.AddDate(random.IntN(4), random.IntN(5), 0)
			g.ExpectedReturnBips = []int{0, 0, 300, 700}[random.IntN(4)]
			switch random.IntN(6) {
			case 0:
				g.TargetAmount = money.New(g.TargetAmount.Amount, []string{"EUR", "JPY"}[random.IntN(2)])
				g.CurrentAmount = money.Zero(g.TargetAmount.Currency)
			case 1:
				g.PausedUntil = day(5, 1)
			case 2:
				g.CurrentAmount = g.TargetAmount
			case 3:
				g.MonthlyContribution = usd(int64(100 + random.IntN(50_000)))
			}
			goals = append(goals, g)
		}
		still := slices.Clone(goals)
		for i := range still {
			still[i].ExpectedReturnBips = 0
		}
		grows, err := read.With(goals)
		if err != nil {
			t.Fatal(err)
		}
		none, err := read.With(still)
		if err != nil {
			t.Fatal(err)
		}
		for _, member := range []string{"", "ann"} {
			got, flat := toSpend(t, grows, grows.ViewOf(member)), toSpend(t, none, none.ViewOf(member))
			more := flat.Goals.Amount.Amount > got.Goals.Amount.Amount
			if more != (got.GoalsFlat != nil) || more && *got.GoalsFlat != flat.Goals.Amount {
				t.Fatalf("household %d for %q: the goals ask for %v and without growth for %v, want %v", seed, member, got.Goals.Amount, got.GoalsFlat, flat.Goals.Amount)
			}
			if more {
				named++
			}
		}
	}
	if named < 50 {
		t.Errorf("only %d of the households name an amount without growth, too few to compare", named)
	}
}

// Which transfers are still open is found once for a book. To ask it costs the same with a long history.
func TestToSpendLooksForOpenTransfersOnce(t *testing.T) {
	work := func(transfers int) float64 {
		f := home(t, account("chk", domain.TypeChecking, usd(500_000)), account("fund", domain.TypeInvestment, usd(900_000)))
		kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "later", FromID: "chk", DestinationID: "fund", DestinationKind: domain.EarmarkKindAccount,
			Amount: usd(70_000), Currency: "USD", CreatedAt: day(1, 1)})
		var rows []domain.Transaction
		for i := range transfers {
			id := fmt.Sprint("t", i)
			rows = append(rows, domain.Transaction{ID: id + "-out", AccountID: "chk", TransferAccountID: "fund", TransferGroupID: id, Date: day(2, 1), Amount: usd(-1)},
				domain.Transaction{ID: id + "-in", AccountID: "fund", TransferAccountID: "chk", TransferGroupID: id, Date: day(2, 1), Amount: usd(1)})
		}
		kerneltest.Seed(t, f, kernel.Transactions, rows...)
		b := read(t, f)
		if len(b.Waiting) != 1 {
			t.Fatalf("waiting are %v", b.Waiting)
		}
		return testing.AllocsPerRun(5, func() { toSpend(t, b, saving.View{}) })
	}
	if few, many := work(1), work(500); many > few+5 {
		t.Errorf("with 500 transfers it takes %.0f allocations, with one %.0f", many, few)
	}
}
