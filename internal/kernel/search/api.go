// SPDX-License-Identifier: MIT

// Package search finds the records of the household by name.
//
// It reads and changes nothing. Transactions are not in it: there are too many to list, and their
// page has a search of its own.
package search

import "context"

// API is what the search of the app can read. Every member may read all of it.
type API interface {
	// Names returns every record that has a name, in the order of the Kind constants. Within a kind
	// those in use come first, each part in the order of the alphabet.
	Names(ctx context.Context) ([]Named, error)
}

// Kind says what a record is.
type Kind string

// The kinds of record, in the order Names has them.
const (
	Account  Kind = "account"
	Budget   Kind = "budget"
	Goal     Kind = "goal"
	Bill     Kind = "bill" // also income and transfers that repeat
	Task     Kind = "task" // only while it is to be done
	Event    Kind = "event"
	Category Kind = "category"
)

// Kinds returns every kind, in the order of the constants.
func Kinds() []Kind { return []Kind{Account, Budget, Goal, Bill, Task, Event, Category} }

// Named is one record.
type Named struct {
	Kind Kind
	ID   string
	Name string
	// Closed is true for an account and a goal that somebody put away.
	Closed bool
}
