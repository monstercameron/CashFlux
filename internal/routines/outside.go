// SPDX-License-Identifier: MIT

package routines

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// OutsideAlert is one alert ready to be shown by the host outside CashFlux.
type OutsideAlert struct {
	ID    string
	Title string
	Body  string
}

// NotifyOutside returns a Raised callback that forwards new alerts outside CashFlux when quiet
// hours are off and the device opt-in (outside) is settings.PermissionOn. Titles and bodies are
// resolved through translate, falling back to each alert's stored English text.
func NotifyOutside(
	outside func(context.Context) (settings.Permission, error),
	translate func(key string, args ...any) string,
	send func(OutsideAlert),
) func(context.Context, notifications.Raised) {
	return func(ctx context.Context, raised notifications.Raised) {
		if send == nil || outside == nil || raised.Quiet || len(raised.New) == 0 {
			return
		}
		perm, err := outside(ctx)
		if err != nil || perm != settings.PermissionOn {
			return
		}
		for _, alert := range raised.New {
			send(OutsideAlert{
				ID:    alert.ID,
				Title: alert.Title.Resolve(translate),
				Body:  alert.Body.Resolve(translate),
			})
		}
	}
}
