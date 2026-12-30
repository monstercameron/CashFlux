// SPDX-License-Identifier: MIT

package safespend

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// Household is what "You can spend" is worked out from.
type Household struct {
	// Accounts are the ones in view.
	Accounts []domain.Account
	// AllAccounts holds every account of the household when Accounts is narrowed to one view. Bills are then
	// worked out for the household and only those of the view are listed (see bills.View), and
	// waiting transfers can still check archive status and arrival accounts outside the view.
	AllAccounts  []domain.Account
	Transactions []domain.Transaction
	Recurring    []domain.Recurring
	// Goals are those of everybody, because all of them can have money in the accounts in view. Asks
	// reports whose monthly part counts; nil means all.
	Goals []domain.Goal
	Asks  func(domain.Goal) bool
	// Earmarks are the transfers that somebody decided on and has not made.
	Earmarks []domain.Earmark
	// Waiting are those of Earmarks that are still open, for a caller that has them already (see waiting.Open).
	Waiting []domain.Earmark
	// Settled knows which bills are dealt with. Without it none is.
	Settled bills.Settled
	// Rest knows what is left of a bill that was paid in part. Without it each counts in full.
	Rest bills.Rest
	// Behind knows the payments of debts that were due and are open. Without it there are none.
	Behind bills.Behind
	// Charges knows the interest, taxes and insurance that are booked with an amount that is paid on a debt today. Without
	// it a goal for a debt asks for what takes off the debt only.
	Charges func(debt domain.Account, amount money.Money) (repay.Charge, error)
	// Categories are the names of the categories by id. With the words of an entry they say what the bank charged on a card.
	Categories map[string]string
	// Entered are the bills whose payment is entered for a day after today: they are settled, and the money is
	// still in the cash.
	Entered []bills.Bill
	// Keep is the cash that the household wants to have at all times. The zero value is none. One without a
	// currency was saved before the household chose its own, and is in that of Rates.
	Keep  money.Money
	Rates currency.Rates
	Today time.Time
	// Balances are those at the end of today, by account, for a caller that has them already.
	Balances map[string]money.Money
}

// Part is one of Parts, as amounts in their own currencies. Unrated are the currencies without a rate
// that keep an amount from being known; its amounts are left out.
type Part struct {
	Amounts []money.Money
	Unrated []string
}

// Holding is an account that holds cash, and what it holds.
type Holding struct {
	domain.Account
	Balance money.Money
}

// Cash returns the accounts that accountkind.Spendable accepts.
func (h Household) Cash() ([]Holding, error) {
	return h.cashHoldings(true)
}

// Overdrawn returns the counting cash accounts whose balance is below zero, each with its negative
// balance. accountkind.Spendable leaves them out of Cash, and Parts.Overdrawn takes them off first.
func (h Household) Overdrawn() ([]Holding, error) {
	return h.cashHoldings(false)
}

func (h Household) cashHoldings(spendable bool) ([]Holding, error) {
	balances := h.Balances
	if balances == nil {
		var err error
		if balances, err = ledger.BalancesThrough(h.Accounts, h.Transactions, h.Today); err != nil {
			return nil, fmt.Errorf("safespend: balances: %w", err)
		}
	}
	var out []Holding
	for _, account := range h.Accounts {
		if !h.holdsCash(account) {
			continue
		}
		balance, known := balances[account.ID]
		if !known {
			return nil, fmt.Errorf("safespend: account %s has no balance", account.ID)
		}
		if accountkind.Spendable(account, balance.Amount, h.Today) == spendable {
			out = append(out, Holding{Account: account, Balance: balance})
		}
	}
	return out, nil
}

func (h Household) holdsCash(account domain.Account) bool {
	return accountkind.Counts(account) && accountkind.Of(account, h.Today) == accountkind.Cash
}

// household returns all accounts, and which bills belong to the view.
func (h Household) household() ([]domain.Account, bills.View) {
	if h.AllAccounts == nil {
		return h.Accounts, bills.ViewOf(h.Accounts, h.Recurring, nil)
	}
	mine := make(map[string]bool, len(h.Accounts))
	for _, account := range h.Accounts {
		mine[account.ID] = true
	}
	return h.AllAccounts, bills.ViewOf(h.AllAccounts, h.Recurring, func(id string) bool { return mine[id] })
}

