// SPDX-License-Identifier: MIT

package i18n

// kernelKeys holds the wording for failures any page can meet when it saves something.
var kernelKeys = Catalog{
	"kernel.conflict":  "Someone changed this while you were editing. Nothing was saved. Open it again to see the latest.",
	"kernel.notFound":  "This no longer exists. It may have been deleted on another device.",
	"kernel.forbidden": "You can look at this household's records, but not change them.",
	"kernel.busy":      "Your records are being updated. Please try again in a moment.",
	"kernel.failed":    "That didn't work and nothing was saved. Please try again.",
}

func init() {
	for k, v := range kernelKeys {
		english[k] = v
	}
}
