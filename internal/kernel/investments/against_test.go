// SPDX-License-Identifier: MIT

package investments_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAResultThatWentTheOtherWay(t *testing.T) {
	for _, c := range []struct {
		way     investments.Way
		earned  int64
		missing []string
		want    bool
	}{
		{investments.Up, -1, nil, true}, {investments.Up, 1, nil, false}, {investments.Up, 0, nil, false},
		{investments.Down, 1, nil, true}, {investments.Down, -1, nil, false}, {investments.NoCost, 1, nil, false},
		{investments.Up, -1, []string{"CHF"}, false},
	} {
		o := investments.Opening{Way: c.way}
		o.Worth.Missing = c.missing
		if got := o.Against(money.New(c.earned, "USD")); got != c.want {
			t.Errorf("%s and %d without %v: %v", c.way, c.earned, c.missing, got)
		}
	}
}
