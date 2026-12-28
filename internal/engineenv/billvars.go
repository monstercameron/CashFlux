// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/billsched"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// BillsSmartData is the smart-schedule input the wasm layer feeds in. Empty
// Paydays means "pay cycle not configured" — the variables still exist but the
// smart figures equal the raw ones.
type BillsSmartData struct {
	Paydays         []time.Time
	IncomePerPayday int64
	MinKeepMinor    int64
	// Unavailable means the inputs needed for a trustworthy smart-bills result
	// failed validation or checked financial arithmetic. In that case the
	// derived bills_* variables are omitted rather than reported as zero.
	Unavailable bool
}

// BillsSmartVarNames are the fixed smart-bill-schedule variables addBillsSmartVars
// exposes — the schedule as referenceable figures.
var BillsSmartVarNames = []string{
	"bills_low_raw",          // projected 60-day low under the raw due dates (major units)
	"bills_check_load_raw",   // the heaviest pay period's billed total under raw dates
	"bills_check_load_smart", // …and under the pay-ahead smart schedule
	"bills_even_gain",        // how much lighter the heaviest paycheck gets (raw − smart)
	"bills_paid_ahead",       // payments the plan fronts a pay cycle ahead (CycleAhead moves)
	"bills_suggest_gain",     // the best single biller-side shift's low-point gain
}

// BillsSmartHorizonDays is the smart-schedule planning window: this month plus
// the next, so paying next month's occurrence on one of this month's paydays —
// the whole point of pay-ahead — is representable. Views that page the calendar
// further extend their own horizon; the engine variables use this fixed window.
const BillsSmartHorizonDays = 60

// addBillsSmartVars runs the billsched optimizer over the next 60 days of bill
// OCCURRENCES (every repeat of each liability minimum payment + expense
// recurring in the window, not just each bill's next due) against the
// configured pay cycle, exposing the schedule as engine variables. What was paid already is left out, and
// what is late counts today. With no
// paydays configured the raw and smart figures coincide and the gains are 0.
func addBillsSmartVars(out map[string]float64, d Data, major func(int64) float64, liquidMinor int64, liquidErr error) {
	if d.BillsSmart.Unavailable || liquidErr != nil {
		return
	}
	// Outstanding normalizes scheduled amounts with Abs. Validate its
	// source magnitudes first so MinInt64 cannot overflow before the checked
	// conversion below gets a chance to omit the family.
	if scheduledBillMagnitudeError(d.Accounts, d.Recurring) != nil {
		return
	}
	const horizonDays = BillsSmartHorizonDays
	settled := d.Settled
	if settled == nil {
		settled = func(string, time.Time) (bool, error) { return false, nil }
	}
	today := dateutil.DayStart(d.Now)
	accounts, view := d.household()
	occurrences, err := bills.Outstanding(accounts, d.Recurring, settled, d.Now, d.Now.AddDate(0, 0, horizonDays), d.Rates)
	if err != nil {
		return
	}
	occurrences = view.Of(occurrences)
	items := make([]billsched.Item, 0, len(occurrences))
	base := cmp.Or(d.Rates.Base, "USD")
	for _, b := range occurrences {
		due := b.DueDate
		if due.Before(today) {
			due = today // What is late is paid today.
		}
		amount, err := b.Amount.AbsChecked()
		if err != nil {
			return
		}
		converted, err := d.Rates.Convert(amount, base)
		if err != nil {
			return
		}
		items = append(items, billsched.Item{
			ID:      b.AccountID + "|" + b.DueDate.Format("2006-01-02") + "|" + b.Name,
			Name:    b.Name,
			Amount:  converted.Amount,
			Due:     due,
			Movable: !b.Autopay,
		})
	}
	res, err := billsched.OptimizeChecked(liquidMinor, items, d.BillsSmart.Paydays, d.BillsSmart.IncomePerPayday, d.Now, horizonDays, d.BillsSmart.MinKeepMinor)
	if err != nil {
		return
	}

	heaviest := func(loads []billsched.PeriodLoad) (most int64) {
		for _, load := range loads {
			most = max(most, load.Total)
		}
		return most
	}
	out["bills_low_raw"] = major(res.Raw.Low)
	out["bills_check_load_raw"] = major(heaviest(res.Raw.Loads))
	out["bills_check_load_smart"] = major(heaviest(res.Smart.Loads))
	out["bills_even_gain"] = major(res.EvenGainMinor)
	out["bills_paid_ahead"] = float64(len(res.AheadByID))
	out["bills_suggest_gain"] = 0
	if len(res.Suggestions) > 0 {
		out["bills_suggest_gain"] = major(res.Suggestions[0].LowGainMinor)
	}
}

func scheduledBillMagnitudeError(accounts []domain.Account, recurring []domain.Recurring) error {
	for _, a := range accounts {
		if a.Archived || a.Class != domain.ClassLiability || a.DueDayOfMonth <= 0 || a.MinPayment.Amount == 0 {
			continue
		}
		if _, err := a.MinPayment.AbsChecked(); err != nil {
			return err
		}
	}
	for _, r := range recurring {
		if r.Active() && r.Amount.IsNegative() {
			if _, err := r.Amount.AbsChecked(); err != nil {
				return err
			}
		}
	}
	return nil
}
