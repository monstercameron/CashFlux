// SPDX-License-Identifier: MIT

package integrity

import (
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func accountFinding(check Check, a domain.Account) Finding {
	return Finding{Check: check, Severity: SevWarning, EntityType: "account", EntityID: a.ID, Name: a.Name, Currency: a.Currency}
}

// checkBalances adds up every account by itself and compares that with the balance the app shows.
func (b books) checkBalances() []Finding {
	var out []Finding
	together, _ := ledger.Balances(b.Accounts, b.Transactions)
	for _, a := range b.Accounts {
		if len(a.OwnershipShares) > 0 {
			var shares total
			for _, percent := range a.OwnershipShares {
				shares.add(int64(percent))
			}
			if !shares.is(100) {
				found := accountFinding(CheckOwnership, a)
				found.AmountMinor, found.OtherMinor, found.Detail = shares.minor(), 100, "the shares of its owners, in percent, add up to"
				out = append(out, found)
			}
		}
		var sum total
		sum.add(a.OpeningBalance.Amount)
		foreign := false
		for _, t := range b.rows[a.ID] {
			sum.add(t.Amount.Amount)
			foreign = foreign || t.Amount.Currency != a.Currency
		}
		if foreign {
			continue // checkTransactions names the rows.
		}
		balance, err := ledger.Balance(a, b.Transactions)
		at, listed := together[a.ID]
		found := accountFinding(CheckBalance, a)
		found.AmountMinor, found.OtherMinor = balance.Amount, sum.minor()
		switch {
		case err != nil:
			found.Detail = fmt.Sprintf("the balance cannot be worked out (%v)", err)
		case !listed || at != balance:
			found.AmountMinor, found.Detail = at.Amount, "the balance in the list of accounts is"
		case !sum.is(balance.Amount):
			found.Detail = "opening balance and entries, against the balance"
		default:
			stated := reconcile.Stated(balance.Amount, reconcile.ConventionFor(a))
			if !a.IsLiability() || a.Archived || stated <= 0 {
				continue
			}
			found.Check, found.Severity = CheckLiabilitySign, SevInfo
			found.AmountMinor, found.OtherMinor, found.Detail = stated, 0, "a debt on which more was paid than owed, by"
		}
		out = append(out, found)
	}
	return out
}

// endOfTime is after every entry.
var endOfTime = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)

// checkNetWorth adds up the accounts and compares that with net worth and with the balance sheet.
// Accounts without an exchange rate are left out of all three; the app names them where it shows the
// total.
func (b books) checkNetWorth() []Finding {
	if b.Rates.Base == "" {
		return nil
	}
	balances, _ := ledger.Balances(b.Accounts, b.Transactions)
	var counted []domain.Account
	var own, owe, net total
	for _, a := range b.Accounts {
		balance, known := balances[a.ID]
		if !known || !a.CountsInNetWorth() {
			continue
		}
		worth, err := b.Rates.Convert(balance, b.Rates.Base)
		if err != nil {
			continue
		}
		counted = append(counted, a)
		part := reconcile.Stated(worth.Amount, reconcile.ConventionFor(a))
		net.add(part)
		if owned, _ := balancesheet.SideOf(a, part); owned {
			own.add(part)
		} else {
			owe.sum.Sub(&owe.sum, big.NewInt(part))
		}
	}
	var out []Finding
	compare := func(what string, amount int64, want *total) {
		if !want.is(amount) {
			out = append(out, Finding{Check: CheckNetWorth, Severity: SevWarning, EntityType: "household", EntityID: what,
				Currency: b.Rates.Base, AmountMinor: amount, OtherMinor: want.minor(), Detail: "against the sum of the accounts"})
		}
	}
	worth, assets, debts, err := ledger.NetWorth(counted, b.Transactions, b.Rates)
	if err != nil {
		return []Finding{{Check: CheckNetWorth, Severity: SevWarning, EntityType: "household", EntityID: "net worth",
			Currency: b.Rates.Base, OtherMinor: net.minor(), Detail: fmt.Sprintf("it cannot be worked out (%v)", err)}}
	}
	compare("net worth", worth.Amount, &net)
	compare("what is owned", assets.Amount, &own)
	compare("what is owed", debts.Amount, &owe)
	points, err := balancesheet.Series(counted, b.Transactions, []time.Time{endOfTime}, b.Rates)
	if err != nil {
		return append(out, Finding{Check: CheckNetWorth, Severity: SevWarning, EntityType: "household", EntityID: "balance sheet",
			Currency: b.Rates.Base, OtherMinor: net.minor(), Detail: fmt.Sprintf("it cannot be worked out (%v)", err)})
	}
	compare("balance sheet", points[0].NetMinor, &net)
	compare("balance sheet, owned", points[0].AssetsMinor, &own)
	compare("balance sheet, owed", points[0].LiabilitiesMinor, &owe)
	return out
}

