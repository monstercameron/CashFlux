// SPDX-License-Identifier: MIT

package debt

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func (b *books) detail(accountID string, view View) (Detail, error) {
	out := Detail{Today: b.Today, CanEdit: b.canEdit}
	at := slices.IndexFunc(b.InUse, func(a domain.Account) bool { return a.ID == accountID })
	owing := slices.IndexFunc(b.all, func(d kernelread.PlannedDebt) bool { return d.Account.ID == accountID })
	if at < 0 || !isDebt(b.InUse[at]) && owing < 0 {
		out.Gone = true
		return out, nil
	}
	account := b.InUse[at]
	out.CanPlan = b.canEdit && isDebt(account) && !account.ExcludeFromNetWorth
	out.CanPay = b.canPay()
	if !isDebt(account) {
		out.CanPay = b.canMove()
	}
	out.IsLoan, out.IsCard, out.HasBill = account.IsInstallment(), account.Type == domain.TypeCreditCard, b.hasBill(account)
	out.Interest, out.NextInterest, out.Favor = money.Zero(account.Currency), money.Zero(account.Currency), money.Zero(account.Currency)
	if account.MinPayment.IsPositive() && account.MinPayment.Currency == account.Currency {
		net, err := money.Sub(account.MinPayment.Amount, kernelread.Includes(account))
		if err != nil {
			return Detail{}, err
		}
		minimum := money.New(max(0, net), account.Currency)
		out.Minimum = &minimum
	}
	if owing < 0 {
		return b.settled(account, out)
	}
	debt := b.all[owing]
	var now shown
	if debt.Outside == kernelread.InPlan {
		extra, by := b.view(view)
		var err error
		if now, err = b.show(extra, by); err != nil {
			return Detail{}, err
		}
	}
	var err error
	if out.Row, err = b.row(debt, now); err != nil {
		return Detail{}, err
	}
	if out.Concerns, err = b.concerns([]kernelread.PlannedDebt{debt}); err != nil {
		return Detail{}, err
	}
	if out.IsLoan && debt.Terms.Standing == repay.Ends {
		plan, err := debt.Terms.With(0)
		if err != nil {
			return Detail{}, err
		}
		out.Own = plan.Rows[len(plan.Rows)-1].Date
	}
	if debt.Outside != kernelread.InPlan {
		out.State = OutOfPlan
		return out, nil
	}
	rows := now.rows[accountID]
	if _, month := b.next(debt, now); month > 0 {
		interest := rows[month-1].Interest
		if month == 1 {
			interest = opened(debt, rows[0])[0].Interest
		}
		out.NextInterest.Amount = max(0, min(interest, out.Next.Amount.Amount))
	}
	if !now.ends {
		out.State = Endless
		return out, nil
	}
	out.State = InPlan
	for _, row := range rows {
		if out.Interest.Amount, err = money.Add(out.Interest.Amount, row.Interest); err != nil {
			return Detail{}, err
		}
	}
	out.Years, err = years(rows, debt, clockOf(debt), account.Currency)
	return out, err
}

// settled is a debt on which nothing is owed.
func (b *books) settled(account domain.Account, out Detail) (Detail, error) {
	stated, _ := b.Stated(account)
	row, err := b.row(kernelread.PlannedDebt{Account: account, Known: true, Outside: kernelread.Chosen}, shown{})
	if err != nil {
		return Detail{}, err
	}
	row.Reason = ""
	out.Row, out.State = row, PaidOff
	if stated > 0 {
		out.State, out.Favor.Amount = InFavor, stated
	} else if repay.StartsLater(account, b.Today) && !b.hasRows(account.ID) {
		out.State = NotStarted
	}
	return out, nil
}

// years groups payments by calendar year.
func years(rows []payoff.DebtMonth, debt kernelread.PlannedDebt, when clock, code string) ([]Year, error) {
	var out []Year
	var parts []repay.DuePart // the due dates that are open now have each their own
	for i, row := range rows {
		if i == 0 && len(debt.Terms.Lines) > 1 {
			parts = opened(debt, row)
			continue
		}
		parts = append(parts, repay.DuePart{Day: when.at(i + 1), Paid: row.Paid, Interest: row.Interest, Left: row.Left})
	}
	for _, row := range parts {
		day := row.Day
		if len(out) == 0 || out[len(out)-1].Year != day.Year() {
			out = append(out, Year{Year: day.Year(), Paid: money.Zero(code), Interest: money.Zero(code)})
		}
		year := &out[len(out)-1]
		month := Month{Day: day, Paid: money.New(row.Paid, code), Interest: money.New(row.Interest, code), Left: money.New(row.Left, code)}
		var err error
		if year.Paid, err = year.Paid.Add(month.Paid); err != nil {
			return nil, err
		}
		if year.Interest, err = year.Interest.Add(month.Interest); err != nil {
			return nil, err
		}
		year.Left, year.Months = month.Left, append(year.Months, month)
	}
	return out, nil
}
