// SPDX-License-Identifier: MIT

package fixplan_test

import (
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// These are the rules of issue #400, held against random households. The numbers are the same in every
// run, so a household that fails can be found again by its number.

// dice are random numbers that are the same in every run.
type dice struct{ *rand.Rand }

func throw(seed uint64) dice { return dice{rand.New(rand.NewPCG(seed, 0))} }

func pick[T any](d dice, from ...T) T { return from[d.IntN(len(from))] }

// records are all a household has saved. In some of them a rate, a balance or the months are missing.
type records struct {
	plan         fixplan.PlanKind
	answers      map[fixplan.StepKind]fixplan.Answer
	accounts     []domain.Account
	transactions []domain.Transaction
	yen          float64 // the exchange rate, zero while nobody entered one
	noMonth      bool    // there is no whole month of records
	wild         string  // the account whose balance is beyond any amount
}

// household makes up one. "checking" is always there, and so is an account in yen.
func (d dice) household() records {
	r := records{plan: pick(d, fixplan.OrderOfOperations, fixplan.BabySteps), answers: map[fixplan.StepKind]fixplan.Answer{}}
	ready := d.IntN(3) == 0 // Somebody who answered most with yes gets to the later steps.
	for _, plan := range []fixplan.PlanKind{fixplan.OrderOfOperations, fixplan.BabySteps} {
		for _, step := range fixstep.StepsOf(plan) {
			if offered := fixstep.Offers(step); ready && len(offered) > 0 {
				r.answers[step] = pick(d, fixplan.Yes, fixplan.NotMine, fixplan.Yes, fixplan.NotMine, fixplan.No)
			} else if len(offered) > 0 {
				r.answers[step] = pick(d, append(offered, fixplan.Open)...)
			}
		}
	}
	r.accounts = []domain.Account{
		holds("checking", domain.TypeChecking, usd(pick[int64](d, -30000, 0, 50000, 150000, 400000, 90000000))),
		holds("yen", pick(d, domain.TypeSavings, domain.TypeInvestment, domain.TypeInvestment), money.New(pick[int64](d, 0, 1, 5000000), "JPY")),
	}
	for _, id := range []string{"a", "b", "c"}[:d.IntN(4)] {
		kind := pick(d, domain.TypeCreditCard, domain.TypeLoan, domain.TypeMortgage, domain.TypePersonalLoan)
		owed := money.New(-pick[int64](d, 0, 1, 90000, 20000000), pick(d, "USD", "USD", "EUR", "JPY"))
		r.accounts = append(r.accounts, owes(id, kind, owed, pick[float64](d, -1, 0, 5.99, 6, 24.99)))
	}
	switch d.IntN(6) {
	case 0:
		r.noMonth = true
	case 1:
		r.noMonth, r.transactions = true, []domain.Transaction{paid("recent", on(2, 2), usd(-500))}
	case 2:
		r.transactions = []domain.Transaction{paid("only income", on(2, 1), usd(50000))}
	case 3:
		r.transactions = append(months(), domain.Transaction{ID: "in yen", AccountID: "yen", Date: on(2, 9), Payee: "x", Amount: money.New(pick[int64](d, -100, 100), "JPY")})
	default:
		r.transactions = months()
	}
	if d.IntN(8) == 0 {
		at := d.IntN(len(r.accounts))
		r.wild = r.accounts[at].ID
		r.opens(r.wild, math.MaxInt64)
		more := paid("beyond", on(3, 2), money.New(5, r.accounts[at].Currency))
		more.AccountID = r.wild
		r.transactions = append(r.transactions, more)
	}
	return r
}

// opens gives an account another opening balance.
func (r *records) opens(id string, amount int64) {
	r.accounts = slices.Clone(r.accounts)
	for i := range r.accounts {
		if r.accounts[i].ID == id {
			r.accounts[i].OpeningBalance.Amount = amount
		}
	}
}

// complete enters everything that is missing. What it enters is made up and often extreme, because
// nobody knows what the truth would have been.
func (r records) complete(d dice) records {
	if r.yen == 0 {
		r.yen = pick(d, 0.000001, 0.01, 1000)
	}
	if r.wild != "" {
		r.opens(r.wild, pick[int64](d, -9000000, -5, 0, 9000000))
		r.wild = ""
	}
	r.accounts = slices.Clone(r.accounts)
	for i, account := range r.accounts {
		if _, known := account.RateAPR(); account.IsLiability() && !known {
			r.accounts[i].InterestRateAPR = domain.APR(pick[float64](d, 0, 6, 30))
		}
	}
	if r.noMonth {
		// As much comes in as goes out, so that the cash of today stays as it is known.
		cost := pick[int64](d, 100, 100000, 900000000)
		r.noMonth, r.transactions = false, slices.Clone(r.transactions)
		for i, id := range []string{"dec", "jan", "feb"} {
			r.transactions = append(r.transactions, paid(id, on(time.Month(i), 1), usd(-cost)), paid(id+"-pay", on(time.Month(i), 1), usd(cost)))
		}
	}
	return r
}

// open saves the records in a new app.
func (r records) open(t *testing.T) home {
	t.Helper()
	h := home{Fixture: kerneltest.New(t)}
	h.API = fixplan.New(h.Kernel)
	rates := map[string]float64{"EUR": 2}
	if r.yen > 0 {
		rates["JPY"] = r.yen
	}
	if _, err := h.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(rates)})
	}}); err != nil {
		t.Fatal(err)
	}
	if r.wild != "" {
		h.Broken("a balance beyond any amount", integrity.CheckBalance)
	}
	h.Store.Write(t, "appkv", fixstep.PlanKey, string(r.plan))
	for step, answer := range r.answers {
		if answer != fixplan.Open {
			h.Store.Write(t, "appkv", fixstep.AnswerKey(step), string(answer))
		}
	}
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, r.accounts...)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, r.transactions...)
	return h
}

