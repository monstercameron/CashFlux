// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// sampleHousehold stages the sample household for the setup area. Its made-up history stays out: the
// kernel writes the history, and it says that the sample was loaded.
func sampleHousehold(tx *kernel.Tx) (settings.Settings, error) {
	ds, err := store.SampleHousehold(tx.Now())
	if err != nil {
		return settings.Settings{}, err
	}
	values := func(space kernel.Keyspace, all map[string]string) error {
		for name, value := range all {
			if err := kernel.SetValue(tx, space, name, value); err != nil {
				return err
			}
		}
		return nil
	}
	return ds.Settings, errors.Join(
		putAll(tx, kernel.Members, ds.Members), putAll(tx, kernel.Accounts, ds.Accounts), putAll(tx, kernel.AccountGroups, ds.AccountGroups),
		putAll(tx, kernel.Institutions, ds.Institutions), putAll(tx, kernel.BalanceSnapshots, ds.BalanceSnapshots),
		putAll(tx, kernel.Categories, ds.Categories), putAll(tx, kernel.Transactions, ds.Transactions), putAll(tx, kernel.TxnLinks, ds.TxnLinks),
		putAll(tx, kernel.PayeeAliases, ds.PayeeAliases), putAll(tx, kernel.Rules, ds.Rules), putAll(tx, kernel.Documents, ds.Documents),
		putAll(tx, kernel.Recurring, ds.Recurring), putAll(tx, kernel.Cancellations, ds.SubscriptionCancellations),
		putAll(tx, kernel.Ignores, ds.SubscriptionIgnores), putAll(tx, kernel.Budgets, ds.Budgets), putAll(tx, kernel.Goals, ds.Goals),
		putAll(tx, kernel.Earmarks, ds.Earmarks), putAll(tx, kernel.AllocProfiles, ds.AllocProfiles), putAll(tx, kernel.Plans, ds.Plans),
		putAll(tx, kernel.Events, ds.Events), putAll(tx, kernel.SweepRules, ds.SweepRules), putAll(tx, kernel.DebtPayments, ds.DebtPaymentLinks),
		putAll(tx, kernel.DebtPayeeRules, ds.DebtPayeeRules), putAll(tx, kernel.Holdings, ds.Holdings), putAll(tx, kernel.RealizedSales, ds.RealizedSales),
		putAll(tx, kernel.SharedExpenses, ds.SharedExpenses), putAll(tx, kernel.Settlements, ds.Settlements), putAll(tx, kernel.Tasks, ds.Tasks),
		putAll(tx, kernel.CustomFields, ds.CustomFields), putAll(tx, kernel.SavedInsights, ds.SavedInsights), putAll(tx, kernel.Conversations, ds.Conversations),
		putAll(tx, kernel.Formulas, ds.Formulas), putAll(tx, kernel.CustomPages, ds.CustomPages), putAll(tx, kernel.Placements, ds.Placements),
		putAll(tx, kernel.Molecules, ds.Molecules), putAll(tx, kernel.Artifacts, ds.Artifacts), putAll(tx, kernel.Workflows, ds.Workflows),
		putAll(tx, kernel.WorkflowRuns, ds.WorkflowRuns), values(kernel.Values, ds.KV), values(kernel.SettingValues, ds.SettingsKV),
	)
}

func putAll[T any](tx *kernel.Tx, c kernel.Collection[T], values []T) error {
	for _, value := range values {
		if err := kernel.Put(tx, c, value); err != nil {
			return err
		}
	}
	return nil
}
