// SPDX-License-Identifier: MIT

package kerneltext

// pages is why internal/kernel/pages refused a page of one's own.
var pages = texts{
	"pages.problem.name":      "Give the page a name.",
	"pages.problem.nameLong":  "Use at most 60 characters.",
	"pages.problem.nameTaken": "Another page has this name. Choose a different one.",
	// %s = what stands between the braces.
	"pages.problem.opening":     "“%s” can't be worked out. Check the name of the figure.",
	"pages.problem.openingLong": "Use at most 200 characters.",
	"pages.problem.width":       "This tile can't be that wide. Choose another width.",
	"pages.rule.name":           "The pages “%s” and “%s” would have the same name or address.",
}
