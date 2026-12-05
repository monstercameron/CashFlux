// SPDX-License-Identifier: MIT

package txntable

import "strings"

// SearchMatchHint returns a concise secondary label naming the field that
// matched query when the row's visible description does not already contain it
// (#234). Self-explanatory rows return "" to stay compact.
func SearchMatchHint(query, displayedDesc, rawPayee, resolvedPayee, note string, tags []string) string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(displayedDesc), q) {
		return ""
	}
	if p := strings.TrimSpace(resolvedPayee); p != "" && strings.Contains(strings.ToLower(p), q) {
		return "Merchant: " + p
	}
	if p := strings.TrimSpace(rawPayee); p != "" && strings.Contains(strings.ToLower(p), q) {
		return "Merchant: " + p
	}
	if n := strings.TrimSpace(note); n != "" && strings.Contains(strings.ToLower(n), q) {
		if len(n) > 48 {
			n = n[:45] + "…"
		}
		return "Note: " + n
	}
	for _, tag := range tags {
		if t := strings.TrimSpace(tag); t != "" && strings.Contains(strings.ToLower(t), q) {
			return "Tag: #" + t
		}
	}
	return ""
}
