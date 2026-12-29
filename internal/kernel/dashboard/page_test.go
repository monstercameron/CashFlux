// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/idlecash"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	saved "github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/safespend"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// sample is the household of the old tests, seen by the new page.
func sample(t *testing.T) (*kerneltest.Fixture, dashboard.API) {
	f, _ := household(t)
	return f, dashboard.New(f.Kernel)
}

func home(t *testing.T, api dashboard.API, memberID string, tiles ...string) dashboard.Page {
	t.Helper()
	view := dashboard.View{MemberID: memberID, Tiles: map[string]widgetcfg.Config{}}
	for _, tile := range tiles {
		view.Tiles[tile] = nil
	}
	page, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func repeating(id string, amount int64, due time.Time) domain.Recurring {
	return domain.Recurring{ID: id, Label: id, Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: due}
}

func saving(id string, target int64, until time.Time) domain.Goal {
	return domain.Goal{ID: id, Name: id, TargetAmount: usd(target), CurrentAmount: usd(0), TargetDate: until}
}

// setAside is a goal without a target day that has some money in the checking account.
func setAside(id string, amount int64) domain.Goal {
	goal := saving(id, 2*amount, time.Time{})
	goal.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: usd(amount)}}
	return goal
}

// transfer is money that was shared out for the fund and is still in the checking account.
func transfer(id string, amount int64) domain.Earmark {
	return domain.Earmark{ID: id, FromID: "checking", DestinationID: "fund", DestinationKind: domain.EarmarkKindAccount, Amount: usd(amount), Currency: "USD"}
}

func fund() domain.Account {
	a := account("fund", "USD", 0)
	a.Type = domain.TypeInvestment
	return a
}

func TestSpendable(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 31)), repeating("april", 50000, on(4, 1)))
	kerneltest.Seed(t, f, kernel.Goals, saving("trip", 70000, on(9, 18)))
	s := home(t, api, "").Spendable
	// 198000 in checking and 5000 euro cents; 40000 for the rent and 70000 over seven months, this one included.
	if s.State != dashboard.Fine || !s.Until.Equal(on(3, 31)) || s.Cash.Amount != usd(208000) || s.Bills.Amount != usd(40000) ||
		s.BillCount != 1 || s.Goals.Amount != usd(10000) || s.Left.Amount != usd(158000) || s.Lacking != usd(0) || !s.Left.Complete() {
		t.Errorf("fine: %+v", s)
	}
	for _, c := range []struct {
		rent, lacking int64
		state         dashboard.SpendState
	}{{198000, 0, dashboard.Spent}, {200000, 2000, dashboard.GoalsShort}, {208001, 1, dashboard.Short}} {
		kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", c.rent, on(3, 31)))
		if s := home(t, api, "").Spendable; s.State != c.state || s.Lacking != usd(c.lacking) {
			t.Errorf("rent of %d: %s, %v missing", c.rent, s.State, s.Lacking)
		}
	}
}

// What is late is taken off, and what is paid or charged to a card is not (#537).
func TestSpendableTakesOffWhatIsStillOwed(t *testing.T) {
	f, api := sample(t)
	late, paid, onCard := repeating("late", 30000, on(3, 10)), repeating("paid", 7000, on(3, 25)), repeating("on card", 900, on(3, 12))
	card := account("visa", "USD", 0)
	card.Type, card.Class, onCard.AccountID = domain.TypeCreditCard, domain.ClassLiability, "visa"
	kerneltest.Seed(t, f, kernel.Accounts, card)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 31)), late, paid, onCard)
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:paid|2026-03-25":1}`)
	page := home(t, api, "", dashboard.TileBills)
	s := page.Spendable
	if s.Late.Amount != usd(30000) || s.LateCount != 1 || s.Bills.Amount != usd(40000) || s.BillCount != 1 || s.Left.Amount != usd(208000-70000) {
		t.Errorf("%+v", s)
	}
	if page.Late.Total.Amount != usd(30900) || page.Late.Count != 2 {
		t.Errorf("late in all: %+v", page.Late)
	}
	if b := page.Tiles.Bills; b.Total != 1 || b.Due.Amount != usd(40000) || b.Rows[0].Name != "rent" {
		t.Errorf("tile: %+v", b)
	}
}

// The line of the cash goes through every payment that is taken off, and ends at what is left.
func TestTheCashDayByDay(t *testing.T) {
	f, api := sample(t)
	twice := repeating("twice", 1000, on(3, 4))
	twice.Cadence = domain.CadenceWeekly
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 20)), repeating("late", 30000, on(3, 10)), twice)
	kerneltest.Seed(t, f, kernel.Goals, saving("trip", 60000, on(9, 18)), setAside("car", 12000))
	kerneltest.Seed(t, f, kernel.Accounts, fund())
	kerneltest.Seed(t, f, kernel.Earmarks, transfer("later", 700))
	f.Store.Write(t, "appkv", bills.KeepKey, `{"Amount":150000,"Currency":"USD"}`)
	page := home(t, api, "", dashboard.TileAttention)
	line, s := page.Cash, page.Spendable
	// "twice" was missed on the 4th and the 11th, and is due again today and on the 25th.
	if line == nil || len(line.Days) != 14 || !line.Days[0].Day.Equal(on(3, 18)) || !line.Days[13].Day.Equal(s.Until) {
		t.Fatalf("%+v", line)
	}
	for i, want := range map[int]int64{0: 208000 - 30000 - 1000 - 1000, 1: 176000, 2: 136000, 6: 136000, 7: 135000, 13: 135000} {
		if line.Days[i].Amount != usd(want) {
			t.Errorf("day %d: %v, want %d", i, line.Days[i].Amount, want)
		}
	}
	if line.Start.Amount != usd(208000) || line.Low.Amount != usd(135000) || !line.Low.Day.Equal(on(3, 25)) || line.Keep != usd(150000) || line.Tight != dues.BelowKeep {
		t.Errorf("%+v", line)
	}
	if s.Aside.Amount != usd(12000) || s.Planned.Amount != usd(700) || line.Days[13].Amount != usd(s.Left.Amount.Amount+s.Aside.Amount.Amount+s.Goals.Amount.Amount+s.Planned.Amount.Amount+s.Keep.Amount) {
		t.Errorf("it ends at %v, and of that is left %+v", line.Days[13].Amount, s)
	}
	if s.State != dashboard.KeepShort || s.Keep != usd(113728) || s.KeepLacking != usd(36272) || s.Lacking != usd(36272) || s.Left.Amount != usd(0) {
		t.Errorf("what stays: %+v", s)
	}
	if len(line.Moves) != s.LateCount+s.BillCount {
		t.Fatalf("%d moves, %d late and %d open", len(line.Moves), s.LateCount, s.BillCount)
	}
	if first := line.Moves[0]; !first.Late || !first.Day.Equal(on(3, 18)) || !first.Amount.IsNegative() || first.RecordID != "recurring:"+first.Name {
		t.Errorf("%+v", first)
	}
	for _, need := range page.Needs {
		if need.Name == "twice" && need.Missed != 1 {
			t.Errorf("%+v", need)
		}
	}
}

func TestTheCashWithoutARateOrAnAccount(t *testing.T) {
	f, api := sample(t)
	foreign := repeating("abroad", 0, on(3, 20))
	foreign.Amount = money.New(-5000, "GBP")
	kerneltest.Seed(t, f, kernel.Recurring, foreign)
	line := home(t, api, "").Cash
	if len(line.Moves) != 1 || line.Moves[0].Amount != foreign.Amount || !slices.Equal(line.Missing, []string{"GBP"}) || line.Low.Amount != usd(208000) || line.Tight != dues.Calm {
		t.Errorf("%+v", line)
	}
	_, empty := fresh(t)
	if line := home(t, empty, "").Cash; line != nil {
		t.Errorf("without an account: %+v", line)
	}
}

