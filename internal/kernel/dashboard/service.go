// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the dashboard area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) DismissUnconfirmed(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.dismissUnconfirmed", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		f, err := read(tx, tx.Now(), tx.Today(), "")
		if err != nil {
			return err
		}
		accounts, err := f.unconfirmedAccounts()
		if err != nil || len(accounts) == 0 {
			return err
		}
		dismissed, err := stored[freshness.Dismissals](tx, keyDismissals)
		if err != nil {
			return err
		}
		return store(tx, keyDismissals, dismissed.Dismiss(accounts, tx.Now()))
	}})
}

func (s service) DismissSetup(ctx context.Context) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.dismissSetup", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.SettingValues, keySetupDismissed, "1")
	}})
}
