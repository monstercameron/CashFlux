// SPDX-License-Identifier: MIT

package kernel

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// The kinds of failure a caller can act on. Test for them with errors.Is.
var (
	// ErrInvalid means the input was rejected. errors.As with *InvalidError gives the fields.
	ErrInvalid = errors.New("kernel: the input is not valid")
	// ErrNotFound means a record the command needs does not exist.
	ErrNotFound = errors.New("kernel: the record does not exist")
	// ErrExists means the id is already used by a different record.
	ErrExists = errors.New("kernel: the id belongs to a different record")
	// ErrConflict means the record changed after the caller read it. Nothing was written.
	ErrConflict = errors.New("kernel: the record changed since it was read")
	// ErrForbidden means the active member's role does not permit the command.
	ErrForbidden = errors.New("kernel: the active member may not do this")
	// ErrUnread means that who is using the app could not be read, so nobody may change anything. It is
	// an ErrForbidden with a reason of its own: no role was given that forbids it.
	ErrUnread = fmt.Errorf("%w: who is using the app could not be read", ErrForbidden)
	// ErrBusy means other writes kept arriving and the command gave up. Nothing was written.
	ErrBusy = errors.New("kernel: the data kept changing, try again")
	// ErrInternal means a defect in the kernel or an area package. Nothing was written.
	ErrInternal = errors.New("kernel: internal error")
	// ErrStale is returned by Storage when the data moved past the version asked for.
	ErrStale = errors.New("kernel: the data changed after it was read")
)

// Problem is one rejected input. Code is stable and is what the UI looks its wording up by, for
// example "events.name.required". Args are the values that wording needs: money.Money, int, string
// or time.Time, never preformatted text.
type Problem struct {
	Field string
	Code  string
	Args  []any
}

// InvalidError lists every problem found, so a form can show them together.
type InvalidError struct {
	Problems []Problem
}

// Error lists the problem codes. It is meant for logs, not for people.
func (e *InvalidError) Error() string {
	codes := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		codes[i] = p.Code
	}
	return ErrInvalid.Error() + ": " + strings.Join(codes, ", ")
}

// Is reports that an InvalidError is an ErrInvalid.
func (e *InvalidError) Is(target error) bool { return target == ErrInvalid }

// Problems collects rejected inputs. The zero value is ready to use.
type Problems struct {
	list []Problem
}

// Add records a problem with a field.
func (p *Problems) Add(field, code string, args ...any) {
	p.list = append(p.list, Problem{Field: field, Code: code, Args: args})
}

// Err returns an *InvalidError, or nil when nothing was recorded.
func (p *Problems) Err() error {
	if len(p.list) == 0 {
		return nil
	}
	return &InvalidError{Problems: p.list}
}

// ProblemDay means that a day is outside the years that a household has to do with. Its values are the first
// and the last of them.
const ProblemDay = "kernel.problem.day"

// firstYear and lastYear are far enough for the oldest person's birthday and for the last payment of any loan.
// Beyond them stands a mistyped year, from which a bill would have thousands of due dates to look through.
const firstYear, lastYear = 1900, 2200

// CheckDay records a problem with a day whose year must be mistyped. A zero day is none and passes.
func (p *Problems) CheckDay(field string, day time.Time) {
	if year := day.Year(); !day.IsZero() && (year < firstYear || year > lastYear) {
		p.Add(field, ProblemDay, firstYear, lastYear)
	}
}

// CheckDay refuses a day as Problems.CheckDay does, for a command that has nothing else to check.
func CheckDay(field string, day time.Time) error {
	var problems Problems
	problems.CheckDay(field, day)
	return problems.Err()
}

// encode returns a record as it is stored. JSON has no day in a year of five digits. That is the fault of
// whoever entered it and not of the app, so it is refused like any other input.
func encode(table, id string, value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		failed, ok := cause.(*json.MarshalerError)
		if ok && (failed.Type == reflect.TypeFor[time.Time]() || failed.Type == reflect.TypeFor[*time.Time]()) {
			return nil, &InvalidError{Problems: []Problem{{Code: ProblemDay, Args: []any{firstYear, lastYear}}}}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("kernel: encode %s %q: %w", table, id, err)
	}
	return raw, nil
}

// recordError names the record an error is about. It never includes the record's contents.
func recordError(err error, table, id string) error {
	return fmt.Errorf("%w (%s %q)", err, table, id)
}
