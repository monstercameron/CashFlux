// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"splitEditor.left":        "Left to assign: %s",
		"splitEditor.ownerColumn": "Who",
		"splitEditor.newCategory": "New category",
		"splitEditor.cellLabel":      "%d categories",
		"splitEditor.r4Saved":        "Split saved",
		"splitEditor.replaceConfirm": "This transaction is split across %d categories. Choosing %s will remove all split lines and their details.",
		"splitEditor.replaceAction":  "Replace split",
	} {
		english[key] = value
	}
}