func TestTheCashOfTheMonthSoFar(t *testing.T) {
	f, api := sample(t)
	past := home(t, api, "").Cash.Past
	if len(past) != 17 || !past[0].Day.Equal(on(3, 1)) || !past[16].Day.Equal(on(3, 17)) {
		t.Fatalf("%+v", past)
	}
	for d, want := range map[int]int64{1: 260000, 2: 220000, 4: 220000, 5: 215000, 10: 205000, 12: 209000, 17: 209000} {
		if past[d-1].Amount != usd(want) {
			t.Errorf("on day %d: %v, want %d", d, past[d-1].Amount, want)
		}
	}
	f.Clock.Set(time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC))
	if past = home(t, api, "").Cash.Past; past != nil {
		t.Errorf("on the first of the month: %+v", past)
	}
	f, api = fresh(t)
	young := account("young", "USD", 700)
	young.BalanceAsOf = time.Date(2026, 3, 16, 20, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Accounts, young)
	if past = home(t, api, "").Cash.Past; len(past) != 2 || !past[0].Day.Equal(on(3, 16)) || past[0].Amount != usd(700) {
		t.Errorf("an account since the 16th: %+v", past)
	}
}

// Somebody can plan a budget that begins next month. Home leaves it out until then, as Budgets does, and has
// one that begins later this month.
func TestABudgetIsOnHomeFromTheMonthItBegins(t *testing.T) {
	f, api := household(t)
	budget := func(id string, period domain.Period, begins time.Time) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: "home", Period: period, Limit: usd(90000), EffectiveFrom: begins}
	}
	month := time.Date(kerneltest.Now.Year(), kerneltest.Now.Month(), 1, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, f, kernel.Budgets, budget("always", domain.PeriodSemimonthly, time.Time{}), budget("now", domain.PeriodSemimonthly, month.AddDate(0, 0, 15)),
		budget("later", domain.PeriodWeekly, month.AddDate(0, 0, 21)), budget("next", domain.PeriodSemimonthly, month.AddDate(0, 1, 0)))
	b := home(t, api, "", dashboard.TileBudgets).Tiles.Budgets
	if b.Total != 3 || len(b.Rows) != 3 {
		t.Fatalf("Home has %d budgets: %+v", b.Total, b.Rows)
	}
	for _, row := range b.Rows {
		if row.Limit.Amount != 90000 || row.ID == "later" && (row.Pace != 0 || !row.Spent.IsZero()) {
			t.Errorf("%+v", row)
		}
	}
}

func TestABudgetOfOneMemberNamesThem(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam"})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "own", CategoryID: "food", Scope: domain.ScopeIndividual, OwnerID: "sam", Period: domain.PeriodMonthly, Limit: usd(90000)},
		domain.Budget{ID: "shared", CategoryID: "home", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Period: domain.PeriodMonthly, Limit: usd(90000)})
	owners := map[string]string{}
	for _, row := range home(t, api, "", dashboard.TileBudgets).Tiles.Budgets.Rows {
		owners[row.ID] = row.Owner
	}
	if len(owners) != 2 || owners["own"] != "Sam" || owners["shared"] != "" {
		t.Errorf("%v", owners)
	}
}

// Money that is set aside for goals is not money to spend, and Home says when the bills need it (#584).
func TestWhatIsSetAsideIsNotForSpending(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	hers := setAside("hers", 50000)
	hers.OwnerID = "ann"
	// What an older version stored without an account may be anywhere.
	loose := saving("loose", 90000, time.Time{})
	loose.AccountID, loose.CurrentAmount = "checking", usd(3000)
	kerneltest.Seed(t, f, kernel.Goals, hers, loose)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 31)))
	for _, c := range []struct {
		rent, left, lacking int64
		state               dashboard.SpendState
	}{{40000, 118000, 0, dashboard.Fine}, {158000, 0, 0, dashboard.Spent}, {158100, -100, 100, dashboard.AsideShort}, {208000, -50000, 50000, dashboard.AsideShort}, {208100, -50100, 100, dashboard.Short}} {
		kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", c.rent, on(3, 31)))
		if s := home(t, api, "").Spendable; s.State != c.state || s.Left.Amount != usd(c.left) || s.Lacking != usd(c.lacking) || s.Aside.Amount != usd(50000) || s.Loose.Amount != usd(3000) {
			t.Errorf("rent of %d: %+v", c.rent, s)
		}
	}
	// When the account belongs to everybody, nobody can spend what is in it for Ann's goal.
	shared := account("checking", "USD", 100000)
	shared.OwnerID = domain.GroupOwnerID
	kerneltest.Seed(t, f, kernel.Accounts, shared)
	if s := home(t, api, "ben").Spendable; s.Aside.Amount != usd(50000) {
		t.Errorf("for Ben: %+v", s)
	}
}

// Every page that says what can be spent says the same (#537).
func TestEveryPageSaysTheSameIsLeft(t *testing.T) {
	f, api := sample(t)
	card, locked, broke, hidden := account("visa", "USD", -90000), account("locked", "USD", 900), account("broke", "USD", -700), account("hidden", "USD", 5000)
	card.Type, card.Class, card.DueDayOfMonth, card.MinPayment = domain.TypeCreditCard, domain.ClassLiability, 25, usd(3500)
	locked.LockUntil, hidden.ExcludeFromNetWorth = on(6, 1), true
	kerneltest.Seed(t, f, kernel.Accounts, card, locked, broke, hidden, fund())
	onCard, weekly := repeating("on card", 900, on(3, 22)), repeating("weekly", 250, on(3, 6))
	onCard.AccountID, weekly.Cadence = "visa", domain.CadenceWeekly
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 31)), repeating("late", 30000, on(3, 10)), repeating("paid", 7000, on(3, 25)), onCard, weekly)
	kerneltest.Seed(t, f, kernel.Goals, saving("trip", 70000, on(9, 18)), setAside("car", 12000))
	kerneltest.Seed(t, f, kernel.Earmarks, transfer("later", 700))
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:paid|2026-03-25":1}`)
	f.Store.Write(t, "appkv", bills.KeepKey, `{"Amount":20000,"Currency":"USD"}`)

	s := home(t, api, "").Spendable
	// 208000 in cash; 700 is overdrawn (broke), 30000 and 250 are late, 40000, 3500 and twice 250 are open,
	// 10000 is for the trip, 12000 is set aside for the car, 700 is still to go to the fund, and 20000 stay.
	if s.Overdrawn.Amount != usd(700) || s.Left.Amount != usd(208000-700-30250-44000-10000-12000-700-20000) {
		t.Fatalf("%+v", s)
	}
	at, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (safespend.Household, error) {
		settings, failed := kernel.Settings(r)
		out := safespend.Household{Rates: kernelread.Rates(settings), Today: f.Kernel.Now()}
		var errs [7]error
		out.Keep, errs[6] = kernelread.AmountToKeep(r, out.Rates)
		out.Accounts, errs[0] = kernel.List(r, kernel.Accounts)
		out.Transactions, errs[1] = kernel.List(r, kernel.Transactions)
		out.Goals, errs[2] = kernel.List(r, kernel.Goals)
		out.Recurring, errs[3] = kernelread.Recurring(r)
		out.Earmarks, errs[5] = kernel.List(r, kernel.Earmarks)
		out.Settled, errs[4] = kernelread.Settled(r)
		return out, errors.Join(append(errs[:], failed)...)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := s.Left.Amount.Amount
	if answer, err := at.Answer(); err != nil || answer.Left != want {
		t.Errorf("the shared function: %+v, %v", answer, err)
	}
	vars := engineenv.Vars(engineenv.Data{Accounts: at.Accounts, Transactions: at.Transactions, Goals: at.Goals, Recurring: at.Recurring, Earmarks: at.Earmarks,
		Keep: at.Keep, Settled: at.Settled, Rates: at.Rates, Now: at.Today})
	if got := vars["safe_to_spend"]; got != float64(want)/100 {
		t.Errorf("safe_to_spend is %v", got)
	}
	idle, err := idlecash.FromLedger(idlecash.LedgerInputs{Accounts: at.Accounts, Transactions: at.Transactions, Goals: at.Goals, Recurring: at.Recurring, Earmarks: at.Earmarks,
		Keep: at.Keep, Settled: at.Settled, Rates: at.Rates, Now: at.Today, BenchmarkAPRPercent: 4})
	if err != nil || idle.IdleMinor != want {
		t.Errorf("idle cash: %+v, %v", idle, err)
	}
}

