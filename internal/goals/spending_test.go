// SPDX-License-Identifier: MIT

package goals

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

var spendingRates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}

func carFund(id string, loose int64, set ...domain.GoalAllocation) domain.Goal {
	return domain.Goal{ID: id, Name: "The " + id, IsSinkingFund: true, CategoryID: "car",
		TargetAmount: money.New(100000, "USD"), CurrentAmount: money.New(loose, "USD"), Allocations: set}
}

func setAsideIn(account string, amount int64, code string) domain.GoalAllocation {
	return domain.GoalAllocation{AccountID: account, Amount: money.New(amount, code)}
}

func purchase(id string, amount int64) *domain.Transaction {
	return &domain.Transaction{ID: id, AccountID: "checking", CategoryID: "car", Amount: money.New(-amount, "USD"),
		Date: time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)}
}

func everyAccount(string) bool { return true }

// household applies changes one command after the other.
type household struct {
	t       *testing.T
	goals   []domain.Goal
	rates   currency.Rates
	account func(string) bool
}

func (h *household) change(changes ...TransactionChange) []SkippedFund {
	h.t.Helper()
	before := slices.Clone(h.goals)
	account := h.account
	if account == nil {
		account = everyAccount
	}
	out, err := ApplySpending(h.goals, changes, account, h.rates)
	if err != nil {
		h.t.Fatal(err)
	}
	if !reflect.DeepEqual(before, h.goals) {
		h.t.Fatal("the goals passed in were changed")
	}
	for _, g := range out.Goals {
		h.goals = slices.Clone(h.goals)
		h.goals[slices.IndexFunc(h.goals, func(o domain.Goal) bool { return o.ID == g.ID })] = g
	}
	return out.Skipped
}

func (h *household) covered(i int) int64 {
	h.t.Helper()
	c, err := EvaluateCoverage(h.goals[i], spendingRates)
	if err != nil {
		h.t.Fatal(err)
	}
	return c.Covered.Amount
}

func (h *household) wants(what string, amounts ...int64) {
	h.t.Helper()
	for i, want := range amounts {
		if got := h.covered(i); got != want {
			h.t.Errorf("%s: fund %d holds %d, want %d", what, i, got, want)
		}
	}
}

func TestADeletedOrMergedPurchaseGivesBackWhatItTook(t *testing.T) {
	// The example of #582: a repair of $120.00 typed in twice.
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 50000)}}
	first, second := purchase("a", 12000), purchase("b", 12000)
	h.change(TransactionChange{After: first})
	h.change(TransactionChange{After: second})
	h.wants("after both", 26000)
	kept := *first
	kept.Note = "merged"
	h.change(TransactionChange{Before: second}, TransactionChange{Before: first, After: &kept})
	h.wants("after merging", 38000)
	h.change(TransactionChange{Before: &kept})
	h.wants("after deleting", 50000)
	if h.goals[0].Spent != nil {
		t.Errorf("remembers %v", h.goals[0].Spent)
	}
}

func TestAFundGivesNoMoreThanItHasAndGetsNoMoreBack(t *testing.T) {
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 10000)}}
	big, late := purchase("a", 12000), purchase("b", 500)
	h.change(TransactionChange{After: big})
	h.wants("emptied", 0)
	h.change(TransactionChange{After: late})
	h.goals[0].CurrentAmount = money.New(700, "USD") // set aside afterwards
	h.change(TransactionChange{Before: late})
	h.wants("a purchase that took nothing gives nothing back", 700)
	h.change(TransactionChange{Before: big})
	h.wants("the fund gets back what it gave", 10700)
}

