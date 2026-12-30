// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
)

// Wording translates a copy key the kernel returned, with its arguments. Amounts and days among
// them are written the way they are everywhere else.
func Wording(ctx context.Context, key string, args ...any) string {
	return Use(ctx).Notices([]kernel.Notice{{Code: key, Args: args}})
}

// Kept writes a text that was kept, such as that of an alert, for whoever reads it now. One of an older version
// has no key, only its words.
func Kept(ctx context.Context, text notifications.Text) string {
	if text.Key == "" {
		return text.String()
	}
	return Use(ctx).Notices([]kernel.Notice{kernelcopy.Kept(text, kernelcopy.Months(Month))})
}
