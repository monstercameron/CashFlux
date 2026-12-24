// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"io"
	"os"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// The households in testdata/firstday were saved by the app before the port. In each somebody added a budget
// of $100.00 and changed something. The app left the first day of the budget where it was when the period or
// the weeks changed, so a period could begin before the budget did. It had a limit of zero then.
func TestOldHouseholdsKeepTheLimitsSomebodySet(t *testing.T) {
	raw, err := os.ReadFile("testdata/firstday/households.json")
	if err != nil {
		t.Fatal(err)
	}
	var households map[string]json.RawMessage
	if err := json.Unmarshal(raw, &households); err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC) }
	const none = -1 // The budget is not on the page.
	type look struct {
		now, view time.Time // view is the first day of the month that is looked at.
		want      int64
	}
	then, april, back := day(3, 18), day(4, 10), day(3, 1)
	for name, looks := range map[string][]look{
		"weekly to monthly":                               {{then, back, 40000}, {april, day(4, 1), 40000}, {april, back, 40000}},
		"weekly to monthly, then other weeks":             {{then, back, 40000}, {april, day(4, 1), 40000}, {april, back, 40000}},
		"weekly to monthly in the next month":             {{day(4, 2), day(4, 1), 40000}, {april, day(4, 1), 40000}, {april, back, none}},
		"monday to sunday":                                {{then, back, 10000}, {april, day(4, 1), 10000}, {april, back, 10000}},
		"sunday to monday":                                {{then, back, 10000}, {april, day(4, 1), 10000}, {april, back, 10000}},
		"raise for good from May":                         {{day(5, 10), day(5, 1), 13000}, {day(5, 10), back, 13000}},
		"raise once from May":                             {{day(5, 10), day(5, 1), 10000}, {day(5, 10), back, 10000}},
		"new amount in the first month":                   {{then, back, 12000}, {april, day(4, 1), 12000}, {april, back, 12000}},
		"new amount in the first month, then other weeks": {{then, back, 12000}, {april, day(4, 1), 12000}, {april, back, 12000}},
	} {
		if households[name] == nil {
			t.Fatalf("there is no household %q", name)
		}
		for _, l := range looks {
			app, err := appstate.New(io.Discard, false)
			if err != nil {
				t.Fatal(err)
			}
			app.SetClock(func() time.Time { return l.now.Add(15 * time.Hour) })
			if err := app.ImportJSON(households[name]); err != nil {
				t.Fatal(name, err)
			}
			host, err := New(app, Options{})
			if err != nil {
				t.Fatal(err)
			}
			page, err := host.Budgets.Page(t.Context(), budgets.View{From: l.view, To: l.view.AddDate(0, 1, -1)})
			if err != nil {
				t.Fatal(name, err)
			}
			got := int64(none)
			for _, line := range page.Budgets {
				got = line.Limit.Amount
			}
			if got != l.want {
				t.Errorf("%s: on %s the month of %s has a limit of %d, want %d", name, l.now.Format(time.DateOnly), l.view.Format(time.DateOnly), got, l.want)
			}
		}
	}
}
