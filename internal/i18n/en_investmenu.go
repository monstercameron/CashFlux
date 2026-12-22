// SPDX-License-Identifier: MIT

package i18n

// investMenuKeys holds the English strings for the holdings-row ⋯ menu (close /
// delete a security). Merged via init so this file does not touch en.go.
var investMenuKeys = Catalog{
	"investments.holdingMenuAria":   "Holding actions",
	"investments.closePosition":     "Close position…",
	"investments.closeConfirm":      "Remove %s because you no longer have it? If you sold it, record the sale instead: that keeps the gain for your taxes. The balance of the account does not change either way.",
	"investments.closeConfirmBtn":   "Close position",
	"investments.deleteHoldingItem": "Delete record…",
}

func init() {
	for k, v := range investMenuKeys {
		english[k] = v
	}
}
