// SPDX-License-Identifier: MIT

package i18n

// assistant580Keys holds English strings added for CashFlux issue #580 (undo
// notices for assistant deletions and localized untitled chat label).
var assistant580Keys = Catalog{
	"insights.untitledChat": "Untitled chat",
	"insights.convDeleted":  "Conversation deleted",
	"insights.pinDeleted":   "Pinned answer deleted",
	"insights.turnDeleted":  "Message deleted",
	"insights.turnReplaced": "Question edited",
}

func init() {
	for k, v := range assistant580Keys {
		english[k] = v
	}
}
