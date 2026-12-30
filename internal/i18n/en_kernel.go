// SPDX-License-Identifier: MIT

package i18n

import (
	"maps"

	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

// What the kernel says stands in internal/kerneltext, so that the new app has it without the texts of the old one.
func init() { maps.Insert(english, kerneltext.All()) }
