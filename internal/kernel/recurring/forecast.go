// SPDX-License-Identifier: MIT

package recurring

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

// forecast plays everything that is known to come up to a day against the cash there is.
func (b records) forecast(to time.Time) (Forecast, error) {
	f, err := b.Forecast(to)
	return b.shown(f), err
}

func (b records) shown(f dues.Forecast) Forecast {
	return Forecast{To: f.To, Start: f.Start, Overdrawn: f.Overdrawn, In: f.In, Out: f.Out, End: f.End, Events: b.ours(f.Events),
		OutsideCash: b.ours(f.OutsideCash), Days: f.Days, Low: f.Low, Tight: f.Tight, NextIncome: f.NextIncome}
}