func TestACorrectedPurchase(t *testing.T) {
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 50000)}}
	bought := purchase("a", 12000)
	h.change(TransactionChange{After: bought})
	dearer := *bought
	dearer.Amount = money.New(-15000, "USD")
	h.change(TransactionChange{Before: bought, After: &dearer})
	h.wants("a higher amount", 35000)
	food := dearer
	food.CategoryID = "food"
	h.change(TransactionChange{Before: &dearer, After: &food})
	h.wants("another category", 50000)
	h.change(TransactionChange{Before: &food, After: &dearer})
	h.wants("back again", 35000)
	noted := dearer
	noted.Note = "receipt"
	if out, err := ApplySpending(h.goals, []TransactionChange{{Before: &dearer, After: &noted}}, everyAccount, spendingRates); err != nil || out.Goals != nil {
		t.Errorf("a new note changed %v, %v", out.Goals, err)
	}
	// Changing the day of a settled purchase updates its move history without changing the balance.
	movedDay := dearer
	movedDay.Date = dearer.Date.AddDate(0, 0, 3)
	outMoved, err := ApplySpending(h.goals, []TransactionChange{{Before: &dearer, After: &movedDay}}, everyAccount, spendingRates)
	if err != nil || len(outMoved.Goals) != 1 || outMoved.Goals[0].CurrentAmount != h.goals[0].CurrentAmount {
		t.Errorf("a new day changed balance unexpectedly: %+v, %v", outMoved.Goals, err)
	} else {
		for _, m := range outMoved.Goals[0].Moves {
			if m.TransactionID == dearer.ID && !m.Day.Equal(movedDay.Date) {
				t.Errorf("move day = %v, want %v", m.Day, movedDay.Date)
			}
		}
	}
	refund := dearer
	refund.Amount = money.New(15000, "USD")
	h.change(TransactionChange{Before: &dearer, After: &refund})
	h.wants("money that comes in takes nothing", 50000)
}

// withoutBasis leaves out what Mend compares, which TestMend looks at.
func withoutBasis(spent []domain.GoalSpending) []domain.GoalSpending {
	out := slices.Clone(spent)
	for i := range out {
		out[i].Basis = ""
	}
	return out
}

func TestWhereAPurchaseTakesTheMoneyFrom(t *testing.T) {
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{
		carFund("fund", 1000, setAsideIn("savings", 4000, "USD"), setAsideIn("checking", 2000, "USD"))}}
	bought := purchase("a", 3500)
	h.change(TransactionChange{After: bought})
	want := []domain.GoalSpending{
		{TransactionID: "a", AccountID: "checking", Amount: money.New(2000, "USD")},
		{TransactionID: "a", Amount: money.New(1000, "USD")},
		{TransactionID: "a", AccountID: "savings", Amount: money.New(500, "USD")},
	}
	if g := h.goals[0]; !reflect.DeepEqual(withoutBasis(g.Spent), want) || !reflect.DeepEqual(g.Allocations, []domain.GoalAllocation{setAsideIn("savings", 3500, "USD")}) {
		t.Fatalf("took %v and left %v", g.Spent, g.Allocations)
	}
	h.change(TransactionChange{Before: bought})
	g := h.goals[0]
	if g.CurrentAmount != money.New(1000, "USD") || len(g.Allocations) != 2 || g.AllocatedMinor() != 6000 {
		t.Errorf("gave back to %v and %v", g.CurrentAmount, g.Allocations)
	}
}

func TestMoneyOfAnAccountThatIsGoneDoesNotComeBack(t *testing.T) {
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 1000, setAsideIn("checking", 2000, "USD"))}}
	bought := purchase("a", 2500)
	h.change(TransactionChange{After: bought})
	h.account = func(id string) bool { return id != "checking" }
	h.change(TransactionChange{Before: bought})
	h.wants("only the money that was not in the account", 1000)
}

func TestAPurchaseIsTakenOnce(t *testing.T) {
	// Two funds for the same category: together they give what was spent, not each of them.
	first, second := carFund("z", 5000), carFund("a", 50000)
	first.FundingOrder, second.FundingOrder = 1, 2
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{second, first}}
	bought := purchase("p", 12000)
	h.change(TransactionChange{After: bought})
	h.wants("the first in the order gives first", 43000, 0)
	h.change(TransactionChange{Before: bought})
	h.wants("both get theirs back", 50000, 5000)
	bought.GoalID = "a"
	h.change(TransactionChange{After: bought})
	h.wants("the fund that the purchase names gives first", 38000, 5000)
}

func TestSplitPurchases(t *testing.T) {
	trip := carFund("trip", 9000)
	trip.CategoryID = "travel"
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 50000), trip}}
	bought := purchase("a", 10000)
	bought.CategoryID = "food"
	bought.Splits = []domain.CategorySplit{{CategoryID: "car", Amount: money.New(-2500, "USD")}, {CategoryID: "food", Amount: money.New(-6500, "USD")},
		{CategoryID: "travel", Amount: money.New(-1000, "USD")}}
	h.change(TransactionChange{After: bought})
	h.wants("each fund pays its line", 47500, 8000)
	moved := *bought
	moved.Splits = []domain.CategorySplit{{CategoryID: "car", Amount: money.New(-10000, "USD")}}
	h.change(TransactionChange{Before: bought, After: &moved})
	h.wants("another split", 40000, 9000)
	refunded := *bought
	refunded.Splits = []domain.CategorySplit{{CategoryID: "car", Amount: money.New(500, "USD")}, {CategoryID: "food", Amount: money.New(-10500, "USD")}}
	h.change(TransactionChange{Before: &moved, After: &refunded})
	h.wants("a line that brings money in takes nothing", 50000, 9000)
}

