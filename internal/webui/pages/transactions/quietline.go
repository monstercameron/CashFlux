// SPDX-License-Identifier: MIT

package transactions

// quietLine keeps the line about what CashFlux sorted by itself out of a list that somebody is looking at. The
// app sorts old payments some seconds after it was opened. The line would come above everything then, and push
// the search, the filters and the list down under a finger. It comes when the list is opened the next time, or
// shows something else. The bell says it at once.
type quietLine struct {
	look  look
	drawn bool
	// silent says that there was nothing to say when the list was drawn first.
	silent bool
}

// says returns how many payments the line speaks of in what a look shows now, or 0 for no line.
func (q *quietLine) says(at look, sorted int) int {
	if !q.drawn || q.look != at {
		*q = quietLine{look: at, drawn: true, silent: sorted == 0}
	}
	if q.silent {
		return 0
	}
	return sorted
}
