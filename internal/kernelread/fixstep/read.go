// SPDX-License-Identifier: MIT

package fixstep

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// household is what the steps are judged by.
type household struct {
	now, today time.Time
	rates      currency.Rates
	windows    freshness.Windows
	// empty means that there is no account in use. accounts are those of them that count.
	empty    bool
	accounts []domain.Account
	// stated is what is in each account today, below zero for what is owed. An account whose balance
	// cannot be worked out is missing.
	stated map[string]money.Money
	cash   kernel.Total
	// unread is a cash account without a balance; cash says nothing then.
	unread *domain.Account
	goalID string

	order   payoff.Strategy
	picked  bool
	plan    PlanKind
	answers map[StepKind]reply

	usual cashflow.TypicalMonth
	kept  healthscore.Measure
	// left is what is kept in an average month, and unpriced the currencies that something was paid in
	// during those months and that have no exchange rate.
	left     money.Money
	unpriced []string
	// whole is the first day after a whole month of records.
	whole time.Time
}

// Shared holds records a caller has already loaded so ReadFrom does not re-read or recompute them.
// When HasLists is true, Accounts, Transactions, and Goals are used as given instead of listing
// those tables again. Typical, when non-nil and compatible with the active accounts, avoids
// recomputing the 3-month cashflow average.
type Shared struct {
	HasLists     bool
	Accounts     []domain.Account
	Transactions []domain.Transaction
	Goals        []domain.Goal
	Typical      *cashflow.TypicalMonth
}

// Read judges the plan of the household. now is the kernel's clock.
func Read(r kernel.Reader, now time.Time) (Book, error) {
	return ReadFrom(r, now, Shared{})
}

// ReadFrom judges the plan of the household, reusing any lists and summaries supplied in shared.
func ReadFrom(r kernel.Reader, now time.Time, shared Shared) (Book, error) {
	h, err := readFrom(r, now, shared)
	if err != nil {
		return Book{}, err
	}
	book := Book{Today: h.today, Empty: h.empty}
	if book.Empty {
		return book, nil
	}
	return book, h.fill(&book)
}

// ToDo returns the step that money which is left over goes to: the first one from Now on that is not
// done. Its State is ToDo, or Ask or FindOut when somebody has to answer it before anybody can say what
// comes first. ok is false when there is no such step, and at Give.
//
// It passes over Match, which is paid from wages and not from what is left, over Deductibles while
// nobody answered it, and over steps that the records cannot judge. It passes over no other question: the
// debts that the plan puts last would come before saving for retirement then.
func (b Book) ToDo() (step Step, ok bool) {
	for _, step := range b.Steps[b.Now:] {
		switch {
		case step.State == Done, step.State == Unknown, step.Kind == Match, step.Kind == Deductibles && step.State != ToDo:
		default:
			return step, step.State != NoEnd
		}
	}
	return Step{}, false
}

func readFrom(r kernel.Reader, now time.Time, shared Shared) (*household, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	h := &household{
		now: now, today: dateutil.DayStart(now), rates: kernelread.Rates(settings),
		windows: kernelread.FreshnessWindows(settings), empty: true, answers: map[StepKind]reply{},
	}
	accounts := shared.Accounts
	if !shared.HasLists {
		if accounts, err = kernel.List(r, kernel.Accounts); err != nil {
			return nil, err
		}
	}
	for _, account := range accounts {
		h.empty = h.empty && account.Archived
		if accountkind.Counts(account) {
			h.accounts = append(h.accounts, account)
		}
	}
	if h.empty {
		return h, nil
	}
	transactions := shared.Transactions
	if !shared.HasLists {
		if transactions, err = kernel.List(r, kernel.Transactions); err != nil {
			return nil, err
		}
	}
	if err := h.readBalances(r, transactions); err != nil {
		return nil, err
	}
	if err := h.readChoices(r); err != nil {
		return nil, err
	}
	goals := shared.Goals
	if !shared.HasLists {
		if goals, err = goalbook.All(r, h.today); err != nil {
			return nil, err
		}
	}
	for _, goal := range goals {
		if !goal.Archived && goal.EssentialBasisMinor > 0 {
			h.goalID = goal.ID
			break
		}
	}
	return h, h.readMonth(r, accounts, transactions, shared.Typical)
}

