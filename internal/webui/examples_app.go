// SPDX-License-Identifier: MIT

//go:build js && wasm && !preview

package webui

import (
	assistantarea "github.com/monstercameron/CashFlux/internal/kernel/assistant"
	categoriesarea "github.com/monstercameron/CashFlux/internal/kernel/categories"
	creditarea "github.com/monstercameron/CashFlux/internal/kernel/credit"
	debtarea "github.com/monstercameron/CashFlux/internal/kernel/debt"
	documentsarea "github.com/monstercameron/CashFlux/internal/kernel/documents"
	fixplanarea "github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	goalsarea "github.com/monstercameron/CashFlux/internal/kernel/goals"
	healtharea "github.com/monstercameron/CashFlux/internal/kernel/health"
	householdarea "github.com/monstercameron/CashFlux/internal/kernel/household"
	loansarea "github.com/monstercameron/CashFlux/internal/kernel/loans"
	pagesarea "github.com/monstercameron/CashFlux/internal/kernel/pages"
	rulesarea "github.com/monstercameron/CashFlux/internal/kernel/rules"
	settingsapi "github.com/monstercameron/CashFlux/internal/kernel/settings"
	studioarea "github.com/monstercameron/CashFlux/internal/kernel/studio"
	transactionsarea "github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// In release browser builds, Specimen and every page's Example() stay unreferenced so the linker
// drops them and their generic instantiations completely.
var (
	assistantExample    func() assistantarea.API
	categoriesExample   func() categoriesarea.API
	creditExample       func() creditarea.API
	customExample       func() pagesarea.API
	debtExample         func() debtarea.API
	documentsExample    func() documentsarea.API
	fixplanExample      func() fixplanarea.API
	goalsExample        func() goalsarea.API
	healthExample       func() healtharea.API
	householdExample    func() householdarea.API
	loansExample        func() loansarea.API
	rulesExample        func() rulesarea.API
	settingsExample     func() settingsapi.API
	studioExample       func() studioarea.API
	transactionsExample func() transactionsarea.API
)

func addSpecimen(pages []page) []page { return pages }
