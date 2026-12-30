// SPDX-License-Identifier: MIT

package bills

import (
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// BookingID identifies the booking of one due date of a recurring item. The ids of its
// transactions follow from it, so two devices that book the same due date make the same records.
func BookingID(recurringID string, due time.Time) string {
	return occurrence("recurring:", recurringID, due)
}

// BookedPrefix is what every BookedKey begins with.
const BookedPrefix = "recurring-occurrence:recurring:"

// BookedKey is where the app remembers that it has booked a due date. It stays when the
// transactions are edited or deleted, so the due date is never booked again.
func BookedKey(recurringID string, due time.Time) string {
	return occurrence(BookedPrefix, recurringID, due)
}

func occurrence(prefix, recurringID string, due time.Time) string {
	var buf [96]byte
	b := append(buf[:0], prefix...)
	b = strconv.AppendQuote(b, recurringID)
	b = append(b, ':')
	b = due.AppendFormat(b, dateutil.Layout)
	return string(b)
}

// BookedOf returns the recurring item and the due date of a BookedKey, and false for another key.
func BookedOf(key string) (recurringID string, due time.Time, ok bool) {
	rest, ok := strings.CutPrefix(key, BookedPrefix)
	if !ok {
		return "", time.Time{}, false
	}
	quoted, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return "", time.Time{}, false
	}
	day, ok := strings.CutPrefix(rest[len(quoted):], ":")
	recurringID, err = strconv.Unquote(quoted)
	if !ok || err != nil {
		return "", time.Time{}, false
	}
	due, err = time.Parse(dateutil.Layout, day)
	return recurringID, due, err == nil && BookedKey(recurringID, due) == key
}

// SettledBy returns the question whether nothing is left to do about a due date of a bill: somebody
// marked it as paid, a transaction was matched to it, or the app has booked it. marked is read with
// Paid, links are all links of the household, and booked says whether something is stored at a
// BookedKey.
func SettledBy(marked map[string]int64, links []domain.TxnLink, booked func(key string) (bool, error)) Settled {
	matched := MatchesOf(links).ByDue
	return func(billID string, due time.Time) (bool, error) {
		if _, ok := marked[domain.OccurrenceKey(billID, due)]; ok {
			return true, nil
		}
		item, repeats := RecurringIDFromAccount(billID)
		if !repeats {
			return false, nil
		}
		if _, ok := matched[billmatch.Key(item, due)]; ok {
			return true, nil
		}
		return booked(BookedKey(item, due))
	}
}
