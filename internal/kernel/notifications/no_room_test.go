// SPDX-License-Identifier: MIT

package notifications_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
)

// Messages that take the room of an alert that was read do not make it a new one, when its payment is deleted
// and put back afterwards.
func TestAMessageTakesTheRoomOfAnAlertThatWasRead(t *testing.T) {
	f, n := checked(t)
	if _, err := n.SetRead(t.Context(), true, sofa); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(kerneltest.Now.Add(time.Hour))
	for i := range notifyfeed.Limit {
		note := notifications.Note{ID: fmt.Sprint("note", i), Severity: notifications.Critical, Title: copytext.Plain("A note")}
		if _, err := n.Post(t.Context(), note); err != nil {
			t.Fatal(err)
		}
	}
	if slices.Contains(ids(page(t, n, notifications.Lens{})), sofa) {
		t.Fatal("there is still room for the earlier alert")
	}
	if _, err := n.DismissAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(t, n)

	deleted, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.delete", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "sofa")
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}
	check(t, n)
	if _, err := f.Kernel.Undo(t.Context(), deleted); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(alertIDs(check(t, n).New), sofa) {
		t.Error("the alert that was read is announced again")
	}
	listed := false
	for _, entry := range page(t, n, notifications.Lens{}).Entries {
		for _, alert := range entry.Alerts {
			listed = listed || alert.ID == sofa && alert.Read
		}
	}
	if !listed {
		t.Error("the alert that was read is not there as a read one")
	}
}

// When something that is stored cannot be read, a check says so and changes nothing, so that no alert goes as if
// its reason had ended.
func TestACheckOfDamagedBooksChangesNothing(t *testing.T) {
	for _, place := range [][2]string{
		{"transactions", "damaged"}, {"accounts", "damaged"}, {"recurring", "damaged"}, {"budgets", "damaged"}, {"tasks", "damaged"},
		{"appkv", "cashflux:notify:feed"}, {"appkv", "cashflux:notify:delivered"}, {"appkv", "cashflux:notify:answers"},
	} {
		t.Run(place[0]+" "+place[1], func(t *testing.T) {
			f, n := checked(t)
			f.Unreadable("one record is damaged on purpose")
			f.Store.Write(t, place[0], place[1], 5)
			before := f.Store.Dump()
			if raised, err := n.Check(t.Context()); err == nil {
				t.Errorf("the check went through and raised %+v", raised.New)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("the check changed something")
			}
		})
	}
}

// An alert of an older version has no amount, so the page shows the one of its payment.
func TestAnOldAlertShowsTheAmountOfItsPayment(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "appkv", "cashflux:notify:feed", `[{"id":"`+sofa+`","title":"Large payment","severity":"warning","at":1773700000}]`)
	for _, entry := range page(t, n, notifications.Lens{}).Entries {
		for _, alert := range entry.Alerts {
			if alert.ID == sofa && alert.Amount != nil && *alert.Amount == usd(60000) {
				return
			}
		}
	}
	t.Error("the amount of the payment is not shown")
}
