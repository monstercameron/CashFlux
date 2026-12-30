// SPDX-License-Identifier: MIT

package goals

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func march(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }

func boughtOn(id string, amount int64, day int) *domain.Transaction {
	t := purchase(id, amount)
	t.Date = march(day)
	return t
}

// refundOf links money that came back on a day to a purchase.
func refundOf(bought *domain.Transaction, amount int64, day int) Refunds {
	back := domain.Transaction{ID: bought.ID + "-back", AccountID: bought.AccountID, Date: march(day), Amount: money.New(amount, bought.Amount.Currency)}
	return Refunds{Transactions: []domain.Transaction{*bought, back},
		Links: []domain.TxnLink{{ID: "l-" + bought.ID, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{bought.ID, back.ID}}}}
}

// book is what is entered: purchases, each with the refunds linked to it.
type book struct {
	t         *testing.T
	goals     []domain.Goal
	rates     currency.Rates
	purchases map[string]TransactionChange // only After and RefundsAfter
}

func (b *book) funds(today int) Funds {
	return Funds{Goals: b.goals, Account: everyAccount, Rates: b.rates, Today: march(today)}
}

func (b *book) take(out Spending, err error) []SkippedFund {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	for _, g := range out.Goals {
		for i := range b.goals {
			if b.goals[i].ID == g.ID {
				b.goals[i] = g
			}
		}
	}
	return out.Skipped
}

func (b *book) enter(today int, t *domain.Transaction, refunds Refunds) []SkippedFund {
	b.t.Helper()
	was := b.purchases[t.ID]
	b.purchases[t.ID] = TransactionChange{After: t, RefundsAfter: refunds}
	return b.take(b.funds(today).Apply([]TransactionChange{{Before: was.After, RefundsBefore: was.RefundsAfter, After: t, RefundsAfter: refunds}}))
}

func (b *book) settle(today int) []SkippedFund {
	b.t.Helper()
	skipped := b.take(b.funds(today).Settle(func(id string) (*domain.Transaction, Refunds, error) {
		return b.purchases[id].After, b.purchases[id].RefundsAfter, nil
	}))
	if b.funds(today).Due() {
		b.t.Errorf("after settling the %d. something is still due", today)
	}
	return skipped
}

func (b *book) holds(what string, want ...int64) {
	b.t.Helper()
	for i, g := range b.goals {
		if got := g.CurrentAmount.Amount + g.AllocatedMinor(); got != want[i] {
			b.t.Errorf("%s: %s holds %d, want %d", what, g.ID, got, want[i])
		}
	}
}

func bookOf(t *testing.T, all ...domain.Goal) *book {
	return &book{t: t, goals: all, rates: spendingRates, purchases: map[string]TransactionChange{}}
}

func TestSettlingFollowsTheDays(t *testing.T) {
	b := bookOf(t, carFund("fund", 500))
	early, late := boughtOn("z", 400, 10), boughtOn("a", 300, 12)
	b.enter(5, late, Refunds{})
	b.enter(5, early, refundOf(early, 150, 14))
	b.holds("before their days", 500)
	b.settle(13)
	b.holds("the earlier one took 400 and the later one the rest", 0)
	b.settle(14)
	b.holds("the refund came", 150)

	again := bookOf(t, carFund("fund", 500))
	again.enter(5, late, Refunds{})
	again.enter(5, early, refundOf(early, 150, 14))
	again.settle(20)
	again.holds("all at once comes to the same", 150)
}

func TestRefundsWaitAndGoAgain(t *testing.T) {
	b := bookOf(t, carFund("fund", 500))
	bought := boughtOn("a", 400, 10)
	b.enter(10, bought, refundOf(bought, 100, 15))
	b.holds("the refund is ahead", 100)
	b.enter(10, bought, Refunds{})
	if b.settle(16); len(b.goals[0].Spent) != 1 {
		t.Errorf("a refund that is gone is still waited for: %+v", b.goals[0].Spent)
	}
	b.holds("the refund was taken off before it came", 100)
	b.enter(16, bought, refundOf(bought, 100, 15))
	b.holds("linked after its day", 200)
	b.enter(16, bought, refundOf(bought, 250, 15))
	b.holds("it is more", 350)
	b.enter(16, bought, refundOf(bought, 50, 15))
	b.holds("it is less", 150)
	dated := refundOf(bought, 50, 2) // before the purchase
	b.enter(16, bought, dated)
	b.holds("it is dated before the purchase", 150)
	note := *bought
	note.Payee = "Other"
	b.enter(16, &note, dated)
	b.holds("an edit of the payee", 150)
}

