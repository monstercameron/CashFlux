// SPDX-License-Identifier: MIT

package domain

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
)

// PastCategory is a category that a recurring bill was filed under before somebody changed it.
type PastCategory struct {
	// Until is the last calendar day on which it held.
	Until      time.Time `json:"until"`
	CategoryID string    `json:"categoryId"`
}

// PastAccount is an account that a recurring bill was paid from before somebody changed it.
// Whose bill it is follows from the account, so past months keep counting it for the same person.
type PastAccount struct {
	// Until is the last calendar day on which it held.
	Until     time.Time `json:"until"`
	AccountID string    `json:"accountId"`
}

// HasHistory reports whether the bill records any earlier category or account.
func (r Recurring) HasHistory() bool {
	return len(r.PastCategories) > 0 || len(r.PastAccounts) > 0
}

// CategoryOn returns the category under which the bill was filed on day.
func (r Recurring) CategoryOn(day time.Time) string {
	if len(r.PastCategories) == 0 {
		return r.CategoryID
	}
	d := dateutil.CalendarDayUTC(day)
	for _, past := range r.PastCategories {
		if !d.After(dateutil.CalendarDayUTC(past.Until)) {
			return past.CategoryID
		}
	}
	return r.CategoryID
}

// AccountOn returns the account from which the bill was paid on day.
func (r Recurring) AccountOn(day time.Time) string {
	if len(r.PastAccounts) == 0 {
		return r.AccountID
	}
	d := dateutil.CalendarDayUTC(day)
	for _, past := range r.PastAccounts {
		if !d.After(dateutil.CalendarDayUTC(past.Until)) {
			return past.AccountID
		}
	}
	return r.AccountID
}

// ForHistoryOn returns the bill with the category and account that held on day.
func (r Recurring) ForHistoryOn(day time.Time) Recurring {
	if !r.HasHistory() {
		return r
	}
	r.CategoryID = r.CategoryOn(day)
	r.AccountID = r.AccountOn(day)
	return r
}

// KeepCategory records before.CategoryID as holding through until when CategoryID changed.
// Changing twice on the same day keeps the value that held on the day before; reverting removes it.
func (r Recurring) KeepCategory(before Recurring, until time.Time) Recurring {
	past := slices.Clone(before.PastCategories)
	if r.CategoryID == before.CategoryID {
		r.PastCategories = past
		return r
	}
	until = dateutil.CalendarDayUTC(until)
	if !before.CreatedAt.IsZero() && until.Before(dateutil.CalendarDayUTC(before.CreatedAt)) {
		r.PastCategories = past
		return r
	}
	if n := len(past); n > 0 && !until.After(dateutil.CalendarDayUTC(past[n-1].Until)) {
		if past[n-1].CategoryID == r.CategoryID {
			past = past[:n-1]
		}
		if len(past) == 0 {
			past = nil
		}
		r.PastCategories = past
		return r
	}
	r.PastCategories = append(past, PastCategory{Until: until, CategoryID: before.CategoryID})
	return r
}

// KeepAccount records before.AccountID as holding through until when AccountID changed.
// Changing twice on the same day keeps the value that held on the day before; reverting removes it.
func (r Recurring) KeepAccount(before Recurring, until time.Time) Recurring {
	past := slices.Clone(before.PastAccounts)
	if r.AccountID == before.AccountID {
		r.PastAccounts = past
		return r
	}
	until = dateutil.CalendarDayUTC(until)
	if !before.CreatedAt.IsZero() && until.Before(dateutil.CalendarDayUTC(before.CreatedAt)) {
		r.PastAccounts = past
		return r
	}
	if n := len(past); n > 0 && !until.After(dateutil.CalendarDayUTC(past[n-1].Until)) {
		if past[n-1].AccountID == r.AccountID {
			past = past[:n-1]
		}
		if len(past) == 0 {
			past = nil
		}
		r.PastAccounts = past
		return r
	}
	r.PastAccounts = append(past, PastAccount{Until: until, AccountID: before.AccountID})
	return r
}
