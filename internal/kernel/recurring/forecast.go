// SPDX-License-Identifier: MIT

package recurring

import (
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// shown describes a forecast of the shared list as this area shows it.
func (b register) shown(f dues.Forecast) (Forecast, error) {
	out := Forecast{To: f.To, Start: f.Start, Overdrawn: f.Overdrawn, In: f.In, Out: f.Out, End: f.End,
		Days: f.Days, Low: f.Low, Tight: f.Tight, NextIncome: f.NextIncome}
	b.view = View{}
	var err error
	if out.Events, err = b.rows(f.Events, f); err != nil {
		return out, err
	}
	out.OutsideCash, err = b.rows(f.OutsideCash, dues.Forecast{})
	return out, err
}
