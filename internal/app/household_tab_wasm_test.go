// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestHouseholdTabRendersHeroCardsAndControls(t *testing.T) {
	var managedMembers bool
	var pickedMethod string

	fixture := render.New(t)
	defer fixture.Cleanup()
	fixture.Render(Body(uic.CreateElement(func() uic.Node {
		return settingsHouseholdPane(settingsLeftProps{
			MemberChips: []uic.Node{
				memberChip(domain.Member{ID: "m1", Name: "Marcus Hartley", Color: "#7c83ff"}),
				memberChip(domain.Member{ID: "m2", Name: "Priya Hartley", Color: "#54b884"}),
			},
			MemberCount:        2,
			DefaultAccountName: "Everyday Checking",
			OnManageMembers:    func() { managedMembers = true },
			Base:               "USD",
			CurMethod:          budgeting.MethodSimple,
			OnMethodSelect:     func(v string) { pickedMethod = v },
			ScreenToggles: []uic.Node{
				ui.ToggleRow(ui.ToggleRowProps{Label: "Show Accounts", On: true}),
				ui.ToggleRow(ui.ToggleRowProps{Label: "Show Budgets", On: false}),
			},
			VisibleScreensCount: 1,
			TotalScreensCount:   2,
			FXRows: []uic.Node{
				uic.CreateElement(fxRateRow, fxRateRowProps{
					Code: "EUR", Base: "USD", Rate: currency.Quote(1.08), AsOf: "Nov 28, 2026", Stale: true,
				}),
			},
			FXConfiguredCount: 1,
			FXStaleCount:      1,
		})
	})))
	fixture.Stabilize()

	text := fixture.Text()
	for _, want := range []string{
		uistate.T("household1.title"),
		uistate.T("household1.peopleCardTitle"),
		uistate.T("household1.currencyCardTitle"),
		uistate.T("household1.screensCardTitle"),
		uistate.T("household1.fxCardTitle"),
		"Marcus Hartley",
		"Priya Hartley",
		"Everyday Checking",
		"1 of 2 screens",
		"EUR",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Household tab omitted %q: %q", want, text)
		}
	}

	if findAppTestID(fixture, "section", "household-status-card") == nil {
		t.Fatal("household-status-card StatusHero is missing")
	}
	if findAppTestID(fixture, "div", "household-summary-pipeline") == nil {
		t.Fatal("household-summary-pipeline is missing")
	}
	if findAppTestID(fixture, "span", "fx-inverse") == nil {
		t.Fatal("fx-inverse hint is missing")
	}
	if findAppTestID(fixture, "span", "fx-asof") == nil {
		t.Fatal("fx-asof hint is missing")
	}
	if findAppTestID(fixture, "span", "fx-stale") == nil {
		t.Fatal("fx-stale badge is missing")
	}

	manageBtn := findAppTestID(fixture, "button", "household-manage-members")
	if manageBtn == nil {
		t.Fatal("household-manage-members button is missing")
	}
	manageBtn.Click()
	if !managedMembers {
		t.Fatal("clicking Manage members button did not invoke OnManageMembers")
	}

	for _, btn := range fixture.AllByTag("button") {
		if btn.Attr("role") == "radio" && strings.TrimSpace(btn.Text()) == uistate.T("household1.methodZeroShort") {
			btn.Click()
			break
		}
	}
	if pickedMethod != string(budgeting.MethodZeroBased) {
		t.Fatalf("budget method callback = %q, want %q", pickedMethod, budgeting.MethodZeroBased)
	}
}
