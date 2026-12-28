// SPDX-License-Identifier: MIT

package fixplan_test

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func on(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(amount int64) money.Money { return money.New(amount, "USD") }

// holds is an account with money on it, checked yesterday.
func holds(id string, kind domain.AccountType, amount money.Money) domain.Account {
	return domain.Account{ID: id, Name: "The " + id, Class: domain.ClassAsset, Type: kind, Currency: amount.Currency, OpeningBalance: amount, BalanceAsOf: on(3, 17)}
}

// owes is an account with a debt at a yearly rate; a rate below zero is none.
func owes(id string, kind domain.AccountType, amount money.Money, rate float64) domain.Account {
	account := holds(id, kind, amount)
	account.Class = domain.ClassLiability
	if rate >= 0 {
		account.InterestRateAPR = domain.APR(rate)
	}
	return account
}

func paid(id string, day time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: day, Payee: id, Amount: amount}
}

// months are three whole months in which 1,000.00 had to be paid and 1,250.00 came in.
func months() []domain.Transaction {
	return []domain.Transaction{
		paid("dec", on(0, 1), usd(-100000)), paid("dec-pay", on(0, 2), usd(125000)),
		paid("jan", on(1, 5), usd(-100000)), paid("jan-pay", on(1, 6), usd(125000)),
		paid("feb", on(2, 5), usd(-100000)), paid("feb-pay", on(2, 6), usd(125000)),
	}
}

type home struct {
	*kerneltest.Fixture
	fixplan.API
}

// household has a base of US dollars, in which a euro is two dollars and yen have no rate.
func household(t *testing.T, base string, accounts []domain.Account, transactions ...domain.Transaction) home {
	t.Helper()
	f := kerneltest.New(t)
	rates := map[string]float64{"EUR": 2}
	if base == "EUR" {
		rates = map[string]float64{"USD": 0.5}
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base, FXRates: currency.Quotes(rates)})
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Accounts, accounts...)
	kerneltest.Seed(t, f, kernel.Transactions, transactions...)
	return home{f, fixplan.New(f.Kernel)}
}

func (h home) page(t *testing.T) fixplan.Page {
	t.Helper()
	page, err := h.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func (h home) step(t *testing.T, kind fixplan.StepKind) fixplan.Step {
	t.Helper()
	page := h.page(t)
	for _, step := range page.Steps {
		if step.Kind == kind {
			return step
		}
	}
	t.Fatalf("%s is not a step of %s", kind, page.Plan)
	return fixplan.Step{}
}

func (h home) choose(t *testing.T, plan fixplan.PlanKind) {
	t.Helper()
	if _, err := h.Choose(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
}

func (h home) say(t *testing.T, step fixplan.StepKind, answer fixplan.Answer) {
	t.Helper()
	if _, err := h.Answer(t.Context(), step, answer); err != nil {
		t.Fatalf("%s to %s: %v", answer, step, err)
	}
}

func ids(debts []fixplan.Debt) string {
	var out []string
	for _, debt := range debts {
		out = append(out, debt.AccountID)
	}
	return strings.Join(out, " ")
}

func TestWithoutAnAccountInUseThereIsNothingToSay(t *testing.T) {
	old := holds("old", domain.TypeChecking, usd(100))
	old.Archived = true
	h := household(t, "USD", []domain.Account{old})
	page := h.page(t)
	if !page.Empty || !page.CanEdit || !page.Today.Equal(on(3, 18)) || page.Steps != nil || page.Plans != nil {
		t.Errorf("got %+v", page)
	}
}

func TestTheFirstStepThatIsNotDone(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(400000)), owes("visa", domain.TypeCreditCard, usd(-50000), 24.99)}, months()...)
	page := h.page(t)
	if page.Plan != fixplan.OrderOfOperations || len(page.Steps) != 9 || page.Now != 0 || page.Done != 2 || page.Questions != 2 {
		t.Fatalf("a new household: %+v", page)
	}
	h.say(t, fixplan.Deductibles, fixplan.Yes)
	if page = h.page(t); page.Now != 1 || page.Questions != 1 || page.Done != 3 {
		t.Errorf("after one answer: now %d, %d questions, %d done", page.Now, page.Questions, page.Done)
	}
	h.say(t, fixplan.Match, fixplan.NotMine)
	page = h.page(t)
	if page.Now != 2 || page.Questions != 0 || page.Done != 4 || page.Steps[2].State != fixplan.ToDo || ids(page.Steps[2].Debts) != "visa" {
		t.Errorf("after both answers: %+v", page)
	}
	if len(page.Plans) != 2 || page.Plans[0].First.Kind != fixplan.ExpensiveDebt || page.Plans[1].First.Kind != fixplan.AllDebts || page.Plans[1].First.Number != 2 {
		t.Errorf("the plans to choose from: %+v", page.Plans)
	}
	if page.Old != nil {
		t.Errorf("a balance checked yesterday is old: %+v", page.Old)
	}
	h.say(t, fixplan.Match, fixplan.Unsure)
	if page = h.page(t); page.Now != 1 || page.Questions != 0 || page.Steps[1].State != fixplan.FindOut {
		t.Errorf("after not sure: %+v", page)
	}
}

