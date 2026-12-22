// SPDX-License-Identifier: MIT

package appstate

import "github.com/monstercameron/CashFlux/internal/engineenv"

// EngineRecords returns every record of the household that formulas are worked out from. The caller
// adds the ledger, the rates, the period and what it knows from its own page, and replaces the
// accounts and transactions when only some are in view.
func (a *App) EngineRecords() engineenv.Data {
	return engineenv.Data{
		Accounts: a.Accounts(), Transactions: a.Transactions(), Members: a.Members(),
		Budgets: a.Budgets(), Goals: a.Goals(), Tasks: a.Tasks(), Categories: a.Categories(),
		Recurring: a.Recurring(), Earmarks: a.Earmarks(), Settled: a.BillSettled(), Keep: a.AmountToKeep(),
		CustomDefs: a.CustomFieldDefs(), Molecules: a.Molecules(),
	}
}
