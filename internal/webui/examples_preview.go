// SPDX-License-Identifier: MIT

//go:build !js || !wasm || preview

package webui

import (
	"github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/pages/credit"
	"github.com/monstercameron/CashFlux/internal/webui/pages/custom"
	"github.com/monstercameron/CashFlux/internal/webui/pages/debt"
	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/pages/fixplan"
	"github.com/monstercameron/CashFlux/internal/webui/pages/goals"
	"github.com/monstercameron/CashFlux/internal/webui/pages/health"
	"github.com/monstercameron/CashFlux/internal/webui/pages/household"
	"github.com/monstercameron/CashFlux/internal/webui/pages/loans"
	"github.com/monstercameron/CashFlux/internal/webui/pages/rules"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/pages/specimen"
	"github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

var (
	assistantExample    = assistant.Example
	categoriesExample   = categories.Example
	creditExample       = credit.Example
	customExample       = custom.Example
	debtExample         = debt.Example
	documentsExample    = documents.Example
	fixplanExample      = fixplan.Example
	goalsExample        = goals.Example
	healthExample       = health.Example
	householdExample    = household.Example
	loansExample        = loans.Example
	rulesExample        = rules.Example
	settingsExample     = settings.Example
	studioExample       = studio.Example
	transactionsExample = transactions.Example
)

func addSpecimen(pages []page) []page {
	return append(pages, page{id: "specimen", path: "/specimen", page: specimen.Page, copy: specimen.Copy})
}
