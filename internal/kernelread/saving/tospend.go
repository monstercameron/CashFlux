// SPDX-License-Identifier: MIT

package saving

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/safespend"
)

// ToSpend is what can be spent until the end of the month, and why. Cash less all the other parts is
// Left, which names what is missing in any of them.
type ToSpend struct {
	Until time.Time
	Cash  kernel.Total
	// Overdrawn is what overdrawn cash accounts owe at the end of today, as a positive amount. It comes
	// off Cash first, because that money has to be found before bills and goals.
	Overdrawn kernel.Total
	// Late and Bills are the payments in Owed.
	Late, Bills kernel.Total
	// Aside is set aside for goals in Accounts, whoever owns the goal, for each at most what it holds.
	// Goals is what the goals in view still ask for this month. Setting it aside moves it from one to
	// the other.
	Aside, Goals kernel.Total
	// GoalsFlat is what Goals would be if no money grew. Nil when no goal in view asks for less because
	// it counts on growth. Growth is an estimate, so whoever shows the one names the other.
	GoalsFlat *money.Money
	// Planned was shared out on Allocate and still has to be transferred out of the cash.
	Planned kernel.Total
	// Keep is what stays because the household wants to have an amount at all times: that amount, and at
	// most what all the others leave, so Left is never below zero because of it. KeepLacking is what is
	// missing of the amount. Both are zero when nobody set one, and in the View of a member.
	Keep, KeepLacking money.Money
	Left              kernel.Total
	Verdict           safespend.Verdict
	// Lacking is how much is missing by the verdict, and never below zero.
	Lacking money.Money
	// Accounts hold the cash. OverdrawnAccounts are the cash accounts below zero. Without either there
	// is no answer.
	Accounts          []domain.Account
	OverdrawnAccounts []domain.Account
	Owed              safespend.Owed
	// Loose is what goals in view are said to have, where they save in one of Accounts and nobody said
	// that the money is there. It is not taken off, because it may be anywhere.
	Loose kernel.Total
}

// ForGoals is what is left alone for goals: what is set aside for them, what they still ask for this month, and
// what was shared out and still has to be transferred.
func (s ToSpend) ForGoals() (money.Money, error) {
	out, err := s.Aside.Amount.Add(s.Goals.Amount)
	if err != nil {
		return out, err
	}
	return out.Add(s.Planned.Amount)
}

// View narrows ToSpend to some accounts and goals. A nil function takes all of them.
type View struct {
	Account func(id string) bool
	Goal    func(domain.Goal) bool
	// Member says that it is what one member can spend. The amount to keep is about the cash of the
	// whole household, so it does not count then.
	Member bool
}

// ViewOf is the view of one member: the accounts and goals that are theirs or the household's. Without a member
// it is everything. Home and Goals ask it, so that they say the same about one person.
func (b Book) ViewOf(memberID string) View {
	if memberID == "" {
		return View{}
	}
	inView := make(map[string]bool, len(b.Accounts))
	for _, a := range b.Accounts {
		inView[a.ID] = a.InViewOf(memberID)
	}
	return View{
		Member:  true,
		Account: func(id string) bool { return inView[id] },
		Goal:    func(goal domain.Goal) bool { return domain.InViewOf(goal.OwnerID, memberID) },
	}
}