// Whatever the household has, wants and owes: the lines of the answer add up to it, and each one that can
// be below zero has a state that says so.
func TestTheLinesOfTheAnswerAddUp(t *testing.T) {
	random := uint64(342)
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Accounts, fund())
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"})
	seen := map[dashboard.SpendState]int{}
	for range 400 {
		some := func(most int64) int64 {
			random ^= random << 13
			random ^= random >> 7
			random ^= random << 17
			return int64(random>>63) * int64(random%uint64(most))
		}
		kerneltest.Seed(t, f, kernel.Accounts, account("broke", "USD", -some(80000)))
		kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 1+some(150000), on(3, 31)), repeating("late", 1+some(90000), on(3, 10)))
		kerneltest.Seed(t, f, kernel.Goals, saving("trip", 7+some(300000), on(9, 18)), setAside("car", 1+some(90000)))
		kerneltest.Seed(t, f, kernel.Earmarks, transfer("later", 1+some(20000)))
		f.Store.Write(t, "appkv", bills.KeepKey, fmt.Sprintf(`{"Amount":%d,"Currency":"USD"}`, some(120000)))
		for _, member := range []string{"", "ann"} {
			page := home(t, api, member)
			s := page.Spendable
			sum := s.Overdrawn.Amount.Amount + s.Late.Amount.Amount + s.Bills.Amount.Amount + s.Aside.Amount.Amount + s.Goals.Amount.Amount + s.Planned.Amount.Amount + s.Keep.Amount + s.Left.Amount.Amount
			if sum != s.Cash.Amount.Amount {
				t.Fatalf("%q: the lines come to %d: %+v", member, sum, s)
			}
			if page.Cash != nil && len(page.Cash.Days) > 0 {
				chartEnd := page.Cash.Days[len(page.Cash.Days)-1].Amount.Amount
				if chartEnd-s.SpokenFor.Amount != s.Left.Amount.Amount {
					t.Fatalf("%q: chart end %d less spoken for %d != left %d", member, chartEnd, s.SpokenFor.Amount, s.Left.Amount.Amount)
				}
			}
			fine := s.State == dashboard.Fine || s.State == dashboard.Spent
			if s.State != dashboard.Unknown && (fine != s.Lacking.IsZero() || (s.State == dashboard.Fine) != s.Left.Amount.IsPositive() || s.State == dashboard.KeepShort && !s.Left.Amount.IsZero()) {
				t.Fatalf("%q: %+v", member, s)
			}
			seen[s.State]++
		}
	}
	for _, state := range []dashboard.SpendState{dashboard.Fine, dashboard.KeepShort, dashboard.GoalsShort, dashboard.AsideShort, dashboard.Short} {
		if seen[state] == 0 {
			t.Errorf("%s never came: %v", state, seen)
		}
	}
}

// R7-14-1: an overdrawn cash account is taken off Spendable as Overdrawn, so the chart's last day
// less SpokenFor equals Left, and Cash keeps only positive spendable accounts.
func TestOverdrawnAccountAgreesBetweenChartAndHeadline(t *testing.T) {
	f, api := sample(t)
	// sample() has $2,080 in positive cash; add an overdrawn account at -$500.
	kerneltest.Seed(t, f, kernel.Accounts, account("over", "USD", -500_00))
	kerneltest.Seed(t, f, kernel.Goals, setAside("car", 120_00))
	page := home(t, api, "")
	s := page.Spendable
	if s.Cash.Amount != usd(2080_00) || s.Overdrawn.Amount != usd(500_00) {
		t.Fatalf("Cash=%v Overdrawn=%v, want $2,080 and $500", s.Cash.Amount, s.Overdrawn.Amount)
	}
	last := page.Cash.Days[len(page.Cash.Days)-1].Amount.Amount
	if last-s.SpokenFor.Amount != s.Left.Amount.Amount {
		t.Fatalf("chart last day (%d) - SpokenFor (%d) = %d, want Left (%d)", last, s.SpokenFor.Amount, last-s.SpokenFor.Amount, s.Left.Amount.Amount)
	}
	// Household B numbers from specialist-14: $19,899.90 positive cash, -$1,820.00 overdrawn,
	// $9,146.44 spoken for -> chart ends at $18,079.90, Left is $8,933.46.
	f2, api2 := fresh(t)
	sav := account("savings", "USD", 19899_90)
	sav.Type = domain.TypeSavings
	chk := account("checking", "USD", -1820_00)
	kerneltest.Seed(t, f2, kernel.Accounts, sav, chk)
	kerneltest.Seed(t, f2, kernel.Goals, domain.Goal{
		ID: "res", Name: "Reserve", TargetAmount: usd(10000_00),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(9146_44)}},
	})
	p2 := home(t, api2, "")
	if p2.Spendable.Cash.Amount != usd(19899_90) || p2.Spendable.Overdrawn.Amount != usd(1820_00) ||
		p2.Spendable.SpokenFor != usd(9146_44) || p2.Spendable.Left.Amount != usd(8933_46) ||
		p2.Cash.Days[len(p2.Cash.Days)-1].Amount != usd(18079_90) {
		t.Fatalf("household B mismatch: spendable=%+v cashEnd=%v", p2.Spendable, p2.Cash.Days[len(p2.Cash.Days)-1].Amount)
	}
}

// R7-S8-1: bills due in the seven days after Spendable.Until are named when Left does not cover them
// or when no scheduled income arrives before them, while Left and Until stay unchanged.
func TestComingAfterPeriodEnd(t *testing.T) {
	dec := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	jan := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }

	// Report case: Dec 27, $1,850 in checking, rent of $900 due Friday Jan 1, no income before.
	f, api := fresh(t)
	f.Clock.Set(dec(27).Add(12 * time.Hour))
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", 1850_00))
	rent := repeating("rent", 900_00, jan(1))
	rent.Label = "Rent"
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	s := home(t, api, "").Spendable
	if s.Left.Amount != usd(1850_00) || !s.Until.Equal(dec(31)) {
		t.Fatalf("period or amount changed: Left=%v Until=%s", s.Left.Amount, s.Until)
	}
	if s.After == nil || s.After.Count != 1 || s.After.First.Name != "Rent" || s.After.First.Amount != usd(900_00) || !s.After.First.Due.Equal(jan(1)) {
		t.Fatalf("After = %+v, want Rent $900 due Jan 1", s.After)
	}

	// Income arriving Dec 30 (before Jan 1) + cash left ($1,850) covers $900 -> no warning.
	pay := repeating("pay", -2000_00, dec(30))
	pay.Label = "Paycheck"
	kerneltest.Seed(t, f, kernel.Recurring, pay)
	if got := home(t, api, "").Spendable.After; got != nil {
		t.Fatalf("covered with income before Jan 1: After = %+v, want nil", got)
	}

	// Income arriving Dec 30, but cash left ($400) does NOT cover $900 -> still named.
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", 400_00))
	if got := home(t, api, "").Spendable.After; got == nil || got.First.Name != "Rent" {
		t.Fatalf("uncovered with income before Jan 1: After = %+v, want Rent", got)
	}

	// Income arriving Jan 5 (after Jan 1) + cash left ($1,850) covers $900 -> still named (no income before).
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", 1850_00))
	pay.NextDue = jan(5)
	kerneltest.Seed(t, f, kernel.Recurring, pay)
	if got := home(t, api, "").Spendable.After; got == nil || got.First.Name != "Rent" {
		t.Fatalf("income after Jan 1: After = %+v, want Rent", got)
	}

	// Bill on Jan 8 (8 days after Dec 31) is outside the 7-day window.
	rent.NextDue = jan(8)
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	if got := home(t, api, "").Spendable.After; got != nil {
		t.Fatalf("bill on Jan 8: After = %+v, want nil", got)
	}

	// Missing exchange rate in Left: $1,850 USD in checking, an unrated EUR bill this month,
	// paycheck Dec 30, and $900 USD rent Jan 1. Because Left is incomplete we cannot know it covers
	// rent, so After must still warn instead of silently hiding the bill (ADR 0002 rule 6).
	rent.NextDue = jan(1)
	pay.NextDue = dec(30)
	unrated := domain.Recurring{ID: "eur-bill", Label: "Euro bill", Amount: money.New(-3000_00, "EUR"), Cadence: domain.CadenceMonthly, NextDue: dec(29)}
	kerneltest.Seed(t, f, kernel.Recurring, rent, pay, unrated)
	s = home(t, api, "").Spendable
	if s.Left.Complete() {
		t.Fatalf("expected Left to be incomplete with missing EUR rate, got %+v", s.Left)
	}
	if s.After == nil || s.After.First.Name != "Rent" {
		t.Fatalf("incomplete Left with income before Jan 1: After = %+v, want Rent warning", s.After)
	}
}

