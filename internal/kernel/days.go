// SPDX-License-Identifier: MIT

package kernel

import (
	"reflect"
	"slices"
	"time"
)

// ProblemDay means that a day is outside the years that a household has to do with. Its values are the first
// and the last of them.
const ProblemDay = "kernel.problem.day"

// firstYear and lastYear are far enough for the oldest person's birthday and for the last payment of any loan.
// Beyond them stands a mistyped year, from which a bill would have thousands of due dates to look through.
const firstYear, lastYear = 1900, 2200

// mistyped reports whether a day is outside those years. A zero day is none and is not mistyped.
func mistyped(day time.Time) bool {
	year := day.Year()
	return !day.IsZero() && (year < firstYear || year > lastYear)
}

// CheckDay records a problem with a day whose year must be mistyped. A zero day is none and passes.
func (p *Problems) CheckDay(field string, day time.Time) {
	if mistyped(day) {
		p.Add(field, ProblemDay, firstYear, lastYear)
	}
}

// CheckDay refuses a day as Problems.CheckDay does, for a command that has nothing else to check.
func CheckDay(field string, day time.Time) error {
	var problems Problems
	problems.CheckDay(field, day)
	return problems.Err()
}

// checkDays refuses a record with a mistyped day that it did not have before, so that no command can forget
// to ask. A day that a record already has does not stop any other change of it.
func checkDays[T any](tx *Tx, c Collection[T], value T) error {
	days := mistypedDays(reflect.ValueOf(value), nil)
	if len(days) == 0 {
		return nil
	}
	before, _, err := Get(tx, c, c.id(value))
	if err != nil {
		return err
	}
	known := mistypedDays(reflect.ValueOf(before), nil)
	for _, day := range days {
		if !slices.ContainsFunc(known, day.Equal) {
			return CheckDay("", day)
		}
	}
	return nil
}

// mistypedDays adds to found every mistyped day in a value and in what it holds.
func mistypedDays(value reflect.Value, found []time.Time) []time.Time {
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !value.IsNil() {
			return mistypedDays(value.Elem(), found)
		}
	case reflect.Slice, reflect.Array:
		if holdsNoDay(value.Type().Elem().Kind()) {
			return found
		}
		for i := range value.Len() {
			found = mistypedDays(value.Index(i), found)
		}
	case reflect.Map:
		if holdsNoDay(value.Type().Elem().Kind()) {
			return found
		}
		for _, key := range value.MapKeys() {
			found = mistypedDays(value.MapIndex(key), found)
		}
	case reflect.Struct:
		if value.Type() == reflect.TypeFor[time.Time]() {
			if day := value.Interface().(time.Time); mistyped(day) {
				found = append(found, day)
			}
			return found
		}
		for field, held := range value.Fields() {
			if field.IsExported() {
				found = mistypedDays(held, found)
			}
		}
	}
	return found
}

// holdsNoDay reports a kind of text or number, so that a long list of them is not looked through.
func holdsNoDay(kind reflect.Kind) bool {
	return kind <= reflect.Complex128 || kind == reflect.String
}