func (h *household) readBalances(r kernel.Reader, transactions []domain.Transaction) error {
	// An account that does not add up is missing from the balances, and only its own steps are unknown.
	balances, _ := ledger.BalancesThrough(h.accounts, transactions, h.today)
	h.stated = make(map[string]money.Money, len(h.accounts))
	cash, err := kernel.NewSummer(r)
	if err != nil {
		return err
	}
	for i, account := range h.accounts {
		balance, ok := balances[account.ID]
		if ok {
			balance, err = balance.Mul(account.InflowSign())
			ok = err == nil
		}
		if ok {
			h.stated[account.ID] = balance
		}
		switch {
		case !ok && accountkind.Of(account, h.today) == accountkind.Cash:
			h.unread = &h.accounts[i]
		case ok && accountkind.Spendable(account, balance.Amount, h.today):
			if err := cash.Add(balance); err != nil {
				return err
			}
		}
	}
	h.cash = cash.Total()
	return nil
}

func (h *household) readChoices(r kernel.Reader) error {
	var err error
	if h.plan, err = Chosen(r); err != nil {
		return err
	}
	if h.order, h.picked, err = kernelread.DebtOrder(r); err != nil {
		return err
	}
	for _, plan := range []PlanKind{OrderOfOperations, BabySteps} {
		for _, step := range StepsOf(plan) {
			if h.answers[step], err = saved(r, step); err != nil {
				return err
			}
		}
	}
	return nil
}

// readMonth works out the average month, by the rules of Health.
func (h *household) readMonth(r kernel.Reader, accounts []domain.Account, transactions []domain.Transaction, precomputed *cashflow.TypicalMonth) error {
	var measures healthscore.Measures
	canReuse := precomputed != nil && !slices.ContainsFunc(accounts, func(a domain.Account) bool {
		return a.Archived && accountkind.OfType(a.Type) == accountkind.Loans
	})
	if canReuse {
		measures = healthscore.MeasureKeptFromTypical(*precomputed, h.rates, h.today)
	} else {
		links, err := kernel.List(r, kernel.TxnLinks)
		if err != nil {
			return err
		}
		netted := budgeting.NewNettedLedgerAsOf(transactions, h.today, links)
		view := budgeting.ViewInput{
			Rates:        h.rates,
			Base:         h.rates.Base,
			Transactions: transactions,
			Ledger:       &netted,
			Given:        kernelread.GivenLater(r, h.today),
		}
		measures = healthscore.MeasureKept(healthscore.Records{Accounts: accounts, View: view}, h.today, false)
	}
	if measures.Kept.Err != nil {
		return measures.Kept.Err
	}
	h.usual, h.kept, h.left = measures.Typical, measures.Kept, measures.Left
	if !h.usual.Known() {
		first, ok := cashflow.FirstWholeMonth(transactions)
		if !ok {
			if first = dateutil.MonthStart(h.today); h.today.After(first) {
				first = dateutil.AddMonths(first, 1)
			}
		}
		h.whole = dateutil.AddMonths(first, 1)
		return nil
	}
	if len(h.usual.Missing) == 0 {
		return nil
	}
	from, to := h.usual.Flows[0].From, dateutil.MonthStart(h.today)
	for i := range transactions {
		code := transactions[i].Amount.Currency
		if transactions[i].Amount.IsNegative() && dateutil.InRange(transactions[i].Date, from, to) && slices.Contains(h.usual.Missing, code) && !slices.Contains(h.unpriced, code) {
			h.unpriced = append(h.unpriced, code)
		}
	}
	slices.Sort(h.unpriced)
	return nil
}