// Home knows what a later day leaves, as Planning does, and says nothing about it for one member.
func TestALaterDayBelowTheAmountToKeep(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"})
	if s := home(t, api, "").Spendable; s.Daily != nil {
		t.Errorf("without income: %+v", s.Daily)
	}
	tax := repeating("tax", 280000, on(4, 9))
	tax.Cadence = domain.CadenceYearly
	kerneltest.Seed(t, f, kernel.Recurring, repeating("pay", -100000, on(3, 28)), tax)
	f.Store.Write(t, "appkv", bills.KeepKey, `{"Amount":50000,"Currency":"USD"}`)
	s := home(t, api, "").Spendable
	// $2,080 and $1,000, less $2,800 and $70 that the sample owes by then, are $210, and $500 should stay.
	if s.State != dashboard.Fine || s.Daily == nil || s.Daily.State != saved.DailyShort || !s.Daily.Day.Equal(on(4, 9)) || *s.Daily.Short != usd(29000) {
		t.Errorf("%+v, a day %+v", s, s.Daily)
	}
	if s = home(t, api, "ann").Spendable; s.Daily != nil {
		t.Errorf("for Ann: %+v", s.Daily)
	}
}

func TestSpendableWithoutCashOrRates(t *testing.T) {
	f, api := fresh(t)
	kerneltest.Seed(t, f, kernel.Accounts, func() domain.Account {
		a := account("house", "USD", 100)
		a.Type = domain.TypeProperty
		return a
	}())
	if s := home(t, api, "").Spendable; s.State != dashboard.Unknown {
		t.Errorf("a house is no money to spend: %+v", s)
	}

	f, api = sample(t)
	locked, old := account("locked", "USD", 7), account("old", "USD", 100)
	locked.LockUntil, old.BalanceAsOf = on(6, 1), on(1, 2)
	kerneltest.Seed(t, f, kernel.Accounts, locked, old, account("yen", "JPY", 5))
	yen := saving("yen", 600, on(9, 18))
	yen.CurrentAmount = money.New(5, "JPY")
	mixed := saving("mixed", 68000, on(9, 18))
	mixed.CurrentAmount = money.New(6000, "EUR")
	kerneltest.Seed(t, f, kernel.Goals, yen, mixed)
	s := home(t, api, "").Spendable
	if s.Cash.Amount != usd(208100) || !slices.Equal(s.Left.Missing, []string{"JPY"}) || s.Goals.Amount != usd(8000) {
		t.Errorf("got %+v", s)
	}
	if len(s.Old) != 1 || s.Old[0].ID != "old" || !s.Old[0].Since.Equal(on(1, 2)) || s.Old[0].Days != 75 {
		t.Errorf("old balances: %+v", s.Old)
	}
}

func kinds(needs []dashboard.Need, level dashboard.NeedLevel) []string {
	var out []string
	for _, need := range needs {
		if need.Level == level {
			out = append(out, string(need.Kind)+" "+need.Name)
		}
	}
	return out
}

// What is probably entered twice is a need, with the number that Duplicates shows.
func TestLikelyCopiesAreANeed(t *testing.T) {
	f, api := sample(t)
	count := func(memberID string) int {
		for _, need := range home(t, api, memberID).Needs {
			if need.Kind == dashboard.NeedCopies {
				return need.Count
			}
		}
		return 0
	}
	if got := count(""); got != 0 {
		t.Fatalf("%d before anything is there twice", got)
	}
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"})
	first := entry("lunch", on(3, 9), -1250, "food")
	first.Source = domain.TxnSourceImported
	second := first
	second.ID, second.Source = "lunch-again", domain.TxnSourceManual
	kerneltest.Seed(t, f, kernel.Transactions, first, second)
	groups, err := kernel.Query(t.Context(), f.Kernel, kernelread.Copies)
	if err != nil {
		t.Fatal(err)
	}
	likely := 0
	for _, group := range kernelread.Open(groups) {
		if group.Likely {
			likely++
		}
	}
	if got := count(""); got != likely || got != 1 {
		t.Errorf("%d, and %d are likely", got, likely)
	}
	if got := count("ann"); got != 0 {
		t.Errorf("%d for one member", got)
	}
}

func TestNeeds(t *testing.T) {
	f, api := sample(t)
	broke := account("broke", "USD", -500)
	broke.BalanceAsOf = on(1, 1)
	kerneltest.Seed(t, f, kernel.Accounts, broke, account("yen", "JPY", 5))
	collected := repeating("collected", 100, on(3, 19))
	collected.Autopay = true
	weekly := repeating("weekly", 100, on(3, 20))
	weekly.Cadence = domain.CadenceDaily
	kerneltest.Seed(t, f, kernel.Recurring, repeating("late", 100, on(3, 10)), repeating("tomorrow", 100, on(3, 19)), collected, weekly, repeating("far", 100, on(3, 26)))
	budget := func(id string, limit int64) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(limit)}
	}
	reached := budget("saving", 100000)
	reached.Direction = domain.DirectionSave
	// 42000 went to the home in March.
	kerneltest.Seed(t, f, kernel.Budgets, budget("over", 40000), budget("near", 44000), budget("fine", 90000), reached)
	task := func(id string, due time.Time, priority domain.TaskPriority) domain.Task {
		return domain.Task{ID: id, Title: id, Status: domain.StatusOpen, Due: due, Priority: priority}
	}
	kerneltest.Seed(t, f, kernel.Tasks, task("overdue", on(3, 17), domain.PriorityLow), task("today", on(3, 18), domain.PriorityLow),
		task("important", time.Time{}, domain.PriorityHigh), task("someday", time.Time{}, domain.PriorityLow))
	f.Store.Write(t, "appkv", reconcile.DraftKey("checking"), "12.00|2026-03-01")
	f.Store.Write(t, "appkv", "cashflux:import-wip", "4")

	needs := home(t, api, "").Needs
	if got, want := kinds(needs, dashboard.Wrong), []string{"overdrawn broke", "billLate late", "over over", "taskLate overdue"}; !slices.Equal(got, want) {
		t.Errorf("wrong: %q", got)
	}
	if got, want := kinds(needs, dashboard.Now), []string{"bill tomorrow"}; !slices.Equal(got, want) {
		t.Errorf("now: %q", got)
	}
	if got, want := kinds(needs, dashboard.Soon), []string{"bill collected", "bill weekly", "near near", "taskDue today", "task important", "rate JPY",
		"balances ", "statement checking", "import ", "review "}; !slices.Equal(got, want) {
		t.Errorf("soon: %q", got)
	}
	by := map[string]dashboard.Need{}
	for _, need := range needs {
		by[need.Name+string(need.Kind)] = need
	}
	if n := by["brokeoverdrawn"]; n.Amount != usd(500) || n.RecordID != "broke" || n.Household {
		t.Errorf("overdrawn %+v", n)
	}
	if n := by["overover"]; n.Amount != usd(2000) || n.DaysLeft != 13 {
		t.Errorf("over %+v", n)
	}
	if n := by["nearnear"]; n.Amount != usd(2000) || n.DaysLeft != 14 {
		t.Errorf("near %+v", n)
	}
	if n := by["latebillLate"]; n.RecordID != "recurring:late" || !n.Day.Equal(on(3, 10)) || n.Amount != usd(100) {
		t.Errorf("late %+v", n)
	}
	if n := by["overduetaskLate"]; !n.Household || !n.Day.Equal(on(3, 17)) {
		t.Errorf("task %+v", n)
	}
	if by["import"].Count != 4 || by["balances"].Count != 2 || by["review"].Count != 4 {
		t.Errorf("counts %+v %+v %+v", by["import"], by["balances"], by["review"])
	}

	if _, err := api.Configure(t.Context(), dashboard.TileAttention, dashboard.NeedOptions{BillDays: 14}.Settings()); err != nil {
		t.Fatal(err)
	}
	if got := kinds(home(t, api, "").Needs, dashboard.Soon); !slices.Equal(got, []string{"rate JPY"}) {
		t.Errorf("switched off: %q", got)
	}
}