func TestEveryStepCanBeDone(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(400000))}, months()...)
	for _, step := range []fixplan.StepKind{fixplan.Deductibles, fixplan.Match, fixplan.RothAndHealth, fixplan.Limits, fixplan.Quarter, fixplan.Ahead} {
		h.say(t, step, fixplan.Yes)
	}
	page := h.page(t)
	if page.Now != 9 || page.Done != 9 || page.Plans[0].First != nil || page.Old != nil {
		t.Errorf("got %+v", page)
	}
	h.choose(t, fixplan.BabySteps)
	h.say(t, fixplan.Fifteen, fixplan.No)
	page = h.page(t)
	if page.Plan != fixplan.BabySteps || page.Now != 3 || page.Steps[3].State != fixplan.ToDo || page.Done != 4 {
		t.Errorf("the other plan: %+v", page)
	}
	h.say(t, fixplan.Fifteen, fixplan.Yes)
	h.say(t, fixplan.College, fixplan.NotMine)
	if page = h.page(t); page.Steps[page.Now].Kind != fixplan.Give || page.Steps[page.Now].State != fixplan.NoEnd || page.Done != 6 {
		t.Errorf("the last baby step: %+v", page)
	}
}

func TestAnswersKeepTheirDay(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(100))})
	h.Store.Write(t, "appkv", "plan.q.deductible", "yes")
	h.Store.Write(t, "appkv", "plan.q.match", "perhaps")
	h.Store.Write(t, "appkv", "plan.q.roth", "unsure")
	h.Store.Write(t, "appkv", "plan.framework", "envelopes")
	if step := h.step(t, fixplan.Deductibles); step.Answer != fixplan.Yes || step.State != fixplan.Done || !step.Answered.IsZero() || !slices.Equal(step.Answers, []fixplan.Answer{fixplan.Yes, fixplan.No, fixplan.Unsure, fixplan.NotMine}) {
		t.Errorf("an answer from before days were kept: %+v", step)
	}
	if h.step(t, fixplan.Match).State != fixplan.Ask || h.step(t, fixplan.RothAndHealth).State != fixplan.Ask {
		t.Error("a word that is no answer to a step was taken for one")
	}
	h.say(t, fixplan.Match, fixplan.No)
	if step := h.step(t, fixplan.Match); step.State != fixplan.ToDo || !step.Answered.Equal(on(3, 18)) {
		t.Errorf("a new answer: %+v", step)
	}
	h.Clock.Set(kerneltest.Now.AddDate(0, 0, 3))
	before := h.Store.Dump()
	receipt, err := h.Answer(t.Context(), fixplan.Match, fixplan.No)
	if err != nil || len(before["appkv"]) != len(h.Store.Dump()["appkv"]) || !h.step(t, fixplan.Match).Answered.Equal(on(3, 18)) {
		t.Errorf("the same answer again: %+v %v", receipt, err)
	}
	h.say(t, fixplan.Match, fixplan.Open)
	h.say(t, fixplan.Match, fixplan.Open)
	if step := h.step(t, fixplan.Match); step.State != fixplan.Ask || step.Answer != fixplan.Open || !step.Answered.IsZero() {
		t.Errorf("an answer that was taken back: %+v", step)
	}
	if _, kept := h.Store.Dump()["appkv"]["plan.q.match"]; kept {
		t.Error("an answer that was taken back is still stored")
	}
	h.choose(t, fixplan.BabySteps)
	h.choose(t, fixplan.BabySteps)
	h.say(t, fixplan.Match, fixplan.Yes) // It belongs to the other plan and is kept for it.
	h.choose(t, fixplan.OrderOfOperations)
	if h.step(t, fixplan.Match).Answer != fixplan.Yes {
		t.Error("an answer was lost with the change of plan")
	}
}

