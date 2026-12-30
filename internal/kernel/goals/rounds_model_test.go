// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// TestSettingAsideTogetherMatchesTheProvedModel compares round-ups, the plan for all goals, what a finished
// goal gives back and the outcome of another amount a month with formal/lean/CashFlux/GoalRounds.lean.
func TestSettingAsideTogetherMatchesTheProvedModel(t *testing.T) {
	checks := []func(*testing.T, []string){checkRoundUps, checkPlan, checkFreed, checkOtherAmount}
	seen := make([]int, len(checks))
	for i, line := range leanvectors.Lines(t, "goal-rounds.tsv") {
		cells := strings.Split(line, "\t")
		kind := numbers(t, cells[0])[0]
		seen[kind]++
		t.Run(fmt.Sprintf("line %d", i+1), func(t *testing.T) { checks[kind](t, cells[1:]) })
	}
	for kind, count := range seen {
		if count < 20 {
			t.Errorf("only %d lines of kind %d", count, kind)
		}
	}
}

// purse is a household with cash in savings and in checking, on a day of March 2026.
func purse(t *testing.T, today int, savings, checking int64, all ...domain.Goal) (*kerneltest.Fixture, service) {
	t.Helper()
	f := kerneltest.New(t, withHooks)
	f.Clock.Set(time.Date(2026, time.March, today, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60)))
	_, err := do(t, f, func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	})
	ok(t, err)
	account := func(id, code string, kind domain.AccountType, amount int64) domain.Account {
		return domain.Account{ID: id, Name: id, Class: domain.ClassAsset, Type: kind, Currency: code, OpeningBalance: money.New(amount, code),
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("savings", "USD", domain.TypeSavings, savings), account("checking", "USD", domain.TypeChecking, checking),
		account("euros", "EUR", domain.TypeSavings, 0), account("yen", "JPY", domain.TypeSavings, 0))
	kerneltest.Seed(t, f, kernel.Goals, all...)
	return f, service{f.Kernel}
}

func purchaseOn(id string, day int, cents int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: on(2026, 3, day), Desc: "Shop", Amount: usd(-cents)}
}

func checkRoundUps(t *testing.T, cells []string) {
	f, area := purse(t, 1, 5000000, 5000000, inSavings(wish("jar", time.Time{}), 1))
	_, err := area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "jar"})
	ok(t, err)
	enter := func(when int64) {
		for i, text := range listed(cells[0]) {
			if v := numbers(t, text); v[0] == when {
				put(t, f, purchaseOn(fmt.Sprint("buy", i), int(v[1]), v[2]))
			}
		}
	}
	look := func(day int64) int64 {
		f.Clock.Set(time.Date(2026, time.March, int(day), 21, 0, 0, 0, time.FixedZone("UTC-5", -5*60*60)))
		got, err := area.RoundUps(t.Context())
		ok(t, err)
		return got.Amount.Amount.Amount
	}
	enter(1)
	first := look(numbers(t, cells[1])[0])
	same(t, "what came together", first, numbers(t, cells[3])[0])
	if first > 0 {
		proposal := propose(t, area, ProposalAsk{})
		_, err := area.SetAsideAll(t.Context(), proposal.Plan)
		ok(t, err)
		same(t, "set aside", stored(t, f, "jar").Allocations[0].Amount, usd(first))
		same(t, "what waits right after it", look(numbers(t, cells[1])[0]), int64(0))
	}
	enter(2)
	same(t, "what waits later", look(numbers(t, cells[2])[0]), numbers(t, cells[4])[0])
}

