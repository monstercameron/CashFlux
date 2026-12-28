// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package debt_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

// The row and the drawer said "by Dec 5" long after that day, and nothing said that the payment is late.
func TestALatePayment(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) {
		row := &p.Planned.Rows[0]
		row.Next.Day = p.Today.AddDate(0, 0, -9)
		late := debt.Late{BillID: "recurring:card", DebtID: row.AccountID, Name: "Card payment", Day: row.Next.Day, Amount: usd(290_00)}
		row.Late, p.Late = []debt.Late{late}, []debt.Late{late}
		p.Answer.Next = row.Next
	}
	s := b.open(t, "/debt")
	says(t, s, "Card payment of $290 was due Dec 13.", "Late: $290 was due Dec 13", "Next, pay $290 on Sapphire Card, due since Dec 13, and the minimum on the others.")
	if strings.Contains(s.Text(), "by Dec 13") || strings.Contains(s.Text(), "Pay $290, due since") {
		t.Errorf("asks for it by a day that has passed, or twice on one row: %s", s.Text())
	}
	if href, _ := s.Find("link", "Record payment: Card payment").Attr("href"); href != "/recurring?pay=recurring%3Acard&due=2026-12-13" {
		t.Errorf("Record payment goes to %q", href)
	}
	b.app.Identity.Become(domain.RoleViewer)
	s = b.open(t, "/debt")
	says(t, s, "Card payment of $290 was due Dec 13.")
	if href, _ := s.Find("link", "Open: Card payment").Attr("href"); href != "/recurring?open=recurring%3Acard" {
		t.Errorf("Open goes to %q", href)
	}
}

// A payment that can still be booked, or of which a part came in, is not late. It is not asked for by a day that has
// passed either.
func TestAPaymentWhoseDayHasPassed(t *testing.T) {
	b := household(t)
	b.change = func(p *debt.Page) { p.Planned.Rows[0].Next.Day = p.Today.AddDate(0, 0, -2) }
	s := b.open(t, "/debt")
	says(t, s, "Pay $290, due since Dec 20")
	if strings.Contains(s.Text(), "Late:") {
		t.Error("says that it is late")
	}
}
