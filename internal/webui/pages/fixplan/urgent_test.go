// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package fixplan_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What cannot wait comes before the first step, with its amounts and links, and the step stays where it was.
func TestWhatCannotWaitComesFirst(t *testing.T) {
	usd := func(cents int64) money.Money { return money.New(cents, "USD") }
	december := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }
	joint := fixplan.Overdrawn{AccountID: "joint", Name: "Joint Checking", By: usd(1_820_00)}
	gym := fixplan.Late{BillID: "recurring:gym", Name: "Gym", Day: december(3), Amount: usd(45_00)}
	loan := fixplan.Late{BillID: "loan", ToDebt: true, DebtID: "loan", Name: "Car loan", Day: december(5), Amount: usd(320_50)}
	car := fixplan.Late{BillID: "recurring:car", Name: "Car insurance", Day: december(20), Amount: usd(460_00)}
	page := func(canEdit bool, total kernel.Total, overdrawn []fixplan.Overdrawn, late ...fixplan.Late) fixplan.API {
		return with(func(p *fixplan.Page) {
			p.CanEdit, p.Overdrawn, p.Late, p.LateTotal = canEdit, overdrawn, late, total
		})
	}
	some := kernel.Total{Amount: usd(365_50)}

	s := open(t, page(true, some, []fixplan.Overdrawn{joint}, gym, loan), "/plan")
	s.WaitFor("each by itself", has(s, "First settle what cannot wait. After that, step 3 is next: Pay off expensive debt."))
	s.WaitFor("the amounts", has(s, "Joint Checking is overdrawn by $1,820."))
	s.WaitFor("a bill", has(s, "Gym of $45 was due Dec 3."))
	s.WaitFor("a debt", has(s, "$320.50 on Car loan was due Dec 5."))
	link(t, s, "Move money: Joint Checking", "/accounts?open=transfer&to=joint&amount=1820.00")
	link(t, s, "Record payment: Gym", "/recurring?pay=recurring%3Agym&due=2026-12-03")
	link(t, s, "Pay: Car loan", "/accounts?open=transfer&to=loan&amount=320.50")

	s = open(t, page(true, kernel.Total{Amount: usd(825_50)}, []fixplan.Overdrawn{joint}, gym, loan, car), "/plan")
	s.WaitFor("the bills in one line", has(s, "3 bills are late, $825.50 together: Gym, Car loan, Car insurance."))
	link(t, s, "See bills", "/recurring")

	s = open(t, page(true, kernel.Total{Amount: usd(45_00), Missing: []string{"GBP"}}, []fixplan.Overdrawn{joint}, gym, loan, car), "/plan")
	s.WaitFor("no sum that leaves something out", has(s, "3 bills are late: Gym, Car loan, Car insurance."))

	var many []fixplan.Overdrawn
	for i := range 4 {
		many = append(many, fixplan.Overdrawn{AccountID: fmt.Sprint("a", i), Name: fmt.Sprint("Account ", i), By: usd(10_00)})
	}
	s = open(t, page(true, some, many, gym, loan), "/plan")
	s.WaitFor("the late bills are never cut off", has(s, "2 bills are late, $365.50 together: Gym, Car loan."))
	link(t, s, "2 more accounts are overdrawn", "/accounts")

	s = open(t, page(false, some, []fixplan.Overdrawn{joint}, gym), "/plan")
	s.WaitFor("somebody who only looks", has(s, "Joint Checking is overdrawn by $1,820."))
	link(t, s, "Open: Joint Checking", "/accounts?open=joint")
	link(t, s, "Open: Gym", "/recurring?open=recurring%3Agym")

	s = open(t, page(true, kernel.Total{Amount: usd(0)}, nil), "/plan")
	s.WaitFor("nothing is urgent", has(s, "Pay off"))
	if strings.Contains(s.Text(), "cannot wait") {
		t.Errorf("nothing is urgent, and the page says: %s", s.Text())
	}
}
