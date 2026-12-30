// SPDX-License-Identifier: MIT

//go:build !js || !wasm

// Lives of bills, the part that does not depend on how a month is worked out: a removed bill is nowhere, files and
// sync keep what is over, deleting other things around a bill, lists that may not grow without end, and clocks.
// It needs bill_life_test.go. Only the kernel's API and saved files are used.
package apphost_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// says reports whether a value holds a text anywhere: in a field, a list, a map, or behind a pointer.
func says(v reflect.Value, text string, deep int, seen map[uintptr]bool) (path string, found bool) {
	if deep > 14 || !v.IsValid() {
		return "", false
	}
	switch v.Kind() {
	case reflect.String:
		return "", strings.Contains(strings.ToLower(v.String()), text)
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return "", false
		}
		seen[v.Pointer()] = true
		return says(v.Elem(), text, deep+1, seen)
	case reflect.Interface:
		return says(v.Elem(), text, deep+1, seen)
	case reflect.Struct:
		for i := range v.NumField() {
			if path, ok := says(v.Field(i), text, deep+1, seen); ok {
				return "." + v.Type().Field(i).Name + path, true
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 && v.Kind() == reflect.Slice {
			return "", strings.Contains(strings.ToLower(string(v.Bytes())), text)
		}
		for i := range v.Len() {
			if path, ok := says(v.Index(i), text, deep+1, seen); ok {
				return fmt.Sprintf("[%d]%s", i, path), true
			}
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if _, ok := says(key, text, deep+1, seen); ok {
				return fmt.Sprintf("{%v}", key), true
			}
			if path, ok := says(v.MapIndex(key), text, deep+1, seen); ok {
				return fmt.Sprintf("{%v}%s", key, path), true
			}
		}
	}
	return "", false
}

// changes reports whether a method changes something: it answers with a receipt.
func changes(method reflect.Type) bool {
	receipt := reflect.TypeFor[kernel.Receipt]()
	for i := range method.NumOut() {
		out := method.Out(i)
		if out == receipt {
			return true
		}
		if out.Kind() == reflect.Struct {
			if f, ok := out.FieldByName("Receipt"); ok && f.Type == receipt {
				return true
			}
		}
	}
	return false
}

// places asks every question of every area that needs no answer first (its arguments are empty), and returns where a text
// is said. Activity is left out: it tells what was done, and that names what is gone.
func (l *billLife) places(text string) map[string]string {
	l.t.Helper()
	out := map[string]string{}
	host := reflect.ValueOf(l.host).Elem()
	for i := range host.NumField() {
		area, name := host.Field(i), host.Type().Field(i).Name
		if area.Kind() != reflect.Interface || area.IsNil() || name == "Activity" || name == "Settings" || name == "Admin" || strings.HasPrefix(name, "Old") {
			continue
		}
		for j := range area.NumMethod() {
			method, called := area.Method(j), area.Type().Method(j).Name
			kind := method.Type()
			if kind.IsVariadic() || changes(kind) || kind.NumOut() != 2 || kind.NumIn() == 0 || kind.In(0) != reflect.TypeFor[context.Context]() {
				continue
			}
			in := []reflect.Value{reflect.ValueOf(l.t.Context())}
			for k := 1; k < kind.NumIn(); k++ {
				in = append(in, reflect.Zero(kind.In(k)))
			}
			func() {
				defer func() { _ = recover() }() // an empty question that an area does not expect
				answer := method.Call(in)
				if err, _ := answer[1].Interface().(error); err != nil {
					return
				}
				if path, ok := says(answer[0], text, 0, map[uintptr]bool{}); ok {
					out[name+"."+called] = path
				}
			}()
		}
	}
	return out
}

// A removed bill is on no page and in no answer. It was paid under another name, so that only the bill itself has this one.
func TestARemovedBillIsNowhere(t *testing.T) {
	const secret = "zyxwvut"
	l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
	l.spread("ins", 600_00, lifeYearly, on2026(2, 28))
	l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(2, 10), false)
	l.on(2, 10)
	l.pay("car", on2026(2, 10), 1400_00)
	l.on(2, 28)
	l.pay("ins", on2026(2, 28), 640_00)
	l.on(3, 5)
	l.edit("ins", "a name", func(f *recurring.Form) { f.Name = "Zyxwvut one" })
	l.edit("car", "a name", func(f *recurring.Form) { f.Name = "Zyxwvut two" })
	there := l.places(secret)
	t.Logf("while it is there, %d answers name it: %v", len(there), slices.Sorted(maps.Keys(there)))
	if len(there) < 5 {
		t.Fatal("the search does not see a bill that is there")
	}
	l.remove("ins")
	l.remove("car")
	for _, day := range []time.Time{on2026(3, 5), on2026(4, 12)} {
		l.on(day.Month(), day.Day())
		for where, path := range l.places(secret) {
			t.Errorf("%s: %s still names the removed bill, at %s", day.Format("Jan 2"), where, path)
		}
	}
	for _, id := range []string{"ins", "car"} {
		if _, err := l.host.Recurring.Item(t.Context(), id); err == nil {
			t.Errorf("the page of %s still opens", id)
		}
		if _, err := l.host.Recurring.Form(t.Context(), id); err == nil {
			t.Errorf("the form of %s still opens", id)
		}
		if _, err := l.host.Recurring.Pause(t.Context(), id, true); err == nil {
			t.Errorf("%s can still be paused", id)
		}
		if _, err := l.host.Recurring.Pay(t.Context(), recurring.Payment{ID: id, Due: on2026(4, 10)}); err == nil {
			t.Errorf("%s can still be paid", id)
		}
	}
	if posted, err := l.host.Recurring.PostDue(t.Context()); err != nil || posted.Count != 0 {
		t.Errorf("a removed bill books itself: %+v, %v", posted, err)
	}
}