// Undo has to bring back the day of an answer and the older kind without a day, not only the word.
func TestUndoBringsBackWhatWasSaved(t *testing.T) {
	for name, change := range map[string]func(home) (kernel.Receipt, error){
		"another answer":     func(h home) (kernel.Receipt, error) { return h.Answer(t.Context(), fixplan.Match, fixplan.Yes) },
		"no answer any more": func(h home) (kernel.Receipt, error) { return h.Answer(t.Context(), fixplan.Match, fixplan.Open) },
		"instead of an old one": func(h home) (kernel.Receipt, error) {
			return h.Answer(t.Context(), fixplan.Deductibles, fixplan.No)
		},
		"a first answer": func(h home) (kernel.Receipt, error) { return h.Answer(t.Context(), fixplan.Quarter, fixplan.Yes) },
		"another plan":   func(h home) (kernel.Receipt, error) { return h.Choose(t.Context(), fixplan.BabySteps) },
	} {
		h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(100))})
		h.Store.Write(t, "appkv", "plan.q.deductible", "yes")
		h.say(t, fixplan.Match, fixplan.Unsure)
		h.Clock.Set(kerneltest.Now.AddDate(0, 0, 3))
		values, page := h.Store.Dump()["appkv"], h.page(t)
		receipt, err := change(h)
		if err != nil || reflect.DeepEqual(h.Store.Dump()["appkv"], values) {
			t.Fatalf("%s: nothing changed, %v", name, err)
		}
		if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
			t.Fatalf("%s: undo: %v", name, err)
		}
		if got := h.Store.Dump()["appkv"]; !reflect.DeepEqual(got, values) || !reflect.DeepEqual(h.page(t), page) {
			t.Errorf("%s: after undo %v is saved, before it was %v", name, got, values)
		}
	}
}

// An answer that cannot be read may be a real one, so nothing is written over it.
func TestADamagedAnswerIsNotReplaced(t *testing.T) {
	for key, change := range map[string]func(home) error{
		"plan.q.match":   func(h home) error { _, err := h.Answer(t.Context(), fixplan.Match, fixplan.No); return err },
		"plan.framework": func(h home) error { _, err := h.Choose(t.Context(), fixplan.BabySteps); return err },
	} {
		h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(100))})
		h.Unreadable("a damaged answer must not be written over")
		h.Store.Write(t, "appkv", key, []int{1})
		before := h.Store.Dump()
		if err := change(h); err == nil {
			t.Errorf("%s: the damaged value was passed over", key)
		}
		if !reflect.DeepEqual(h.Store.Dump(), before) {
			t.Errorf("%s: something was saved", key)
		}
	}
}

func TestWhatIsRefused(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(100))})
	code := func(err error) string {
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) != 1 {
			return ""
		}
		return invalid.Problems[0].Field + " " + invalid.Problems[0].Code
	}
	for _, step := range []fixplan.StepKind{fixplan.ExpensiveDebt, fixplan.Give, "pets"} {
		if _, err := h.Answer(t.Context(), step, fixplan.Yes); code(err) != "step "+fixplan.ProblemStep {
			t.Errorf("%s: %v", step, err)
		}
	}
	for step, answer := range map[fixplan.StepKind]fixplan.Answer{fixplan.Limits: fixplan.Unsure, fixplan.Match: "maybe"} {
		if _, err := h.Answer(t.Context(), step, answer); code(err) != "answer "+fixplan.ProblemAnswer {
			t.Errorf("%s to %s: %v", answer, step, err)
		}
	}
	if _, err := h.Choose(t.Context(), "envelopes"); code(err) != "plan "+fixplan.ProblemPlan {
		t.Errorf("an unknown plan: %v", err)
	}
	h.Identity.Become(domain.RoleViewer)
	if _, err := h.Answer(t.Context(), fixplan.Match, fixplan.Yes); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a member who may only look answers: %v", err)
	}
	if _, err := h.Choose(t.Context(), fixplan.BabySteps); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a member who may only look chooses: %v", err)
	}
	if h.page(t).CanEdit {
		t.Error("a member who may only look can edit")
	}
}

