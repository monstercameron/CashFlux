// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// copyLists is the wording of lists and boards.
var copyLists = i18n.Catalog{
	Messages: map[string]string{
		"web.row.more": "More for {name}",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.row.missing": {One: "Without {currencies}, which has no exchange rate", Other: "Without {currencies}, which have no exchange rate"},
	},
}
