// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package budgets_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestDrawerSeparatesSetAsideBillsAndExplainsFreedLanding(t *testing.T) {
	t.Run("paid set-aside bill explains freed amount and does not say Today under Still to pay", func(t *testing.T) {
		app, api := household(t)
		due := date(time.March, 18) // kerneltest.Now
		kerneltest.Seed(t, app.Fixture, kernel.Recurring,
			domain.Recurring{
				ID: "club", Label: "Warehouse club", CategoryID: "food", AccountID: "checking",
				Amount: usd(-60000), Cadence: domain.CadenceYearly, SmoothIntoBudgets: true,
				NextDue: due.AddDate(1, 0, 0),
			},
			domain.Recurring{
				ID: "box", Label: "Farm box", CategoryID: "food", AccountID: "checking",
				Amount: usd(-4000), Cadence: domain.CadenceMonthly, NextDue: date(time.March, 25),
			},
		)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{
			ID: "pay-club", Date: due, Payee: "Warehouse club", CategoryID: "food", AccountID: "checking", Amount: usd(-30000),
		})
		kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.BillLink("club", due, "pay-club", due))

		s := open(t, app, api, "/budgets?month=2026-03&open=food")
		s.WaitFor("landing explanation", has(s, "Warehouse club: $600 was set aside, $300 of it is free again."))
		var headings []string
		for _, h := range s.QueryAll("[role=dialog] h3") {
			headings = append(headings, strings.TrimSpace(h.Text()))
		}
		joined := strings.Join(headings, "|")
		if !strings.Contains(joined, "Still to pay") || !strings.Contains(joined, "Set aside this month") {
			t.Fatalf("headings = %v, want both Still to pay and Set aside this month", headings)
		}
		// Find the Still to pay table/section and ensure neither Warehouse club nor Today appears there.
		dialog := s.Text()
		stillIdx := strings.Index(dialog, "Still to pay")
		asideIdx := strings.Index(dialog, "Set aside this month")
		if stillIdx < 0 || asideIdx < 0 || stillIdx >= asideIdx {
			t.Fatalf("expected Still to pay before Set aside this month in: %s", dialog)
		}
		stillSection := dialog[stillIdx:asideIdx]
		if strings.Contains(stillSection, "Warehouse club") || strings.Contains(stillSection, "Today") {
			t.Errorf("Still to pay section should not list paid set-aside bill or Today: %q", stillSection)
		}
		asideSection := dialog[asideIdx:]
		if !strings.Contains(asideSection, "Warehouse club") {
			t.Errorf("Set aside this month section missing Warehouse club: %q", asideSection)
		}
		if strings.Contains(asideSection, "Today") {
			t.Errorf("Set aside this month should not label already-paid bill as Today: %q", asideSection)
		}
	})

	t.Run("paused set-aside bill explains pause in Spanish", func(t *testing.T) {
		texts, err := language.Read("es")
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{
			"web.budgets.open.setAsideMonth":   "Apartado este mes",
			"web.budgets.open.setAsidePeriod":  "Apartado en este periodo",
			"web.budgets.open.freed.paused":    "{bill} está en pausa: los {amount} apartados vuelven a estar libres.",
			"web.budgets.open.freed.cancelled": "{bill} se canceló: los {amount} apartados vuelven a estar libres.",
			"web.budgets.open.freed.removed":   "{bill} se eliminó: los {amount} apartados vuelven a estar libres.",
			"web.budgets.open.landed.less":     "{bill}: se apartaron {setAside} y {free} vuelven a estar libres.",
			"web.budgets.open.landed.more":     "{bill}: se apartaron {setAside}; {extra} más cuentan como gastados.",
			"web.budgets.open.landed.paid":     "{bill}: se pagaron {setAside} con lo apartado.",
		} {
			if got := texts.Messages[key]; got != want {
				t.Errorf("es %s = %q, want %q", key, got, want)
			}
		}
		_ = design.SetLanguage
	})
}