func TestRefundsOfSplitPurchasesAndOtherCurrencies(t *testing.T) {
	trip := carFund("trip", 1000)
	trip.CategoryID = "trip"
	b := bookOf(t, carFund("fund", 500), trip)
	split := boughtOn("a", 400, 10)
	split.CategoryID = ""
	split.Splits = []domain.CategorySplit{{CategoryID: "car", Amount: money.New(-100, "USD")}, {CategoryID: "trip", Amount: money.New(-300, "USD")}}
	b.enter(10, split, Refunds{})
	b.holds("each line takes from its own", 400, 700)
	b.enter(10, split, refundOf(split, 200, 10))
	b.holds("half came back", 450, 850)
	b.enter(10, split, Refunds{})
	b.holds("the link is gone", 400, 700)

	euro := bookOf(t, carFund("fund", 0, setAsideIn("savings", 1000, "EUR")))
	bought := boughtOn("e", 500, 10) // 400 EUR
	euro.enter(10, bought, Refunds{})
	euro.holds("in the currency of the goal", 600)
	euro.enter(10, bought, refundOf(bought, 250, 10))
	euro.holds("half of it", 800)
	euro.rates = currency.Rates{Base: "USD"} // what is remembered needs no rate
	euro.enter(10, bought, refundOf(bought, 500, 10))
	euro.holds("all of it, at the rate of then", 1000)

	euro.goals[0].Spent[0].Paid, euro.goals[0].Spent[0].Returned = money.Money{}, nil // an older version kept less
	skipped := euro.enter(10, bought, refundOf(bought, 250, 10))
	if len(skipped) != 1 || skipped[0].Reason != SkippedNoRate {
		t.Errorf("without a rate and without what was paid: %+v", skipped)
	}
}

func TestRefundsLeaveGoalsThatArePutAway(t *testing.T) {
	b := bookOf(t, carFund("fund", 500))
	bought := boughtOn("a", 400, 10)
	b.enter(10, bought, Refunds{})
	b.goals[0].Archived = true
	b.enter(10, bought, refundOf(bought, 400, 10))
	b.holds("put away", 100)
}

// What a refund gave back can be in use when the link goes: then the purchase takes it from where it
// takes its money, and the next goal helps.
func TestTakingAgainWhatIsNotThere(t *testing.T) {
	b := bookOf(t, carFund("fund", 400), carFund("next", 1000))
	bought := boughtOn("a", 400, 10)
	b.enter(10, bought, Refunds{})
	b.enter(10, bought, refundOf(bought, 400, 10))
	b.holds("all came back", 400, 1000)
	b.goals[0].CurrentAmount.Amount = 150
	b.enter(10, bought, Refunds{})
	b.holds("250 are missing there", 0, 750)
	b.enter(10, bought, refundOf(bought, 400, 10))
	b.holds("and each gets its own back", 150, 1000)
}

func TestGoalsThatBeginAndStopToPay(t *testing.T) {
	fund, other := carFund("fund", 500), carFund("other", 500)
	other.CategoryID = "trip"
	past, later, latest := boughtOn("p", 10, 1), boughtOn("b", 20, 20), boughtOn("a", 30, 25)
	all := []domain.Transaction{*latest, *past, *later}
	f := Funds{Goals: []domain.Goal{fund, other}, Account: everyAccount, Rates: spendingRates, Today: march(10), Categories: map[string]string{"fund": ""}}
	out := f.Await(all)
	if len(out) != 1 || len(out[0].Spent) != 2 || out[0].Spent[0].TransactionID != "b" || out[0].Spent[1].TransactionID != "a" {
		t.Fatalf("began: %+v", out)
	}
	stopped := out[0]
	stopped.IsSinkingFund = false
	f.Goals, f.Categories = []domain.Goal{stopped, other}, map[string]string{"fund": "car", "other": "trip"}
	if out = f.Await(all); len(out) != 1 || len(out[0].Spent) != 0 {
		t.Fatalf("stopped: %+v", out)
	}
	if out = f.Await(nil); len(out) != 1 {
		t.Fatalf("stopped with nothing entered: %+v", out)
	}
	if PaysFor(stopped) != "" || PaysFor(other) != "trip" || Follows(domain.Goal{}) || !Follows(stopped) {
		t.Error("PaysFor and Follows")
	}
	named := domain.Goal{Contributions: []domain.GoalContribution{{TxnID: "x"}}}
	moved := domain.Goal{Moves: []domain.GoalMove{{TransactionID: "x"}}}
	if !Follows(named) || !Follows(moved) {
		t.Error("a goal that names a transaction does not follow it")
	}
	b := bookOf(t, named, moved)
	b.purchases["x"] = TransactionChange{After: boughtOn("x", 1, 1)}
	b.take(b.funds(10).Apply([]TransactionChange{{Before: boughtOn("x", 1, 1)}}))
	if Follows(b.goals[0]) || Follows(b.goals[1]) {
		t.Errorf("a deleted transaction is still named: %+v", b.goals)
	}
}

func TestSettlingReportsWhatItCannotRead(t *testing.T) {
	b := bookOf(t, carFund("fund", 500))
	bought := boughtOn("a", 400, 10)
	broken := errors.New("unreadable")
	fails := func(string) (*domain.Transaction, Refunds, error) { return nil, Refunds{}, broken }
	gone := func(string) (*domain.Transaction, Refunds, error) { return nil, Refunds{}, nil }
	b.enter(5, bought, refundOf(bought, 100, 15))
	if _, err := b.funds(12).Settle(fails); !errors.Is(err, broken) {
		t.Errorf("a purchase: %v", err)
	}
	b.settle(12)
	if _, err := b.funds(15).Settle(fails); !errors.Is(err, broken) {
		t.Errorf("a refund: %v", err)
	}
	b.take(b.funds(15).Settle(gone))
	b.holds("the purchase cannot be found", 100)
}