func TestMonth(t *testing.T) {
	f, api := sample(t)
	m := home(t, api, "", dashboard.TileMonth).Tiles.Month
	// Home cost 30000 by 18 February and 42000 by today; nothing else changed as much. The 7000 of
	// next week are not spent yet.
	if m.Income.Amount != usd(100000) || m.Spending.Amount != usd(52000) || m.SavedPercent != 48 || !m.Before.Equal(on(2, 1)) ||
		m.Compared != dashboard.More || m.Difference != usd(22000) || m.Mover != "Home" || !m.MoverUp || m.MoverChange != usd(12000) {
		t.Errorf("got %+v", m)
	}
	kerneltest.Seed(t, f, kernel.Transactions, entry("feb-food", on(2, 18), -90000, "food"), entry("feb-late", on(2, 19), -90000, "food"))
	m = home(t, api, "", dashboard.TileMonth).Tiles.Month
	if m.Compared != dashboard.Less || m.Difference != usd(68000) || m.Mover != "Food" || m.MoverUp || m.MoverChange != usd(86000) {
		t.Errorf("less: %+v", m)
	}
	f.Clock.Set(on(2, 28).Add(12 * time.Hour))
	if m = home(t, api, "", dashboard.TileMonth).Tiles.Month; m.Compared != dashboard.NotCompared || m.MoverChange != usd(0) {
		t.Errorf("nothing in January: %+v", m)
	}
}

func TestTiles(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Recurring, repeating("rent", 40000, on(3, 31)), repeating("gym", 100, on(3, 20)), repeating("april", 1, on(4, 1)))
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:gym|2026-03-20":1}`)
	behind, reached, chores := saving("behind", 1000, on(3, 10)), saving("reached", 1000, on(5, 1)), saving("someday", 1000, time.Time{})
	reached.CurrentAmount = usd(1000)
	kerneltest.Seed(t, f, kernel.Goals, reached, chores, behind, saving("trip", 1000, on(12, 1)))
	kerneltest.Seed(t, f, kernel.Tasks,
		domain.Task{ID: "later", Title: "later", Status: domain.StatusOpen, Due: on(3, 20)}, domain.Task{ID: "open", Title: "open", Status: domain.StatusOpen},
		domain.Task{ID: "done", Title: "done", Status: domain.StatusDone}, domain.Task{ID: "late", Title: "late", Status: domain.StatusOpen, Due: on(3, 1)})
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "fine", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(90000)},
		domain.Budget{ID: "over", Name: "over", CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(40000)},
		domain.Budget{ID: "yen", Name: "yen", CategoryID: "home", Period: domain.PeriodMonthly, Limit: money.New(1, "JPY")})

	tiles := home(t, api, "", dashboard.TileBills, dashboard.TileGoals, dashboard.TileTasks, dashboard.TileBudgets, dashboard.TileRecent,
		dashboard.TileCashFlow, dashboard.TileWorth, dashboard.TileAccounts, dashboard.TileBreakdown, dashboard.TileForecast, dashboard.TileChanges).Tiles
	if len(tiles.Failed) != 0 {
		t.Fatalf("failed: %v", tiles.Failed)
	}
	if b := tiles.Bills; b.Total != 1 || b.Due.Amount != usd(40000) || !b.Until.Equal(on(3, 31)) || b.Rows[0].ID != "recurring:rent" || b.Rows[0].RecurringID != "rent" {
		t.Errorf("bills %+v", b)
	}
	if g := tiles.Goals; g.Total != 4 || g.OnTrack != 3 || g.Rows[0].ID != "behind" || g.Rows[0].OnTrack || g.Rows[1].ID != "trip" || g.Rows[2].ID != "someday" || !g.Rows[3].Reached {
		t.Errorf("goals %+v", g)
	}
	if l := tiles.Tasks; l.Open != 3 || l.Late != 1 || l.Rows[0].ID != "late" || !l.Rows[0].Late || l.Rows[1].ID != "later" || l.Rows[2].ID != "open" {
		t.Errorf("to-dos %+v", l)
	}
	b := tiles.Budgets
	if b.Total != 3 || b.Over != 1 || b.Near != 0 || b.Fine != 1 || !slices.Equal(b.Unavailable, []string{"yen"}) || !slices.Equal(b.Missing, []string{"JPY"}) || len(b.Rows) != 2 {
		t.Fatalf("budgets %+v", b)
	}
	if r := b.Rows[0]; r.ID != "over" || r.Lacking != usd(2000) || r.Spent != usd(42000) || r.Limit != usd(40000) || r.Pace != 58 {
		t.Errorf("over %+v", r)
	}
	if r := b.Rows[1]; r.Name != "Food" || r.Lacking != usd(0) {
		t.Errorf("fine %+v", r)
	}
	if r := tiles.Recent; len(r) != 5 || r[0].ID != "tonight" || r[0].Category != "Food" || r[0].Account != "checking" || r[0].Amount != usd(-1000) || r[3].Category != "Snacks" {
		t.Errorf("recent %+v", r)
	}
	if c := tiles.CashFlow; len(c.Months) != 2 || c.Compared != dashboard.More || c.Difference != usd(48000) {
		t.Errorf("months %+v", c)
	}
	if w := tiles.Worth; w.Own.Amount != usd(208000) || w.Owe.Amount != usd(20000) || w.Net.Amount != usd(188000) || !w.Since.Equal(on(3, 1)) ||
		w.Compared != dashboard.More || w.Difference != usd(48000) || len(w.Points) != 3 || w.Household != nil {
		t.Errorf("worth %+v", w)
	}
	if a := tiles.Accounts; a.Total != 3 || tiles.Breakdown.Total.Amount != usd(52000) || tiles.Forecast.Today.Amount != usd(208000) {
		t.Errorf("accounts %+v", a)
	}
}

// An overpaid card is money that the household owns.
func TestAnOverpaidCardIsNotADebt(t *testing.T) {
	f, api := sample(t)
	card := account("card", "USD", 300)
	card.Class, card.Type, card.LiabilitySign = domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityNegativeOwed
	loan := account("loan", "USD", 700)
	loan.Class, loan.Type, loan.LiabilitySign = domain.ClassLiability, domain.TypeLoan, domain.LiabilityPositiveOwed
	kerneltest.Seed(t, f, kernel.Accounts, card, loan)
	balances := map[string]money.Money{}
	for _, row := range home(t, api, "", dashboard.TileAccounts).Tiles.Accounts.Rows {
		balances[row.ID] = row.Balance
	}
	if balances["card"] != usd(300) || balances["loan"] != usd(-700) {
		t.Errorf("got %v", balances)
	}
}

// The tile has room for a few accounts. Those that hold most are among them, by what they are worth, then come the debts, and
// one without an exchange rate is last, as on the page of accounts.
func TestTheTileShowsTheAccountsThatHoldMost(t *testing.T) {
	f, api := sample(t)
	debt := account("a-debt", "USD", -5_00)
	debt.Class, debt.Type, debt.LiabilitySign = domain.ClassLiability, domain.TypeCreditCard, domain.LiabilityNegativeOwed
	kerneltest.Seed(t, f, kernel.Accounts, account("a-little", "USD", 1_00), debt, account("no-rate", "ISK", 9_000_000_00), account("z-most", "USD", 90_000_00))
	view := dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileAccounts: {"count": "12"}}}
	page, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, row := range page.Tiles.Accounts.Rows {
		got = append(got, row.ID)
	}
	at := func(id string) int { return slices.Index(got, id) }
	if at("z-most") != 0 || at("no-rate") != len(got)-1 || at("a-little") > at("a-debt") {
		t.Errorf("the accounts come as %q", got)
	}
}

// One tile that cannot be worked out leaves the page and the other tiles alone.
func TestATileFailsAlone(t *testing.T) {
	f, api := sample(t)
	damaged(f, "debts too large to add up", integrity.CheckNetWorth)
	huge := func(id string) domain.Account {
		loan := account(id, "USD", math.MinInt64/2-1)
		loan.Class, loan.Type = domain.ClassLiability, domain.TypeLoan
		return loan
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("broke", "USD", -1), huge("a"), huge("b"))
	page := home(t, api, "", dashboard.TileBills, dashboard.TileMonth, dashboard.TileWorth)
	if len(page.Tiles.Failed) != 1 || page.Tiles.Failed[dashboard.TileWorth] == nil || page.Tiles.Bills == nil || page.Tiles.Month == nil {
		t.Errorf("got %+v", page.Tiles)
	}
	if len(page.Needs) == 0 || page.Needs[0].Kind != dashboard.NeedOverdrawn {
		t.Errorf("the needs are gone: %+v", page.Needs)
	}
	if page.Spendable.State != dashboard.Fine {
		t.Errorf("the answer is gone: %+v", page.Spendable)
	}
	// Without knowing what is paid, nothing counts as paid: what is left to spend is the least it can be. The
	// app names the list on every page.
	f.Store.Write(t, "appkv", bills.PaidKey, "{")
	if _, err := api.Page(t.Context(), dashboard.View{}); err != nil {
		t.Errorf("the list of paid bills closes the page: %v", err)
	}
}

