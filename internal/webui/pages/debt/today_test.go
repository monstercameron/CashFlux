// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

func TestAPaymentForToday(t *testing.T) {
	for kind, want := range map[debt.Case]string{
		debt.Pay:    "Next, pay $290 on Sapphire Card today, and the minimum on the others.",
		debt.PayOff: "Next, pay $290 on Sapphire Card today. That pays it off.",
		debt.One:    "Next, pay $290 today.",
	} {
		t.Run(string(kind), func(t *testing.T) {
			b := household(t)
			b.change = func(p *debt.Page) {
				p.Answer.Case, p.Answer.Next.Day = kind, p.Today
				p.Planned.Rows[0].Next.Day = p.Today
			}
			s := b.open(t, "/debt")
			says(t, s, want, "Pay $290 today")
			if strings.Contains(s.Text(), "by today") {
				t.Error("says that something is to be paid by today")
			}
		})
	}
}