// Its old payment stays as it was. What it says about the bill leads somewhere, or it says nothing.
func TestThePaymentOfARemovedBill(t *testing.T) {
	l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
	l.spread("ins", 600_00, lifeYearly, on2026(2, 28))
	l.on(2, 28)
	l.pay("ins", on2026(2, 28), 600_00)
	l.on(3, 5)
	l.remove("ins")
	l.buys("later", "ins", "Home", 600_00)
	all, err := kernel.Query(t.Context(), l.host.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	l.ok(kernel.Receipt{}, err)
	for _, x := range all {
		detail, err := l.host.Transactions.Transaction(t.Context(), x.ID)
		l.ok(kernel.Receipt{}, err)
		for _, b := range detail.Belongs {
			if _, err := l.host.Recurring.Item(t.Context(), b.RecordID); b.RecordID != "" && strings.Contains(strings.ToLower(fmt.Sprintf("%v", b.Kind)), "bill") && err != nil {
				t.Errorf("the payment of %s leads to %s, which does not open: %v", x.Date.Format("Jan 2"), b.RecordID, err)
			}
		}
		if x.ID == "later" && detail.HasBill {
			t.Error("a new payment counts as one of the removed bill, so nobody can make a bill of it")
		}
	}
}

// story is paid and removed: an insurance (spread, dearer, late) and a loan bill. Months over: January to April.
func story(t *testing.T) *billLife {
	l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
	l.spread("ins", 600_00, lifeYearly, on2026(2, 20))
	l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(2, 10), false)
	l.on(2, 10)
	l.pay("car", on2026(2, 10), 1400_00)
	l.on(3, 3)
	l.pay("ins", on2026(2, 20), 640_00)
	l.on(4, 10)
	l.remove("ins")
	l.remove("car")
	l.on(5, 3)
	return l
}

func (l *billLife) file() []byte {
	l.t.Helper()
	raw, err := l.app.ExportJSON()
	l.ok(kernel.Receipt{}, err)
	return raw
}

// opened is another device with that file.
func (l *billLife) opened(raw []byte) *billLife {
	l.t.Helper()
	app, err := appstate.New(io.Discard, false)
	l.ok(kernel.Receipt{}, err)
	other := &billLife{t: l.t, app: app, now: l.now, dev: new(household.Memory), budgets: l.budgets}
	app.SetClock(func() time.Time { return other.now })
	other.host, err = apphost.New(app, apphost.Options{Device: other.dev})
	l.ok(kernel.Receipt{}, err)
	l.ok(kernel.Receipt{}, app.ImportJSON(raw))
	_ = other.dev.Choose("ann")
	return other
}

