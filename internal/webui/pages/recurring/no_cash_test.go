// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestNoCashAccountHidesSumAndExplainsNoCash(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rent", Label: "Rent", Amount: usd(-1_200_00), Cadence: domain.CadenceMonthly, NextDue: day(4, 1),
	})
	s := open(t, app, "/recurring")
	s.WaitFor("no cash answer", has(s, "Add a checking, savings or cash account to see whether there is enough."))
	if has(s, "How this adds up")() {
		t.Fatalf("CaseNoCash must not show 'How this adds up': %s", s.Text())
	}
	if has(s, "left")() {
		t.Fatalf("CaseNoCash must not show row left balance: %s", s.Text())
	}

	sSum := open(t, app, "/recurring?open=sum")
	sSum.WaitFor("no cash sum drawer", has(sSum, "Add a checking, savings or cash account to see whether there is enough."))
	if has(sSum, "In your accounts today")() {
		t.Fatalf("?open=sum with CaseNoCash must not subtract bills from $0.00: %s", sSum.Text())
	}
}
