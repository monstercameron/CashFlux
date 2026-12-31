// SPDX-License-Identifier: MIT

package recurring

import (
	"cmp"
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
	case !f.Known:
		out.Case, out.Missing = CaseNoCash, slices.Concat(f.Start.Missing, f.Overdrawn.Missing)
		slices.Sort(out.Missing)
		out.Missing = slices.Compact(out.Missing)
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
	if i := slices.IndexFunc(f.Events, func(d dues.Due) bool { return d.Value == nil }); i >= 0 {
		stop := f.Events[i]
		out.StopsOn, out.StopsBill, out.StopsCurrency = stop.Day, stop.Name, stop.Amount.Currency
		if out.Case != CaseNoCash && !(out.Case == CaseRunsOut && out.Short.Day.Before(stop.Day)) {
			out.Until = stop.Day
			if out.Case == CaseRunsOut {
				out.Case, out.Short, out.ShortAfter = CaseEnough, Balance{}, ""
				if low, ok := lowestBefore(f.Days, stop.Day); ok {
					out.Low, out.LowAfter = low, f.Largest(low.Day)
					switch dues.TightnessOf(f.Start.Amount.Amount-f.Overdrawn.Amount.Amount, low.Amount.Amount, b.Keep.Amount) {
					case BelowKeep:
						out.Case = CaseUnderKeep
					case Tight:
						out.Case = CaseTight
					}
				}
			}
		}
	}
	return out, nil
}

// needs lists overdrawn accounts that pay a bill (largest overdraft first), then accounts that run
// short (soonest first), and then what still charges although it was cancelled.
func (b records) needs(r kernel.Reader) ([]Need, error) {
	troubles, err := b.Troubles(b.Today.AddDate(0, 0, warnDays))
	if err != nil {
		return nil, err
	}
	var out []Need
	for _, t := range troubles {
		need := Need{Kind: AccountShort, ID: t.Account.ID, Name: t.Account.Name, Cause: t.Cause, Amount: kernel.Total{Amount: t.Amount}, Day: t.Day}
		switch {
		case t.Kind == dues.OverLimit, t.Kind == dues.Overdrawn && !t.Pays: // no bill of this page
			continue
		case t.Kind == dues.Overdrawn:
			need.Kind = AccountOverdrawn
		}
		out = append(out, need)
	}
	cancelled, err := kernel.List(r, kernel.Cancellations)
	if err != nil {
		return nil, err
	}
	charging, err := b.charging(cancelled)
	if err != nil {
		return nil, err
	}
	for _, c := range charging {
		out = append(out, Need{Kind: ChargingAgain, ID: cmp.Or(c.ItemID, b.idOf(c.Name)), Name: c.Name, Amount: c.Total, Day: c.CancelledOn})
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
