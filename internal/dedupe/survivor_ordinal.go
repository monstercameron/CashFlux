// SPDX-License-Identifier: MIT

package dedupe

// SurvivorOrdinal returns the 1-based position of survivorID in ids (defaulting
// to 1 when survivorID is empty or absent), so duplicate-review headers reflect
// whichever entry the user selected to keep (#219).
func SurvivorOrdinal(ids []string, survivorID string) int {
	for i, id := range ids {
		if id == survivorID {
			return i + 1
		}
	}
	return 1
}
