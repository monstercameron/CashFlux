// SPDX-License-Identifier: MIT

package styles

// dateFieldSelector matches the date and time pickers, which iOS draws as a
// native control with its own minimum width.
const dateFieldSelector = `input[type="date"], input[type="month"], input[type="week"], input[type="time"], input[type="datetime-local"]`

// registerRulesDateFields keeps date and time fields inside their forms on
// iPhone. With the native look (appearance: auto) iOS gives these fields a
// built-in minimum width, adds the padding to a 100%-wide field and centres the
// value, so the field pokes out past the right edge of its form. On touch
// screens they drop the native look and size like every other field; tapping
// one still opens the iOS date or time picker.
func registerRulesDateFields() {
	rule(dateFieldSelector,
		prop("min-width", "0"),
		prop("max-width", "100%"),
		prop("box-sizing", "border-box"),
	)
	ruleMedia("(pointer: coarse)", dateFieldSelector,
		prop("-webkit-appearance", "none"),
		prop("appearance", "none"),
		// Without the native look an empty field would shrink to its padding.
		prop("min-height", "44px"),
	)
	rule("input::-webkit-date-and-time-value",
		prop("text-align", "start"),
		prop("margin", "0"),
	)
}
