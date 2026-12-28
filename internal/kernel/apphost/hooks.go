// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/fixplan"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/help"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
)

// reactions returns every area's reactions in the order they run. Each runs once and sees what
// the ones before it staged, so a transaction is categorised before bills, funds, budgets and
// tasks look at it, and workflows and notifications see the finished result. What a workflow does
// then goes to those before it once more, on its own. Documents come last,
// because they sum up what an import added, with what workflows did to it. They change no transaction. Only what an
// Undo leaves of an import is up to them before everybody else.
func reactions() []kernel.Hook {
	earlier := slices.Concat(
		documents.EarlyReactions(),
		rules.Reactions(),
		transactions.Reactions(),
		duplicates.Reactions(),
		accounts.Reactions(),
		categories.Reactions(),
		recurring.Reactions(),
		goals.Reactions(),
		debt.Reactions(),
		loans.Reactions(),
		accounts.LateReactions(),
		credit.Reactions(),
		budgets.Reactions(),
		allocation.Reactions(),
		planning.Reactions(),
		investments.Reactions(),
		networth.Reactions(),
		reports.Reactions(),
		health.Reactions(),
		fixplan.Reactions(),
		household.Reactions(),
		tasks.Reactions(),
		studio.Reactions(),
		pages.Reactions(),
		menu.Reactions(),
		dashboard.Reactions(),
		artifacts.Reactions(),
		assistant.Reactions(),
		settings.Reactions(),
		setup.Reactions(),
		admin.Reactions(),
		help.Reactions(),
		activity.Reactions(),
		notifications.Reactions(),
	)
	return slices.Concat(
		earlier,
		workflows.Reactions(recurring.BookDue, earlier),
		transactions.LateReactions(),
		documents.Reactions(),
	)
}

// invariants returns every area's invariants. Their order does not matter.
func invariants() []kernel.Hook {
	return slices.Concat(
		accounts.Invariants(),
		activity.Invariants(),
		admin.Invariants(),
		allocation.Invariants(),
		artifacts.Invariants(),
		assistant.Invariants(),
		budgets.Invariants(),
		categories.Invariants(),
		credit.Invariants(),
		dashboard.Invariants(),
		debt.Invariants(),
		documents.Invariants(),
		duplicates.Invariants(),
		fixplan.Invariants(),
		goals.Invariants(),
		health.Invariants(),
		help.Invariants(),
		household.Invariants(),
		investments.Invariants(),
		loans.Invariants(),
		networth.Invariants(),
		notifications.Invariants(),
		pages.Invariants(),
		menu.Invariants(),
		planning.Invariants(),
		recurring.Invariants(),
		reports.Invariants(),
		rules.Invariants(),
		settings.Invariants(),
		setup.Invariants(),
		studio.Invariants(),
		tasks.Invariants(),
		transactions.Invariants(),
		workflows.Invariants(),
	)
}