func TestSpendingInAnotherCurrency(t *testing.T) {
	fund := carFund("fund", 0, setAsideIn("euro", 4000, "EUR"), setAsideIn("yen", 9000, "JPY"), setAsideIn("savings", 9000, "USD"))
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{fund}}
	bought := purchase("a", 7500)
	skipped := h.change(TransactionChange{After: bought})
	// EUR 40.00 is $50.00, the yen have no rate, and savings gives the other $25.00.
	want := []domain.GoalSpending{{TransactionID: "a", AccountID: "euro", Amount: money.New(4000, "EUR"), Paid: money.New(5000, "USD")}, {TransactionID: "a", AccountID: "savings", Amount: money.New(2500, "USD")}}
	if !reflect.DeepEqual(withoutBasis(h.goals[0].Spent), want) {
		t.Errorf("took %v", h.goals[0].Spent)
	}
	if !reflect.DeepEqual(skipped, []SkippedFund{{GoalID: "fund", GoalName: "The fund", TransactionID: "a", Reason: SkippedNoRate, Currency: "JPY"}}) {
		t.Errorf("skipped %v", skipped)
	}
	// A new rate changes nothing about what comes back.
	h.rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})}
	h.change(TransactionChange{Before: bought})
	if got := h.goals[0].Allocations; len(got) != 3 || !slices.Contains(got, fund.Allocations[0]) || !slices.Contains(got, fund.Allocations[2]) {
		t.Errorf("gave back %v", got)
	}
}

func TestPurchasesFromBeforeFundsRememberedThem(t *testing.T) {
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 38000)}}
	old := purchase("a", 12000)
	dearer := *old
	dearer.Amount = money.New(-15000, "USD")
	unrecorded := []SkippedFund{{GoalID: "fund", GoalName: "The fund", TransactionID: "a", Reason: SkippedUnrecorded}}
	if skipped := h.change(TransactionChange{Before: old, After: &dearer}); !reflect.DeepEqual(skipped, unrecorded) {
		t.Errorf("a correction said %v", skipped)
	}
	h.wants("a correction does not take it again", 38000)
	if skipped := h.change(TransactionChange{Before: &dearer}); !reflect.DeepEqual(skipped, unrecorded) {
		t.Errorf("a deletion said %v", skipped)
	}
	h.wants("nothing is guessed", 38000)
	h.goals[0].CreatedAt = old.Date.AddDate(0, 1, 0)
	if skipped := h.change(TransactionChange{Before: old}); skipped != nil {
		t.Errorf("a purchase older than the fund said %v", skipped)
	}
}

func TestWhatTakesNothing(t *testing.T) {
	finished, checklist, goal := carFund("finished", 100), carFund("checklist", 100), carFund("goal", 100)
	finished.Archived, checklist.Kind, goal.IsSinkingFund = true, domain.GoalKindChecklist, false
	transfer, checkpoint := purchase("t", 50), purchase("c", 50)
	transfer.TransferAccountID, checkpoint.BalanceCheckpointAt = "savings", checkpoint.Date
	all := []domain.Goal{finished, checklist, goal}
	for _, test := range []struct {
		name  string
		goals []domain.Goal
		by    *domain.Transaction
	}{{"other goals", all, purchase("a", 50)}, {"a transfer", []domain.Goal{carFund("fund", 100)}, transfer}, {"a balance", []domain.Goal{carFund("fund", 100)}, checkpoint}} {
		out, err := ApplySpending(test.goals, []TransactionChange{{After: test.by}}, everyAccount, spendingRates)
		if err != nil || out.Goals != nil || out.Skipped != nil {
			t.Errorf("%s: %+v, %v", test.name, out, err)
		}
	}
	// A goal that was finished in the meantime takes nothing back and forgets the purchase.
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{carFund("fund", 100)}}
	h.change(TransactionChange{After: purchase("a", 60)})
	h.goals[0].Archived = true
	h.change(TransactionChange{Before: purchase("a", 60)})
	if g := h.goals[0]; g.CurrentAmount.Amount != 40 || g.Spent != nil {
		t.Errorf("a finished goal holds %v and remembers %v", g.CurrentAmount, g.Spent)
	}
}