func TestNothingToPayDeductiblesFrom(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(0))})
	h.say(t, fixplan.Deductibles, fixplan.Yes)
	if step := h.step(t, fixplan.Deductibles); step.State != fixplan.Ask || step.Answer != fixplan.Open || !step.Answered.IsZero() || step.Savings.Target != nil {
		t.Errorf("without any savings: %+v", step)
	}
	h.say(t, fixplan.Deductibles, fixplan.No)
	if step := h.step(t, fixplan.Deductibles); step.State != fixplan.ToDo {
		t.Errorf("a no holds: %+v", step)
	}
	h = household(t, "USD", []domain.Account{holds("yen", domain.TypeSavings, money.New(5000, "JPY"))})
	h.say(t, fixplan.Deductibles, fixplan.Yes)
	if step := h.step(t, fixplan.Deductibles); step.State != fixplan.Done || !slices.Equal(step.Savings.Cash.Missing, []string{"JPY"}) {
		t.Errorf("savings that cannot be converted are savings: %+v", step)
	}
}

// Issue #616: what the plan calls a debt, and which one comes first.
func TestDebts(t *testing.T) {
	out, in := false, true
	left := owes("left", domain.TypeCreditCard, usd(-900), 30)
	left.IncludeInPayoff = &out
	private := owes("private", domain.TypeLoan, usd(-900), 30)
	private.ExcludeFromNetWorth = true
	flat := owes("flat", domain.TypeMortgage, usd(-9000000), 7)
	flat.IncludeInPayoff = &in
	accounts := []domain.Account{
		holds("checking", domain.TypeChecking, usd(-8600)), holds("euros", domain.TypeChecking, money.New(-5000, "EUR")),
		owes("visa", domain.TypeCreditCard, usd(-200000), 26.9), owes("store", domain.TypeCreditCard, usd(-60000), 26.9),
		owes("line", domain.TypeLineOfCredit, usd(-1000), 6), owes("friend", domain.TypePersonalLoan, usd(-5000), 0),
		owes("car", domain.TypeLoan, usd(-700000), 5.99), owes("clinic", domain.TypeLoan, usd(-30000), -1),
		owes("odd", domain.TypeLoan, usd(-40000), math.MaxFloat64), owes("yen", domain.TypeLoan, money.New(-1000, "JPY"), 9),
		owes("paid", domain.TypeCreditCard, usd(-100), 20), owes("power", domain.TypeUtilities, usd(-9000), -1),
		owes("house", domain.TypeMortgage, usd(-20000000), 3.1), left, private, flat,
	}
	refund := paid("refund", on(3, 1), usd(300))
	refund.AccountID = "paid" // More than was owed on that card.
	h := household(t, "USD", accounts, refund)
	expensive := h.step(t, fixplan.ExpensiveDebt)
	if got, want := ids(expensive.Debts), "euros checking odd store visa line clinic yen"; got != want || expensive.State != fixplan.ToDo {
		t.Errorf("expensive debts are %s, want %s", got, want)
	}
	checking, clinic, line := expensive.Debts[1], expensive.Debts[6], expensive.Debts[5]
	if !checking.Overdrawn || checking.Rate != nil || checking.Owed != usd(8600) || checking.Name != "The checking" || checking.Card {
		t.Errorf("an overdrawn account: %+v", checking)
	}
	if clinic.Rate != nil || clinic.Overdrawn || !line.Card || line.Rate == nil {
		t.Errorf("got %+v and %+v", clinic, line)
	}
	if share, err := line.Rate.Of(10000, money.RoundHalfAwayFromZero); err != nil || share != 600 {
		t.Errorf("6%% of 10,000 is %d (%v)", share, err)
	}
	cheap := h.step(t, fixplan.CheapDebt)
	if got, want := ids(cheap.Debts), "flat car house friend"; got != want || cheap.State != fixplan.ToDo {
		t.Errorf("cheap debts are %s, want %s", got, want)
	}

	h.choose(t, fixplan.BabySteps)
	if got, want := ids(h.step(t, fixplan.AllDebts).Debts), "euros checking line friend clinic odd store visa car yen"; got != want {
		t.Errorf("all debts are %s, want %s", got, want)
	}
	if got, want := ids(h.step(t, fixplan.Home).Debts), "flat house"; got != want {
		t.Errorf("mortgages are %s, want %s", got, want)
	}
	h.Store.Write(t, "appkv", kernelread.DebtPlanKey, `{"defaultStrategy":"avalanche"}`)
	if got, want := ids(h.step(t, fixplan.AllDebts).Debts), "euros checking odd store visa line car friend clinic yen"; got != want {
		t.Errorf("in the order picked on Debt they are %s, want %s", got, want)
	}
	h.choose(t, fixplan.OrderOfOperations)
	h.Store.Write(t, "appkv", kernelread.DebtPlanKey, `{"defaultStrategy":"snowball"}`)
	if got, want := ids(h.step(t, fixplan.ExpensiveDebt).Debts), "euros checking line clinic odd store visa yen"; got != want {
		t.Errorf("smallest first they are %s, want %s", got, want)
	}
}

