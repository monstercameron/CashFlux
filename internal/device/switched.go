// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"time"
)

// SwitchedDue reports whether to show the one-time notice after switching from the earlier CashFlux.
func (d *Device) SwitchedDue(_ context.Context, fromEarlier bool, beforeAt time.Time) bool {
	if !fromEarlier && beforeAt.IsZero() {
		return false
	}
	now, err := ask(d, d.state)
	return err == nil && !now.SwitchedSeen
}

// MarkSwitchedSeen notes that the person dismissed the notice after switching from the earlier CashFlux.
func (d *Device) MarkSwitchedSeen(ctx context.Context) error {
	return d.do(ctx, "switchedSeen", func() error { return d.setState(func(s *state) { s.SwitchedSeen = true }) })
}