// A budget for saving that is behind is short of money and not over its limit.
func TestABudgetForSavingIsShortAndNotOver(t *testing.T) {
	f, api := sample(t)
	save := func(id string, target int64) domain.Budget {
		return domain.Budget{ID: id, Name: id, CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(target), Direction: domain.DirectionSave}
	}
	kerneltest.Seed(t, f, kernel.Budgets, save("behind", 200000), domain.Budget{ID: "fine", Name: "fine", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(90000)})
	page := home(t, api, "", dashboard.TileBudgets)
	b := page.Tiles.Budgets
	if b.Over != 0 || b.Behind != 1 || b.Near != 0 || b.Fine != 1 {
		t.Fatalf("%+v", b)
	}
	row := b.Rows[0]
	missing, err := row.Limit.Sub(row.Spent)
	if err != nil || row.ID != "behind" || !row.Saving || !row.Lacking.IsZero() || !row.Short.IsPositive() || row.Short != missing {
		t.Errorf("%+v, %v missing, %v", row, missing, err)
	}
	if other := b.Rows[1]; other.Saving || !other.Short.IsZero() {
		t.Errorf("a budget for spending: %+v", other)
	}
	if over := kinds(page.Needs, dashboard.Wrong); len(over) != 0 {
		t.Errorf("needs: %v", over)
	}

	// With one that is overspent, that one comes first.
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "over", Name: "over", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(1)})
	if b := home(t, api, "", dashboard.TileBudgets).Tiles.Budgets; b.Over != 1 || b.Behind != 1 || b.Rows[0].ID != "over" || !b.Rows[0].Lacking.IsPositive() {
		t.Errorf("%+v", b)
	}
}

func TestOneMember(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam"}, domain.Member{ID: "kim", Name: "Kim"})
	sams, kims, joint := account("sams", "USD", 1000), account("kims", "USD", 20000), account("joint", "USD", 300000)
	sams.OwnerID, kims.OwnerID, joint.OwnerID = "sam", "kim", domain.GroupOwnerID
	kerneltest.Seed(t, f, kernel.Accounts, sams, kims, joint)
	kimsBill, sharedBill := repeating("kims", 5000, on(3, 20)), repeating("shared", 100, on(3, 20))
	kimsBill.AccountID = "kims"
	kerneltest.Seed(t, f, kernel.Recurring, kimsBill, sharedBill)
	task := func(id, member string) domain.Task {
		return domain.Task{ID: id, Title: id, Status: domain.StatusOpen, MemberID: member}
	}
	kerneltest.Seed(t, f, kernel.Tasks, task("a", "sam"), task("b", "kim"), task("c", ""))
	goal := func(id, owner string) domain.Goal {
		g := saving(id, 7000, on(9, 18))
		g.OwnerID = owner
		return g
	}
	kerneltest.Seed(t, f, kernel.Goals, goal("mine", "sam"), goal("theirs", "kim"), goal("ours", domain.GroupOwnerID))
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "b", Name: "b", OwnerID: "kim", CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(1)})

	page := home(t, api, "sam", dashboard.TileTasks, dashboard.TileWorth, dashboard.TileBudgets, dashboard.TileAccounts)
	if len(page.Members) != 2 || page.Members[0].Name == "" || !page.Setup.Budget {
		t.Errorf("page %+v", page)
	}
	if s := page.Spendable; s.Cash.Amount != usd(301000) || s.Bills.Amount != usd(100) || s.Goals.Amount != usd(2000) {
		t.Errorf("spendable %+v", s)
	}
	tiles := page.Tiles
	if tiles.Tasks.Open != 2 || tiles.Budgets.Total != 0 || tiles.Accounts.Total != 2 || tiles.Worth.Net.Amount != usd(301000) ||
		tiles.Worth.Household == nil || tiles.Worth.Household.Amount != usd(188000+321000) {
		t.Errorf("tiles %+v, worth %+v", tiles, tiles.Worth)
	}
	if _, err := api.Page(t.Context(), dashboard.View{MemberID: "nobody"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("an unknown member: %v", err)
	}
}

// Archived accounts hold nothing to spend: the first step is open again, and Home knows that bringing
// one back is a way too (#738). A Home that is not set up yet has no account to bring back.
func TestEveryAccountIsArchived(t *testing.T) {
	f := kerneltest.New(t)
	api := dashboard.New(f.Kernel)
	if page := home(t, api, ""); !page.Empty || page.Setup.Account || page.Setup.AllArchived {
		t.Errorf("no account: %+v", page.Setup)
	}
	old := account("old", "USD", 5000)
	old.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, old)
	if page := home(t, api, ""); page.Empty || page.Setup.Account || !page.Setup.AllArchived {
		t.Errorf("one archived: %+v", page.Setup)
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("used", "USD", 5000))
	if page := home(t, api, ""); !page.Setup.Account || page.Setup.AllArchived {
		t.Errorf("one in use: %+v", page.Setup)
	}
}