func (l *billLife) same(what string, want map[string]gone) {
	l.t.Helper()
	is := l.over(l.now)
	for at, was := range want {
		if is[at] != was {
			l.t.Errorf("%s: %s is %s, was %s", what, at, is[at], was)
		}
	}
}

func (l *billLife) bills() []string {
	l.t.Helper()
	page, err := l.host.Recurring.Page(l.t.Context(), recurring.View{})
	l.ok(kernel.Receipt{}, err)
	var out []string
	for _, item := range page.Items {
		out = append(out, item.Name)
	}
	return out
}

// A file keeps what the months that are over count, and the removed bill stays hidden. Erasing leaves nothing.
func TestAFileKeepsTheMonthsThatAreOver(t *testing.T) {
	l := story(t)
	want := l.over(l.now)
	other := l.opened(l.file())
	other.same("after export and import", want)
	if got := other.bills(); len(got) != 0 {
		t.Errorf("after import the removed bills are there again: %v", got)
	}
	if again := other.opened(other.file()); len(again.bills()) != 0 {
		t.Error("the second file brings them back")
	}
	// The same bill again, by its name: the past stays with the old one.
	other.spread("ins2", 600_00, lifeYearly, on2026(14, 20))
	other.same("the same bill added again", want)
	l.ok(kernel.Receipt{}, l.app.Wipe())
	if strings.Contains(string(l.file()), "Car payment") {
		t.Error("something of a removed bill is left after erasing")
	}
}

// A file of the version of branch main knows only these fields of a bill. Any step afterwards leaves its months that are over alone.
func TestAFileOfTheOlderVersion(t *testing.T) {
	known := []string{"id", "label", "amount", "cadence", "nextDue", "dueDay", "accountId", "categoryId", "autopost", "autopay", "moves", "smoothIntoBudgets", "paused", "service", "provider", "createdAt"}
	for _, withDay := range []bool{true, false} {
		for _, how := range []string{"nothing", "cancelled", "removed", "paused", "price", "category", "due"} {
			t.Run(fmt.Sprintf("%s, day it was added known %v", how, withDay), func(t *testing.T) {
				l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
				l.spread("ins", 600_00, lifeYearly, on2026(11, 20))
				l.on(4, 10)
				var file map[string]any
				l.ok(kernel.Receipt{}, json.Unmarshal(l.file(), &file))
				for _, bill := range file["recurring"].([]any) {
					maps.DeleteFunc(bill.(map[string]any), func(field string, _ any) bool {
						return !slices.Contains(known, field) || !withDay && field == "createdAt"
					})
				}
				raw, err := json.Marshal(file)
				l.ok(kernel.Receipt{}, err)
				old := l.opened(raw)
				switch how {
				case "price":
					old.edit("ins", "a new price", func(f *recurring.Form) { f.Amount = lifeUSD(-900_00) })
				case "category":
					old.edit("ins", "Food", func(f *recurring.Form) { f.CategoryID = "Food" })
				case "due":
					old.edit("ins", "another due date", func(f *recurring.Form) { f.NextDue = on2026(9, 20) })
				default:
					old.stop(how, "ins")
				}
				old.on(6, 2)
			})
		}
	}
}

