// SPDX-License-Identifier: MIT

package budgets

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// giveRest gives a row what the others leave of the income, or of the maximum when that is less. Without
// knowing both the income and what the others get, it keeps its amount.
func (p *planner) giveRest(row *planRow, income kernel.Total, others int64, known bool) error {
	if !known || !p.incomeKnown() || !income.Complete() || !income.Amount.IsPositive() {
		return nil
	}
	may := income.Amount.Amount
	if p.ask.Max != nil {
		may = min(may, p.ask.Max.Amount)
	}
	rest, err := budgeting.Rest(may, others)
	row.Amount, row.TakesRest = money.New(rest, p.base), true
	return err
}

// propose makes the plan fit and adds it up.
func (p *planner) propose(r kernel.Reader) (Proposal, error) {
	fail := func(err error) (Proposal, error) { return Proposal{}, err }
	out := Proposal{Month: p.month, SpentIn: p.spentIn(), Accounts: p.accounts, Plan: Plan{Day: p.month}}
	var err error
	if out.Income, err = join(p.page.Income, p.page.CarriedIn); err != nil {
		return fail(err)
	}
	fixed, free := p.accounts.Amount.Amount, int64(0)
	var last *planRow // It gets the rest.
	missing := slices.Clone(p.accounts.Missing)
	var rows []*planRow
	var weights []int64
	for i := range p.rows {
		row := &p.rows[i]
		if !row.Included {
			continue
		}
		if len(row.Missing) > 0 {
			missing = append(missing, row.Missing...)
			continue
		}
		if row.ID == p.ask.RestID && row.CanTakeRest && !row.Kept {
			last = row
			continue
		}
		monthly, err := p.rowMonthly(*row)
		if err != nil {
			return fail(err)
		}
		settled := monthly
		if row.free() {
			settled = row.settled
			rows, weights = append(rows, row), append(weights, monthly-settled)
		}
		if fixed, err = money.Add(fixed, settled); err != nil {
			return fail(err)
		}
		if free, err = money.Add(free, monthly-settled); err != nil {
			return fail(err)
		}
	}
	total, err := money.Add(fixed, free)
	if err != nil {
		return fail(err)
	}
	if limit := p.ask.Max; limit != nil {
		if total, err = p.applyMax(limit, fixed, total, rows, weights, &out); err != nil {
			return fail(err)
		}
	}
	missing = p.missing(missing)
	if last != nil {
		if err := p.giveRest(last, out.Income, total, len(missing) == 0); err != nil {
			return fail(err)
		}
		lastMonthly, err := p.rowMonthly(*last)
		if err != nil {
			return fail(err)
		}
		if total, err = money.Add(total, lastMonthly); err != nil {
			return fail(err)
		}
	}
	out.Total = kernel.Total{Amount: money.New(total, p.base), Missing: missing}
	out.Fixed = kernel.Total{Amount: money.New(fixed, p.base), Missing: missing}
	if p.incomeKnown() && out.Income.Amount.IsPositive() && out.Income.Complete() && out.Total.Complete() {
		rest, err := out.Income.Amount.Sub(out.Total.Amount)
		if err != nil {
			return fail(err)
		}
		out.Unassigned = &rest
	}
	p.write(&out)
	if err := p.writeNeeds(r, &out); err != nil {
		return fail(err)
	}
	return out, nil
}

// applyMax enforces an explicit plan ceiling and shrinks flexible rows to fit.
func (p *planner) applyMax(limit *money.Money, fixed, total int64, rows []*planRow, weights []int64, out *Proposal) (int64, error) {
	if err := checkAmount(*limit, p.base); err != nil {
		return 0, err
	}
	out.NoRoom = fixed > limit.Amount
	if !out.NoRoom && total > limit.Amount {
		if err := p.share(limit.Amount-fixed, rows, weights, true); err != nil {
			return 0, err
		}
		shrunk, err := p.monthlyOf(rows)
		if err != nil {
			return 0, err
		}
		total = fixed + shrunk // Not more than the maximum.
	}
	return total, nil
}

// monthlyOf adds up what rows take in a month, besides what is settled.
func (p *planner) monthlyOf(rows []*planRow) (int64, error) {
	total := int64(0)
	for _, row := range rows {
		monthly, err := p.rowMonthly(*row)
		if err != nil {
			return 0, err
		}
		if total, err = money.Add(total, monthly-row.settled); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// write puts the rows into the proposal, and what saving them changes into its plan.
func (p *planner) write(out *Proposal) {
	for _, row := range p.rows {
		out.Rows = append(out.Rows, row.ProposalRow)
		switch {
		case !row.New && row.Amount != row.Current:
			out.Plan.Changes = append(out.Plan.Changes, Change{ID: row.ID, Stamp: row.stamp, Amount: row.Amount})
		case row.New && row.Included && row.Amount.IsPositive():
			out.Plan.New = append(out.Plan.New, Draft{ID: kernel.NewID(), Name: row.Name, OwnerID: Shared, CategoryIDs: []string{row.ID}, Period: Monthly, Amount: row.Amount})
		}
	}
}
