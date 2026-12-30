// SPDX-License-Identifier: MIT

package i18n

// settingsKernelKeys holds what the kernel's settings area says when it refuses something.
var settingsKernelKeys = Catalog{
	// Sync and the lock.
	"settings.problem.hint": "The hint must not contain the passcode.",
}

func init() {
	for key, text := range settingsKernelKeys {
		english[key] = text
	}
}
