// SPDX-License-Identifier: MIT

package routines

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// oldPayments files the payments from before every payment needed a category, where that is sure (#305). What
// another device has sent can make it unsure, so it waits for sync. Whoever sets Options.Unsynced calls Look then.
func (r *Routines) oldPayments(ctx context.Context) ([]kernel.Notice, error) {
	if r.unsynced {
		return nil, nil
	}
	old, err := r.host.Transactions.FileOld(ctx)
	if err == nil && old.Filed > 0 {
		r.post(ctx, notifications.Info, id("old-payments"), kernel.Notice{Code: "routines.old"}, kernel.Notice{Code: "routines.old.text", Args: []any{old.Filed, old.Left}})
	}
	return nil, err
}