// Spending and income booked on an archived account still belong to the household's history on Home,
// matching Reports and Budgets, while the archived account stays out of net worth and the account list (#865).
func TestArchivedAccountTransactionsCountInMonth(t *testing.T) {
	f := kerneltest.New(t)
	api := dashboard.New(f.Kernel)
	closed := account("closed", "USD", 500_00)
	closed.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", 3000_00), closed)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	archSpend := entry("arch-food", on(3, 6), -110_00, "food")
	archSpend.AccountID = "closed"
	kerneltest.Seed(t, f, kernel.Transactions,
		entry("sal", on(3, 1), 2000_00, ""),
		entry("active-food", on(3, 5), -60_00, "food"),
		archSpend,
	)
	page, err := api.Page(t.Context(), dashboard.View{Tiles: map[string]widgetcfg.Config{
		dashboard.TileMonth: nil, dashboard.TileBreakdown: nil, dashboard.TileCashFlow: nil, dashboard.TileRecent: nil, dashboard.TileAccounts: nil, dashboard.TileWorth: nil,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if page.Tiles.Month.Spending.Amount != usd(170_00) {
		t.Errorf("month spending = %v, want $170.00 (including archived account's $110.00)", page.Tiles.Month.Spending.Amount)
	}
	if page.Tiles.Breakdown.Total.Amount != usd(170_00) {
		t.Errorf("breakdown total = %v, want $170.00", page.Tiles.Breakdown.Total.Amount)
	}
	if last := page.Tiles.CashFlow.Months[len(page.Tiles.CashFlow.Months)-1]; last.Spending.Amount != usd(170_00) {
		t.Errorf("cash flow spending = %v, want $170.00", last.Spending.Amount)
	}
	if !slices.ContainsFunc(page.Tiles.Recent, func(r dashboard.RecentRow) bool {
		return r.ID == "arch-food" && r.Account == "closed" && r.Amount == usd(-110_00)
	}) {
		t.Errorf("recent dropped archived-account transaction: %+v", page.Tiles.Recent)
	}
	if page.Tiles.Accounts.Total != 1 {
		t.Errorf("active accounts = %d, want 1", page.Tiles.Accounts.Total)
	}
	// Net worth counts only the active checking account: 3000 + 2000 - 60 = 4940.
	if page.Tiles.Worth.Net.Amount != usd(4940_00) {
		t.Errorf("net worth = %v, want $4,940.00", page.Tiles.Worth.Net.Amount)
	}
}

func TestWhatChangedInPlainKinds(t *testing.T) {
	f, api := sample(t)
	f.Store.Write(t, "appkv", "cashflux:visit:baseline", strconv.FormatInt(kerneltest.Now.AddDate(0, 0, -10).Unix(), 10))
	changes, err := api.WhatChanged(t.Context(), dashboard.ChangesView{})
	if err != nil || len(changes.Items) == 0 {
		t.Fatalf("got %+v, %v", changes, err)
	}
	worth := changes.Items[0]
	if worth.Kind != dashboard.ChangeWorth || worth.Up || worth.Amount != usd(7000) || worth.Flow != usd(-7000) || worth.Balances != usd(0) {
		t.Errorf("net worth %+v", worth)
	}
	for _, change := range changes.Items {
		if change.Kind == "" || change.Amount.IsNegative() {
			t.Errorf("got %+v", change)
		}
	}
}

// Without tiles in the view the page follows the saved arrangement and its options.
func TestThePageFollowsTheArrangement(t *testing.T) {
	f, api := sample(t)
	limits := map[string]int64{"a": 90000, "b": 40000, "c": 44000, "d": 41000, "e": 40500}
	for id, limit := range limits {
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: id, Name: id, CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(limit)})
	}
	done(t)(api.Configure(t.Context(), dashboard.TileBudgets, dashboard.Options{Rows: 3, Months: 6, AtRisk: true}.Settings()))
	done(t)(api.SetHidden(t.Context(), []string{dashboard.TileMonth}, true))
	page, err := api.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Tiles.Month != nil || page.Tiles.Worth == nil || page.Tiles.Goals != nil {
		t.Errorf("other tiles than those on the dashboard: %+v", page.Tiles)
	}
	b := page.Tiles.Budgets
	// Budget c ($420 of $440, 95%) is near its limit, even though its pace is heading over, so Home counts it in Near.
	if b.Over != 3 || b.Look != 0 || b.Near != 1 || b.Fine != 1 || len(b.Rows) != 3 || b.Rows[0].ID != "b" {
		t.Errorf("budgets %+v", b)
	}
}

// Amounts that cannot be added up fail in the tiles that need them.
func TestTilesThatOverflow(t *testing.T) {
	f, api := sample(t)
	for _, id := range []string{"castle", "palace"} {
		house := account(id, "USD", 1<<62)
		house.Type = domain.TypeProperty
		kerneltest.Seed(t, f, kernel.Accounts, house)
	}
	tiles := home(t, api, "", dashboard.TileWorth, dashboard.TileMonth, dashboard.TileCashFlow, dashboard.TileBreakdown).Tiles
	if tiles.Failed[dashboard.TileWorth] == nil || len(tiles.Failed) != 1 || tiles.Month == nil {
		t.Errorf("net worth: %v", tiles.Failed)
	}
	for _, id := range []string{"yacht", "island"} {
		bought := entry(id, on(3, 4), -1<<62, "home")
		bought.AccountID = "castle"
		kerneltest.Seed(t, f, kernel.Transactions, bought)
	}
	tiles = home(t, api, "", dashboard.TileMonth, dashboard.TileCashFlow, dashboard.TileBreakdown, dashboard.TileRecent).Tiles
	for _, id := range []string{dashboard.TileMonth, dashboard.TileCashFlow, dashboard.TileBreakdown} {
		if tiles.Failed[id] == nil {
			t.Errorf("%s hides that it cannot be added up", id)
		}
	}
	if len(tiles.Recent) != 5 {
		t.Errorf("recent transactions went away: %+v", tiles.Recent)
	}
}

// #765: the minimum payment of a card is still taken off after the day it was due. It is late when it is
// missing, and only held back while it can still be booked.
func TestAMissedMinimumPayment(t *testing.T) {
	for name, c := range map[string]struct {
		due, late, open int
		needs           []string
	}{"missed": {10, 1, 0, []string{"billLate visa"}}, "it can still arrive": {16, 0, 1, nil}} {
		f, api := sample(t)
		card := account("visa", "USD", -90000)
		card.Type, card.Class, card.DueDayOfMonth, card.MinPayment = domain.TypeCreditCard, domain.ClassLiability, c.due, usd(3500)
		kerneltest.Seed(t, f, kernel.Accounts, card)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "in", Desc: "Payment", AccountID: "visa", TransferAccountID: "checking", TransferGroupID: "p", Date: on(2, 9), Amount: usd(3500)},
			domain.Transaction{ID: "out", Desc: "Payment", AccountID: "checking", TransferAccountID: "visa", TransferGroupID: "p", Date: on(2, 9), Amount: usd(-3500)})
		page := home(t, api, "", dashboard.TileBills)
		s, line := page.Spendable, page.Cash
		if s.LateCount != c.late || s.BillCount != c.open || s.Late.Amount.Amount+s.Bills.Amount.Amount != 3500 || page.Late.Count != c.late || page.Tiles.Bills.Total != c.open {
			t.Errorf("%s: %+v, late %+v", name, s, page.Late)
		}
		if len(line.Moves) != 1 || line.Moves[0].Late != (c.late == 1) || !line.Moves[0].Day.Equal(on(3, 18)) || line.Moves[0].Amount != usd(-3500) {
			t.Errorf("%s: %+v", name, line.Moves)
		}
		if got := slices.DeleteFunc(kinds(page.Needs, dashboard.Wrong), func(n string) bool { return n != "billLate visa" }); !slices.Equal(got, c.needs) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// #885: archiving (or hiding in one member's view) the funding account of a recurring debt payment
// must not resurrect the debt's raw minimum payment on Home.
func TestArchivingAFundingAccountDoesNotResurrectADebtMinimum(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "kim", Name: "Kim"})
	oldChk := account("old-chk", "USD", 50000)
	oldChk.Archived = true
	annChk, kimChk := account("ann-chk", "USD", 100000), account("kim-chk", "USD", 100000)
	annChk.OwnerID, kimChk.OwnerID = "ann", "kim"
	loan := account("loan", "USD", -1000000)
	loan.Class, loan.Type, loan.OwnerID, loan.DueDayOfMonth, loan.MinPayment = domain.ClassLiability, domain.TypeLoan, domain.GroupOwnerID, 20, usd(32000)
	otherLoan := account("other-loan", "USD", -500000)
	otherLoan.Class, otherLoan.Type, otherLoan.OwnerID, otherLoan.DueDayOfMonth, otherLoan.MinPayment = domain.ClassLiability, domain.TypeLoan, domain.GroupOwnerID, 21, usd(15000)
	kerneltest.Seed(t, f, kernel.Accounts, oldChk, annChk, kimChk, loan, otherLoan)

	payLoan := repeating("pay-loan", 32000, on(3, 20))
	payLoan.AccountID = "old-chk"
	payOther := repeating("pay-other", 15000, on(3, 21))
	payOther.AccountID = "kim-chk"
	rent := repeating("rent", 40000, on(3, 31))
	rent.AccountID = "checking"
	annRent := repeating("ann-rent", 20000, on(3, 31))
	annRent.AccountID = "ann-chk"
	kerneltest.Seed(t, f, kernel.Recurring, payLoan, payOther, rent, annRent)

	whole := home(t, api, "", dashboard.TileBills)
	if whole.Spendable.Bills.Amount != usd(75000) || whole.Spendable.BillCount != 3 || whole.Spendable.LateCount != 0 {
		t.Fatalf("whole spendable: %+v", whole.Spendable)
	}
	if whole.Tiles.Bills.Total != 3 || whole.Tiles.Bills.Due.Amount != usd(75000) {
		t.Fatalf("whole bills tile: %+v", whole.Tiles.Bills)
	}
	for _, row := range whole.Tiles.Bills.Rows {
		if row.ID == "loan" || row.ID == "recurring:pay-loan" || row.ID == "other-loan" {
			t.Errorf("whole bills tile resurrected debt minimum: %+v", row)
		}
	}

	ann := home(t, api, "ann", dashboard.TileBills)
	if ann.Spendable.Bills.Amount != usd(20000) || ann.Spendable.BillCount != 1 || ann.Spendable.LateCount != 0 {
		t.Fatalf("ann spendable: %+v", ann.Spendable)
	}
	if ann.Tiles.Bills.Total != 1 || ann.Tiles.Bills.Due.Amount != usd(20000) || ann.Tiles.Bills.Rows[0].ID != "recurring:ann-rent" {
		t.Fatalf("ann bills tile: %+v", ann.Tiles.Bills)
	}
	for _, need := range ann.Needs {
		if need.RecordID == "loan" || need.RecordID == "other-loan" {
			t.Errorf("ann needs resurrected debt minimum: %+v", need)
		}
	}
}