func checkPlan(t *testing.T, cells []string) {
	var all []domain.Goal
	for i, need := range strings.Split(cells[3], ",") {
		goal := inSavings(wish(fmt.Sprint("goal", i), time.Time{}), i+1)
		goal.TargetAmount, goal.MonthlyContribution = usd(100000000), usd(numbers(t, need)[0])
		all = append(all, goal)
	}
	checking, ups := numbers(t, cells[1])[0], numbers(t, cells[2])[0]
	spent := int64(0)
	if ups > 0 {
		spent = 1000 - ups
	}
	f, area := purse(t, 18, numbers(t, cells[0])[0], checking+spent, all...)
	if ups > 0 {
		put(t, f, purchaseOn("buy", 18, spent))
		_, err := area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "goal0"})
		ok(t, err)
	}
	got := propose(t, area, ProposalAsk{})
	var gets []string
	for _, row := range got.Rows {
		amount := int64(0)
		if row.Amount != nil {
			amount = row.Amount.Amount
		}
		gets = append(gets, fmt.Sprint(amount))
	}
	same(t, "what each gets", strings.Join(gets, ","), cells[4])
	same(t, "the total", got.Total.Amount, usd(numbers(t, cells[5])[0]))
	same(t, "the round-ups are in it", got.Plan.RoundUp != nil, cells[6] == "1")
	same(t, "what is lacking", got.Lacking.Amount, usd(numbers(t, cells[7])[0]))
	same(t, "the case", got.Case, []ProposalCase{ProposalNothing, ProposalNoneFree, ProposalLacking, ProposalFree}[numbers(t, cells[8])[0]])
	if len(got.Plan.Parts) == 0 && got.Plan.RoundUp == nil {
		return
	}
	_, err := area.SetAsideAll(t.Context(), got.Plan)
	ok(t, err)
	aside := int64(0)
	for i := range all {
		for _, a := range stored(t, f, fmt.Sprint("goal", i)).Allocations {
			aside += a.Amount.Amount
		}
	}
	same(t, "what was set aside", usd(aside), got.Total.Amount)
}

func checkFreed(t *testing.T, cells []string) {
	goal := wish("goal", time.Time{})
	for i, place := range []struct{ id, code string }{{"savings", "USD"}, {"euros", "EUR"}, {"yen", "JPY"}} {
		// Nothing in a place is nothing that becomes free.
		goal.Allocations = append(goal.Allocations, domain.GoalAllocation{AccountID: place.id, Amount: money.New(numbers(t, cells[i])[0], place.code)})
	}
	_, area := purse(t, 18, 1000000, 0, goal)
	got, err := area.Finish(t.Context(), "goal")
	ok(t, err)
	want := numbers(t, cells[3])[0]
	if (got.Amount != nil) != (want >= 0) {
		t.Fatalf("%v is free again, want %d", got.Amount, want)
	}
	if got.Amount != nil {
		same(t, "what is free again", got.Amount.Amount, usd(want))
		same(t, "a currency is missing", len(got.Amount.Missing) > 0, cells[4] == "1")
	}
}

func checkOtherAmount(t *testing.T, cells []string) {
	goal := wish("goal", time.Time{})
	goal.CurrentAmount, goal.TargetAmount, goal.MonthlyContribution = usd(numbers(t, cells[0])[0]), usd(numbers(t, cells[1])[0]), usd(numbers(t, cells[2])[0])
	goal.FundingOrder = 2
	all := []domain.Goal{goal}
	if first := numbers(t, cells[9])[0]; first > 0 {
		before := wish("before", time.Time{})
		before.TargetAmount, before.MonthlyContribution, before.FundingOrder = usd(900000000), usd(first), 1
		all = append(all, before)
	}
	f, area := household(t, all...) // $1,000 are left in a month
	got, err := area.Outcome(t.Context(), OutcomeAsk{GoalID: "goal", Monthly: some(numbers(t, cells[3])[0])})
	ok(t, err)
	same(t, "the outcome", got.Kind, []OutcomeKind{Never, ReachedIn, Sooner, Later, Same}[numbers(t, cells[4])[0]])
	same(t, "by how many months", int64(got.Months), numbers(t, cells[5])[0])
	month := func(at time.Time) int64 {
		if at.IsZero() {
			return -1
		}
		return int64(dateutil.MonthsBetween(f.Today(), at))
	}
	same(t, "the end with it", month(got.Finish), numbers(t, cells[6])[0])
	same(t, "the end without it", month(got.Before), numbers(t, cells[7])[0])
	tooMuch := int64(0)
	if got.TooMuch != nil {
		tooMuch = got.TooMuch.Amount
	}
	same(t, "too much", tooMuch, numbers(t, cells[8])[0])
}