func TestADebtWithoutARateIsNotKnownToBeExpensive(t *testing.T) {
	cash := holds("checking", domain.TypeChecking, usd(100))
	h := household(t, "USD", []domain.Account{cash, owes("clinic", domain.TypeLoan, usd(-30000), -1), owes("lender", domain.TypeLoan, usd(-40000), -1)})
	for _, kind := range []fixplan.StepKind{fixplan.ExpensiveDebt, fixplan.CheapDebt} {
		step := h.step(t, kind)
		if step.State != fixplan.Unknown || step.Lack == nil || step.Lack.Kind != fixplan.InterestRate || step.Lack.AccountID != "clinic" || step.Lack.Name != "The clinic" {
			t.Errorf("%s: %+v %+v", kind, step, step.Lack)
		}
	}
	h.choose(t, fixplan.BabySteps)
	if step := h.step(t, fixplan.AllDebts); step.State != fixplan.ToDo || step.Lack != nil {
		t.Errorf("all debts need no rate: %+v", step)
	}
	if step := h.step(t, fixplan.Home); step.State != fixplan.Done || step.Debts != nil {
		t.Errorf("without a mortgage: %+v", step)
	}
	h = household(t, "USD", []domain.Account{cash, owes("house", domain.TypeMortgage, usd(-30000), -1)})
	if h.step(t, fixplan.ExpensiveDebt).State != fixplan.Done || h.step(t, fixplan.CheapDebt).State != fixplan.ToDo {
		t.Error("a mortgage without a rate belongs to the last step")
	}
}

func TestReserve(t *testing.T) {
	account := holds("checking", domain.TypeChecking, usd(150000)) // and 750.00 kept in the three months
	h := household(t, "USD", []domain.Account{account}, months()...)
	kerneltest.Seed(t, h.Fixture, kernel.Goals,
		domain.Goal{ID: "a-trip", Name: "Trip", TargetAmount: usd(100), CurrentAmount: usd(0)},
		domain.Goal{ID: "b-old", Name: "Old", TargetAmount: usd(100), CurrentAmount: usd(0), EssentialBasisMinor: 5, Archived: true},
		domain.Goal{ID: "c-fund", Name: "Fund", TargetAmount: usd(100), CurrentAmount: usd(0), EssentialBasisMinor: 5})
	step := h.step(t, fixplan.Reserve)
	got := step.Savings
	if step.State != fixplan.ToDo || got == nil || got.Cash.Amount != usd(225000) || got.Month != usd(100000) || got.Tenths != 22 ||
		*got.Target != usd(300000) || *got.Short != usd(75000) || got.Percent != 75 || got.GoalID != "c-fund" {
		t.Errorf("got %+v %+v", step, got)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("savings", domain.TypeSavings, usd(74999)))
	if step := h.step(t, fixplan.Reserve); step.State != fixplan.ToDo || step.Savings.Tenths != 29 || step.Savings.Percent != 99 || *step.Savings.Short != usd(1) {
		t.Errorf("a cent short: %+v", step.Savings)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("yen", domain.TypeSavings, money.New(1, "JPY")))
	if step := h.step(t, fixplan.Reserve); step.State != fixplan.Unknown || step.Lack.Kind != fixplan.ExchangeRate || !slices.Equal(step.Lack.Currencies, []string{"JPY"}) || step.Savings.Short == nil {
		t.Errorf("a cent short and yen without a rate: %+v", step)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, holds("savings", domain.TypeSavings, usd(75000)))
	if step := h.step(t, fixplan.Reserve); step.State != fixplan.Done || step.Savings.Tenths != 30 || step.Savings.Short != nil || step.Savings.Percent != 100 || step.Lack != nil {
		t.Errorf("enough without the yen: %+v %+v", step, step.Savings)
	}
}