// TestExactlyOneStepIsCurrent: all steps before the current one are done and it is not, unless all are.
func TestExactlyOneStepIsCurrent(t *testing.T) {
	d, seen := throw(400), map[int]int{}
	for round := range 2000 {
		page := d.household().open(t).page(t)
		now, done := len(page.Steps), 0
		for i, step := range page.Steps {
			if step.State == fixplan.Done {
				done++
			} else if now == len(page.Steps) {
				now = i
			}
		}
		if page.Now != now || page.Done != done || (page.Now == len(page.Steps)) != (page.Done == len(page.Steps)) {
			t.Fatalf("household %d stands on %d with %d done, want %d with %d", round, page.Now, page.Done, now, done)
		}
		asked := 0
		for now+asked < len(page.Steps) && page.Steps[now+asked].State == fixplan.Ask {
			asked++
		}
		if page.Questions != asked {
			t.Fatalf("household %d is asked %d questions, want %d", round, page.Questions, asked)
		}
		for _, choice := range page.Plans {
			if choice.Plan != page.Plan {
				continue
			}
			if (choice.First == nil) != (now == len(page.Steps)) || choice.First != nil && !reflect.DeepEqual(*choice.First, page.Steps[now]) {
				t.Fatalf("household %d: the choice of the plan names another step: %+v", round, choice.First)
			}
		}
		seen[now]++
	}
	if len(seen) != 10 {
		t.Errorf("some steps were never the current one, so nothing was checked there: %v", seen)
	}
}

