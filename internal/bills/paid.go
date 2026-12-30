// SPDX-License-Identifier: MIT

package bills

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// PaidKey is where the due dates that somebody marked as paid or skipped are stored: a JSON object from
// domain.OccurrenceKey to the second it was marked.
const PaidKey = "cashflux:occurrences:paid"

// MarkPaid returns the stored list with one more due date marked. at is when it was marked, or PaidAt for one
// that is marked with its payment. Marking one again only refreshes its time. raw is empty when nothing is
// stored yet.
func MarkPaid(raw, billID string, due, at time.Time) (string, error) {
	return deal(raw, billID, due, at.Unix())
}

// PaidAt is the time to mark a due date with that is paid on a day: now when that is today, and else noon of
// that day. The money that came in on that day is the payment that was meant; see repay.Household.DealtOn.
func PaidAt(now, day time.Time) time.Time {
	noon := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, now.Location())
	if noon.Unix() <= 0 || dateutil.CalendarDayUTC(now).Equal(dateutil.CalendarDayUTC(noon)) {
		return now
	}
	return noon
}

// MarkSkipped returns the stored list with one more due date that nobody pays. Its time is stored below
// zero, so that versions that do not know about skipping leave the due date alone too.
func MarkSkipped(raw, billID string, due, at time.Time) (string, error) {
	u := at.Unix()
	if u <= 0 {
		u = 1
	}
	return deal(raw, billID, due, -u)
}

// Skipped reports whether an entry of the stored list says that the due date was skipped.
func Skipped(at int64) bool { return at < 0 }

func deal(raw, billID string, due time.Time, at int64) (string, error) {
	paid, err := Paid(raw)
	if err != nil {
		return "", err
	}
	paid[domain.OccurrenceKey(billID, due)] = at
	out, err := json.Marshal(paid)
	if err != nil {
		return "", fmt.Errorf("bills: write what is paid: %w", err)
	}
	return string(out), nil
}

// IsPaid returns a function that looks up due dates in the stored list.
func IsPaid(raw string) (func(billID string, due time.Time) bool, error) {
	paid, err := Paid(raw)
	if err != nil {
		return nil, err
	}
	return func(billID string, due time.Time) bool {
		_, ok := paid[domain.OccurrenceKey(billID, due)]
		return ok
	}, nil
}

// Paid reads the list stored at PaidKey. raw is empty when nothing is stored yet.
func Paid(raw string) (map[string]int64, error) {
	paid := map[string]int64{}
	if raw == "" {
		return paid, nil
	}
	if err := json.Unmarshal([]byte(raw), &paid); err != nil {
		return nil, fmt.Errorf("bills: read what is paid: %w", err)
	}
	if paid == nil {
		paid = map[string]int64{}
	}
	return paid, nil
}