func TestReserveThatCannotBeJudged(t *testing.T) {
	account := holds("checking", domain.TypeChecking, usd(150000))
	yen := func(id string, day time.Time, amount int64) domain.Transaction {
		txn := paid(id, day, money.New(amount, "JPY"))
		txn.AccountID = "yen"
		return txn
	}
	for name, test := range map[string]struct {
		transactions []domain.Transaction
		want         fixplan.Lack
	}{
		"no records":                    {nil, fixplan.Lack{Kind: fixplan.Month, From: on(5, 1)}},
		"records since February 2":      {[]domain.Transaction{paid("a", on(2, 2), usd(-5))}, fixplan.Lack{Kind: fixplan.Month, From: on(4, 1)}},
		"only income":                   {[]domain.Transaction{paid("a", on(2, 1), usd(500))}, fixplan.Lack{Kind: fixplan.Spending}},
		"something was paid in yen":     {append(months(), yen("b", on(2, 9), -100)), fixplan.Lack{Kind: fixplan.ExchangeRate, Currencies: []string{"JPY"}}},
		"something was paid in yen too": {append(months(), yen("b", on(2, 9), -100), yen("c", on(2, 10), -100)), fixplan.Lack{Kind: fixplan.ExchangeRate, Currencies: []string{"JPY"}}},
	} {
		t.Run(name, func(t *testing.T) {
			h := household(t, "USD", []domain.Account{account, holds("yen", domain.TypeInvestment, money.New(1000, "JPY"))}, test.transactions...)
			step := h.step(t, fixplan.Reserve)
			if got := step.Lack; step.State != fixplan.Unknown || got == nil || got.Kind != test.want.Kind || !got.From.Equal(test.want.From) || !slices.Equal(got.Currencies, test.want.Currencies) {
				t.Errorf("got %+v %+v", step, got)
			}
			if step.Savings == nil || step.Savings.Target != nil || step.Savings.Tenths != 0 || !step.Savings.Month.IsZero() {
				t.Errorf("a target was made up: %+v", step.Savings)
			}
		})
	}
	h := household(t, "USD", []domain.Account{account, holds("yen", domain.TypeInvestment, money.New(1000, "JPY"))}, append(months(), yen("b", on(2, 9), 100))...)
	if step := h.step(t, fixplan.Reserve); step.State != fixplan.ToDo {
		t.Errorf("income in yen does not matter for what has to be paid: %+v", step)
	}
	h = household(t, "USD", []domain.Account{account, holds("yen", domain.TypeSavings, money.New(1000, "JPY"))})
	if step := h.step(t, fixplan.Reserve); step.Lack == nil || step.Lack.Kind != fixplan.ExchangeRate {
		t.Errorf("a rate comes before a month: %+v", step.Lack)
	}
}

func TestStarter(t *testing.T) {
	h := household(t, "EUR", []domain.Account{holds("checking", domain.TypeChecking, money.New(49999, "EUR"))})
	h.choose(t, fixplan.BabySteps)
	step := h.step(t, fixplan.Starter)
	if step.State != fixplan.ToDo || *step.Savings.Target != money.New(50000, "EUR") || *step.Savings.Short != money.New(1, "EUR") || !step.Savings.Month.IsZero() {
		t.Errorf("got %+v %+v", step, step.Savings)
	}
	h = household(t, "JPY", []domain.Account{holds("checking", domain.TypeChecking, money.New(49999, "JPY"))})
	h.choose(t, fixplan.BabySteps)
	if step := h.step(t, fixplan.Starter); step.State != fixplan.Unknown || step.Lack.Kind != fixplan.ExchangeRate || !slices.Equal(step.Lack.Currencies, []string{"USD"}) {
		t.Errorf("without a rate for the dollar: %+v %+v", step, step.Lack)
	}
}

