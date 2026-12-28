// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/roundups"
)

func propose(t *testing.T, area service, asked ProposalAsk) Proposal {
	t.Helper()
	asked.ID = "plan"
	out, err := area.Proposal(t.Context(), asked)
	ok(t, err)
	return out
}

// amountsIn lists what the rows propose, with -1 for nothing.
func amountsIn(p Proposal) map[string]int64 {
	out := map[string]int64{}
	for _, row := range p.Rows {
		out[row.GoalID] = -1
		if row.Amount != nil {
			out[row.GoalID] = row.Amount.Amount
		}
	}
	return out
}

func inSavings(goal domain.Goal, place int) domain.Goal {
	goal.AccountID, goal.FundingOrder = "savings", place
	return goal
}

func TestTheProposalGoesByTheOrder(t *testing.T) {
	june := on(2026, 6, 30)
	f, area := household(t, inSavings(wish("one", june), 1), inSavings(wish("two", june), 2), inSavings(wish("three", june), 3))
	got := propose(t, area, ProposalAsk{})
	same(t, "enough", amountsIn(got), map[string]int64{"one": 30000, "two": 30000, "three": 30000})
	if got.Case != ProposalFree || got.Total.Amount != usd(90000) || got.Free.Amount != usd(1000000) || !got.Lacking.Amount.IsZero() {
		t.Errorf("got %+v", got)
	}
	// Savings has $500 left.
	put(t, f, domain.Transaction{ID: "roof", AccountID: "savings", CategoryID: "home", Date: f.Today(), Amount: usd(-450000)})
	got = propose(t, area, ProposalAsk{})
	same(t, "short", amountsIn(got), map[string]int64{"one": 30000, "two": 20000, "three": -1})
	if got.Case != ProposalLacking || got.Rows[0].Less || !got.Rows[1].Less || !got.Rows[2].Less {
		t.Errorf("got %+v", got)
	}
	// What a person types stays, and the others get what is left.
	got = propose(t, area, ProposalAsk{Amounts: map[string]*money.Money{"three": some(35000), "one": nil}})
	same(t, "typed", amountsIn(got), map[string]int64{"one": -1, "two": 15000, "three": 35000})
	if got.Problems != nil || got.Rows[2].Less {
		t.Errorf("got %+v", got)
	}
	got = propose(t, area, ProposalAsk{Amounts: map[string]*money.Money{"one": some(50001), "two": euros(5), "three": some(-1)}})
	want := []kernel.Problem{{Field: "one", Code: ProblemTooMuch, Args: []any{"Savings", usd(50000)}},
		{Field: "two", Code: ProblemCurrency}, {Field: "three", Code: ProblemEmpty}}
	same(t, "problems", got.Problems, want)
}

func TestTheCasesOfAProposal(t *testing.T) {
	june := on(2026, 6, 30)
	bens := wish("ben's", time.Time{})
	bens.OwnerID, bens.Scope = "ben", domain.ScopeIndividual
	_, others := household(t, bens)
	same(t, "without goals", propose(t, others, ProposalAsk{MemberID: "ann"}).Rows, []Proposed(nil))
	f, area := household(t, wish("one", time.Time{}))
	same(t, "no part", propose(t, area, ProposalAsk{}).Case, ProposalNothing)
	same(t, "a shared goal", len(propose(t, area, ProposalAsk{MemberID: "ann"}).Rows), 1)
	_, err := area.SetPlan(t.Context(), "one", some(5000))
	ok(t, err)
	put(t, f, domain.Transaction{ID: "roof", AccountID: "savings", CategoryID: "home", Date: f.Today(), Amount: usd(-500000)},
		domain.Transaction{ID: "boat", AccountID: "checking", CategoryID: "home", Date: f.Today(), Amount: usd(-500000)})
	got := propose(t, area, ProposalAsk{})
	if got.Case != ProposalNoneFree || got.Lacking.Amount != usd(5000) || got.Plan.Parts != nil {
		t.Errorf("got %+v", got)
	}
	g := kerneltest.New(t, withHooks)
	kerneltest.Seed(t, g, kernel.Goals, wish("one", june))
	if got := propose(t, service{g.Kernel}, ProposalAsk{}); got.Case != ProposalNoAccount || got.Rows != nil {
		t.Errorf("got %+v", got)
	}
}

