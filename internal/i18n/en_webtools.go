// SPDX-License-Identifier: MIT

package i18n

// The approval card for the assistant's web tools. It asks about sending, not about
// changing, so it has its own words for the title and both answers.
func init() {
	for key, value := range map[string]string{
		"webtools.approveTitle": "The assistant wants to look something up online:",
		"webtools.approve":      "Send",
		"webtools.decline":      "Don't send",
		"webtools.searchLead":   "It will send this search to %s (%s):",
		"webtools.pageLead":     "It will ask %s (%s) to open this page on %s:",
		"webtools.keySent":      "Your webpage reader key goes with it.",
		"webtools.check":        "This is everything it sends. If you see private details in it, don't send it.",
	} {
		english[key] = value
	}
}
