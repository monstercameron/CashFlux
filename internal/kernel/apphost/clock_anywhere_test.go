// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A clock on the wall that shows the same means the same everywhere: every page, and what a person saves, is the same in
// Auckland and in Honolulu as in Greenwich. What compares a moment with a day, which is midnight in Greenwich, breaks it.
func TestTheSameClockSaysTheSameEverywhere(t *testing.T) {
	t.Parallel()
	for _, clock := range []string{"2026-07-01 00:30", "2026-07-31 23:30"} {
		want := pagesAt(t, clock, time.UTC)
		for _, hours := range []int{14, -11} {
			got := pagesAt(t, clock, time.FixedZone("there", hours*3600))
			for name, page := range want {
				if at := firstOther(got[name], page); at >= 0 {
					t.Errorf("%s at %+d hours, %s:\n  there     …%s\n  Greenwich …%s", clock, hours, name, around(got[name], at), around(page, at))
				}
			}
		}
	}
}

// pagesAt opens the example household somewhere, adds budgets and a payment of today, and returns all pages.
func pagesAt(t *testing.T, clock string, where *time.Location) map[string]string {
	t.Helper()
	now, err := time.ParseInLocation("2006-01-02 15:04", clock, where)
	if err != nil {
		t.Fatal(err)
	}
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	app.SetClock(func() time.Time { return now })
	today := dateutil.CalendarDayUTC(now)
	if err := app.Store().Load(store.SampleDatasetAt(today)); err != nil {
		t.Fatal(err)
	}
	h, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, every := range []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks} {
		edited(t, h.Kernel, func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Categories, domain.Category{ID: string(every), Name: "Every " + string(every), Kind: domain.KindExpense})
		})
		answered(h.Budgets.Add(ctx, budgets.Draft{ID: string(every), Name: "Every " + string(every), OwnerID: domain.GroupOwnerID, CategoryIDs: []string{string(every)}, Period: every,
			Amount: money.New(100_00, "USD"), Day: today, CarryOver: true}))(t)
		paid := money.New(25_00, "USD")
		answered(h.Transactions.Add(ctx, transactions.Draft{ID: "paid-" + string(every), Amount: &paid, Payee: "Corner shop", CategoryID: string(every), AccountID: "acct-checking", Day: today}))(t)
		answered(h.Budgets.Raise(ctx, budgets.Raise{ID: string(every), Stamp: budgetStampOf(t, h, string(every)), Day: today, Amount: money.New(5_00, "USD")}))(t)
	}

	out := map[string]string{}
	host := reflect.ValueOf(h).Elem()
	for i := range host.NumField() {
		area, name := host.Field(i), host.Type().Field(i).Name
		if area.Kind() != reflect.Interface || area.IsNil() || name == "Pages" || !area.MethodByName("Page").IsValid() {
			continue
		}
		page := area.MethodByName("Page")
		in := []reflect.Value{reflect.ValueOf(ctx)}
		for j := 1; j < page.Type().NumIn(); j++ {
			in = append(in, reflect.Zero(page.Type().In(j)))
		}
		seen := page.Call(in)
		if err, _ := seen[len(seen)-1].Interface().(error); err != nil {
			continue // a page that needs more than nothing to open
		}
		out[name] = onTheWall(seen[0])
	}
	out["Budgets, the year"] = onTheWall(reflect.ValueOf(answered(h.Budgets.Year(ctx, today.Year(), ""))(t)))
	out["Budgets, finishing"] = onTheWall(reflect.ValueOf(answered(h.Budgets.Closing(ctx, dateutil.AddMonths(dateutil.MonthStart(today), -1), ""))(t)))
	for _, question := range []string{"am I over budget", "how much did I spend this month", "what bills are due", "what can I spend"} {
		out["Assistant, "+question] = onTheWall(reflect.ValueOf(answered(h.Assistant.Answer(ctx, question))(t)))
	}
	out["the records of the budgets"] = onTheWall(reflect.ValueOf(answered(kernel.Query(ctx, h.Kernel, func(r kernel.Reader) ([]domain.Budget, error) { return kernel.List(r, kernel.Budgets) }))(t)))
	return out
}

func budgetStampOf(t *testing.T, h *Host, id string) kernel.Stamp {
	t.Helper()
	return answered(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(r, kernel.Budgets, id) }))(t)
}

// madeAnew are the ids that chance makes, of the changes in the history.
var madeAnew = regexp.MustCompile(`^[0-9a-f]{32}$`)

// onTheWall writes a page down with every time as the clock there shows it. Left out is what really
// is a moment: stamps, and when a change or an answer was made.
func onTheWall(v reflect.Value) string {
	var out strings.Builder
	write := func(what any) { fmt.Fprint(&out, what, " ") }
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		switch at := v.Interface().(type) {
		case time.Time:
			write(at.Format("2006-01-02T15:04:05"))
			return
		case kernel.Stamp:
			return
		}
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if field := v.Type().Field(i); field.IsExported() && field.Name != "At" && field.Name != "AtSec" {
					write(v.Type().Field(i).Name)
					walk(v.Field(i))
				}
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			keys := v.MapKeys()
			slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
			for _, key := range keys {
				write(key)
				walk(v.MapIndex(key))
			}
		case reflect.Func, reflect.Chan:
		default:
			if v.Kind() == reflect.String && madeAnew.MatchString(v.String()) {
				write("an id")
				return
			}
			write(v)
		}
	}
	walk(v)
	return out.String()
}

// firstOther returns where two texts begin to differ, or -1.
func firstOther(a, b string) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return min(len(a), len(b))
	}
	return -1
}

func around(text string, at int) string { return text[max(0, at-120):min(len(text), at+80)] }
