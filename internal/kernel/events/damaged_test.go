// SPDX-License-Identifier: MIT

package events_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/events"
)

// A record that cannot be read is an error everywhere. A cost without it would look complete.
func TestADamagedRecordIsAnError(t *testing.T) {
	for _, table := range []string{"transactions", "events", "accounts", "categories", "txnlinks", "payeealiases", "settings"} {
		t.Run(table, func(t *testing.T) {
			f, api := household(t)
			if _, err := api.Add(t.Context(), trip()); err != nil {
				t.Fatal(err)
			}
			choosing, err := api.Choosing(t.Context(), "trip")
			if err != nil {
				t.Fatal(err)
			}
			choice, second := events.Choice{EventID: "trip"}, trip()
			for _, payment := range choosing.Payments {
				choice.Leave = append(choice.Leave, payment.Ref)
			}
			second.ID = "second"

			f.Unreadable("a record is damaged on purpose")
			id := "damaged"
			if table == "settings" {
				id = "app"
			}
			f.Store.Write(t, table, id, 7)
			before := f.Store.Dump()
			fails := func(what string, err error) {
				t.Helper()
				if err == nil {
					t.Errorf("%s says nothing", what)
				}
			}
			_, err = api.Page(t.Context())
			fails("Page", err)
			_, err = api.Choosing(t.Context(), "trip")
			fails("Choosing", err)
			_, err = api.Cost(t.Context(), []string{"first-day"})
			fails("Cost", err)
			_, err = api.Course(t.Context(), "trip")
			fails("Course", err)
			if table == "settings" {
				return // what belongs to an event does not depend on them
			}
			_, err = api.Choose(t.Context(), choice)
			fails("Choose", err)
			_, err = api.SetTagged(t.Context(), "trip", "after", true)
			fails("SetTagged", err)
			_, err = api.Add(t.Context(), second)
			fails("Add", err)
			_, err = api.Edit(t.Context(), events.Edit{Draft: choosing.Event.Draft, Stamp: choosing.Event.Stamp})
			fails("Edit", err)
			if table == "txnlinks" {
				_, err = api.Remove(t.Context(), "trip")
				fails("Remove", err)
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("something was written")
			}
		})
	}
}
