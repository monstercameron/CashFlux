// SPDX-License-Identifier: MIT

package styles

import "strings"

// What the tests of the source and those of the finished sheet both allow. The first read files and run
// natively only, the second run in the browser build too.
var (
	allowedFontSizeTokens = map[string]bool{
		"var(--font-size-xs)":   true,
		"var(--font-size-sm)":   true,
		"var(--font-size-md)":   true,
		"var(--font-size-lg)":   true,
		"var(--font-size-xl)":   true,
		"var(--font-size-2xl)":  true,
		"var(--font-size-hero)": true,
		"inherit":               true,
		"100%":                  true,
	}
	allowedFontWeightTokens = map[string]bool{
		"var(--font-weight-regular)":  true,
		"var(--font-weight-medium)":   true,
		"var(--font-weight-semibold)": true,
		"inherit":                     true,
	}
)

func stripImportant(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimSpace(strings.TrimSuffix(v, "!important"))
	return v
}
