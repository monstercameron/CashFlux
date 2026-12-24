// SPDX-License-Identifier: MIT

package afford

// Result is the answer in the form the assistant and the old planning screen read. It goes when both
// ask through Ask.
type Result struct {
	Affordable       bool
	ProjectedBalance int64 // before what is kept
	Available        int64 // after it
	Shortfall        int64 // what is missing when it does not fit
	MonthsNeeded     int   // 0 when it fits now, Never when it never does
}

// CanAffordChecked asks without goals. A month before today means now.
func CanAffordChecked(amount, start, monthlyNet int64, months int, reserved int64) (Result, error) {
	a, err := Ask(Question{Price: amount, Now: start, Usual: monthlyNet, Keep: reserved, Months: max(months, 0)})
	if err != nil {
		return Result{}, err
	}
	r := Result{Affordable: a.Fits, ProjectedBalance: a.Now + a.Usual, Available: a.Have, MonthsNeeded: a.First}
	if !a.Fits {
		r.Shortfall = -a.Left
	}
	return r, nil
}

// CanAfford is CanAffordChecked for callers that have nowhere to put an error. What cannot be worked
// out does not fit.
func CanAfford(amount, start, monthlyNet int64, months int, reserved int64) Result {
	r, err := CanAffordChecked(amount, start, monthlyNet, months, reserved)
	if err != nil {
		return Result{MonthsNeeded: Never}
	}
	return r
}
