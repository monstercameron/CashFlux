// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// QuickAddBudgetImpact renders the entry-time budget-impact caption (TX17): a
// single t-caption line answering "what does this entry do to my money?" while
// Quick-Add is being filled.
//
//   - categoryID / amountMinor are the in-progress entry. amountMinor is the
//     unsigned magnitude the user typed (Quick-Add applies the sign on save).
//   - When categoryID has a budget THIS period, the line leads with what the
//     entry leaves in that budget ("leaves $142 in Dining this month"). The tone
//     shifts to a warning when the entry would push the budget over its limit.
//   - It always shows safe-to-spend, read from the same live engine surface the
//     dashboard uses (safe_to_spend molecule).
//   - It renders nothing until a category is chosen and a non-zero amount typed —
//     the two inputs the caption needs. The budget clause is omitted when the
//     category has no budget (safe-to-spend still shows).
//
// The caption is advisory only; the actual over-budget "cover" moment (TX14) is
// posted by the save path, not here.
func QuickAddBudgetImpact(app *appstate.App, categoryID string, amountMinor int64) uic.Node {
	return QuickAddBudgetImpactWithContext(app, categoryID, amountMinor, "", "")
}

// QuickAddBudgetImpactWithContext renders the entry-time budget-impact caption
// using the selected account currency (#153), the draft date's budget period
// (#154), and effective rollover/adjusted budget availability (#152).
func QuickAddBudgetImpactWithContext(app *appstate.App, categoryID string, amountMinor int64, accountCurrency, dateStr string) uic.Node {
	if app == nil || categoryID == "" || amountMinor <= 0 {
		return Fragment()
	}

	now := time.Now()
	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	entryCur := accountCurrency
	if entryCur == "" {
		entryCur = base
	}
	entryDate := now
	if parsed, err := dateutil.ParseDate(dateStr); err == nil && !parsed.IsZero() {
		entryDate = parsed
	}
	rates := settings.RatesIn(base)
	weekStart := uistate.LoadPrefs().WeekStartWeekday()

	impact := budgetview.PreviewEntryBudgetImpact(budgetview.EntryBudgetImpactInput{
		Budgets:         app.Budgets(),
		Categories:      app.Categories(),
		Recurring:       app.Recurring(),
		Ledger:          budgetLedgerForApp(app),
		Rates:           rates,
		Base:            base,
		WeekStart:       weekStart,
		HouseholdMethod: settings.BudgetMethod(),
		CategoryID:      categoryID,
		EntryAmount:     money.New(amountMinor, entryCur),
		EntryDate:       entryDate,
		Now:             now,
	})

	// Safe-to-spend from the live engine surface (major-unit float → minor units),
	// formatted like every other money figure (symbol + thousands grouping).
	vars := liveEngineVars(app)
	stsMinor := int64(vars["safe_to_spend"]*100 + 0.5)
	if vars["safe_to_spend"] < 0 {
		stsMinor = int64(vars["safe_to_spend"]*100 - 0.5)
	}
	stsText := fmtMoney(money.New(stsMinor, base))

	var line string
	warn := false
	if impact.Found {
		switch {
		case impact.Unavailable:
			line = fmt.Sprintf("Exchange rate unavailable to estimate %s (%s). %s", impact.BudgetName, impact.PeriodLabel, uistate.T("txImpact.safeOnly", stsText))
		case impact.Over:
			warn = true
			if impact.IsCurrentPeriod {
				line = uistate.T("txImpact.overBudget", impact.BudgetName, fmtMoney(money.New(absCents(impact.LeaveMinor), impact.Currency)), stsText)
			} else {
				line = fmt.Sprintf("Pushes %s %s over for %s. %s", impact.BudgetName, fmtMoney(money.New(absCents(impact.LeaveMinor), impact.Currency)), impact.PeriodLabel, uistate.T("txImpact.safeOnly", stsText))
			}
		default:
			if impact.IsCurrentPeriod {
				line = uistate.T("txImpact.leaves", fmtMoney(money.New(impact.LeaveMinor, impact.Currency)), impact.BudgetName, stsText)
			} else {
				line = fmt.Sprintf("Leaves %s in %s for %s. %s", fmtMoney(money.New(impact.LeaveMinor, impact.Currency)), impact.BudgetName, impact.PeriodLabel, uistate.T("txImpact.safeOnly", stsText))
			}
		}
	} else {
		line = uistate.T("txImpact.safeOnly", stsText)
	}

	classes := []any{css.Class("t-caption", tw.TextDim)}
	if warn {
		classes = []any{css.Class("t-caption", "neg")}
	}
	return P(append(classes,
		Attr("role", "status"),
		Attr("data-testid", "qa-budget-impact"),
		Style(map[string]string{"margin-top": "var(--space-1)"}),
		line)...)
}

// absCents returns the absolute value of a minor-unit amount for display.
func absCents(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
