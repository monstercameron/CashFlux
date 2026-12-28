// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package documents_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// The review names the payment that was pending, a person says that it is the same one, and nothing is booked twice.
func TestAPendingPaymentThatGotAnotherAmount(t *testing.T) {
	f, s := tookBack(t, pending, "2026-07-06,HOTEL,-104.00,Completed\n")
	shows(s, "Same as HOTEL, with another amount?")
	s.Press("button", "Next question")
	shows(s, "HOTEL, −$90, Jul 6, came with an earlier file, and this one does not have it any more. Is this the same payment, with its final amount?")
	s.Press("button", "Same payment")
	shows(s, "1 payment that is already here gets another amount.")
	s.Press("button", "Already here 1")
	shows(s, "It had −$90 before")
	s.Press("button", "Finish")
	s.WaitFor("the final amount", func() bool {
		return slices.ContainsFunc(kerneltest.All(t, f.Fixture, kernel.Transactions), func(p domain.Transaction) bool { return p.Amount.Amount == -104_00 })
	})
	if got := booked(t, f); got != 2 {
		t.Fatalf("%d transactions, not 2", got)
	}
}

// A payment that was pending and is in the next file under no amount is named, with the way to it.
func TestAPendingPaymentThatIsGoneIsNamed(t *testing.T) {
	_, s := tookBack(t, pending, "2026-07-05,TAXI,-9.00,Completed\n2026-07-07,TAXI,-9.00,Completed\n")
	shows(s, "HOTEL, −$90, Jul 6, was pending, and this file does not have it any more.")
	s.Find("link", "Look at HOTEL")
}