// Two devices change one bill. Whichever answer is given, no month that is over counts what neither device had, and a bill that
// is cancelled or removed afterwards asks for nothing in the months that follow.
func TestTwoDevicesAndOneBill(t *testing.T) {
	acts := map[string]func(l *billLife){
		"cancelled": func(l *billLife) { l.cancel("ins") },
		"removed":   func(l *billLife) { l.remove("ins") },
		"paused":    func(l *billLife) { l.pause("ins", true) },
		"price": func(l *billLife) {
			l.edit("ins", "a new price", func(f *recurring.Form) { f.Amount = lifeUSD(-900_00) })
		},
		"category": func(l *billLife) { l.edit("ins", "Food", func(f *recurring.Form) { f.CategoryID = "Food" }) },
		"paid":     func(l *billLife) { l.pay("ins", on2026(6, 20), 600_00) },
	}
	for _, first := range slices.Sorted(maps.Keys(acts)) {
		for _, second := range slices.Sorted(maps.Keys(acts)) {
			for _, prefer := range []syncengine.MergePreference{syncengine.PreferLocal, syncengine.PreferServer} {
				t.Run(fmt.Sprintf("%s here, %s there, keep %s", first, second, prefer), func(t *testing.T) {
					l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
					l.spread("ins", 600_00, lifeYearly, on2026(6, 20))
					l.on(3, 10)
					a, b := l.opened(l.file()), l.opened(l.file())
					a.calm, b.calm = true, true // what one device does alone is asked in TestLivesOfBills
					acts[first](a)
					b.now = b.now.AddDate(0, 0, 1)
					acts[second](b)
					merged, _, err := syncengine.MergeDatasets(a.file(), b.file(), nil, nil, prefer)
					l.ok(kernel.Receipt{}, err)
					c := l.opened(merged)
					c.now = b.now
					here, there := a.over(b.now), b.over(b.now)
					for at, is := range c.over(b.now) {
						if is != here[at] && is != there[at] {
							t.Errorf("%s: %s, neither device had it: %s and %s", at, is, here[at], there[at])
						}
					}
					c.now = on2026(6, 3).Add(12 * time.Hour)
					if len(c.bills()) == 0 || c.stopped("ins") {
						for _, m := range []time.Month{4, 5} {
							for _, budget := range c.budgets {
								if is := c.month(budget, m); is.sum() != 0 {
									t.Errorf("the bill is stopped, and %s in %s still counts %s", budget, m, is)
								}
							}
						}
					}
				})
			}
		}
	}
}

// stopped reports whether a bill asks for nothing: its page has no next due day ahead in the next two years.
func (l *billLife) stopped(id string) bool {
	l.t.Helper()
	raw, err := l.host.Recurring.Export(l.t.Context(), recurring.View{From: l.now.AddDate(0, 0, 1), To: l.now.AddDate(2, 0, 0)})
	l.ok(kernel.Receipt{}, err)
	return !strings.Contains(string(raw), id)
}

// Deleting what stands around a removed bill changes no month that is over.
func TestDeletingAroundARemovedBill(t *testing.T) {
	t.Run("an account it once had", func(t *testing.T) {
		l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
		l.account("old", domain.TypeChecking, 0)
		l.add(recurring.Draft{ID: "ins", Name: "ins", Amount: lifeUSD(-600_00), Cadence: lifeYearly, NextDue: on2026(2, 20), AccountID: "old", SetAside: true})
		l.on(2, 10)
		l.edit("ins", "another account", func(f *recurring.Form) { f.AccountID = "chk" })
		l.on(2, 20)
		l.pay("ins", on2026(2, 20), 650_00)
		l.on(3, 5)
		l.remove("ins")
		l.step("deleting the account", func() { l.ok(l.host.Accounts.Remove(t.Context(), "old")) })
	})
	t.Run("the account it had last", func(t *testing.T) {
		l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
		l.account("old", domain.TypeChecking, 0)
		l.add(recurring.Draft{ID: "ins", Name: "ins", Amount: lifeUSD(-600_00), Cadence: lifeYearly, NextDue: on2026(2, 20), AccountID: "old", SetAside: true})
		l.on(2, 20)
		l.payment(recurring.Payment{ID: "ins", Due: on2026(2, 20), Amount: lifeUSD(650_00), AccountID: "chk"})
		l.on(3, 5)
		l.remove("ins")
		l.step("deleting the account", func() { l.ok(l.host.Accounts.Remove(t.Context(), "old")) })
	})
	for _, from := range []string{"Food", "Home"} { // the budget goes on with the new category
		t.Run(from+" is merged into a new category", func(t *testing.T) {
			l := story(t)
			l.category("New")
			l.merge(from, "New")
		})
	}
	t.Run("a person leaves", func(t *testing.T) {
		l := story(t)
		l.ok(l.host.Household.AddPerson(t.Context(), household.PersonDraft{ID: "bob", Name: "Bob", Role: domain.RoleAdmin}))
		l.step("Bob leaves", func() { l.ok(l.host.Household.RemovePerson(t.Context(), "bob", "ann")) })
	})
	// Undo brings back exactly what there was. Then every month counts what it would count had nobody removed the bill:
	// March, too, which was over without it. (Q4: exact undo comes before "no step changes a month that is over".)
	t.Run("undo of removing, a month later", func(t *testing.T) {
		start := func() *billLife {
			l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
			l.spread("ins", 600_00, lifeYearly, on2026(2, 20))
			l.on(2, 20)
			l.pay("ins", on2026(2, 20), 640_00)
			l.on(3, 5)
			l.calm = true
			return l
		}
		l, never := start(), start()
		before := string(l.file())
		removed := l.ok(l.host.Recurring.Remove(t.Context(), "ins"))
		l.on(4, 10)
		never.on(4, 10)
		if _, err := l.host.Kernel.Undo(t.Context(), removed); err != nil {
			t.Fatal(err)
		}
		if len(l.bills()) != 1 {
			t.Error("the bill is not back")
		}
		if bill(t, before) != bill(t, string(l.file())) {
			t.Error("undo does not bring back exactly what there was")
		}
		l.same("after undo", never.over(never.now))
	})
}

