// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// reads is the drawer in one line, or the page when nothing is open.
func (s *livedScreen) reads() string { return oneLine(drawerOf(s.said())) }

// matching opens the matching of Ana Checking and goes to its second step.
func matching(t *testing.T, c *lived, day, balance string) *livedScreen {
	t.Helper()
	s := c.open(t, "/accounts?match=chk", "en")
	s.fill("Last day", day)
	s.fill("Balance on that day", balance)
	s.press("button", "Next")
	return s
}

// The payment to Dr Weiss is corrected from $187.41 to $200 in another window while the list to tick is open.
// "Money out" beside the list follows, and so does the row to tick.
func TestTheRowToTickFollowsACorrection(t *testing.T) {
	c := atNoon(t)
	s := matching(t, c, "2026-03-18", "10,700.00")
	mustSay(t, "the list before", s.reads(), "−$187.41")
	other := c.open(t, "/transactions?edit=med", "en")
	other.fill("Amount", "200")
	other.press("button", "Save changes")
	s.settle()
	mustSay(t, "how the month adds up", s.reads(), "Money out | $200.00")
	mustSay(t, "the list to tick", s.reads(), "Dr WeissMar 16 | −$200.00")
	mustNotSay(t, "the list to tick", s.reads(), "−$187.41")
}

// Everything up to Feb 28 is cleared, so nothing is there to tick for a statement of that day. The payments of March
// are not in the list, as the words beside it say.
func TestTheListToTickEndsWithTheStatement(t *testing.T) {
	c := atNoon(t)
	s := matching(t, c, "2026-02-28", "10,000")
	mustNotSay(t, "a statement of Feb 28", s.reads(), "Acme PayrollMar 2")
	mustNotSay(t, "a statement of Feb 28", s.reads(), "Dr WeissMar 16")
}

// An address with an alert that there is not opens a drawer that says so, below a title in words.
func TestAnAlertThatIsNotThere(t *testing.T) {
	c := atNoon(t)
	said := c.open(t, "/settings?view=alerts&open=low_balance", "en").reads()
	mustSay(t, "the drawer", said, "This no longer exists")
	mustNotSay(t, "the drawer", said, "web.settings")
}

// "Move money to Groceries" is open. In another window a payment for groceries goes from $272.49 to $300, so the
// budget is $70.75 over and no longer $43.24. The drawer does not go on saying that $43.24 covers everything.
func TestMovingMoneyKnowsWhatIsMissing(t *testing.T) {
	c := atNoon(t)
	s := c.open(t, "/budgets?cover=b-groc", "en")
	mustSay(t, "the drawer before", s.reads(), "Groceries is $43.24 over.")
	other := c.open(t, "/transactions?edit=groc1-2603", "en")
	other.fill("Amount", "300")
	other.press("button", "Save changes")
	s.settle()
	mustSay(t, "a new drawer", oneLine(drawerOf(c.open(t, "/budgets?cover=b-groc", "en").said())), "Groceries is $70.75 over.")
	mustNotSay(t, "the open drawer", s.reads(), "Groceries is $43.24 over.")
	mustNotSay(t, "the open drawer", s.reads(), "All covered. $43.24 moves now.")
}

// The first month of the books is gone when nothing is in it any more, and an Undo brings it back into the drawer that
// is open on it.
func TestAMonthOfAReportComesBackWithAnUndo(t *testing.T) {
	c := followed(t, nil)
	s := c.open(t, "/reports?months=all&open=2025-09", "en")
	was := s.said()
	emptied := must[kernel.Receipt](t)(c.host.Kernel.Do(t.Context(), kernel.Command{Name: "test.empty", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		all, err := kernel.List(tx, kernel.Transactions)
		for _, one := range all {
			if err == nil && one.Date.Before(dayOf(2025, 10, 1)) {
				_, err = kernel.Delete(tx, kernel.Transactions, one.ID)
			}
		}
		return err
	}}))
	s.settle()
	mustSay(t, "the drawer of an empty month", s.reads(), "This no longer exists")
	must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), emptied))
	if s.settle(); s.said() != was {
		t.Errorf("after the Undo:\n%s", differs(s.said(), was))
	}
}