// Owed lists the bills of the view that have to come out of the cash; see Owe.
func (h Household) Owed() (Owed, error) {
	accounts, view := h.household()
	owed, err := Owe(accounts, h.Recurring, h.Settled, h.Today, h.Rates)
	if err != nil {
		return Owed{}, err
	}
	if owed.Late, err = bills.Left(owed.Late, h.Rest); err != nil {
		return Owed{}, err
	}
	if owed.Open, err = bills.Left(owed.Open, h.Rest); err != nil {
		return Owed{}, err
	}
	behind, err := bills.WithBehind(nil, accounts, h.Behind)
	if err != nil {
		return Owed{}, err
	}
	var late, waiting []bills.Bill
	for _, bill := range behind {
		if bill.Waiting {
			waiting = append(waiting, bill)
		} else {
			late = append(late, bill)
		}
	}
	open := slices.Concat(waiting, owed.Open)
	for _, bill := range h.Entered {
		if !bill.DueDate.After(Until(h.Today)) { // the day of the payment, as on Bills, Planning and Budgets
			open = append(open, bill)
		}
	}
	owed.Late = view.Of(bills.Sorted(owed.Late, late))
	owed.Open = view.Of(bills.Sorted(open))
	return owed, nil
}

// Aside returns what is set aside for goals in the accounts of Cash, whoever owns the goal, and for
// each account at most what it holds. goals.BuildAccountReservations says how much it is.
func (h Household) Aside(cash []Holding) Part {
	accounts, balances := make([]domain.Account, len(cash)), map[string]money.Money{}
	for i, holding := range cash {
		accounts[i], balances[holding.ID] = holding.Account, holding.Balance
	}
	index := goals.BuildAccountReservations(h.Goals, accounts, balances, h.Rates)
	var out Part
	for _, holding := range cash {
		position := index.ByAccount[holding.ID]
		switch {
		case position.Overbooked:
			out.Amounts = append(out.Amounts, money.New(aside(holding.Balance.Amount, holding.Balance.Amount), holding.Balance.Currency))
		case position.ReservedKnown:
			out.Amounts = append(out.Amounts, money.New(aside(holding.Balance.Amount, position.Reserved.Amount), holding.Balance.Currency))
		default:
			for code, amount := range index.ByCurrency[holding.ID] {
				if h.Rates.Has(code) {
					out.Amounts = append(out.Amounts, money.New(amount, code))
				} else {
					out.Unrated = append(out.Unrated, code)
				}
			}
		}
	}
	out.Unrated = sorted(out.Unrated)
	return out
}

// aside is what an account keeps for goals: what is set aside there, and not more than it holds.
func aside(balance, reserved int64) int64 { return min(max(balance, 0), max(reserved, 0)) }

// Asked returns what goals still ask for this month, after what was set aside for them since it began.
// owed is that of all accounts.
func (h Household) Asked(owed Owed) (Part, error) {
	plans, err := h.Saving(owed)
	if err != nil {
		return Part{}, err
	}
	return h.Ask(plans), nil
}

// Ask is Asked for goals that Saving has worked out.
func (h Household) Ask(plans []goalplan.Goal) Part {
	var out Part
	for _, plan := range plans {
		if !plan.TargetAmount.IsPositive() || h.Asks != nil && !h.Asks(plan.Goal) {
			continue
		}
		switch {
		case plan.Needs.IsPositive():
			out.Amounts = append(out.Amounts, plan.Needs)
		case plan.AsksNow():
			out.Unrated = append(out.Unrated, plan.Missing...)
		}
	}
	out.Unrated = sorted(out.Unrated)
	return out
}

func sorted(codes []string) []string { return slices.Compact(slices.Sorted(slices.Values(codes))) }

// openEarmarks returns the transfers that were decided and are still to be made.
func (h Household) openEarmarks() ([]domain.Earmark, error) {
	if h.Waiting != nil {
		return h.Waiting, nil
	}
	accounts, _ := h.household()
	return waiting.Open(h.Earmarks, accounts, h.Transactions, h.Rates, h.Today)
}

// Planned returns what was shared out and still has to be transferred from cash to a place that is no
// cash, one amount for each place in its currency. What a bill in owed takes for the same place is not
// in it: money shared out for a card also pays its minimum.
func (h Household) Planned(owed Owed) (Part, error) {
	active, err := h.openEarmarks()
	if err != nil {
		return Part{}, fmt.Errorf("safespend: planned transfers: %w", err)
	}
	cash := map[string]bool{}
	for _, account := range h.Accounts {
		cash[account.ID] = h.holdsCash(account)
	}
	var failed error
	due := func(place string) money.Money {
		total, err := h.paidInto(place, active, owed)
		if err != nil {
			failed = err
		}
		return total
	}
	amounts, err := waiting.TakenOff(active, func(id string) bool { return cash[id] }, due)
	if err == nil {
		err = failed
	}
	if err != nil {
		return Part{}, fmt.Errorf("safespend: planned transfers: %w", err)
	}
	return Part{Amounts: amounts}, nil
}