func TestAPlanIsAllOrNothing(t *testing.T) {
	june := on(2026, 6, 30)
	f, area := household(t, inSavings(wish("one", june), 1), inSavings(wish("two", june), 2))
	start := f.Store.Dump()
	plan := propose(t, area, ProposalAsk{}).Plan
	receipt, err := area.SetAsideAll(t.Context(), plan)
	ok(t, err)
	if len(receipt.Changes) != 2 || !reflect.DeepEqual(stored(t, f, "two").Allocations, []domain.GoalAllocation{at("savings", 30000)}) {
		t.Errorf("got %+v", receipt)
	}
	again, err := area.SetAsideAll(t.Context(), plan)
	if err != nil || again.Changed() {
		t.Errorf("sent twice: %+v, %v", again, err)
	}
	// Another device made its proposal before that.
	late := plan
	late.ID = "other"
	if _, err := area.SetAsideAll(t.Context(), late); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
	if got := propose(t, area, ProposalAsk{}); got.Case != ProposalNothing {
		t.Errorf("got %+v", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(f.Store.Dump(), start) {
		t.Errorf("undo: %v", err)
	}
	broken := propose(t, area, ProposalAsk{Amounts: map[string]*money.Money{"two": some(600000)}}).Plan
	_, err = area.SetAsideAll(t.Context(), broken)
	refused(t, err, "two "+ProblemTooMuch)
	same(t, "nothing happened", f.Store.Dump(), start)
	_, err = area.SetAsideAll(t.Context(), Plan{ID: "x"})
	refused(t, err, "amount "+ProblemEmpty)
	_, err = area.SetAsideAll(t.Context(), Plan{})
	refused(t, err, "id "+ProblemEmpty)
	_, err = area.SetAsideAll(t.Context(), Plan{ID: "y", Parts: []PlanPart{{GoalID: "one", Amount: usd(1)}}})
	refused(t, err, "one "+ProblemEmpty)
	stale := propose(t, area, ProposalAsk{}).Plan
	_, err = do(t, f, func(tx *kernel.Tx) error {
		account, err := kernel.Require(tx, kernel.Accounts, "savings")
		if err != nil {
			return err
		}
		account.Name = "Nest egg"
		return kernel.Put(tx, kernel.Accounts, account)
	})
	ok(t, err)
	if _, err := area.SetAsideAll(t.Context(), stale); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
}

func bought(f *kerneltest.Fixture, id string, back int, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", CategoryID: "home", Date: f.Today().AddDate(0, 0, -back), Amount: usd(-amount)}
}

func TestRoundingUp(t *testing.T) {
	june := on(2026, 6, 30)
	f, area := household(t, inSavings(wish("one", june), 1), wish("two", june, at("savings", 120000)))
	put(t, f, bought(f, "before", 1, 150))
	_, err := area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "two"})
	refused(t, err, "goal "+ProblemRoundUpGoal)
	_, err = area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "gone"})
	refused(t, err, "goal "+ProblemRoundUpGoal)
	if _, err = area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "one", AccountIDs: []string{"gone"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	rule := RoundUpRule{On: true, GoalID: "one", AccountIDs: []string{"checking"}}
	_, err = area.SetRoundUps(t.Context(), rule)
	ok(t, err)
	refund := domain.Transaction{ID: "refund", AccountID: "checking", CategoryID: "home", Date: f.Today(), Amount: usd(110)}
	put(t, f, bought(f, "coffee", 0, 420), bought(f, "returned", 0, 110), refund)
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"returned", "refund"}})
	got, err := area.RoundUps(t.Context())
	ok(t, err)
	same(t, "round-ups", got, RoundUps{Rule: rule, Amount: kernel.Total{Amount: usd(80)}, Since: f.Today(),
		Goals: []Choice{{"one", "one"}}, Accounts: []Choice{{"checking", "Checking"}, {"savings", "Savings"}}})

	p := propose(t, area, ProposalAsk{})
	same(t, "in the plan", p.RoundUp, &RoundUp{GoalID: "one", Goal: "one", Amount: usd(80), Included: true})
	same(t, "total", p.Total.Amount, usd(30080))
	without := propose(t, area, ProposalAsk{WithoutRoundUps: true})
	if without.Plan.RoundUp != nil || without.RoundUp.Included || without.Total.Amount != usd(30000) {
		t.Errorf("got %+v", without)
	}
	put(t, f, bought(f, "tea", 0, 250))
	if _, err := area.SetAsideAll(t.Context(), p.Plan); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("the round-ups changed: %v", err)
	}
	p = propose(t, area, ProposalAsk{})
	_, err = area.SetAsideAll(t.Context(), p.Plan)
	ok(t, err)
	goal := stored(t, f, "one")
	if goal.Allocations[0].Amount != usd(30130) || len(goal.Contributions) != 2 || !goal.Contributions[1].RoundUp {
		t.Errorf("got %+v", goal)
	}
	put(t, f, bought(f, "cake", 0, 390))
	if got, err = area.RoundUps(t.Context()); err != nil || got.Amount.Amount != usd(10) {
		t.Errorf("a purchase counted twice: %+v, %v", got.Amount, err)
	}
	_, err = area.SetRoundUps(t.Context(), RoundUpRule{GoalID: "one"})
	ok(t, err)
	if got, err = area.RoundUps(t.Context()); err != nil || !got.Amount.Amount.IsZero() || !got.Since.IsZero() {
		t.Errorf("off: %+v, %v", got, err)
	}
	if again := propose(t, area, ProposalAsk{}); again.RoundUp != nil {
		t.Errorf("got %+v", again.RoundUp)
	}
}