func TestABalanceThatCannotBeWorkedOut(t *testing.T) {
	broken := holds("checking", domain.TypeChecking, usd(math.MaxInt64))
	h := household(t, "USD", []domain.Account{broken, holds("savings", domain.TypeSavings, usd(100))}, paid("more", on(3, 2), usd(5)))
	h.Broken("a balance beyond any amount", integrity.CheckBalance)
	for _, kind := range []fixplan.StepKind{fixplan.Reserve, fixplan.ExpensiveDebt} {
		step := h.step(t, kind)
		if step.State != fixplan.Unknown || step.Lack == nil || step.Lack.Kind != fixplan.Balance || step.Lack.AccountID != "checking" || step.Savings != nil {
			t.Errorf("%s: %+v %+v", kind, step, step.Lack)
		}
	}
	if step := h.step(t, fixplan.CheapDebt); step.State != fixplan.Done {
		t.Errorf("an account that holds money is no cheap debt: %+v", step)
	}
	if step := h.step(t, fixplan.Deductibles); step.Savings != nil || step.State != fixplan.Ask {
		t.Errorf("got %+v", step)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, owes("visa", domain.TypeCreditCard, usd(-100), 20))
	if step := h.step(t, fixplan.ExpensiveDebt); step.State != fixplan.ToDo || ids(step.Debts) != "visa" {
		t.Errorf("a known debt is enough to know what to do: %+v", step)
	}
}

func TestWhatIsKeptAndTheLimitsOfTheYear(t *testing.T) {
	h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(100000))}, months()...)
	if step := h.step(t, fixplan.Quarter); step.Kept == nil || *step.Kept != 2000 {
		t.Errorf("a fifth is kept: %+v", step)
	}
	limits := h.step(t, fixplan.Limits).Limits
	if limits == nil || limits.Year != 2026 || limits.Workplace != usd(2450000) || limits.IRA != usd(750000) || limits.Health != usd(440000) || limits.HealthFamily != usd(875000) || limits.CatchUpAge != 50 || limits.HealthCatchUpAge != 55 {
		t.Errorf("got %+v", limits)
	}
	h.Clock.Set(on(3, 1).AddDate(5, 0, 0))
	if h.step(t, fixplan.Limits).Limits != nil {
		t.Error("limits of a year that nobody has looked up")
	}
	h = household(t, "EUR", []domain.Account{holds("checking", domain.TypeChecking, money.New(100, "EUR"))}, paid("a", on(2, 1), money.New(-100, "EUR")))
	if h.step(t, fixplan.Limits).Limits != nil || h.step(t, fixplan.Quarter).Kept != nil {
		t.Error("limits in euros, or a share of no income")
	}
}

func TestABalanceThatNeedsConfirming(t *testing.T) {
	cash, never, visa, home := holds("cash", domain.TypeChecking, usd(100)), holds("never", domain.TypeSavings, usd(100)), owes("visa", domain.TypeCreditCard, usd(-100), 20), holds("home", domain.TypeProperty, usd(100))
	cash.BalanceAsOf, never.BalanceAsOf, visa.BalanceAsOf, home.BalanceAsOf = on(1, 5), time.Time{}, on(1, 4), on(-20, 1)
	h := household(t, "USD", []domain.Account{cash, never, visa, home})
	if old := h.page(t).Old; old == nil || old.AccountID != "never" || !old.Checked.IsZero() || old.Name != "The never" {
		t.Errorf("one that was never checked comes first: %+v", old)
	}
	h.say(t, fixplan.Deductibles, fixplan.NotMine)
	h.say(t, fixplan.Match, fixplan.NotMine)
	if old := h.page(t).Old; old == nil || old.AccountID != "visa" || !old.Checked.Equal(on(1, 4)) {
		t.Errorf("the debt rests on its own balance: %+v", old)
	}
}

func TestWhatCannotBeReadIsAnError(t *testing.T) {
	for table, key := range map[string]string{"accounts": "x", "transactions": "x", "goals": "x", "appkv": kernelread.DebtPlanKey, "txnlinks": "x", "recurring": "x"} {
		h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(100))})
		h.Unreadable("a damaged record is not the same as none")
		h.Store.Write(t, table, key, []int{1})
		if _, err := h.Page(t.Context()); err == nil {
			t.Errorf("%s: a damaged record was passed over", table)
		}
	}
}

