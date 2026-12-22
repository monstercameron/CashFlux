// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/cancelwatch"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// warnDays is how far ahead an account that runs short is reported, as on Accounts.
const warnDays = 30

// opening answers whether the money reaches.
func (b records) opening(f dues.Forecast) (Opening, error) {
	out := Opening{Case: CaseEnough, Until: f.To, Low: f.Low, LowAfter: f.Largest(f.Low.Day), Keep: b.Keep}
	for _, d := range slices.Concat(f.Events, f.OutsideCash) {
		if d.State == Overdue {
			out.Late++
		}
	}
	out.Missing = slices.Concat(f.Start.Missing, f.Overdrawn.Missing, f.In.Missing, f.Out.Missing)
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	switch {
	case len(b.CashAccounts()) == 0:
		out.Case = CaseNoCash
	case f.Tight == RunsOut:
		out.Case = CaseRunsOut
		short := f.Days[slices.IndexFunc(f.Days, func(d Balance) bool { return d.Amount.IsNegative() })]
		amount, err := short.Amount.NegChecked()
		if err != nil {
			return out, err
		}
		out.Short, out.ShortAfter = Balance{Day: short.Day, Amount: amount}, f.Largest(short.Day)
	case f.Tight == BelowKeep:
		out.Case = CaseUnderKeep
	case len(f.Events)+len(f.OutsideCash) == 0:
		out.Case = CaseNothingDue
	case f.Tight == Tight:
		out.Case = CaseTight
	}
	return out, nil
}

// needs lists the accounts that run short, the soonest first, and then what still charges although it
// was cancelled.
func (b records) needs(r kernel.Reader) ([]Need, error) {
	var out []Need
	for _, account := range b.CashAccounts() {
		short, found, err := b.RunsShort(account.ID, b.Today.AddDate(0, 0, warnDays))
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, Need{Kind: AccountShort, ID: short.AccountID, Name: short.Account, Cause: short.Cause,
				Amount: kernel.Total{Amount: short.Amount}, Day: short.Day})
		}
	}
	slices.SortStableFunc(out, func(a, b Need) int { return a.Day.Compare(b.Day) })
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return nil, err
	}
	charging, err := b.charging(cancelled)
	if err != nil {
		return nil, err
	}
	for _, c := range charging {
		out = append(out, Need{Kind: ChargingAgain, ID: b.idOf(c.Name), Name: c.Name, Amount: c.Total, Day: c.CancelledOn})
	}
	return out, nil
}

// idOf returns the item with a name, empty when there is none.
func (b records) idOf(name string) string {
	for _, item := range b.Items {
		if cancelwatch.SameName(item.Label, name) {
			return item.ID
		}
	}
	return ""
}
