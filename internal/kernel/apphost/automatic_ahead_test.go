// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// TestTheCourseOfAnAccountIsWhatTheAppThenDoes makes households with bills and income that book themselves, workflows
// that move money, and round-ups. It notes the balances that the page of each account expects, and then lets the app run
// on each of the next ninety days. Every balance has to be the expected one.
func TestTheCourseOfAnAccountIsWhatTheAppThenDoes(t *testing.T) {
	seen := map[string]int{}
	for seed := range uint64(24) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { livesAsExpected(t, rand.New(rand.NewPCG(seed, 77)), seen) })
	}
	for _, what := range []string{"schedule", "bill", "debt", "debt with a bill", "euros", "round-up"} {
		if seen[what] < 3 {
			t.Errorf("only %d times: %s", seen[what], what)
		}
	}
}

func livesAsExpected(t *testing.T, rnd *rand.Rand, seen map[string]int) {
	e := newBooks(t)
	e.rate("EUR", "1.25")
	e.account("chk", "Checking", domain.TypeChecking, "USD", 20_000_00)
	e.account("sav", "Savings", domain.TypeSavings, "USD", 9_000_00)
	e.account("eur", "Euros", domain.TypeSavings, "EUR", 8_000_00)
	e.account("visa", "Visa", domain.TypeCreditCard, "USD", -6_000_00)
	for i := range 6 {
		_, err := e.add(fmt.Sprint("shop", i), "chk", "c-food", dollars(1_00+rnd.Int64N(50_00)), false, e.day(15).AddDate(0, 0, -8*i))
		e.ok(err)
	}
	whole := func(most int64) money.Money { return dollars((1 + rnd.Int64N(most)) * 100) }
	cadence := func() domain.RecurringCadence {
		return []domain.RecurringCadence{domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceMonthly, domain.CadenceMonthly}[rnd.IntN(4)]
	}
	later := func() time.Time { return e.day(16 + rnd.IntN(30)) }
	item := func(id string, amount money.Money, pays string) {
		category := "c-food"
		if amount.IsPositive() {
			category = "c-pay"
		}
		_, err := e.h.Recurring.Add(e.ctx, recurring.Draft{ID: id, Name: id, Amount: amount, Cadence: cadence(), NextDue: later(), AccountID: "chk",
			CategoryID: category, PostsItself: true, PaysAccountID: pays, PaysNoDebt: pays == "" && amount.IsNegative()})
		e.ok(err)
	}
	item("Pay", whole(900), "")
	item("Gym", dollars(-whole(60).Amount), "")
	flow := func(id, to string, start workflows.Start, formula string) {
		amount := whole(90)
		_, err := e.h.Workflows.Add(e.ctx, workflows.Draft{ID: id, Name: id, On: true, Start: start, Formula: formula,
			Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "chk", ToAccountID: to, Amount: &amount}}})
		e.ok(err)
	}
	schedule := func() workflows.Start {
		return workflows.Start{Kind: workflows.StartScheduled, Every: cadence(), FirstDay: later()}
	}
	flow("save", "sav", schedule(), "")
	seen["schedule"]++
	flow("never", "sav", schedule(), "net_worth < -90000000")
	if rnd.IntN(2) == 0 {
		flow("with a bill", "sav", workflows.Start{Kind: workflows.StartBillDue}, "")
		seen["bill"]++
	}
	if rnd.IntN(2) == 0 {
		flow("abroad", "eur", schedule(), "")
		seen["euros"]++
	}
	if rnd.IntN(2) == 0 {
		flow("card", "visa", schedule(), "")
		seen["debt"]++
		if rnd.IntN(3) > 0 {
			item("Visa bill", dollars(-whole(90).Amount), "visa")
			seen["debt with a bill"]++
		}
	}
	if rnd.IntN(2) == 0 {
		e.ok(e.app.Store().SetSettingKV(prefs.StorageKey, fmt.Sprintf(`{"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav","roundUpLastPeriod":%q}`,
			[]string{"", "2026-03", "2026-04"}[rnd.IntN(3)])))
		e.ok(e.app.AfterReversal())
		seen["round-up"]++
	}
	expected := map[string]map[time.Time]int64{}
	for _, id := range []string{"chk", "sav", "eur"} {
		details, err := e.h.Accounts.Details(e.ctx, id, 30)
		e.ok(err)
		expected[id] = map[time.Time]int64{}
		for _, day := range details.Ahead {
			expected[id][day.Day] = day.Amount.Amount
		}
	}
	today := e.day(15)
	for i := range dues.CourseDays + 1 {
		day := today.AddDate(0, 0, i)
		e.runDue()
		_, err := e.h.Accounts.RunMonthlyRoundUp(e.ctx, "Round-up")
		e.ok(err)
		for id, days := range expected {
			if want, known := days[day]; known && e.balance(id).Amount != want {
				t.Fatalf("%s holds %v on %s, and its page expected %v", id, e.balance(id), day.Format("Jan 2"), money.New(want, e.balance(id).Currency))
			}
		}
		e.now = e.now.AddDate(0, 0, 1)
	}
	if len(expected["chk"]) < dues.CourseDays || len(expected["sav"]) < dues.CourseDays {
		t.Errorf("the pages expect %d and %d days", len(expected["chk"]), len(expected["sav"]))
	}
}
