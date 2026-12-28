// SPDX-License-Identifier: MIT

package notifications_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
)

// reminded checks for alerts on a day at ten and returns the reminder of a backup, "" for none.
func reminded(t *testing.T, f *kerneltest.Fixture, n notifications.API, on time.Time) string {
	t.Helper()
	f.Clock.Set(on.Add(10 * time.Hour))
	check(t, n)
	var found []string
	for _, id := range ids(page(t, n, notifications.Lens{Tab: notifications.Watching})) {
		if strings.HasPrefix(id, "default-backup@") {
			found = append(found, id)
		}
	}
	if len(found) > 1 {
		t.Fatalf("on %s there are %q", on.Format(time.DateOnly), found)
	}
	return strings.Join(found, "")
}

func dismissed(t *testing.T, n notifications.API, id string) notifications.Dismissed {
	t.Helper()
	out, err := n.Dismiss(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A dismissed reminder of a backup stays away for a whole period, whatever month or week begins meanwhile.
func TestADismissedBackupReminderStaysAwayForAPeriod(t *testing.T) {
	for name, tc := range map[string]struct {
		cadence, last string
		first, again  time.Time // the days on which it comes
	}{
		"monthly, at the end of a short month": {"monthly", "2026-01-31T09:00:00Z", day(time.February, 28), day(time.March, 28)},
		"weekly, before a Monday":              {"weekly", "2026-02-01T09:00:00Z", day(time.February, 8), day(time.February, 15)},
		"never backed up":                      {"monthly", "", day(time.January, 20), day(time.February, 20)},
	} {
		t.Run(name, func(t *testing.T) {
			f, n := household(t)
			f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", tc.last)
			f.Store.Write(t, "settingskv", "cashflux:backupCadence", tc.cadence)
			if tc.last != "" {
				if id := reminded(t, f, n, tc.first.AddDate(0, 0, -1)); id != "" {
					t.Errorf("too early: %s", id)
				}
			}
			for _, comes := range []time.Time{tc.first, tc.again} {
				id := reminded(t, f, n, comes)
				if id == "" {
					t.Fatalf("nothing on %s", comes.Format(time.DateOnly))
				}
				for d := range 3 { // it is the same one until somebody answers it
					if now := reminded(t, f, n, comes.AddDate(0, 0, d)); now != id {
						t.Errorf("%d days later it is %q, not %q", d, now, id)
					}
				}
				f.Clock.Set(comes.Add(10 * time.Hour))
				dismissed(t, n, id)
				if comes.Equal(tc.again) {
					break
				}
				for on := comes; on.Before(tc.again); on = on.AddDate(0, 0, 1) {
					if id := reminded(t, f, n, on); id != "" {
						t.Errorf("%s is there on %s", id, on.Format(time.DateOnly))
					}
				}
			}
		})
	}
}

// A backup after the dismissal starts the period anew.
func TestABackupAfterTheDismissalStartsThePeriodAnew(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-02-10T09:00:00Z")
	dismissed(t, n, reminded(t, f, n, day(time.March, 10)))
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-03-20T09:00:00Z")
	for on := day(time.March, 20); on.Before(day(time.April, 20)); on = on.AddDate(0, 0, 1) {
		if id := reminded(t, f, n, on); id != "" {
			t.Fatalf("%s is there on %s", id, on.Format(time.DateOnly))
		}
	}
	if reminded(t, f, n, day(time.April, 20)) == "" {
		t.Error("it did not come a month after the backup")
	}
}

// Taking the dismissal back brings the same reminder back, also after the next check.
func TestADismissedBackupReminderCanBePutBack(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-02-10T09:00:00Z")
	id := reminded(t, f, n, day(time.March, 10))
	gone := dismissed(t, n, id)
	if now := reminded(t, f, n, day(time.March, 11)); now != "" {
		t.Fatalf("%s is still there", now)
	}
	if _, err := n.Restore(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	for _, on := range []time.Time{day(time.March, 11), day(time.March, 12), day(time.April, 30)} {
		if now := reminded(t, f, n, on); now != id {
			t.Errorf("on %s it is %q, not %q", on.Format(time.DateOnly), now, id)
		}
	}
}

// One that nobody answers stays the same one, also when the dismissal before it is long ago, and is raised once.
func TestAnUnansweredBackupReminderIsRaisedOnce(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-02-10T09:00:00Z")
	dismissed(t, n, reminded(t, f, n, day(time.March, 10)))
	id := reminded(t, f, n, day(time.April, 10))
	for on := day(time.April, 11); on.Before(day(time.September, 1)); on = on.AddDate(0, 0, 1) {
		f.Clock.Set(on.Add(10 * time.Hour))
		if raised := check(t, n); slices.ContainsFunc(raised.New, func(a notifications.Alert) bool { return a.Kind == notifications.BackupDue }) {
			t.Fatalf("raised again on %s", on.Format(time.DateOnly))
		}
	}
	if now := reminded(t, f, n, day(time.September, 1)); now != id || id == "" {
		t.Errorf("it is %q, not %q", now, id)
	}
}

// An earlier version noted no time of the dismissal and named the reminder after the month.
func TestABackupReminderDismissedInAnEarlierVersion(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-01-31T09:00:00Z")
	raised := day(time.February, 28).Add(9 * time.Hour).Unix()
	f.Store.Write(t, "appkv", "cashflux:notify:answers", fmt.Sprintf(`[{"id":"default-backup@backup@2026-02","dismissed":true,"at":%d}]`, raised))
	if id := reminded(t, f, n, day(time.March, 1)); id != "" {
		t.Errorf("%s is there a day after", id)
	}
	if reminded(t, f, n, day(time.March, 28)) == "" {
		t.Error("it did not come a month later")
	}
}
