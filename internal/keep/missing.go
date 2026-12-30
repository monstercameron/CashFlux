// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// OpenRest opens the household without the changes that cannot be read. A copy of everything that was there
// stays on the device. Only a person may decide this.
func (k *Keeper) OpenRest(ctx context.Context) error {
	k.turn.Lock()
	defer k.turn.Unlock()
	if status := k.Status(); status.State != settings.SavingUnopened || status.Trouble != settings.TroubleMissing {
		return ErrClosed
	}
	_, err := k.open(ctx, k.home, true)
	return err
}

// asks is the status while a person decides about a household in which saved changes are missing.
func (k *Keeper) asks(seen Seen) settings.SavingStatus {
	return settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleMissing, Missing: seen.missing, Until: lastChange(seen.Dataset)}
}

// lastChange is when the newest entry of the history was made, or zero without any.
func lastChange(dataset []byte) (last time.Time) {
	var household struct {
		AuditEntries []struct {
			At time.Time `json:"at"`
		} `json:"auditEntries"`
	}
	if json.Unmarshal(dataset, &household) != nil {
		return last
	}
	for _, entry := range household.AuditEntries {
		if entry.At.After(last) {
			last = entry.At
		}
	}
	return last
}
