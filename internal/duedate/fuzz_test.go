// SPDX-License-Identifier: MIT

package duedate

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// FuzzParse types anything into the line of a to-do or of a transaction. The words are all there
// afterwards, in the title or in what was read as a day, and a day is one that a household can have.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{"pay rent on friday", "in 99999999999 days", "in 9223372036854775807 weeks", "31 february", "29/2/2027", "every 0 days", "the 45th", "next next friday", "12026-01-01", "0000-00-00", "-1/-1", "el viernes que viene", "\x00 mon \xff", "ｆｒｉ"} {
		f.Add(seed, int64(1_800_000_000))
	}
	f.Fuzz(func(t *testing.T, text string, unix int64) {
		now := time.Date(1950, 1, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, int(uint64(unix)%80_000))
		for _, how := range []How{{}, {Order: DayFirst, WeekStart: time.Monday, Spanish: true}, {Order: EitherWay}} {
			for name, draft := range map[string]Draft{"Parse": how.Parse(text, now), "ParsePast": how.ParsePast(text, now)} {
				words := strings.Fields(text)
				if len(words) != len(draft.Kept) {
					t.Fatalf("%s(%q): %d words, and %d are accounted for", name, text, len(words), len(draft.Kept))
				}
				if !draft.Found() && plain(text) != plain(draft.Title) {
					t.Errorf("%s(%q) found nothing and made the title %q", name, text, draft.Title)
				}
				if due := draft.Due; !due.IsZero() && (dateutil.Mistyped(due) || due.Hour() != 0) {
					t.Errorf("%s(%q) at %s is %s", name, text, now.Format(time.DateOnly), due)
				}
			}
		}
	})
}

// plain is a text without what a title loses at its end.
func plain(text string) string {
	return strings.TrimRight(strings.Join(strings.Fields(text), " "), " ,;:-")
}

// A to-do "in 99999999999 days" was due in the year 273792650.
func TestAMistypedDayStaysInTheTitle(t *testing.T) {
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for _, text := range []string{"call in 99999999999 days", "call in 9223372036854775807 weeks", "call in 3000 years", "call 1/2/20266", "call 1/2/-5", "call 0202-01-01"} {
		if got := Parse(text, now); got.Found() || got.Title != text {
			t.Errorf("%q: due %s, title %q", text, got.Due, got.Title)
		}
	}
	if got := (How{Spanish: true}).Parse("llamar en 99999999 días", now); got.Found() {
		t.Errorf("in Spanish: due %s", got.Due)
	}
}