// ToSpend works out what can be spent. Home, Planning, Goals and Allocate show the same figure because all
// ask here.
func (b Book) ToSpend(view View) (ToSpend, error) {
	inView := func(id string) bool { return view.Account == nil || view.Account(id) }
	h := safespend.Household{
		Accounts:     slices.DeleteFunc(slices.Clone(b.Accounts), func(a domain.Account) bool { return !inView(a.ID) }),
		AllAccounts:  b.Accounts,
		Transactions: b.Transactions,
		Recurring:    b.Items,
		Goals:        b.All, Asks: view.Goal, Waiting: b.Waiting, Settled: b.Settled, Rest: b.RestOnItsDay, Behind: b.Behind, Charges: b.Payable().Charges, Categories: b.categories, Entered: b.entered, Rates: b.Rates, Today: b.Today,
	}
	out := ToSpend{Until: safespend.Until(b.Today), Lacking: money.Zero(b.Rates.Base)}
	var err error
	if b.balances != nil {
		h.Balances = b.balances
	} else if h.Balances, err = ledger.BalancesThrough(h.Accounts, h.Transactions, h.Today); err != nil {
		return out, err
	}
	holdings, err := h.Cash()
	if err != nil {
		return out, err
	}
	var cash safespend.Part
	for _, holding := range holdings {
		out.Accounts, cash.Amounts = append(out.Accounts, holding.Account), append(cash.Amounts, holding.Balance)
	}
	overdrawnHoldings, err := h.Overdrawn()
	if err != nil {
		return out, err
	}
	for _, holding := range overdrawnHoldings {
		out.OverdrawnAccounts = append(out.OverdrawnAccounts, holding.Account)
	}
	overdrawn, err := safespend.OverdrawnAmounts(overdrawnHoldings)
	if err != nil {
		return out, err
	}
	if out.Owed, err = h.Owed(); err != nil {
		return out, err
	}
	asked := h.Ask(b.Goals)
	planned, err := h.Planned(out.Owed)
	if err != nil {
		return out, err
	}
	for _, part := range []struct {
		total *kernel.Total
		safespend.Part
	}{
		{&out.Cash, cash}, {&out.Overdrawn, overdrawn},
		{&out.Late, safespend.AmountsOf(out.Owed.Late)}, {&out.Bills, safespend.AmountsOf(out.Owed.Open)},
		{&out.Aside, h.Aside(holdings)}, {&out.Goals, asked}, {&out.Planned, planned}, {&out.Loose, loose(h, out.Accounts)},
	} {
		if *part.total, err = b.sum(part.Part); err != nil {
			return out, err
		}
	}
	if out.GoalsFlat, err = b.flat(h, out.Goals.Amount); err != nil {
		return out, err
	}
	keep := b.Keep
	if view.Member {
		keep.Amount = 0
	}
	return out, out.judge(keep)
}

// flat is what the goals would ask for if none of them counted on growth, or nil when that is no more
// than they ask for.
func (b Book) flat(h safespend.Household, asked money.Money) (*money.Money, error) {
	plans, grows := slices.Clone(b.Goals), false
	for i := range plans {
		goal := plans[i].Goal
		if goal.ExpectedReturnBips == 0 {
			continue // It asks for the same. So does one for a debt, which never counts on growth.
		}
		goal.ExpectedReturnBips, grows = 0, true
		var err error
		if plans[i], err = goalplan.Of(goal, b.Rates, b.Today); err != nil {
			return nil, err
		}
	}
	if !grows {
		return nil, nil
	}
	total, err := b.sum(h.Ask(plans))
	if err != nil || total.Amount.Amount <= asked.Amount {
		return nil, err
	}
	return &total.Amount, nil
}

// judge works out what is left.
func (s *ToSpend) judge(keep money.Money) error {
	got, err := safespend.Parts{
		Cash: s.Cash.Amount.Amount, Overdrawn: s.Overdrawn.Amount.Amount, Late: s.Late.Amount.Amount, Bills: s.Bills.Amount.Amount,
		Aside: s.Aside.Amount.Amount, Goals: s.Goals.Amount.Amount, Planned: s.Planned.Amount.Amount, Keep: max(keep.Amount, 0),
	}.Judge()
	if err != nil {
		return err
	}
	base := s.Lacking.Currency
	s.Verdict, s.Lacking.Amount = got.Verdict, got.Lacking
	s.Keep, s.KeepLacking = money.New(got.Kept, base), money.New(max(keep.Amount, 0)-got.Kept, base)
	s.Left = kernel.Total{Amount: money.New(got.Left, base),
		Missing: together(s.Cash.Missing, s.Overdrawn.Missing, s.Late.Missing, s.Bills.Missing, s.Aside.Missing, s.Goals.Missing, s.Planned.Missing)}
	return nil
}

