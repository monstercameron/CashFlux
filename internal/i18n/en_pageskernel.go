// SPDX-License-Identifier: MIT

package i18n

// pagesKernelKeys holds the wording for the codes internal/kernel/pages reports.
var pagesKernelKeys = Catalog{
	"pages.problem.name":      "Give the page a name.",
	"pages.problem.nameLong":  "Use at most 60 characters.",
	"pages.problem.nameTaken": "Another page has this name. Choose a different one.",
	// %s = what stands between the braces.
	"pages.problem.opening":     "“%s” can't be worked out. Check the name of the figure.",
	"pages.problem.openingLong": "Use at most 200 characters.",
	"pages.problem.width":       "This tile can't be that wide. Choose another width.",
	"pages.rule.name": "The pages “%s” and “%s” would have the same name or address.",
}

func init() {
	for key, text := range pagesKernelKeys {
		english[key] = text
	}
}
