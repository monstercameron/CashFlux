// SPDX-License-Identifier: MIT

package app

import "strings"

// supersededWorkspaceRecordKeys returns every key in keys that starts with any
// non-empty prefix in prefixes. Used when bundling/swapping workspaces so
// obsolete incremental journal records are tombstoned atomically instead of
// triggering spurious unclaimed-journal recovery on a later return (#210).
func supersededWorkspaceRecordKeys(keys []string, prefixes ...string) []string {
	var out []string
	for _, key := range keys {
		for _, prefix := range prefixes {
			if prefix != "" && strings.HasPrefix(key, prefix) {
				out = append(out, key)
				break
			}
		}
	}
	return out
}
