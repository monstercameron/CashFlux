// SPDX-License-Identifier: MIT

// Package docexpiry decides which filed documents need a reminder to renew them, such as an
// insurance policy or a registration, and which of the existing reminders are over because a newer
// document of the same kind was filed.
package docexpiry

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// DefaultLeadDays is how many days before a document runs out its reminder appears.
const DefaultLeadDays = 30

// TaskField is the custom field a reminder's task keeps its Reminder.Key in.
const TaskField = "docExpiryKey"

// TaskKey returns the key of the reminder a task was made for, or "" for any other task.
func TaskKey(t domain.Task) string {
	key, _ := t.Custom[TaskField].(string)
	return key
}

// Reminder is one document that has to be renewed soon.
type Reminder struct {
	AccountID  string
	ArtifactID string
	Label      string
	ExpiresAt  time.Time
	// Key names what to renew and when, so each renewal gets one reminder of its own.
	Key string
}

// MadeFor reports whether a task is the one for this reminder. A new one has the key as its id;
// those made by older versions carry a key without the day.
func (r Reminder) MadeFor(t domain.Task) bool {
	key := TaskKey(t)
	return t.ID == r.Key || key == r.Key || key == subject(r.Key) && dateutil.DayStart(t.Due).Equal(dateutil.DayStart(r.ExpiresAt))
}

// key puts documents with the same label under one subject, and a document without one under a
// subject of its own.
func key(accountID string, d domain.AccountDocRef) string {
	return "docexpiry:" + accountID + ":" + cmp.Or(d.LabelKey(), d.ArtifactID) + dayMark + dateutil.FormatDate(d.ExpiresAt)
}

// dayMark separates the subject of a key from the day.
const dayMark = "@"

func subject(key string) string { return key[:max(0, strings.LastIndex(key, dayMark))] }

// superseded reports whether doc i is replaced by a strictly-newer document of the
// same label on the same account. A blank label can never be superseded (no join
// key), so each label-less document stands alone.
func superseded(docs []domain.AccountDocRef, i int) bool {
	k := docs[i].LabelKey()
	if k == "" {
		return false
	}
	for j := range docs {
		if j == i {
			continue
		}
		if docs[j].LabelKey() == k && docs[j].AttachedAt.After(docs[i].AttachedAt) {
			return true
		}
	}
	return false
}

// DueReminders returns the reminders for the documents of all accounts that run out within lead
// days of today, or already have. A document replaced by a newer one with the same label needs
// none. The one that runs out first comes first.
func DueReminders(accounts []domain.Account, leadDays int, today time.Time) []Reminder {
	var due []Reminder
	for _, account := range accounts {
		for i, d := range account.DocRefs {
			if d.ExpiresAt.IsZero() || d.ArtifactID == "" || superseded(account.DocRefs, i) ||
				today.Before(d.ExpiresAt.AddDate(0, 0, -leadDays)) {
				continue
			}
			r := Reminder{AccountID: account.ID, ArtifactID: d.ArtifactID, Label: d.Label, ExpiresAt: d.ExpiresAt, Key: key(account.ID, d)}
			if !slices.ContainsFunc(due, func(other Reminder) bool { return other.Key == r.Key }) {
				due = append(due, r)
			}
		}
	}
	slices.SortStableFunc(due, func(a, b Reminder) int {
		return cmp.Or(a.ExpiresAt.Compare(b.ExpiresAt), cmp.Compare(a.Key, b.Key))
	})
	return due
}

// Plan compares the reminders that are due with the tasks there are. missing are the reminders
// without a task, whether open or done, and over the open tasks whose document was renewed or
// removed.
func Plan(due []Reminder, tasks []domain.Task) (missing []Reminder, over []domain.Task) {
	for _, r := range due {
		if !slices.ContainsFunc(tasks, r.MadeFor) {
			missing = append(missing, r)
		}
	}
	for _, t := range tasks {
		if TaskKey(t) != "" && t.Status != domain.StatusDone &&
			!slices.ContainsFunc(due, func(r Reminder) bool { return r.MadeFor(t) }) {
			over = append(over, t)
		}
	}
	return missing, over
}
