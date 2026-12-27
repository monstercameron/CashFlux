// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

func TestPayAddressForSettledDueShowsBillNotNextMonthForm(t *testing.T) {
	// Report R7-specialist-9-1 scenario: gym $50 due Dec 3, today Dec 27.
	app := household(t, 2_380_00, domain.Recurring{
		ID: "rec-gym", Label: "Gym", Amount: usd(-50_00), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC), AccountID: "checking",
	})
	app.Clock.Set(time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC))

	// 1. Record payment for Dec 3, then press Back: closing replaced the pay entry so Back stays
	// on /recurring without reopening the form or offering Jan 3.
	s := open(t, app, "/recurring?pay=recurring%3Arec-gym&due=2026-12-03")
	s.WaitFor("pay form open", has(s, "$50 was expected, due Dec 3."))
	s.Press("button", "Record payment")
	s.WaitFor("paid toast", has(s, "Gym marked as paid"))
	if rows := kerneltest.All(t, app.Fixture, kernel.Transactions); len(rows) != 1 {
		t.Fatalf("expected 1 booked transaction, got %+v", rows)
	}

	s.Router().Back()
	s.Flush()
	if len(s.QueryAll(`[role="dialog"]`)) != 0 {
		t.Fatalf("Back after Record payment reopened a drawer: %s", s.Text())
	}
	if strings.Contains(s.Text(), "is expected, due Jan 3") || strings.Contains(s.Text(), "Add it to your transactions") {
		t.Fatalf("Back after Record payment offered next month's form: %s", s.Text())
	}

	// 2. Bookmark / revisiting the settled due address shows the bill and no form.
	s.Router().Navigate("/recurring?pay=recurring%3Arec-gym&due=2026-12-03")
	s.Flush()
	s.WaitFor("bill shown for settled due", has(s, "Gym is $50 every month."))
	if strings.Contains(s.Text(), "is expected, due Jan 3") || strings.Contains(s.Text(), "Add it to your transactions") {
		t.Fatalf("settled due address offered next month's form: %s", s.Text())
	}

	b := open(t, app, "/recurring?pay=recurring%3Arec-gym&due=2026-12-03")
	b.WaitFor("bill shown for bookmark", has(b, "Gym is $50 every month."))
	if strings.Contains(b.Text(), "is expected, due Jan 3") || strings.Contains(b.Text(), "Add it to your transactions") {
		t.Fatalf("bookmark to paid due offered next month's form: %s", b.Text())
	}

	// 3. Undo reopens Dec 3: now the same address offers Dec 3 again (not Jan 3).
	s.Press("button", "Undo")
	s.WaitFor("form reopens for Dec 3 after Undo", has(s, "$50 was expected, due Dec 3."))
	if rows := kerneltest.All(t, app.Fixture, kernel.Transactions); len(rows) != 0 {
		t.Fatalf("expected 0 transactions after Undo, got %+v", rows)
	}

	// 4. Another window pays Dec 3 while this window has the form open:
	// the form closes into the bill view instead of flipping to Jan 3.
	if _, err := recurring.New(app.Kernel).Pay(t.Context(), recurring.Payment{
		ID: "rec-gym", Due: time.Date(2026, time.December, 3, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	s.WaitFor("bill shown after other window pays", has(s, "Gym is $50 every month."))
	if strings.Contains(s.Text(), "is expected, due Jan 3") || strings.Contains(s.Text(), "Add it to your transactions") {
		t.Fatalf("other window paying switched this window to next month's form: %s", s.Text())
	}
	if rows := kerneltest.All(t, app.Fixture, kernel.Transactions); len(rows) != 1 {
		t.Fatalf("expected still 1 transaction, got %+v", rows)
	}
}