// bill is the one bill of a file, as it is saved.
func bill(t *testing.T, raw string) string {
	t.Helper()
	var file struct {
		Recurring []json.RawMessage `json:"recurring"`
	}
	if err := json.Unmarshal([]byte(raw), &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Recurring) == 0 {
		return ""
	}
	return string(file.Recurring[0])
}

// What is kept of a bill does not grow with clicks on one day, and slowly with days.
func TestWhatIsKeptOfABillDoesNotGrow(t *testing.T) {
	l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
	l.calm = true
	l.spread("ins", 600_00, lifeYearly, on2026(2, 28))
	l.on(2, 3)
	round := func(minor int64) {
		l.pause("ins", true)
		l.pause("ins", false)
		l.edit("ins", "Food", func(f *recurring.Form) { f.CategoryID, f.Amount = "Food", lifeUSD(-minor) })
		l.edit("ins", "Home", func(f *recurring.Form) { f.CategoryID, f.Amount = "Home", lifeUSD(-600_00) })
		l.edit("ins", "no more set aside", func(f *recurring.Form) { f.SetAside = false })
		l.edit("ins", "set aside", func(f *recurring.Form) { f.SetAside = true })
	}
	round(700_00)
	once := len(bill(t, string(l.file())))
	for i := range 50 {
		round(int64(700_00 + i))
	}
	if often := len(bill(t, string(l.file()))); often > once {
		t.Errorf("one round of changes keeps %d bytes, fifty more on the same day %d", once, often)
	}
	for i := range 60 {
		l.now = on2026(3, 1+i).Add(12 * time.Hour)
		l.pause("ins", i%2 == 0)
		if i%2 == 1 {
			l.edit("ins", "another category", func(f *recurring.Form) { f.CategoryID = []string{"Home", "Food"}[i/2%2] })
		}
	}
	t.Logf("after one day %d bytes, after 60 days with a change on each %d", once, len(bill(t, string(l.file()))))
}

// The clock of the device goes back, somebody changes the bill, and the clock is put right. January and February were over long
// before and count what they did.
func TestAClockThatGoesBack(t *testing.T) {
	for _, how := range []string{"paused", "price", "category"} {
		t.Run(how, func(t *testing.T) {
			l := openLife(t, on2026(1, 2), budgets.ZeroBased, budgets.Monthly)
			l.calm = true
			l.spread("ins", 600_00, lifeYearly, on2026(2, 28))
			l.on(2, 28)
			l.pay("ins", on2026(2, 28), 600_00)
			l.on(3, 20)
			l.pause("ins", true)
			l.on(4, 20)
			l.pause("ins", false)
			want := l.over(on2026(3, 2)) // January and February
			for _, back := range []time.Time{on2026(4, 5), on2026(3, 5)} {
				l.now = back
				switch how {
				case "paused":
					l.pause("ins", true)
					l.pause("ins", false)
				case "price":
					l.edit("ins", how, func(f *recurring.Form) { f.Amount = lifeUSD(-700_00) })
					l.edit("ins", how, func(f *recurring.Form) { f.Amount = lifeUSD(-600_00) })
				case "category":
					l.edit("ins", how, func(f *recurring.Form) { f.CategoryID = "Food" })
					l.edit("ins", how, func(f *recurring.Form) { f.CategoryID = "Home" })
				}
			}
			l.on(5, 5)
			l.same("after the clock was back in March", want)
		})
	}
}
