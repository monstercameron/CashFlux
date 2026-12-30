// SPDX-License-Identifier: MIT

package activity

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// kinds are the kinds of records by table. A table that is missing is Other.
var kinds = map[string]Kind{
	kernel.Transactions.Table(): Transaction, kernel.TxnLinks.Table(): Transaction, kernel.Accounts.Table(): Account, kernel.Recurring.Table(): Bill,
	kernel.Cancellations.Table(): Bill, kernel.Ignores.Table(): Bill, kernel.Budgets.Table(): Budget, kernel.Goals.Table(): Goal,
	kernel.Tasks.Table(): ToDo, kernel.Events.Table(): Event, kernel.Categories.Table(): Category, kernel.Rules.Table(): Rule,
	kernel.Workflows.Table(): Workflow, kernel.Documents.Table(): File, kernel.Artifacts.Table(): File,
	kernel.Members.Table(): Member, kernel.CustomPages.Table(): CustomPage, kernel.Placements.Table(): Tile,
	kernel.Molecules.Table(): Figure, kernel.Formulas.Table(): Figure, kernel.PayeeAliases.Table(): Merchant,
	kernel.CustomFields.Table(): CustomField, settingsTable: Setting,
}

// The tables that are no collection: the household's settings, and the two of named values.
const (
	settingsTable      = "settings"
	valuesTable        = "appkv"
	settingValuesTable = "settingskv"
)

// valueKinds are the kinds of named values, by how their names begin. All others are settings.
var valueKinds = []struct {
	prefix string
	kind   Kind
}{
	{"recurring-occurrence:", Bill}, {bills.PaidKey, Bill}, {"cashflux:bills:", Bill}, {"cashflux:subs:", Bill},
	{"cashflux:budgets:", Budget}, {"cashflux:goals:", Goal}, {"cashflux:import", File},
	{"cashflux:wb-cards", Tile}, {"cashflux:reconcile:draft:", Account},
}

func isValue(table string) bool { return table == valuesTable || table == settingValuesTable }

func kindOf(table, id string) Kind {
	if !isValue(table) {
		if kind, ok := kinds[table]; ok {
			return kind
		}
		return Other
	}
	for _, value := range valueKinds {
		if strings.HasPrefix(id, value.prefix) {
			return value.kind
		}
	}
	return Setting
}

// earlierTables are the tables behind the words earlier versions of the app wrote for a kind of record.
var earlierTables = map[string]string{
	"transaction": kernel.Transactions.Table(), "account": kernel.Accounts.Table(), "recurring item": kernel.Recurring.Table(),
	"budget": kernel.Budgets.Table(), "goal": kernel.Goals.Table(), "task": kernel.Tasks.Table(), "category": kernel.Categories.Table(),
	"rule": kernel.Rules.Table(), "workflow": kernel.Workflows.Table(), "document": kernel.Documents.Table(),
	"artifact": kernel.Artifacts.Table(), "member": kernel.Members.Table(), "settings": settingsTable,
	"page": kernel.CustomPages.Table(), "events": kernel.Events.Table(),
}

// groups are the groups of kinds. A kind that is missing is a group of its own.
var groups = map[Kind]Group{
	Rule: Categories, Workflow: Categories, Merchant: Categories, Member: Household, Setting: Household, CustomField: Household,
	Event: AnythingElse, CustomPage: AnythingElse, Tile: AnythingElse, Figure: AnythingElse,
}

func groupOf(kind Kind) Group {
	if group, ok := groups[kind]; ok {
		return group
	}
	return Group(kind)
}

// about returns the record a change was about: the first one written that a person knows by name. A
// setting that a command wrote on the way does not count when there is another, and neither does a
// payment that it only linked. What a file brought in is about the file.
func (h *household) about(e entry) subject {
	all := h.subjects(e)
	if source(e) == ByImport {
		for _, s := range all {
			if s.table == kernel.Documents.Table() {
				return s
			}
		}
	}
	first := func(match func(subject) bool) int { return slices.IndexFunc(all, match) }
	direct := first(func(s subject) bool { return !s.linked && s.kind != Setting && s.kind != Other })
	if direct < 0 || isValue(all[direct].table) {
		if linked := first(func(s subject) bool { return s.linked }); linked >= 0 {
			return all[linked]
		}
	}
	switch {
	case direct >= 0:
		return all[direct]
	case len(all) > 0:
		return all[0]
	}
	return subject{}
}

func (h *household) kind(e entry) Kind {
	if len(e.Changes) == 0 {
		if kind, ok := kinds[earlierTables[strings.ToLower(e.EntityType)]]; ok {
			return kind
		}
		return Other
	}
	return h.about(e).kind
}

func (h *household) action(e entry) Action {
	switch e.Action {
	case auditlog.ActionUndone:
		return Undid
	case auditlog.ActionRedone:
		return PutBack
	}
	if len(e.Changes) > 0 {
		return h.about(e).action()
	}
	switch strings.ToLower(e.Action) {
	case "added", "create", "created":
		return Added
	case "deleted", "delete", "removed":
		return Removed
	}
	return Changed
}

func recordAction(change auditlog.RecordChange) Action {
	went, came := hides(change)
	switch {
	case change.Added(), came:
		return Added
	case change.Removed(), went:
		return Removed
	}
	return Changed
}
