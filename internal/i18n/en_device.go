// SPDX-License-Identifier: MIT

package i18n

// deviceKeys say why the device did not take what a command wanted to keep on it.
var deviceKeys = Catalog{
	"device.problem.refused":   "The browser does not let CashFlux keep anything, so nothing was changed. Check whether it blocks storage for this site.",
	"device.problem.elsewhere": "Another CashFlux window has saved something in the meantime, so nothing was changed. Look again, then try once more.",
}

func init() {
	for key, text := range deviceKeys {
		english[key] = text
	}
}
