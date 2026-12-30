// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

func TestBillsStartsDaysCapitalizedAndNeverSaysBooked(t *testing.T) {
	re := regexp.MustCompile(`(?i)\bbook(ed)?\b`)
	for key, msg := range page.Copy.Messages {
		if re.MatchString(msg) {
			t.Errorf("%s contains book/booked: %q", key, msg)
		}
	}
	for key, p := range page.Copy.Plurals {
		if re.MatchString(p.One) {
			t.Errorf("%s (one) contains book/booked: %q", key, p.One)
		}
		if re.MatchString(p.Other) {
			t.Errorf("%s (other) contains book/booked: %q", key, p.Other)
		}
	}

	t.Run("paying since and finding payments capitalize day", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "paid-power", AccountID: "checking", Date: today, Desc: "City Power", Amount: usd(-96_00),
		})
		rev := recurring.Review{
			Count: 1,
			Found: []recurring.Found{{
				Signature: "sig-yday", Name: "Beacon Bank", Certainty: recurring.Likely,
				Amount: usd(9_50), Low: usd(9_50), High: usd(9_50),
				Rhythm: "monthly", Cadence: domain.CadenceMonthly, Day: 17, Count: 3,
				AccountID: "checking", First: day(1, 17), Last: today.AddDate(0, 0, -1),
				Charges: []recurring.Seen{{TransactionID: "c1", Payee: "Beacon Bank", Day: today.AddDate(0, 0, -1), Amount: usd(9_50)}},
			}},
		}
		api := dupFindingsAPI{API: recurring.New(app.Kernel), rev: rev}
		s := app.Open(t, "/recurring", "/recurring?found=sig-yday", page.Page(api), page.Copy)
		s.WaitFor("finding drawer open", has(s, "Beacon Bank", "Payments"))
		if !strings.Contains(s.Text(), "Yesterday") {
			t.Fatalf("finding payment row did not capitalize Yesterday: %s", s.Text())
		}

		// Record a payment today and check "Paying since" in the bill drawer.
		s.Router().Navigate("/recurring?pay=power")
		s.Flush()
		s.WaitFor("pay form", has(s, "Record payment"))
		s.PressInDrawer("Record payment")
		s.WaitFor("recorded toast", has(s, "City Power marked as paid"))
		s.Router().Navigate("/recurring?open=power")
		s.Flush()
		s.WaitFor("details shown", has(s, "Paying since"))
		if !strings.Contains(s.Text(), "Paying sinceToday") {
			t.Fatalf("Paying since did not capitalize Today: %s", s.Text())
		}
	})
}
