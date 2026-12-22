// SPDX-License-Identifier: MIT

package design

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// copyWords is the wording of values, frames, settings and files.
var copyWords = i18n.Catalog{
	Messages: map[string]string{
		"web.months.none": "less than a month",
		"web.bytes.kilo":  "{size} kB",
		"web.bytes.mega":  "{size} MB",
		"web.bytes.giga":  "{size} GB",
		"web.bytes.tera":  "{size} TB",
		"web.moment":      "{day}, {time}",
		"web.value.none":  "empty",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.months":     {One: "{count} month", Other: "{count} months"},
		"web.bytes.byte": {One: "{size} byte", Other: "{size} bytes"},
	},
}
