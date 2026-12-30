// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// A payment that is matched to two due dates of a bill has a line for each, and Unlink takes away its own.
func TestUnlinkIsAboutOneDay(t *testing.T) {
	app := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", Amount: usd(-25_50), Cadence: domain.CadenceWeekly, NextDue: march(19), AccountID: "checking"})
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.BillLink("gym", march(5), "paint", kerneltest.Now), domain.BillLink("gym", march(12), "paint", kerneltest.Now))
	s := real(t, app, "/transactions?open=paint")
	s.WaitFor("both due dates", has(s, "Mar 5", "Mar 12", "Unlink"))
	buttons := func() (out int) {
		for _, b := range s.QueryAll(`[role="dialog"] li button`) {
			if b.Text() == "Unlink" {
				out++
			}
		}
		return out
	}
	if n := buttons(); n != 2 {
		t.Fatalf("%d lines can be unlinked, want 2", n)
	}
	for _, b := range s.QueryAll(`[role="dialog"] li button`) {
		if b.Text() == "Unlink" {
			s.User.Click(b)
			break
		}
	}
	s.WaitFor("the message", has(s, "Unlinked"))
	s.WaitFor("one line less", func() bool { return buttons() == 1 })
	var left []string
	for _, link := range kerneltest.All(t, app.Fixture, kernel.TxnLinks) {
		left = append(left, link.ID)
	}
	if !slices.Equal(left, []string{"billmatch-gym|2026-03-12"}) {
		t.Errorf("left are %v", left)
	}
}