func TestAFundThatChangedItsCurrency(t *testing.T) {
	fund := carFund("fund", 500)
	fund.Spent = []domain.GoalSpending{{TransactionID: "a", Amount: money.New(300, "JPY")}, {TransactionID: "b", Amount: money.New(400, "EUR")}}
	h := &household{t: t, rates: spendingRates, goals: []domain.Goal{fund}}
	skipped := h.change(TransactionChange{Before: purchase("a", 60)}, TransactionChange{Before: purchase("b", 60)})
	h.wants("with a rate it comes back", 1000)
	if len(skipped) != 1 || skipped[0].Currency != "JPY" || !reflect.DeepEqual(h.goals[0].Spent, fund.Spent[:1]) {
		t.Errorf("without a rate: %v, remembers %v", skipped, h.goals[0].Spent)
	}
}

// TestTakingMatchesTheProvedModel reads the numbers formal/lean/generate/Goals.lean wrote from the
// definitions about which "nothing is taken twice and everything comes back" is proved.
func TestTakingMatchesTheProvedModel(t *testing.T) {
	for _, f := range vectors(t, "fund-spending.tsv", 1000) {
		have, want := numbers(t, f[1]), numbers(t, f[2])
		fund := carFund("fund", 0)
		for i, amount := range have {
			fund.Allocations = append(fund.Allocations, setAsideIn("account-"+strconv.Itoa(i), amount, "USD"))
		}
		h := &household{t: t, rates: spendingRates, goals: []domain.Goal{fund}}
		bought := purchase("a", numbers(t, f[0])[0])
		h.change(TransactionChange{After: bought})
		took := make([]int64, len(have))
		for _, entry := range h.goals[0].Spent {
			if entry.AccountID != "" {
				i, err := strconv.Atoi(strings.TrimPrefix(entry.AccountID, "account-"))
				if err != nil {
					t.Fatal(err)
				}
				took[i] = entry.Amount.Amount
			}
		}
		if !slices.Equal(took, want) {
			t.Fatalf("%v: took %v", f, took)
		}
		h.change(TransactionChange{Before: bought})
		back := make([]int64, len(have))
		for _, a := range h.goals[0].Allocations {
			i, _ := strconv.Atoi(strings.TrimPrefix(a.AccountID, "account-"))
			back[i] = a.Amount.Amount
		}
		if !slices.Equal(back, have) {
			t.Fatalf("%v: gave back %v", f, back)
		}
	}
}

