// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Pay filled in a mortgage payment without the taxes and insurance in it.
func TestPayFillsInTheTaxesToo(t *testing.T) {
	next := debt.Next{AccountID: "home", Amount: money.New(1_300_00, "USD"), Includes: money.New(200_00, "USD")}
	if got := payHref(next); got != "/accounts?open=transfer&to=home&amount=1500.00" {
		t.Errorf("Pay opens %s", got)
	}
}
