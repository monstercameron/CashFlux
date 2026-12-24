// SPDX-License-Identifier: MIT

package i18n

var effectiveRateKeys = Catalog{
	"smart.a13.assumeAverage": "Measured against the average balance over that time. The amount for a year uses today's balance.",
}

func init() {
	for key, value := range effectiveRateKeys {
		english[key] = value
	}
}