func TestSpendingThatCannotBeWorkedOut(t *testing.T) {
	tooMuch := purchase("a", 1)
	tooMuch.Amount.Amount = math.MinInt64
	lines := purchase("b", 1)
	lines.Splits = []domain.CategorySplit{{CategoryID: "car", Amount: money.New(-math.MaxInt64, "USD")}, {CategoryID: "car", Amount: money.New(-5, "USD")}}
	full := carFund("fund", math.MaxInt64)
	full.Spent = []domain.GoalSpending{{TransactionID: "c", Amount: money.New(1, "USD")}}
	for name, test := range map[string]struct {
		goal   domain.Goal
		change TransactionChange
	}{
		"an amount":                 {carFund("fund", 5), TransactionChange{After: tooMuch}},
		"its lines":                 {carFund("fund", 5), TransactionChange{After: lines}},
		"an amount that is deleted": {carFund("fund", 5), TransactionChange{Before: tooMuch}},
		"a correction":              {carFund("fund", 5), TransactionChange{Before: tooMuch, After: tooMuch}},
		"a fund that is full":       {full, TransactionChange{Before: purchase("c", 1)}},
	} {
		if out, err := ApplySpending([]domain.Goal{test.goal}, []TransactionChange{test.change}, everyAccount, spendingRates); err == nil {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

func TestFutureAndExcludedSpendingWaitsForItsDay(t *testing.T) {
	mar15 := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	mar25 := time.Date(2026, 3, 25, 0, 0, 0, 0, time.UTC)
	fund := carFund("fund", 0, setAsideIn("checking", 500_00, "USD"))
	funds := func(all []domain.Goal, today time.Time) Funds {
		return Funds{Goals: all, Account: everyAccount, Rates: spendingRates, Today: today}
	}
	effective := func(all []domain.Goal, booked []domain.Transaction, today time.Time) ([]domain.Goal, error) {
		out, err := funds(all, today).Settle(func(id string) (*domain.Transaction, Refunds, error) {
			for i := range booked {
				if booked[i].ID == id {
					return &booked[i], Refunds{}, nil
				}
			}
			return nil, Refunds{}, nil
		})
		if len(out.Goals) == 0 {
			return all, err
		}
		return out.Goals, err
	}

	future := &domain.Transaction{ID: "t-fut", AccountID: "checking", CategoryID: "car", Amount: money.New(-400_00, "USD"), Date: mar25}
	res, err := funds([]domain.Goal{fund}, mar15).Apply([]TransactionChange{{After: future}})
	if err != nil {
		t.Fatalf("ApplySpendingAsOf future: %v", err)
	}
	if len(res.Goals) != 1 || res.Goals[0].AllocatedMinor() != 500_00 {
		t.Fatalf("future purchase drained fund early: %+v", res.Goals)
	}
	goalsAfterFuture := res.Goals

	// Excluded from reports does not drain or record pending.
	excluded := &domain.Transaction{ID: "t-excl", AccountID: "checking", CategoryID: "car", Amount: money.New(-100_00, "USD"), Date: mar15, ExcludeFromReports: true}
	resExcl, err := funds(goalsAfterFuture, mar15).Apply([]TransactionChange{{After: excluded}})
	if err != nil || len(resExcl.Goals) != 0 {
		t.Fatalf("excluded purchase changed fund: %+v, err=%v", resExcl.Goals, err)
	}

	// Effective on Mar 15 still has $500; Effective on Mar 25 drains $400 without saving.
	eff15, err := effective(goalsAfterFuture, []domain.Transaction{*future, *excluded}, mar15)
	if err != nil || eff15[0].AllocatedMinor() != 500_00 {
		t.Fatalf("Effective(Mar 15) = %d, err=%v; want 50000", eff15[0].AllocatedMinor(), err)
	}
	eff25, err := effective(goalsAfterFuture, []domain.Transaction{*future, *excluded}, mar25)
	if err != nil || eff25[0].AllocatedMinor() != 100_00 {
		t.Fatalf("Effective(Mar 25) = %d, err=%v; want 10000", eff25[0].AllocatedMinor(), err)
	}

	// A purchase on Mar 15 takes from the $500 available on Mar 15; on Mar 25 the pending future takes the remaining $100.
	todayTxn := &domain.Transaction{ID: "t-now", AccountID: "checking", CategoryID: "car", Amount: money.New(-400_00, "USD"), Date: mar15}
	resToday, err := funds(goalsAfterFuture, mar15).Apply([]TransactionChange{{After: todayTxn}})
	if err != nil || len(resToday.Goals) != 1 || resToday.Goals[0].AllocatedMinor() != 100_00 {
		t.Fatalf("today purchase after future = %+v, err=%v", resToday.Goals, err)
	}
	eff25Both, err := effective(resToday.Goals, []domain.Transaction{*future, *todayTxn}, mar25)
	if err != nil || eff25Both[0].AllocatedMinor() != 0 {
		t.Fatalf("Effective(Mar 25) with both = %d, err=%v; want 0", eff25Both[0].AllocatedMinor(), err)
	}

	// Moving a settled purchase into the future returns its money on Mar 15 and marks it pending.
	movedFuture := *todayTxn
	movedFuture.Date = mar25
	resMoved, err := funds(resToday.Goals, mar15).Apply([]TransactionChange{{Before: todayTxn, After: &movedFuture}})
	if err != nil || len(resMoved.Goals) != 1 || resMoved.Goals[0].AllocatedMinor() != 500_00 {
		t.Fatalf("moving purchase to future did not restore $500: %+v, err=%v", resMoved.Goals, err)
	}
}

// TestRefundsMatchTheProvedModel reads what formal/lean/generate/Goals.lean wrote from the definition about
// which "a refund comes back once and never more than was taken" is proved.
func TestRefundsMatchTheProvedModel(t *testing.T) {
	for _, f := range vectors(t, "fund-refund.tsv", 1000) {
		came, took, want := numbers(t, f[0])[0], numbers(t, f[1]), numbers(t, f[2])
		fund, all := carFund("fund", 0), int64(0)
		for i, amount := range took {
			fund.Allocations = append(fund.Allocations, setAsideIn("account-"+strconv.Itoa(i), amount, "USD"))
			all += amount
		}
		bought := purchase("a", max(all, came))
		back := domain.Transaction{ID: "b", AccountID: bought.AccountID, Date: bought.Date, Amount: money.New(came, "USD")}
		refunds := Refunds{Transactions: []domain.Transaction{*bought, back}, Links: []domain.TxnLink{{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"a", "b"}}}}
		h := &household{t: t, rates: spendingRates, goals: []domain.Goal{fund}}
		h.change(TransactionChange{After: bought})
		h.change(TransactionChange{Before: bought, After: bought, RefundsAfter: refunds})
		got := make([]int64, len(took))
		for _, a := range h.goals[0].Allocations {
			i, err := strconv.Atoi(strings.TrimPrefix(a.AccountID, "account-"))
			if err != nil {
				t.Fatal(err)
			}
			got[i] = a.Amount.Amount
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%v: %v came back", f, got)
		}
		h.change(TransactionChange{Before: bought, After: bought, RefundsBefore: refunds})
		if left := h.goals[0].Allocations; len(left) != 0 {
			t.Fatalf("%v: the refund is gone, and the fund still has %v", f, left)
		}
	}
}

func TestEditSinkingFundPurchaseDateAcrossMonth(t *testing.T) {
	mar15 := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	mar10 := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	feb20 := time.Date(2026, 2, 20, 0, 0, 0, 0, time.UTC)
	feb01 := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	may31 := time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	newFund := func() domain.Goal {
		return domain.Goal{
			ID: "g-rep", Name: "Car Repairs", Kind: domain.GoalKindFinancial,
			TargetAmount: money.New(1000_00, "USD"), TargetDate: may31,
			IsSinkingFund: true, CategoryID: "rep",
			Allocations:   []domain.GoalAllocation{{AccountID: "chk", Amount: money.New(800_00, "USD")}},
			Contributions: []domain.GoalContribution{{ID: "init", AccountID: "chk", At: feb01, Amount: money.New(800_00, "USD")}},
			CreatedAt:     feb01,
		}
	}
	apply := func(goals []domain.Goal, ch TransactionChange) []domain.Goal {
		t.Helper()
		before := slices.Clone(goals)
		out, err := Funds{Goals: goals, Account: everyAccount, Rates: rates, Today: mar15}.Apply([]TransactionChange{ch})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, goals) {
			t.Fatal("input goals slice was mutated")
		}
		if len(out.Goals) == 0 {
			return goals
		}
		return out.Goals
	}
	planOf := func(g domain.Goal) goalplan.Goal {
		t.Helper()
		gp, err := goalplan.Of(g, rates, mar15)
		if err != nil {
			t.Fatal(err)
		}
		return gp
	}

	t.Run("moving past purchase across month boundary updates Moves and monthly ask", func(t *testing.T) {
		gs := []domain.Goal{newFund()}
		txMar := &domain.Transaction{ID: "tx1", AccountID: "chk", CategoryID: "rep", Date: mar10, Amount: money.New(-200_00, "USD"), Payee: "Garage"}
		gs = apply(gs, TransactionChange{After: txMar})
		if gp := planOf(gs[0]); gp.Have.Amount != 600_00 || gp.Part == nil || gp.Part.Amount != 66_67 || gp.Later == nil || gp.Later.Amount != 166_67 || gp.Used.Amount != 200_00 {
			t.Fatalf("after Mar 10 purchase: Have=%s Part=%v Later=%v Used=%s", gp.Have, gp.Part, gp.Later, gp.Used)
		}

		// Correct date from Mar 10 to Feb 20 (both <= today).
		txFeb := *txMar
		txFeb.Date = feb20
		gs = apply(gs, TransactionChange{Before: txMar, After: &txFeb})
		gp := planOf(gs[0])
		if gp.Have.Amount != 600_00 || gp.Part == nil || gp.Part.Amount != 133_34 || gp.Later != nil || !gp.Used.IsZero() {
			t.Fatalf("after moving tx1 to Feb 20: Have=%s Part=%v Later=%v Used=%s (want $600, $133.34, nil, $0)",
				gp.Have, gp.Part, gp.Later, gp.Used)
		}
		if len(gs[0].Moves) != 1 || gs[0].Moves[0].Kind != domain.GoalMoveSpent || !gs[0].Moves[0].Day.Equal(feb20) {
			t.Fatalf("Moves after moving to Feb 20 = %+v, want 1 GoalMoveSpent on 2026-02-20", gs[0].Moves)
		}

		// Note-only edit changes nothing.
		txNoted := txFeb
		txNoted.Note = "brake pads"
		out, err := Funds{Goals: gs, Account: everyAccount, Rates: rates, Today: mar15}.Apply([]TransactionChange{{Before: &txFeb, After: &txNoted}})
		if err != nil || len(out.Goals) != 0 {
			t.Fatalf("note-only edit changed goals: %+v, err=%v", out.Goals, err)
		}

		// Move back from Feb 20 to Mar 10.
		gs = apply(gs, TransactionChange{Before: &txFeb, After: txMar})
		gp = planOf(gs[0])
		if gp.Have.Amount != 600_00 || gp.Part == nil || gp.Part.Amount != 66_67 || gp.Later == nil || gp.Later.Amount != 166_67 || gp.Used.Amount != 200_00 {
			t.Fatalf("after moving tx1 back to Mar 10: Have=%s Part=%v Later=%v Used=%s", gp.Have, gp.Part, gp.Later, gp.Used)
		}
		if len(gs[0].Moves) != 1 || !gs[0].Moves[0].Day.Equal(mar10) {
			t.Fatalf("Moves after moving back to Mar 10 = %+v, want 1 move on 2026-03-10", gs[0].Moves)
		}
	})

	t.Run("amount edit then date move keeps prior spent and back moves in step", func(t *testing.T) {
		gs := []domain.Goal{newFund()}
		tx100 := &domain.Transaction{ID: "tx1", AccountID: "chk", CategoryID: "rep", Date: mar10, Amount: money.New(-100_00, "USD"), Payee: "Garage"}
		gs = apply(gs, TransactionChange{After: tx100})
		tx200 := *tx100
		tx200.Amount = money.New(-200_00, "USD")
		gs = apply(gs, TransactionChange{Before: tx100, After: &tx200})
		txFeb := tx200
		txFeb.Date = feb20
		gs = apply(gs, TransactionChange{Before: &tx200, After: &txFeb})

		gp := planOf(gs[0])
		if gp.Have.Amount != 600_00 || gp.Part == nil || gp.Part.Amount != 133_34 || gp.Later != nil || !gp.Used.IsZero() {
			t.Fatalf("after amount edit + date move: Have=%s Part=%v Later=%v Used=%s", gp.Have, gp.Part, gp.Later, gp.Used)
		}
		for _, m := range gs[0].Moves {
			if !m.Day.Equal(feb20) {
				t.Fatalf("expected all moves on 2026-02-20, got %+v", gs[0].Moves)
			}
		}
	})

	t.Run("same-day linked refund stays on its own day when purchase moves earlier", func(t *testing.T) {
		gs := []domain.Goal{newFund()}
		txMar := &domain.Transaction{ID: "tx1", AccountID: "chk", CategoryID: "rep", Date: mar10, Amount: money.New(-200_00, "USD"), Payee: "Garage"}
		ref := domain.Transaction{ID: "r1", AccountID: "chk", Date: mar10, Amount: money.New(50_00, "USD")}
		refunds := Refunds{
			Transactions: []domain.Transaction{*txMar, ref},
			Links:        []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"tx1", "r1"}}},
		}
		gs = apply(gs, TransactionChange{After: txMar, RefundsAfter: refunds})

		txFeb := *txMar
		txFeb.Date = feb20
		refundsAfter := Refunds{
			Transactions: []domain.Transaction{txFeb, ref},
			Links:        refunds.Links,
		}
		gs = apply(gs, TransactionChange{Before: txMar, After: &txFeb, RefundsBefore: refunds, RefundsAfter: refundsAfter})

		var spentDay, backDay time.Time
		for _, m := range gs[0].Moves {
			if m.Kind == domain.GoalMoveSpent {
				spentDay = m.Day
			} else if m.Kind == domain.GoalMoveBack {
				backDay = m.Day
			}
		}
		if !spentDay.Equal(feb20) || !backDay.Equal(mar10) {
			t.Fatalf("Moves = %+v, want GoalMoveSpent on 2026-02-20 and GoalMoveBack on 2026-03-10", gs[0].Moves)
		}
	})
}
