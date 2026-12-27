// SPDX-License-Identifier: MIT

package domain

// CategoryNeed records whether a spending category is a need or a want for
// 50/30/20 planning, independent of CategoryClass (Flex / "One amount").
//
// Empty means unset: older files load without it, and a category without the
// mark counts as a need when it has an active bill or is Fixed or NonMonthly.
type CategoryNeed string

const (
	// NeedUnset means no explicit need/want choice has been made on the category.
	NeedUnset CategoryNeed = ""
	// NeedNeed marks the category as a need (50% bucket in a 50/30/20 plan).
	NeedNeed CategoryNeed = "need"
	// NeedWant marks the category as a want (30% bucket in a 50/30/20 plan).
	NeedWant CategoryNeed = "want"
)

// Valid reports whether n is empty or one of the known need/want marks.
func (n CategoryNeed) Valid() bool {
	return n == NeedUnset || n == NeedNeed || n == NeedWant
}