func TestOnlyOneRuleRoundsUp(t *testing.T) {
	f, area := household(t, wish("one", on(2026, 6, 30)))
	_, err := do(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, kernelread.PreferencesKey, `{"roundUpEnabled":true}`)
	})
	ok(t, err)
	_, err = area.SetRoundUps(t.Context(), RoundUpRule{On: true, GoalID: "one"})
	refused(t, err, "on "+ProblemRoundUpTwice)
}

func TestARuleThatCannotBeRead(t *testing.T) {
	f, area := household(t, wish("one", on(2026, 6, 30)))
	_, err := do(t, f, func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, "{") })
	ok(t, err)
	if _, err := area.RoundUps(t.Context()); err == nil {
		t.Error("a broken rule was read")
	}
	if _, err := area.Proposal(t.Context(), ProposalAsk{}); err == nil {
		t.Error("a broken rule was read")
	}
	if _, err := area.SetRoundUps(t.Context(), RoundUpRule{}); err == nil {
		t.Error("a broken rule was replaced")
	}
}

// When nothing is free in the household, a goal in a weak currency (rate below 0.001) whose need
// rounds to 0 base cents must still be proposed nothing, not a positive amount under ProposalNoneFree.
func TestProposalNothingFreeWeakCurrency(t *testing.T) {
	f, area := household(t)
	_, err := do(t, f, func(tx *kernel.Tx) error {
		settings, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		settings.FXRates = currency.Quotes(map[string]float64{"VND": 0.00004})
		return kernel.PutSettings(tx, settings)
	})
	ok(t, err)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "vnd", Name: "Vietnam Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "VND"})
	// Savings (USD) has $5,000, Checking (USD) has $5,000, VND savings has 10,000 VND ($0.40).
	// Spend $10,001 from Checking so household FreeForGoals is $0.00 while VND savings still has 10,000 VND locally.
	put(t, f,
		domain.Transaction{ID: "vnd-in", AccountID: "vnd", CategoryID: "pay", Date: f.Today(), Amount: money.New(10000, "VND")},
		domain.Transaction{ID: "drain", AccountID: "checking", CategoryID: "home", Date: f.Today(), Amount: usd(-1000100)})
	g := domain.Goal{
		ID:                  "coffee",
		Name:                "Coffee",
		TargetAmount:        money.New(500, "VND"),
		CurrentAmount:       money.Zero("VND"),
		MonthlyContribution: money.New(100, "VND"),
		AccountID:           "vnd",
		FundingOrder:        1,
		OwnerID:             domain.GroupOwnerID,
		Scope:               domain.ScopeShared,
	}
	usdGoal := inSavings(wish("trip", on(2026, 6, 30)), 2)
	kerneltest.Seed(t, f, kernel.Goals, g, usdGoal)

	got := propose(t, area, ProposalAsk{})
	if got.Case != ProposalNoneFree || !got.Free.Amount.IsZero() {
		t.Fatalf("case=%q free=%v, want %q and 0", got.Case, got.Free.Amount, ProposalNoneFree)
	}
	if len(got.Plan.Parts) != 0 {
		t.Errorf("proposed parts when nothing is free: %+v", got.Plan.Parts)
	}
	if len(got.Rows) != 2 || got.Rows[0].Amount != nil || !got.Rows[0].Less {
		t.Errorf("rows = %+v, want nil amount and Less=true for weak-currency goal", got.Rows)
	}
}