// TestNothingMissingIsGuessed enters what is missing in several ways. A step that was judged without it
// has to be judged the same with it, whatever it turns out to be. Otherwise the judgement was a guess.
func TestNothingMissingIsGuessed(t *testing.T) {
	d, lacks, depends := throw(616), map[fixplan.LackKind]int{}, map[fixplan.StepKind]int{}
	for round := range 1000 {
		r := d.household()
		before := r.open(t).page(t)
		for _, step := range before.Steps {
			if (step.State == fixplan.Unknown) != (step.Lack != nil) {
				t.Fatalf("household %d, %s is %s and lacks %+v", round, step.Kind, step.State, step.Lack)
			}
			if step.Lack != nil {
				lacks[step.Lack.Kind]++
			}
			if len(step.Answers) > 0 {
				checkAnswer(t, round, r.answers[step.Kind], step)
			}
		}
		for range 3 {
			for i, after := range r.complete(d).open(t).page(t).Steps {
				step := before.Steps[i]
				if len(step.Answers) > 0 {
					continue // Only a person judges it.
				}
				if step.State != fixplan.Unknown && after.State != step.State {
					t.Fatalf("household %d, %s was judged %s, and with nothing missing it is %s\n%+v", round, step.Kind, step.State, after.State, r)
				}
				if step.State == fixplan.Unknown && after.State != fixplan.Unknown {
					depends[step.Kind]++
				}
			}
		}
	}
	for _, kind := range []fixplan.LackKind{fixplan.Balance, fixplan.InterestRate, fixplan.ExchangeRate, fixplan.Month, fixplan.Spending} {
		if lacks[kind] == 0 {
			t.Errorf("no step ever lacked %s: %v", kind, lacks)
		}
	}
	for _, kind := range []fixplan.StepKind{fixplan.ExpensiveDebt, fixplan.AllDebts, fixplan.CheapDebt, fixplan.Home, fixplan.Starter, fixplan.Reserve} {
		if depends[kind] == 0 {
			t.Errorf("nothing missing ever mattered for %s: %v", kind, depends)
		}
	}
}

// checkAnswer holds a step that only a person can judge against what that person said.
func checkAnswer(t *testing.T, round int, said fixplan.Answer, step fixplan.Step) {
	t.Helper()
	want := map[fixplan.Answer]fixplan.State{
		fixplan.Open: fixplan.Ask, fixplan.Yes: fixplan.Done, fixplan.NotMine: fixplan.Done, fixplan.No: fixplan.ToDo, fixplan.Unsure: fixplan.FindOut,
	}[said]
	if cash := step.Savings; step.Kind == fixplan.Deductibles && said == fixplan.Yes && cash != nil && cash.Cash.Complete() && cash.Cash.Amount.IsZero() {
		want = fixplan.Ask // Nothing is there to pay them from.
	}
	if step.State != want {
		t.Fatalf("household %d said %q to %s, which is %s, want %s", round, said, step.Kind, step.State, want)
	}
}

// TestTheSameDataGivesTheSameStep reads a household twice, saves the same records in another order, and
// gives them other ids, so that they are stored in another order too.
func TestTheSameDataGivesTheSameStep(t *testing.T) {
	d := throw(295)
	for round := range 200 {
		r := d.household()
		h := r.open(t)
		page := h.page(t)
		if again := h.page(t); !reflect.DeepEqual(again, page) {
			t.Fatalf("household %d, read again:\n%+v\nbefore\n%+v", round, again, page)
		}
		turned := r
		turned.accounts, turned.transactions = slices.Clone(r.accounts), slices.Clone(r.transactions)
		slices.Reverse(turned.accounts)
		slices.Reverse(turned.transactions)
		if other := turned.open(t).page(t); !reflect.DeepEqual(other, page) {
			t.Fatalf("household %d, saved in another order:\n%+v\nbefore\n%+v", round, other, page)
		}
		renamed := map[string]string{}
		for i := range turned.accounts {
			renamed[turned.accounts[i].ID] = string(rune('a'+i)) + "-new"
			turned.accounts[i].ID = renamed[turned.accounts[i].ID]
		}
		for i := range turned.transactions {
			turned.transactions[i].ID = string(rune('a'+i)) + "-new"
			turned.transactions[i].AccountID = renamed[turned.transactions[i].AccountID]
		}
		other := turned.open(t).page(t)
		if other.Now != page.Now || other.Done != page.Done || other.Questions != page.Questions {
			t.Fatalf("household %d stands on %d, and with other ids on %d", round, page.Now, other.Now)
		}
		for i, step := range other.Steps {
			if step.Kind != page.Steps[i].Kind || step.State != page.Steps[i].State {
				t.Fatalf("household %d, %s is %s, and with other ids %s", round, step.Kind, page.Steps[i].State, step.State)
			}
		}
	}
}