// loose lists what goals have in no account, where they save in one of these.
func loose(h safespend.Household, accounts []domain.Account) (out safespend.Part) {
	for _, g := range h.Goals {
		if g.Archived || !g.IsFinancial() || !g.CurrentAmount.IsPositive() || h.Asks != nil && !h.Asks(g) {
			continue
		}
		if slices.ContainsFunc(accounts, func(a domain.Account) bool { return a.ID == g.AccountID }) {
			out.Amounts = append(out.Amounts, g.CurrentAmount)
		}
	}
	return out
}

// sum adds up a part in the household's currency.
func (b Book) sum(part safespend.Part) (kernel.Total, error) {
	out := kernel.Total{Amount: money.Zero(b.Rates.Base), Missing: part.Unrated}
	for _, amount := range part.Amounts {
		value, err := b.Value(amount)
		switch {
		case err != nil:
			return out, err
		case value != nil:
			if out.Amount, err = out.Amount.Add(*value); err != nil {
				return out, err
			}
		case !amount.IsZero():
			out.Missing = append(out.Missing, amount.Currency)
		}
	}
	out.Missing = together(out.Missing)
	return out, nil
}

// together returns all currencies of some lists, sorted and without repeats.
func together(lists ...[]string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(lists...))))
}

// Everyday is the spending of the usual month that was for nothing on the household's list of dues: no
// payment that was matched to a bill or that the app booked for one, and none that has the name of an
// item. The interest and fees of a debt are paid with the payment on it, when that is on the list, and so are the taxes and
// the insurance of a loan. What they come to beyond that payment stays. It is nil without a usual month.
func (b Book) Everyday() (*money.Money, error) {
	if !b.Month.Known() {
		return nil, nil
	}
	paid, names := b.Taken, map[string]bool{}
	for _, item := range b.Items {
		if name := plain(item.Label); name != "" && item.Amount.IsNegative() {
			names[name] = true
		}
	}
	end := dateutil.MonthStart(b.Today)
	start := b.Month.Flows[0].From
	keepFrom := start.AddDate(0, 0, -1)
	keepTo := end.AddDate(0, 0, 1)
	rest := make([]domain.Transaction, 0, 1+len(b.netted)/8)
	// Preserve the first whole month even if every transaction in it was a bill payment.
	rest = append(rest, domain.Transaction{Date: start, Amount: money.Zero(b.Rates.Base)})
	for i := range b.netted {
		t := &b.netted[i]
		if t.Date.Before(keepFrom) || !t.Date.Before(keepTo) {
			continue
		}
		if paid[t.ID] || t.Source == domain.TxnSourceRecurring || names[plain(t.Payee)] || names[plain(t.Desc)] {
			continue
		}
		if debt, known := b.Account(t.AccountID); known && b.owed.Each[debt.ID].IsPositive() && lookback.PaidWithDebt(debt, *t, b.categories[t.CategoryID]) {
			continue
		}
		rest = append(rest, *t)
	}
	month, err := cashflow.Typical(rest, b.Accounts, b.Rates, b.Today, usualMonths, cashflow.Cards{}) // only what was spent
	if err != nil {
		return nil, err
	}
	beyond, err := b.chargedBeyondBills()
	if err == nil {
		month.Spending, err = month.Spending.Add(beyond)
	}
	return &month.Spending, err
}

func plain(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Payday is the first income after today that is due within some days. It is zero when there is none.
func (b Book) Payday(days int) (time.Time, error) {
	incomes, err := b.Incomes(b.Today.AddDate(0, 0, days))
	if err != nil {
		return time.Time{}, err
	}
	at := slices.IndexFunc(incomes, func(d dues.Due) bool { return d.Day.After(b.Today) })
	if at < 0 {
		return time.Time{}, nil
	}
	return incomes[at].Day, nil
}
