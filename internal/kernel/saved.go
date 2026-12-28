// SPDX-License-Identifier: MIT

package kernel

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// This file reads named values that hold JSON. One that is broken, as in a damaged backup, must not be the
// reason why a page or the other data is gone. In a query it counts as not set, and Unreadable names it, because
// a figure without it must not pass for a whole one. A command stops at it: it would pay or move money without
// knowing what was agreed. Only an arrangement, which says how something looks, is made anew by the command that
// changes it. Until then the broken text stays where it is.

// ProblemUnreadable refuses a command that needs a value nobody can read.
const ProblemUnreadable = "kernel.problem.unreadable"

// arrangements are the values, by the start of their name, that hold only how somebody wants to see things and
// lists that make work easier. Without them everything is as if nobody had arranged anything. What somebody
// assumed for retirement is among them: only the form that shows the assumptions writes them, all at once.
var arrangements = []string{
	"cashflux:nav-menu:", "cashflux:reports", "cashflux:report-range", "cashflux:saved-reports", "cashflux:saved-scopes",
	"cashflux:saved-txn-views", "cashflux:txntemplates", "cashflux:todo-views", "cashflux:review-resolutions", "cashflux:smart-categories",
	"cashflux:retirement-plan",
}

// Saved reads a named value that is kept as JSON. ok is false when there is none, or none that anybody can read.
func Saved[T any](r Reader, space Keyspace, name string) (value T, ok bool, err error) {
	ok, err = ReadSaved(r, space, name, &value)
	return value, ok, err
}

// ReadSaved is Saved for a value that already has what counts when nothing is set. Where only a part has another
// type than this version expects, a query gets the parts that fit.
func ReadSaved(r Reader, space Keyspace, name string, to any) (bool, error) {
	raw, ok, err := Value(r, space, name)
	if err != nil || !ok {
		return false, err
	}
	return ReadText(r, name, raw, to)
}

// ReadText is ReadSaved for the text of a named value that is read already.
func ReadText(r Reader, name, raw string, to any) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, nil
	}
	damaged := json.Unmarshal([]byte(raw), to)
	if damaged == nil {
		return true, nil
	}
	if err := MayGuess(r, name); err != nil {
		return false, err
	}
	var part *json.UnmarshalTypeError
	return errors.As(damaged, &part) && part.Field != "", nil
}

// SavedBy reads a named value with the parser of its package, which takes the empty text for a value that was
// never set. A value that the parser refuses counts as that.
func SavedBy[T any](r Reader, space Keyspace, name string, parse func(raw string) (T, error)) (T, error) {
	raw, _, err := Value(r, space, name)
	if err != nil {
		var none T
		return none, err
	}
	value, damaged := parse(raw)
	if damaged == nil {
		return value, nil
	}
	if err := MayGuess(r, name); err != nil {
		return value, err
	}
	return parse("")
}

// MayGuess refuses that a command goes on without a value that is there and that nobody can read. The invariants only
// look at what is there, as a page does.
func MayGuess(r Reader, name string) error {
	if tx, command := r.(*Tx); !command || tx.sealed || slices.ContainsFunc(arrangements, func(start string) bool { return strings.HasPrefix(name, start) }) {
		return nil
	}
	return &InvalidError{Problems: []Problem{{Code: ProblemUnreadable}}}
}

// IsUnreadable reports whether a command, or the rehearsal of one, stopped at a value that nobody can read.
func IsUnreadable(err error) bool {
	var refused *InvalidError
	return errors.As(err, &refused) && slices.ContainsFunc(refused.Problems, func(p Problem) bool { return p.Code == ProblemUnreadable })
}

// broken reports whether text was once JSON and is not any more, as after a file was cut off.
func broken(raw string) bool {
	raw = strings.TrimSpace(raw)
	return (strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[")) && !json.Valid([]byte(raw))
}

// wordsOfPeople are the values that hold what somebody wrote, which may begin like JSON.
var wordsOfPeople = []string{"cashflux:chat-system-prompt", "cashflux:household:left:"}

func unreadable(table, name, raw string) bool {
	arranged := slices.ContainsFunc(arrangements, func(start string) bool { return strings.HasPrefix(name, start) })
	return broken(raw) && (arranged || InHistory(table, name)) &&
		!slices.ContainsFunc(wordsOfPeople, func(start string) bool { return strings.HasPrefix(name, start) })
}

// Unreadable returns the names of the values that somebody set and that nobody can read any more. What the app
// keeps for itself is not among them, because it makes that anew.
func Unreadable(r Reader) ([]string, error) {
	var out []string
	for _, space := range []Keyspace{Values, SettingValues} {
		names, err := Names(r, space)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			raw, _, err := Stored(r, space, name)
			if err != nil {
				return nil, err
			}
			if unreadable(space.table, name, raw) {
				out = append(out, name)
			}
		}
	}
	return out, nil
}
