package txnfilter

import "time"

// calendarDayAfter is how the reference in compiled_reference_test.go reads the last day of a period.
func calendarDayAfter(date, bound time.Time) bool {
	d := time.Date(date.UTC().Year(), date.UTC().Month(), date.UTC().Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(bound.UTC().Year(), bound.UTC().Month(), bound.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return d.After(b)
}
