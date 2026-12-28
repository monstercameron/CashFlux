// SPDX-License-Identifier: MIT

package store

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

// nameRecurring gives every recurring item a name and an ID on ingress. The app never saves one
// without them, but a file from elsewhere can have one, and what adds up the bills skips it: the
// money would be missing from every list and sum, and nobody would be told. With a name it is
// counted, and somebody can find it and mend it. The caller's dataset is preserved.
//
// The name is saved, so it is always the one of the source language: two devices that load the same
// file have to end up with the same item, whatever language they show. Loading is no command of the
// kernel, so this is no step of undo and nothing that Activity tells about somebody.
func nameRecurring(ds Dataset) Dataset {
	nameless := func(r domain.Recurring) bool { return r.ID == "" || strings.TrimSpace(r.Label) == "" }
	if !slices.ContainsFunc(ds.Recurring, nameless) {
		return ds
	}
	items := slices.Clone(ds.Recurring)
	taken := make(map[string]bool, len(items))
	for _, r := range items {
		taken[r.ID] = true
	}
	for i := range items {
		r := &items[i]
		if r.ID == "" {
			r.ID = recurringID(*r, taken)
			taken[r.ID] = true
		}
		if strings.TrimSpace(r.Label) == "" {
			r.Label = kerneltext.Say("recurring.unnamed.payment")
			if r.Amount.IsPositive() {
				r.Label = kerneltext.Say("recurring.unnamed.income")
			}
		}
	}
	ds.Recurring = items
	return ds
}

// recurringID makes an ID from what the item says, so that the same file gives the same ID on every
// device and every time it is read. Items that say the same are numbered in the order of the file.
func recurringID(r domain.Recurring, taken map[string]bool) string {
	said := fmt.Sprintf("%q %d %s %s %s %q", r.Label, r.Amount.Amount, r.Amount.Currency, r.Cadence, r.NextDue.Format(time.DateOnly), r.AccountID)
	base := fmt.Sprintf("recurring-%x", sha256.Sum256([]byte(said)))[:26]
	id := base
	for n := 2; taken[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
