// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// longMatch opens a match with n transactions, of which the first are ticked.
func longMatch(t *testing.T, n, ticked int) (*webuitest.Screen, func() int) {
	t.Helper()
	app, api := household(t, checking())
	rows, ids := make([]domain.Transaction, n), make([]string, n)
	for i := range rows {
		ids[i] = fmt.Sprintf("t%05d", i)
		rows[i] = domain.Transaction{ID: ids[i], AccountID: "checking", Date: app.Today(), Payee: "Shop", Amount: money.New(-1_00, "USD")}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, rows...)
	if _, err := api.KeepStatement(t.Context(), "checking", accounts.Statement{Balance: new(money.New(5_00, "USD")), Day: app.Today()}); err != nil {
		t.Fatal(err)
	}
	if ticked > 0 {
		if _, err := api.SetCleared(t.Context(), "checking", true, ids[:ticked]...); err != nil {
			t.Fatal(err)
		}
	}
	return open(t, app, api, "/accounts?match=checking"), func() int {
		now, err := api.Reconciliation(t.Context(), "checking", nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(now.Ticked)
	}
}

func shows(s *webuitest.Screen, lines int) func() bool {
	return func() bool { return len(s.QueryAll(`#ticks [role="option"]`)) == lines }
}

// The first match of an old account can have thousands of transactions, which cannot all be drawn before a tap is answered.
func TestALongStatementComesInParts(t *testing.T) {
	s, _ := longMatch(t, 230, 0)
	s.WaitFor("the first part", shows(s, 100))
	s.Press("button", "Show 100 more")
	s.WaitFor("the second part", shows(s, 200))
	s.Press("button", "Show 30 more")
	s.WaitFor("all of it", shows(s, 230))
	if len(s.QueryAll("#ticks-more")) > 0 {
		t.Error("there is a button for more, and no more")
	}
}

// A press changes what it is on, and nothing that is not on the screen.
func TestTicksOutOfSightStay(t *testing.T) {
	s, ticked := longMatch(t, 150, 120)
	s.WaitFor("the first part", shows(s, 100))
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[3])
	s.WaitFor("one tick less", func() bool { return ticked() == 119 })
}

// Step 2 is called "Tick" and did not say what to tick.
func TestTheStatementSaysWhatToTick(t *testing.T) {
	const what = "Tick what is on the statement."
	s, _ := longMatch(t, 3, 0)
	s.WaitFor("what to do", has(s, what))
	if len(s.QueryAll(`[data-ticks] #ticks`)) != 1 {
		t.Error("the lines have no boxes")
	}
	s, _ = longMatch(t, 0, 0)
	s.WaitFor("nothing to tick", has(s, "There is nothing left to tick up to this day."))
	if has(s, what)() {
		t.Error("somebody is told to tick, and there is nothing")
	}
}

type slowClearAPI struct {
	accounts.API
	gate chan struct{}
}

func (s slowClearAPI) SetCleared(ctx context.Context, accountID string, cleared bool, ids ...string) (kernel.Receipt, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return kernel.Receipt{}, ctx.Err()
	}
	return s.API.SetCleared(ctx, accountID, cleared, ids...)
}

// Ticking and unticking rows while SetCleared is still saving updates the shown checkboxes at once
// instead of snapping back to the previously saved state.
func TestMatchTicksUpdateOptimisticallyWhileSetClearedWaits(t *testing.T) {
	app, api := household(t, checking())
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "t1", AccountID: "checking", Date: app.Today(), Payee: "Cafe", Amount: money.New(-5_00, "USD")},
		domain.Transaction{ID: "t2", AccountID: "checking", Date: app.Today(), Payee: "Bookshop", Amount: money.New(-8_00, "USD")},
	)
	if _, err := api.KeepStatement(t.Context(), "checking", accounts.Statement{Balance: new(money.New(5_00, "USD")), Day: app.Today()}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetCleared(t.Context(), "checking", true, "t1"); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	defer func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	}()
	s := open(t, app, slowClearAPI{API: api, gate: gate}, "/accounts?match=checking")
	s.WaitFor("both lines", shows(s, 2))
	optSelected := func(i int) string {
		v, _ := s.QueryAll(`#ticks [role="option"]`)[i].Attr("aria-selected")
		return v
	}
	// Row 0 is t1 (saved ticked), row 1 is t2 (saved unticked).
	if optSelected(0) != "true" || optSelected(1) != "false" {
		t.Fatalf("initial aria-selected = [%q, %q], want [true, false]", optSelected(0), optSelected(1))
	}
	// Untick t1 while SetCleared is blocked: must stay unticked optimistically.
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[0])
	s.WaitFor("t1 optimistically unticked", func() bool { return optSelected(0) == "false" })
	// Tick t2 while SetCleared is still blocked: must show ticked optimistically.
	s.User.Click(s.QueryAll(`#ticks [role="option"]`)[1])
	s.WaitFor("t2 optimistically ticked", func() bool { return optSelected(1) == "true" })

	close(gate)
	s.WaitFor("persisted ticks", func() bool {
		now, err := api.Reconciliation(t.Context(), "checking", nil)
		return err == nil && len(now.Ticked) == 1 && now.Ticked[0].ID == "t2"
	})
}
