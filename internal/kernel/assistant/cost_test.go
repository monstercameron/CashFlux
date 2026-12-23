// SPDX-License-Identifier: MIT

package assistant

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCostsThatAreNotKnown(t *testing.T) {
	if costOf(5, false) != (Cost{}) || costOf(0, true) != (Cost{Amount: money.Zero("USD"), Known: true}) {
		t.Error("nothing costs nothing, and only a known price says so")
	}
}
