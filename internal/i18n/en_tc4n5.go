// SPDX-License-Identifier: MIT

package i18n

var tc4n5Keys = Catalog{
	"tc4n5.rule.flow":    "Money direction",
	"tc4n5.rule.inflow":  "Money in",
	"tc4n5.rule.outflow": "Money out",
}

func init() {
	for k, v := range tc4n5Keys {
		english[k] = v
	}
}