func TestSpendablePrecomputedTotals(t *testing.T) {
	f, api := sample(t)
	kerneltest.Seed(t, f, kernel.Recurring,
		repeating("late", 15000, on(3, 10)),
		repeating("rent", 40000, on(3, 31)))
	kerneltest.Seed(t, f, kernel.Goals,
		saving("trip", 70000, on(9, 18)),
		setAside("emergency", 5000))
	s := home(t, api, "").Spendable
	wantBills, _ := s.Bills.Amount.Add(s.Late.Amount)
	if s.BillsTotal != wantBills || s.BillsTotal != usd(55000) {
		t.Errorf("BillsTotal = %v, want %v", s.BillsTotal, wantBills)
	}
	wantSpoken, _ := s.Goals.Amount.Add(s.Aside.Amount)
	if s.SpokenFor != wantSpoken || s.SpokenFor != usd(15000) {
		t.Errorf("SpokenFor = %v, want %v", s.SpokenFor, wantSpoken)
	}
}

func TestGoalsExcludeUnratedFromCounted(t *testing.T) {
	f, api := sample(t)
	jpy := domain.Goal{
		ID: "kyoto", Name: "Trip to Kyoto", TargetAmount: money.New(500000, "JPY"), CurrentAmount: money.New(0, "JPY"), TargetDate: on(12, 1),
		Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(5000)}},
	}
	kerneltest.Seed(t, f, kernel.Goals, saving("usd-goal", 70000, on(9, 18)), jpy)
	g := home(t, api, "", dashboard.TileGoals).Tiles.Goals
	if g == nil {
		t.Fatal("missing goals tile")
	}
	if g.Total != 2 || g.Counted != 1 || g.OnTrack != 1 {
		t.Errorf("got Total=%d Counted=%d OnTrack=%d, want 2/1/1", g.Total, g.Counted, g.OnTrack)
	}
	if !slices.Equal(g.Unknown, []string{"Trip to Kyoto"}) || !slices.Equal(g.UnknownCurrencies, []string{"JPY"}) {
		t.Errorf("got Unknown=%v Currencies=%v, want [Trip to Kyoto] [JPY]", g.Unknown, g.UnknownCurrencies)
	}
}

// A paused goal is neither on track nor behind, so it is in neither of the two numbers.
func TestAPausedGoalIsNeitherOnTrackNorBehind(t *testing.T) {
	f, api := sample(t)
	late, paused, habit := saving("late", 70000, on(1, 5)), saving("paused", 70000, on(1, 5)), saving("habit", 0, time.Time{})
	paused.PausedUntil = on(12, 1)
	habit.Kind, habit.TargetAmount, habit.PausedUntil = domain.GoalKindHabit, money.Money{}, on(12, 1)
	kerneltest.Seed(t, f, kernel.Goals, saving("fine", 70000, time.Time{}), late, paused, habit)
	g := home(t, api, "", dashboard.TileGoals).Tiles.Goals
	if g.Total != 4 || g.Counted != 2 || g.OnTrack != 1 || g.Paused != 2 {
		t.Errorf("of %d goals %d of %d are on track and %d paused, want 1 of 2, and 2 paused", g.Total, g.OnTrack, g.Counted, g.Paused)
	}
	for _, row := range g.Rows {
		if want := row.ID == "paused" || row.ID == "habit"; row.Paused != want || want && row.OnTrack {
			t.Errorf("%s: %+v", row.ID, row)
		}
	}
}

func TestBudgetsWithoutRateIncludesTransactionCurrencies(t *testing.T) {
	f, api := sample(t)
	yen := domain.Account{ID: "yen", Name: "Yen Cash", Type: domain.TypeCash, Class: domain.ClassAsset, Currency: "JPY", OpeningBalance: money.New(50000, "JPY")}
	kerneltest.Seed(t, f, kernel.Accounts, yen)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food"})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "groceries", Name: "Groceries", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(40000)})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "sushi", AccountID: "yen", CategoryID: "food", Date: on(3, 10), Payee: "Sushi", Amount: money.New(-5000, "JPY")})
	b := home(t, api, "", dashboard.TileBudgets).Tiles.Budgets
	if b == nil {
		t.Fatal("missing budgets tile")
	}
	if !slices.Contains(b.Unavailable, "Groceries") {
		t.Errorf("expected Groceries unavailable, got %v", b.Unavailable)
	}
	if !slices.Contains(b.Missing, "JPY") {
		t.Errorf("expected JPY in Missing, got %v", b.Missing)
	}
}

func TestRateNeedsCoversGoalAllocationsAndUnratedBills(t *testing.T) {
	f, api := sample(t)
	g := saving("trip", 1000_00, on(12, 1))
	g.Allocations = []domain.GoalAllocation{{AccountID: "checking", Amount: money.New(5000, "CHF")}}
	bill := domain.Recurring{ID: "uk-rent", Label: "UK Rent", Amount: money.New(-500_00, "GBP"), Cadence: domain.CadenceMonthly, NextDue: on(3, 25)}
	kerneltest.Seed(t, f, kernel.Goals, g)
	kerneltest.Seed(t, f, kernel.Recurring, bill)

	page := home(t, api, "")
	var codes []string
	for _, n := range page.Needs {
		if n.Kind == dashboard.NeedRate {
			codes = append(codes, n.Name)
		}
	}
	if !slices.Contains(codes, "CHF") || !slices.Contains(codes, "GBP") {
		t.Errorf("NeedRate codes = %v, want CHF and GBP", codes)
	}
}

// The household has enough: $10,000 in savings. The checking account has $300 and rent of $450 leaves it on March 20, so
// money has to be moved before, and today when the rent is due today. A card owes $1,250 of a limit of $1,000.
func TestNeedsNameAnAccountThatRunsShortAndACardOverItsLimit(t *testing.T) {
	f, api := fresh(t)
	savings := account("savings", "USD", 10_000_00)
	savings.Type = domain.TypeSavings
	card := func(id string, owed int64) domain.Account {
		a := account(id, "USD", -owed)
		a.Type, a.Class, a.LiabilitySign, a.CreditLimit = domain.TypeCreditCard, domain.ClassLiability, domain.LiabilityNegativeOwed, usd(1000_00)
		return a
	}
	kerneltest.Seed(t, f, kernel.Accounts, savings, account("checking", "USD", 300_00), card("full", 1000_00), card("over", 1250_00), card("far over", 1900_00))
	rent := repeating("rent", 450_00, on(3, 20))
	rent.AccountID = "checking"
	kerneltest.Seed(t, f, kernel.Recurring, rent)

	needs := home(t, api, "").Needs
	if got, want := kinds(needs, dashboard.Wrong), []string{"short checking", "overLimit far over", "overLimit over"}; !slices.Equal(got, want) {
		t.Fatalf("wrong, with the rent due in two days: %q, want %q", got, want)
	}
	by := map[string]dashboard.Need{}
	for _, need := range needs {
		by[need.Name] = need
	}
	if n := by["checking"]; n.Amount != usd(150_00) || !n.Day.Equal(on(3, 20)) || n.RecordID != "checking" {
		t.Errorf("the account that runs short: %+v", n)
	}
	if n := by["over"]; n.Amount != usd(250_00) || n.RecordID != "over" {
		t.Errorf("the card over its limit: %+v", n)
	}

	rent.NextDue = on(3, 18)
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	if got, want := kinds(home(t, api, "").Needs, dashboard.Wrong), []string{"short checking", "overLimit far over", "overLimit over"}; !slices.Equal(got, want) {
		t.Errorf("wrong, when the rent is due today: %q, want %q", got, want)
	}
	rent.NextDue = on(4, 10)
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	if got, want := kinds(home(t, api, "").Needs, dashboard.Wrong), []string{"overLimit far over", "overLimit over"}; !slices.Equal(got, want) {
		t.Errorf("wrong, when the rent is due in more than three weeks: %q, want %q", got, want)
	}
}

// Money that will be missing for the rent on Friday is worse than a budget that is over by some dollars.
func TestAnAccountThatRunsShortStandsBeforeTheBudgets(t *testing.T) {
	f, api := fresh(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "USD", 300_00))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Limit: usd(10_00), Period: domain.PeriodMonthly})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "shop", AccountID: "checking", CategoryID: "food", Payee: "Shop", Date: on(3, 17), Amount: usd(-15_00)})
	rent := repeating("rent", 450_00, on(3, 20))
	rent.AccountID = "checking"
	kerneltest.Seed(t, f, kernel.Recurring, rent)

	if got, want := kinds(home(t, api, "").Needs, dashboard.Wrong), []string{"short checking", "over Food"}; !slices.Equal(got, want) {
		t.Errorf("wrong: %q, want %q", got, want)
	}
}
