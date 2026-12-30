// SPDX-License-Identifier: MIT

package reconcile

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// DraftKey is the name of the saved value that holds an account's unfinished reconciliation.
func DraftKey(accountID string) string { return "cashflux:reconcile:draft:" + accountID }

// maxForms is how many forms of an account are kept: the present one and those that an Undo brings back.
const maxForms = 24

// form is what somebody typed for one statement. Since is domain.Account.StatementSince of its time.
type form struct {
	Since time.Time `json:"since,omitzero"`
	Draft string    `json:"draft"`
}

// forms reads the saved value. Before an account ever began a second form, it is just the first one.
func forms(raw string) []form {
	if raw == "" {
		return nil
	}
	var out []form
	if strings.HasPrefix(raw, "[") && json.Unmarshal([]byte(raw), &out) == nil {
		return out
	}
	return []form{{Draft: raw}}
}

// Draft is the unfinished form in the saved value of an account whose present form began at since. It is
// empty when there is none.
func Draft(raw string, since time.Time) string {
	for _, f := range forms(raw) {
		if f.Since.Equal(since) {
			return f.Draft
		}
	}
	return ""
}

// WithDraft puts the present form into the saved value, and keeps the others for an Undo.
func WithDraft(raw string, since time.Time, draft string) (string, error) {
	kept := slices.DeleteFunc(forms(raw), func(f form) bool { return f.Since.Equal(since) })
	if len(kept) == 0 && since.IsZero() {
		return draft, nil
	}
	kept = append(kept, form{Since: since, Draft: draft})
	slices.SortStableFunc(kept, func(a, b form) int { return a.Since.Compare(b.Since) })
	out, err := json.Marshal(kept[max(0, len(kept)-maxForms):])
	if err != nil {
		return "", fmt.Errorf("reconcile: write the forms of an account: %w", err)
	}
	return string(out), nil
}

// lastYear is the last one after which there still is a time that can be saved.
const lastYear = 9998

// NextForm is when the form after the present one begins: now, or just after every form there is. Damaged ones at the
// end of time do not count, for nothing that can be saved comes after them.
func NextForm(raw string, since, now time.Time) time.Time {
	var last time.Time
	for _, f := range append(forms(raw), form{Since: since}) {
		if f.Since.After(last) && f.Since.Year() <= lastYear {
			last = f.Since
		}
	}
	if now.After(last) {
		return now.UTC()
	}
	return last.Add(time.Nanosecond).UTC()
}
