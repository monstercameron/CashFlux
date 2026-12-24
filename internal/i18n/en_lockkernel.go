// SPDX-License-Identifier: MIT

package i18n

// lockKernelKeys say why a passcode was not taken or not changed.
var lockKernelKeys = Catalog{
	"settings.problem.wait":       "Too many wrong tries. You can try again in %d min.", // %d = the minutes
	"settings.problem.unfinished": "The passcode could not be changed everywhere yet. CashFlux keeps trying. If it closes before, either the old or the new passcode opens it.",
	"settings.problem.unsaved":    "This window has something that is not saved, so the passcode was not changed. Save first, then try once more.",
	"settings.problem.signIns":    "The saved sign-ins cannot be read, so nothing was changed. If you turn the lock off, they are deleted, and then you can set a new passcode.",
	"settings.problem.aiKey":      "The saved AI key cannot be read, so nothing was changed. Clear it or enter it again in Settings, then try once more.",
}

func init() {
	for key, text := range lockKernelKeys {
		english[key] = text
	}
}