// paidInto adds up the bills that pay the debt of an account, in the currency in which the money that
// was shared out arrives there.
func (h Household) paidInto(place string, shared []domain.Earmark, owed Owed) (money.Money, error) {
	var code string
	for _, entry := range shared {
		if entry.FromID != "" && entry.DestinationID == place {
			code = waiting.Amount(entry).Currency
			if entry.Arrives != nil {
				code = entry.Arrives.Currency
			}
		}
	}
	return h.billsFor(place, code, owed)
}

// pays is the account of the debt that a bill pays off, or that of the bill.
func pays(bill bills.Bill) string {
	return cmp.Or(bill.TransferAccountID, bill.AnchorAccountID, bill.AccountID)
}

// Answer says what is left to spend, and why.
type Answer struct {
	Parts
	Judgement
}

// Answer works out what is left to spend until the end of the month, in the base currency of Rates. A
// missing exchange rate is an error here; saving.Book.ToSpend names the currency instead.
func (h Household) Answer() (out Answer, err error) {
	cash, err := h.Cash()
	if err != nil {
		return Answer{}, err
	}
	if out.Cash, err = h.CashTotal(); err != nil {
		return Answer{}, err
	}
	overdrawn, err := h.Overdrawn()
	if err != nil {
		return Answer{}, err
	}
	overdrawnPart, err := OverdrawnAmounts(overdrawn)
	if err != nil {
		return Answer{}, err
	}
	owed, err := h.Owed()
	if err != nil {
		return Answer{}, err
	}
	asked, err := h.Asked(owed)
	if err != nil {
		return Answer{}, err
	}
	planned, err := h.Planned(owed)
	if err != nil {
		return Answer{}, err
	}
	if out.Keep, err = h.Wanted(); err != nil {
		return Answer{}, err
	}
	for _, part := range []struct {
		total *int64
		what  string
		Part
	}{
		{&out.Overdrawn, "overdrawn accounts", overdrawnPart},
		{&out.Late, "late bills", AmountsOf(owed.Late)}, {&out.Bills, "bills", AmountsOf(owed.Open)},
		{&out.Aside, "money set aside", h.Aside(cash)}, {&out.Goals, "goals", asked}, {&out.Planned, "planned transfers", planned},
	} {
		if *part.total, err = h.Total(part.what, part.Part); err != nil {
			return Answer{}, err
		}
	}
	out.Judgement, err = out.Judge()
	return out, err
}

// Wanted is Keep in the base currency of Rates, and zero when there is none.
func (h Household) Wanted() (int64, error) {
	if !h.Keep.IsPositive() {
		return 0, nil
	}
	if h.Keep.Currency == "" {
		return h.Keep.Amount, nil
	}
	return h.Total("the amount to keep", Part{Amounts: []money.Money{h.Keep}})
}

// CashTotal adds up Cash.
func (h Household) CashTotal() (int64, error) {
	cash, err := h.Cash()
	if err != nil {
		return 0, err
	}
	var part Part
	for _, holding := range cash {
		part.Amounts = append(part.Amounts, holding.Balance)
	}
	return h.Total("cash", part)
}

// OverdrawnAmounts turns the negative balances of overdrawn accounts into positive amounts to take
// off Cash.
func OverdrawnAmounts(list []Holding) (Part, error) {
	out := Part{Amounts: make([]money.Money, len(list))}
	for i, holding := range list {
		neg, err := holding.Balance.NegChecked()
		if err != nil {
			return Part{}, fmt.Errorf("safespend: overdrawn account %s: %w", holding.ID, err)
		}
		out.Amounts[i] = neg
	}
	return out, nil
}

// OverdrawnTotal adds up what overdrawn cash accounts owe, as a positive amount in Rates.Base.
func (h Household) OverdrawnTotal() (int64, error) {
	overdrawn, err := h.Overdrawn()
	if err != nil {
		return 0, err
	}
	part, err := OverdrawnAmounts(overdrawn)
	if err != nil {
		return 0, err
	}
	return h.Total("overdrawn accounts", part)
}

// AmountsOf is the part that some bills take.
func AmountsOf(list []bills.Bill) Part {
	out := Part{Amounts: make([]money.Money, len(list))}
	for i, bill := range list {
		out.Amounts[i] = bill.Amount
	}
	return out
}

// Total adds up a part in the base currency of Rates. A missing exchange rate is an error, which names
// the part by what.
func (h Household) Total(what string, part Part) (int64, error) {
	if len(part.Unrated) > 0 {
		return 0, fmt.Errorf("safespend: %s: %w: %v", what, currency.ErrUnknownRate, part.Unrated)
	}
	var total int64
	for _, amount := range part.Amounts {
		converted, err := h.Rates.Convert(amount, h.Rates.Base)
		if err == nil {
			total, err = money.Add(total, converted.Amount)
		}
		if err != nil {
			return 0, fmt.Errorf("safespend: %s: %w", what, err)
		}
	}
	return total, nil
}