// checkStatements compares every balance that was matched with a statement with the entries it was
// matched against, and reports the oldest that no longer holds.
//
// An entry that was ticked after the match belongs to a later statement, even when it is dated before
// this one: a check is written in one month and cashed in the next. Entries from before the app noted
// when they were ticked do not say so, which is why an older match that has any of them is not
// evidence. The newest one is compared in any case.
func (b books) checkStatements() []Finding {
	var out []Finding
	for _, a := range b.Accounts {
		for i, r := range a.Reconciliations {
			if r.StatementBalance.Currency != "" && r.StatementBalance.Currency != a.Currency {
				continue
			}
			var then, now total // the entries ticked at the time, and all that are ticked by now
			then.add(a.OpeningBalance.Amount)
			now.add(a.OpeningBalance.Amount)
			dated := true
			for _, t := range b.rows[a.ID] {
				if t.Amount.Currency != "" && t.Amount.Currency != a.Currency { // in no balance, and a finding of its own
					continue
				}
				if !t.Cleared || t.IsBalanceCheckpoint() || dateutil.CalendarDayUTC(t.Date).After(dateutil.CalendarDayUTC(r.Through())) {
					continue
				}
				now.add(t.Amount.Amount)
				if !t.ClearedAt.After(r.At) {
					then.add(t.Amount.Amount)
				}
				dated = dated && !t.ClearedAt.IsZero()
			}
			if !dated && i < len(a.Reconciliations)-1 {
				continue
			}
			var statement total
			statement.add(r.StatementBalance.Amount)
			statement.add(-r.DifferenceMinor)
			if a.InflowSign() < 0 {
				statement.sum.Neg(&statement.sum)
			}
			if then.sum.Cmp(&statement.sum) == 0 || now.sum.Cmp(&statement.sum) == 0 {
				continue
			}
			if a.InflowSign() < 0 {
				now.sum.Neg(&now.sum)
				statement.sum.Neg(&statement.sum)
			}
			found := accountFinding(CheckReconcileDrift, a)
			found.AmountMinor, found.OtherMinor = now.minor(), statement.minor()
			found.Detail = fmt.Sprintf("the ticked entries, against the balance that was matched for %s", dateutil.FormatDate(r.Through()))
			out = append(out, found)
			break
		}
	}
	return out
}

// checkReserved compares what is set aside for goals in an account with what it holds. Spending can
// take an account below that on purpose, so it is something to look at and not a mistake.
func (b books) checkReserved() []Finding {
	if !slices.ContainsFunc(b.Goals, func(g domain.Goal) bool { return len(g.Allocations) > 0 }) {
		return nil
	}
	balances, _ := ledger.BalancesThrough(b.Accounts, b.Transactions, b.Today)
	index := goals.BuildAccountReservations(b.Goals, b.Accounts, balances, b.Rates)
	var out []Finding
	for _, position := range index.Warnings(1) {
		found := accountFinding(CheckReserved, position.Account)
		found.Severity = SevInfo
		for _, goal := range position.GoalRefs {
			found.Records = append(found.Records, goal.ID)
		}
		found.Records = slices.Insert(found.Records, 0, position.Account.ID)
		switch {
		case !position.Exists:
			found.Severity, found.Detail = SevWarning, "money is set aside in an account that does not exist"
		case position.Overbooked:
			found.AmountMinor, found.OtherMinor = position.Reserved.Amount, position.Balance.Amount
			found.Detail = "set aside for goals, against the balance"
		default:
			continue // An exchange rate or the balance is missing, which other checks and pages say.
		}
		out = append(out, found)
	}
	return out
}
