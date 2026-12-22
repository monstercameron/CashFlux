// SPDX-License-Identifier: MIT

package i18n

// duplicatesKernelKeys say what merging does to the balances, and why the kernel refused it.
var duplicatesKernelKeys = Catalog{
	"duplicates.effectHolds":     "%s holds %s now, and %s after merging.",
	"duplicates.effectOwes":      "You owe %s on %s now, and %s after merging.",
	"duplicates.effectPlanned":   "The balance of %s stays as it is today. On %s it changes by %s.",
	"duplicates.effectUnknown":   "The balance of %s cannot be worked out. Merging changes it by %s.",
	"duplicates.effectReopens":   "The match of %s with the statement of %s is opened again, because one of these entries was part of it.",
	"duplicates.effectSetByHand": "You set the balance of %s yourself on %s, with these entries in it. Check it after merging.",
	"duplicates.effectFund":      "%s gets %s back.",
	"duplicates.problem.few":     "Tick at least two entries to merge them.",
	"duplicates.problem.right":   "One of the choices is from an entry that is not ticked. Choose again.",
}

func init() {
	for key, text := range duplicatesKernelKeys {
		english[key] = text
	}
}