// Issue #616: paid-off cards/loans are done, a mortgage is not done, checking savings do not settle
// retirement steps, overdrawn checking is debt, and unpriced minimum payments or spending do not hide
// known debts.
func TestIssue616Scenarios(t *testing.T) {
	t.Run("paid-off card and loan are done", func(t *testing.T) {
		h := household(t, "USD", []domain.Account{
			holds("checking", domain.TypeChecking, usd(2000000)),
			owes("visa", domain.TypeCreditCard, usd(0), 22.9),
			owes("loan", domain.TypeLoan, usd(0), 8.5),
		}, months()...)
		if got := h.step(t, fixplan.ExpensiveDebt); got.State != fixplan.Done || len(got.Debts) != 0 {
			t.Errorf("ExpensiveDebt with $0 balances: %+v", got)
		}
		h.choose(t, fixplan.BabySteps)
		if got := h.step(t, fixplan.AllDebts); got.State != fixplan.Done || len(got.Debts) != 0 {
			t.Errorf("AllDebts with $0 balances: %+v", got)
		}
	})

	t.Run("mortgage of $212,000 is not done", func(t *testing.T) {
		h := household(t, "USD", []domain.Account{
			holds("checking", domain.TypeChecking, usd(2000000)),
			owes("home", domain.TypeMortgage, usd(-21200000), 3.5),
		}, months()...)
		if got := h.step(t, fixplan.ExpensiveDebt); got.State != fixplan.Done {
			t.Errorf("mortgage should not block ExpensiveDebt: %+v", got)
		}
		if got := h.step(t, fixplan.CheapDebt); got.State != fixplan.ToDo || ids(got.Debts) != "home" {
			t.Errorf("CheapDebt with mortgage: %+v", got)
		}
		h.choose(t, fixplan.BabySteps)
		if got := h.step(t, fixplan.Home); got.State != fixplan.ToDo || ids(got.Debts) != "home" {
			t.Errorf("Baby Steps Home with mortgage: %+v", got)
		}
	})

	t.Run("26 percent kept in checking does not settle retirement steps", func(t *testing.T) {
		txns := []domain.Transaction{
			paid("dec-in", on(0, 1), usd(500000)), paid("dec-out", on(0, 2), usd(-370000)),
			paid("jan-in", on(1, 5), usd(500000)), paid("jan-out", on(1, 6), usd(-370000)),
			paid("feb-in", on(2, 5), usd(500000)), paid("feb-out", on(2, 6), usd(-370000)),
		}
		h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(1000000))}, txns...)
		for _, kind := range []fixplan.StepKind{fixplan.RothAndHealth, fixplan.Limits, fixplan.Quarter} {
			if got := h.step(t, kind); got.State != fixplan.Ask {
				t.Errorf("%s settled from savings rate alone: %+v", kind, got)
			}
		}
		h.choose(t, fixplan.BabySteps)
		if got := h.step(t, fixplan.Fifteen); got.State != fixplan.Ask {
			t.Errorf("Fifteen settled from savings rate alone: %+v", got)
		}
	})

	t.Run("overdrawn checking alone is a debt", func(t *testing.T) {
		h := household(t, "USD", []domain.Account{holds("checking", domain.TypeChecking, usd(-30000))})
		if got := h.step(t, fixplan.ExpensiveDebt); got.State != fixplan.ToDo || ids(got.Debts) != "checking" {
			t.Errorf("ExpensiveDebt with overdrawn checking: %+v", got)
		}
		h.choose(t, fixplan.BabySteps)
		if got := h.step(t, fixplan.AllDebts); got.State != fixplan.ToDo || ids(got.Debts) != "checking" {
			t.Errorf("AllDebts with overdrawn checking: %+v", got)
		}
	})

	t.Run("unpriced minimum payment and spending do not hide known debts", func(t *testing.T) {
		yenCard := owes("yencard", domain.TypeCreditCard, money.New(-50000, "JPY"), 18)
		yenCard.MinPayment = money.New(5000, "JPY")
		yenSpend := paid("yenspend", on(2, 10), money.New(-3000, "JPY"))
		yenSpend.AccountID = "yencard"
		h := household(t, "USD", []domain.Account{
			holds("checking", domain.TypeChecking, usd(500000)),
			owes("visa", domain.TypeCreditCard, usd(-100000), 22.9),
			yenCard,
		}, append(months(), yenSpend)...)
		if got := h.step(t, fixplan.ExpensiveDebt); got.State != fixplan.ToDo || ids(got.Debts) != "visa yencard" {
			t.Errorf("unpriced minimum payment hid debts: %+v", got)
		}
	})
}
