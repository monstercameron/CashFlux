// SPDX-License-Identifier: MIT

package domain

// ShareSource says who decided the amount of an entry that the app booked for a loan payment
// (interest, or taxes and insurance). The zero value means booked by the app, so older files need
// no migration.
type ShareSource string

const (
	// ShareByApp means the app estimated and booked the amount, and may recalculate it when
	// earlier payments or terms change.
	ShareByApp ShareSource = ""
	// ShareByPerson means a person set or corrected the amount, so the app never overwrites or
	// removes it during recalculation.
	ShareByPerson ShareSource = "person"
)
