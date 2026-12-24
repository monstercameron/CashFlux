// SPDX-License-Identifier: MIT

package i18n

var bc5b1Keys = Catalog{
	"sweep.errorSafe":       "Leftovers could not be calculated. Try again after reviewing your budgets.",
	"sweep.capacityLimited": "Limited to %s because that is all the linked account can safely earmark.",
	"sweep.poolRolloverOff": "Sweep is off while leftovers roll over.",
}

func init() {
	for key, value := range bc5b1Keys {
		english[key] = value
	}
}
