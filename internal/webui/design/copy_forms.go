// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// copyForms is the wording of forms, filters and records.
var copyForms = i18n.Catalog{
	Messages: map[string]string{
		"web.form.number":   "Type a number, such as {example}",
		"web.form.commas":   "Use commas between thousands and a point before the decimals, as in {example}",
		"web.form.decimals": "Use at most {count} digits after the point",
		"web.form.whole":    "Use a whole number, without decimals",
		"web.form.tooLarge": "This number is too large",
		"web.form.choose":   "Choose one",
		"web.form.pick":     "Type to search",
		"web.form.noMatch":  "Nothing matches",
		"web.form.none":     "None",
		"web.form.yes":      "Yes",
		"web.form.no":       "No",
	},
}
