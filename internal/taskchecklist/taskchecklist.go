// SPDX-License-Identifier: MIT

// Package taskchecklist holds the ready-made checklists for recurring financial rituals, such as
// the month-end close, and works out when each step is due. Titles are copy keys; the page
// supplies the wording.
package taskchecklist

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// Template is one ready-made checklist.
type Template struct {
	// Key is the checklist's title as a copy key and its identity.
	Key string
	// Due is when the whole checklist is due.
	Due   time.Time
	Steps []Step
}

// Step is one task of a checklist.
type Step struct {
	// Key is the step's title as a copy key.
	Key string
	Due time.Time
}

type step struct {
	key    string
	before int // days before the checklist is due
}

// Templates returns every checklist as it would be added on today, a calendar day. A step that
// should already have been done is due today instead of starting out overdue.
func Templates(today time.Time) []Template {
	monthEnd := dateutil.AddMonths(dateutil.MonthStart(today), 1).AddDate(0, 0, -1)
	return []Template{
		template(today, "todo.tmplMonthEnd", monthEnd,
			step{"todo.tmplMEReconcile", 2}, step{"todo.tmplMEReview", 2}, step{"todo.tmplMEBudgets", 1},
			step{"todo.tmplMEGoals", 1}, step{"todo.tmplMEReports", 0}),
		template(today, "todo.tmplTaxPrep", today.AddDate(0, 0, 30),
			step{"todo.tmplTaxIncome", 21}, step{"todo.tmplTaxDeductible", 14}, step{"todo.tmplTaxReceipts", 14},
			step{"todo.tmplTaxDonations", 7}, step{"todo.tmplTaxExport", 0}),
		template(today, "todo.tmplQuarterly", today.AddDate(0, 0, 14),
			step{"todo.tmplQtrBalances", 10}, step{"todo.tmplQtrSubscriptions", 7}, step{"todo.tmplQtrBudgets", 3},
			step{"todo.tmplQtrGoals", 0}),
		template(today, "todo.tmplSubAudit", today.AddDate(0, 0, 10),
			step{"todo.tmplSubList", 7}, step{"todo.tmplSubUnused", 5}, step{"todo.tmplSubPrices", 3},
			step{"todo.tmplSubInsurance", 2}, step{"todo.tmplSubCancel", 0}),
		template(today, "todo.tmplDebt", today.AddDate(0, 0, 7),
			step{"todo.tmplDebtBalances", 5}, step{"todo.tmplDebtRates", 3}, step{"todo.tmplDebtExtra", 1},
			step{"todo.tmplDebtPlan", 0}),
	}
}

func template(today time.Time, key string, due time.Time, steps ...step) Template {
	t := Template{Key: key, Due: due}
	for _, s := range steps {
		day := due.AddDate(0, 0, -s.before)
		if day.Before(today) {
			day = today
		}
		t.Steps = append(t.Steps, Step{Key: s.key, Due: day})
	}
	return t
}
