// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Wording translates a copy key the kernel returned, with its arguments. Amounts and days among
// them are written the way they are everywhere else.
func Wording(ctx context.Context, key string, args ...any) string {
	return Use(ctx).Notices([]kernel.Notice{{Code: key, Args: args}})
}
