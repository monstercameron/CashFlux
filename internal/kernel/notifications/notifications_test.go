// SPDX-License-Identifier: MIT

package notifications_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

const (
	low  = "default-low-balance@lowbal:checking@2026-W12"
	sofa = "default-large@txn:sofa"
	bill = "default-bill-due@recurring:rent@2026-03-20"
	call = "default-task-reminder@call@2026-03-18"
	pay  = "default-paycheck@paycheck:pay"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

// household has a low balance, a large charge, a bill, a to-do due today and a paycheck.
func household(t *testing.T) (*kerneltest.Fixture, notifications.API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions, c.Invariants = notifications.Reactions(), notifications.Invariants()
	})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", "2026-03-10T10:00:00Z")
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(5000), BalanceAsOf: day(time.March, 18)},
		domain.Account{ID: "savings", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(2000000), BalanceAsOf: day(time.March, 18)})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "sofa", AccountID: "savings", Payee: "Sofas", Date: day(time.March, 2), Amount: usd(-60000)},
		domain.Transaction{ID: "pay", AccountID: "savings", Desc: "Salary", Date: day(time.March, 17), Amount: usd(90000)})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", AccountID: "savings", Amount: usd(-90000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 20)})
	kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: "call", Title: "Call", Status: domain.StatusOpen, Due: day(time.March, 18), ReminderLeadDays: 1, MemberID: "ben"})
	return f, notifications.New(f.Kernel)
}

func checked(t *testing.T) (*kerneltest.Fixture, notifications.API) {
	t.Helper()
	f, n := household(t)
	check(t, n)
	return f, n
}

// A budget that begins next month has no limit yet, so what was spent this month is not over it.
func TestABudgetOfNextMonthRaisesNothing(t *testing.T) {
	for begins, want := range map[time.Time]int{day(time.March, 1): 1, day(time.April, 1): 0} {
		f, n := household(t)
		kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense})
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "lamp", AccountID: "savings", CategoryID: "home", Date: day(time.March, 3), Amount: usd(-700)})
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "home", Name: "Home", CategoryID: "home", Period: domain.PeriodMonthly, Limit: usd(500), EffectiveFrom: begins})
		check(t, n)
		found := 0
		for _, id := range ids(page(t, n, notifications.Lens{})) {
			if strings.Contains(id, "budget") {
				found++
			}
		}
		if found != want {
			t.Errorf("a budget from %s raised %d alerts, want %d", begins.Format(time.DateOnly), found, want)
		}
	}
}

func check(t *testing.T, n notifications.API) notifications.Raised {
	t.Helper()
	raised, err := n.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return raised
}

func page(t *testing.T, n notifications.API, lens notifications.Lens) notifications.Page {
	t.Helper()
	p, err := n.Page(t.Context(), lens)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(p notifications.Page) []string {
	var out []string
	for _, e := range p.Entries {
		for _, a := range e.Alerts {
			out = append(out, a.ID)
		}
	}
	return out
}

func alertIDs(alerts []notifications.Alert) []string {
	var out []string
	for _, a := range alerts {
		out = append(out, a.ID)
	}
	slices.Sort(out)
	return out
}

func find(t *testing.T, p notifications.Page, id string) notifications.Alert {
	t.Helper()
	for _, e := range p.Entries {
		for _, a := range e.Alerts {
			if a.ID == id {
				return a
			}
		}
	}
	t.Fatalf("%s is not among %v", id, ids(p))
	return notifications.Alert{}
}

func TestCheckRaisesEachAlertOnce(t *testing.T) {
	f, n := household(t)
	raised := check(t, n)
	if got, want := alertIDs(raised.New), []string{bill, sofa, low, pay, call}; !slices.Equal(got, want) {
		t.Fatalf("raised %q, want %q", got, want)
	}
	if raised.Quiet || !raised.Receipt.Changed() {
		t.Errorf("got %+v", raised)
	}
	before := f.Store.Dump()
	again := check(t, n)
	if len(again.New) != 0 || again.Receipt.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("the second check changed something: %+v", again)
	}
	if h, err := n.History(t.Context(), notifications.Search{}); err != nil || h.Total != 5 {
		t.Errorf("the history has %d alerts (%v), want 5 without opening the page", h.Total, err)
	}
	f.Store.Write(t, "tasks", "call", nil)
	check(t, n)
	if got := page(t, n, notifications.Lens{}); slices.Contains(ids(got), call) {
		t.Error("the reminder outlived its to-do")
	}
}

func TestCheckAfterFailureLeavesNothing(t *testing.T) {
	f, n := household(t)
	before := f.Store.Dump()
	f.Store.FailCommits(errors.New("disk full"))
	if raised, err := n.Check(t.Context()); err == nil || len(raised.New) != 0 {
		t.Errorf("got %+v, %v", raised, err)
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("something was written")
	}
	if len(check(t, n).New) != 5 {
		t.Error("alerts were lost")
	}
}

func TestQuietHours(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "settingskv", "cashflux:notify:ruleconfig", `{"enabled":{"default-large":false},"quietStartMin":1320,"quietEndMin":420}`)
	raised := check(t, n)
	if !raised.Quiet || slices.Contains(alertIDs(raised.New), sofa) || len(raised.New) != 4 {
		t.Errorf("got %+v", raised)
	}
}

// A viewer cannot change records but does get alerts and may sort through them.
func TestViewerMaySortThroughAlerts(t *testing.T) {
	f, n := household(t)
	f.Identity.Become(domain.RoleViewer)
	if len(check(t, n).New) != 5 {
		t.Error("a viewer gets no alerts")
	}
	if d, err := n.Dismiss(t.Context(), low); err != nil || d.Count != 1 {
		t.Errorf("got %+v, %v", d, err)
	}
	f.Identity.Become("stranger")
	for name, run := range map[string]func() error{
		"check":   func() error { _, err := n.Check(t.Context()); return err },
		"dismiss": func() error { _, err := n.DismissAll(t.Context()); return err },
		"read":    func() error { _, err := n.SetRead(t.Context(), true, bill); return err },
		"visit":   func() error { _, err := n.Visit(t.Context()); return err },
		"clear":   func() error { _, err := n.ClearHistory(t.Context()); return err },
	} {
		if err := run(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestPage(t *testing.T) {
	_, n := checked(t)
	p := page(t, n, notifications.Lens{})
	if got, want := ids(p), []string{call, bill, sofa, low}; !slices.Equal(got[:2], want[:2]) || len(got) != 4 {
		t.Errorf("order %q, want %q first", got, want[:2])
	}
	if p.NeedsYou != 4 || p.Watching != 1 || p.InTab != 4 || p.Total != 5 || p.Snoozed != 0 || len(p.Members) != 2 || len(p.Unread) != 4 {
		t.Errorf("got %+v", p)
	}
	if want := (notifications.Counts{Critical: 1, Warning: 3, Unread: 4}); p.Counts != want {
		t.Errorf("got %+v, want %+v", p.Counts, want)
	}
	b := find(t, p, bill)
	if b.Title.String() != "Pay Rent" || b.Body.String() != "Due in 2 days." || b.DaysLeft != 2 || !b.Due.Equal(day(time.March, 20)) || b.Link != "/bills" {
		t.Errorf("got %+v", b)
	}
	if want := (notifications.Action{Kind: notifications.PayBill, ID: "recurring:rent", Day: day(time.March, 20)}); b.Action != want {
		t.Errorf("got %+v", b.Action)
	}
	if a := find(t, p, sofa); a.About != (notifications.About{Kind: notifications.AboutTransaction, ID: "sofa", Search: "Sofas"}) || a.Kind != notifications.LargeCharge || a.Amount == nil || a.Action.Kind != notifications.NoAction {
		t.Errorf("got %+v", a)
	}
	if a := find(t, p, call); a.MemberID != "ben" || a.Link != "/todo" || a.Action.Kind != notifications.CompleteTask || a.About.Kind != notifications.AboutTask {
		t.Errorf("got %+v", a)
	}
	watching := page(t, n, notifications.Lens{Tab: notifications.Watching})
	if a := find(t, watching, pay); a.Severity != notifications.Info || a.About.Search != "Salary" {
		t.Errorf("got %+v", a)
	}
	ana := page(t, n, notifications.Lens{MemberID: "ana", Severity: notifications.Warning})
	if ana.Shown != 3 || ana.Counts.Critical != 0 || ana.InTab != 4 {
		t.Errorf("Ana sees %+v", ana)
	}
	if critical := page(t, n, notifications.Lens{Severity: notifications.Critical}); critical.Shown != 1 || critical.Counts.Warning != 3 {
		t.Errorf("got %+v", critical)
	}
}

// Text about a due day is right on every day, without a check in between.
func TestDueTextFollowsTheCalendar(t *testing.T) {
	f, n := checked(t)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{kerneltest.Now.Add(24 * time.Hour), "Due tomorrow."}, {kerneltest.Now.Add(48 * time.Hour), "Due today."},
		{kerneltest.Now.Add(72 * time.Hour), "Overdue by 1 day."}, {kerneltest.Now.Add(96 * time.Hour), "Overdue by 2 days."},
	} {
		f.Clock.Set(tc.at)
		if a := find(t, page(t, n, notifications.Lens{}), bill); a.Body.String() != tc.want {
			t.Errorf("on %s: %q, want %q", tc.at.Format(time.DateOnly), a.Body, tc.want)
		}
	}
}

func TestGroups(t *testing.T) {
	f, n := household(t)
	for i := range 3 {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: fmt.Sprint("buy", i), AccountID: "savings", Payee: "Shop", Date: day(time.March, 3), Amount: usd(-70000)})
	}
	check(t, n)
	groups := 0
	for _, e := range page(t, n, notifications.Lens{}).Entries {
		if e.RuleID != "" {
			groups++
			if e.RuleID != "default-large" || len(e.Alerts) != 4 {
				t.Errorf("got %+v", e)
			}
		}
	}
	if groups != 1 {
		t.Errorf("%d groups, want 1", groups)
	}
}

func TestSetRead(t *testing.T) {
	f, n := checked(t)
	if _, err := n.SetRead(t.Context(), true, bill, "gone"); err != nil {
		t.Fatal(err)
	}
	if !find(t, page(t, n, notifications.Lens{}), bill).Read {
		t.Error("still unread")
	}
	h, _ := n.History(t.Context(), notifications.Search{Text: "rent"})
	if len(h.Alerts) != 1 || !h.Alerts[0].Read {
		t.Errorf("the history says %+v", h.Alerts)
	}
	before := f.Store.Dump()
	if r, err := n.SetRead(t.Context(), true, bill); err != nil || r.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("a second time changed %+v (%v)", r, err)
	}
	receipt, err := n.SetRead(t.Context(), false, bill)
	if err != nil || find(t, page(t, n, notifications.Lens{}), bill).Read {
		t.Errorf("still read (%v)", err)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo: %v", err)
	}
}

func TestSnooze(t *testing.T) {
	f, n := checked(t)
	for _, days := range []int{0, -1, 367} {
		var invalid *kernel.InvalidError
		if _, err := n.Snooze(t.Context(), days, bill); !errors.As(err, &invalid) || invalid.Problems[0].Code != notifications.ProblemDays {
			t.Errorf("%d days: got %v", days, err)
		}
	}
	if _, err := n.Snooze(t.Context(), 1, bill, low); err != nil {
		t.Fatal(err)
	}
	p := page(t, n, notifications.Lens{})
	if p.Snoozed != 2 || p.NeedsYou != 2 || p.Total != 5 || slices.Contains(p.Unread, bill) {
		t.Errorf("got %+v", p)
	}
	check(t, n)
	f.Clock.Set(time.Date(2026, time.March, 19, 0, 0, 0, 0, kerneltest.Now.Location()))
	if p := page(t, n, notifications.Lens{}); p.Snoozed != 0 {
		t.Error("tomorrow has come and the alerts are still hidden")
	}
}

func TestDismissAndRestore(t *testing.T) {
	f, n := checked(t)
	before := f.Store.Dump()
	gone, err := n.Dismiss(t.Context(), bill, low, "gone")
	if err != nil || gone.Count != 2 {
		t.Fatalf("got %+v, %v", gone, err)
	}
	check(t, n)
	if p := page(t, n, notifications.Lens{}); p.Total != 3 {
		t.Errorf("a dismissed alert came back: %v", ids(p))
	}
	if h, _ := n.History(t.Context(), notifications.Search{}); h.Total != 5 {
		t.Errorf("the history lost an alert: %+v", h)
	}
	if again, err := n.Dismiss(t.Context(), bill); err != nil || again.Count != 0 || again.Receipt.Changed() {
		t.Errorf("got %+v, %v", again, err)
	}
	// Something else happened to the alerts since, which rules out an ordinary undo.
	if _, err := n.SetRead(t.Context(), true, call); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Restore(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Restore(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	if _, err := n.SetRead(t.Context(), false, call); err != nil {
		t.Fatal(err)
	}
	check(t, n)
	p := page(t, n, notifications.Lens{})
	if p.Total != 5 || !slices.Contains(ids(p), bill) {
		t.Errorf("got %v", ids(p))
	}
	if f.Store.Dump()["appkv"]["cashflux:notify:delivered"] != before["appkv"]["cashflux:notify:delivered"] {
		t.Error("the list of delivered alerts changed")
	}
}

func TestDismissAll(t *testing.T) {
	_, n := checked(t)
	if _, err := n.Snooze(t.Context(), 7, low); err != nil {
		t.Fatal(err)
	}
	gone, err := n.DismissAll(t.Context())
	if err != nil || gone.Count != 5 {
		t.Fatalf("got %+v, %v", gone, err)
	}
	if p := page(t, n, notifications.Lens{}); p.Total != 0 || len(p.Entries) != 0 {
		t.Errorf("got %+v", p)
	}
	if _, err := n.Restore(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	if p := page(t, n, notifications.Lens{}); p.Total != 5 || p.Snoozed != 1 {
		t.Errorf("got %+v", p)
	}
}

func TestBellAndVisit(t *testing.T) {
	f, n := checked(t)
	bell := func() notifications.Bell {
		b, err := n.Bell(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if _, err := n.SetRead(t.Context(), true, bill); err != nil {
		t.Fatal(err)
	}
	if b := bell(); b.New != 3 || b.Critical != 1 || len(b.NeedsYou) != 4 || b.NeedsYou[0].ID != call {
		t.Errorf("before the first visit: %+v", b)
	}
	if p := page(t, n, notifications.Lens{}); p.Counts.New != 0 || !p.LastVisit.IsZero() {
		t.Errorf("got %+v", p)
	}
	if _, err := n.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b := bell(); b.New != 0 {
		t.Errorf("after the visit: %+v", b)
	}
	// The charge is weeks old, but it was entered only now.
	f.Clock.Set(kerneltest.Now.Add(time.Hour))
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bed", AccountID: "savings", Payee: "Beds", Date: day(time.March, 1), Amount: usd(-99000)})
	check(t, n)
	if b := bell(); b.New != 1 {
		t.Errorf("the bell counts %d new alerts, want 1", b.New)
	}
	p := page(t, n, notifications.Lens{})
	if p.Counts.New != 1 || !p.LastVisit.Equal(kerneltest.Now) {
		t.Errorf("got %+v", p)
	}
	if _, err := n.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := page(t, n, notifications.Lens{Since: p.LastVisit}); p.Counts.New != 1 {
		t.Errorf("the alerts stopped being new while the page was open: %+v", p.Counts)
	}
}

func TestTheBellListsTheNewestAlertsFirst(t *testing.T) {
	f, n := checked(t)
	latest := func() []notifications.Alert {
		b, err := n.Bell(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return b.Latest
	}
	before := latest()
	if len(before) == 0 || before[0].ID != call {
		t.Fatalf("alerts of one moment do not begin with the most pressing one: %v", alertIDs(before))
	}
	for i := range 12 {
		f.Clock.Set(kerneltest.Now.Add(time.Duration(i+1) * time.Hour))
		if _, err := n.Post(t.Context(), notifications.Note{ID: fmt.Sprintf("note%d", i), Severity: notifications.Info, Title: copytext.Plain("A note")}); err != nil {
			t.Fatal(err)
		}
	}
	now := latest()
	if len(now) != 10 {
		t.Fatalf("the bell lists %d alerts, want 10", len(now))
	}
	for i, alert := range now {
		if want := kerneltest.Now.Add(time.Duration(12-i) * time.Hour); !alert.RaisedAt.Equal(want) {
			t.Errorf("alert %d is from %v, want %v", i, alert.RaisedAt, want)
		}
	}
	if _, err := n.Snooze(t.Context(), 1, now[0].ID); err != nil {
		t.Fatal(err)
	}
	if after := latest(); after[0].ID != now[1].ID {
		t.Errorf("an alert that is hidden for now is still listed: %v", alertIDs(after))
	}
}

func TestPost(t *testing.T) {
	f, n := checked(t)
	note := notifications.Note{ID: "smart-digest:2026-03", Severity: notifications.Info, Title: copytext.Plain("3 things to look at"), Body: copytext.Plain("Food is up.")}
	for _, bad := range []notifications.Note{{Severity: notifications.Info, Title: note.Title}, {ID: "a@b", Severity: notifications.Info, Title: note.Title},
		{ID: "a", Severity: notifications.Info}, {ID: "a", Title: note.Title}, {ID: "a", Severity: "terrible", Title: note.Title}} {
		if _, err := n.Post(t.Context(), bad); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%+v: got %v", bad, err)
		}
	}
	if _, err := n.Post(t.Context(), note); err != nil {
		t.Fatal(err)
	}
	if a := find(t, page(t, n, notifications.Lens{Tab: notifications.Watching}), note.ID); a.Body.String() != "Food is up." || a.RuleID != "" || a.Link != "" {
		t.Errorf("got %+v", a)
	}
	before := f.Store.Dump()
	if r, err := n.Post(t.Context(), note); err != nil || r.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("a second time: %+v, %v", r, err)
	}
	check(t, n)
	if _, err := n.ClearHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r, err := n.Post(t.Context(), note); err != nil || r.Changed() {
		t.Errorf("posted although it is still there: %+v, %v", r, err)
	}
	if _, err := n.Dismiss(t.Context(), note.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := n.Post(t.Context(), note); err != nil || r.Changed() {
		t.Errorf("a dismissed note came back: %+v, %v", r, err)
	}
}

func TestHistory(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "appkv", "cashflux:notifhistory", `{"items":[{"id":"loud","severity":"critical","message":"Rent","at":200},{"id":"old","message":"Backed up","at":100}]}`)
	all := func(s notifications.Search) []string {
		h, err := n.History(t.Context(), s)
		if err != nil || h.Total != 2 {
			t.Fatalf("got %+v, %v", h, err)
		}
		var out []string
		for _, p := range h.Alerts {
			out = append(out, p.ID+" "+string(p.Severity)+" "+p.Title.String())
		}
		return out
	}
	for _, tc := range []struct {
		search notifications.Search
		want   []string
	}{
		{notifications.Search{}, []string{"loud critical Rent", "old info Backed up"}},
		{notifications.Search{Severity: notifications.Info}, []string{"old info Backed up"}},
		{notifications.Search{Text: "RENT"}, []string{"loud critical Rent"}},
		{notifications.Search{Text: "rent", Severity: notifications.Info}, nil},
	} {
		if got := all(tc.search); !slices.Equal(got, tc.want) {
			t.Errorf("%+v: got %q, want %q", tc.search, got, tc.want)
		}
	}
	if _, err := n.ClearHistory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h, _ := n.History(t.Context(), notifications.Search{}); h.Total != 0 {
		t.Errorf("got %+v", h)
	}
}

func TestHistoryOrdersSameTimeBySeverity(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "appkv", "cashflux:notifhistory", `{"items":[`+
		`{"id":"good","severity":"info","message":"Good to know","at":200},`+
		`{"id":"warn","severity":"warning","message":"Worth a look","at":200},`+
		`{"id":"urgent","severity":"critical","message":"Joint Checking is overdrawn","at":200},`+
		`{"id":"newer-info","severity":"info","message":"Newer note","at":300}`+
		`]}`)
	h, err := n.History(t.Context(), notifications.Search{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range h.Alerts {
		got = append(got, a.ID)
	}
	want := []string{"newer-info", "urgent", "warn", "good"}
	if !slices.Equal(got, want) {
		t.Fatalf("history order = %v, want %v", got, want)
	}
	// Limit must apply after severity tie-breaking so an urgent item is not truncated out.
	limited, err := n.History(t.Context(), notifications.Search{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	var gotLimited []string
	for _, a := range limited.Alerts {
		gotLimited = append(gotLimited, a.ID)
	}
	if wantLimited := []string{"newer-info", "urgent"}; !slices.Equal(gotLimited, wantLimited) {
		t.Fatalf("limited history = %v, want %v", gotLimited, wantLimited)
	}
}

func TestPreview(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "settingskv", "cashflux:notify:ruleconfig", `{"enabled":{"default-large":false}}`)
	before := f.Store.Dump()
	alerts, err := n.Preview(t.Context(), "default-large")
	if err != nil || !slices.Equal(alertIDs(alerts), []string{sofa}) || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("got %+v, %v", alerts, err)
	}
	if alerts, err := n.Preview(t.Context(), "default-stale"); err != nil || len(alerts) != 0 {
		t.Errorf("got %+v, %v", alerts, err)
	}
}

func TestWins(t *testing.T) {
	f, n := household(t)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "roof", Name: "New roof", Kind: domain.GoalKindMilestone, DoneAt: day(time.March, 1)})
	wins := func() []notifications.Win {
		w, err := n.Wins(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	want := []notifications.Win{
		{Key: "reached:roof", Kind: notifications.GoalReached, GoalID: "roof", Name: "New roof", New: true},
		{Key: "worth:USD:1000000", Kind: notifications.NetWorthReached, Amount: usd(1000000), New: true},
		{Key: "unspent:2026-03-03:14", Kind: notifications.DaysWithoutSpend, Count: 15, New: true},
	}
	if got := wins(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if _, err := n.Visit(t.Context(), "reached:roof", "worth:USD:1000000", " "); err != nil {
		t.Fatal(err)
	}
	if got := wins(); got[0].New || got[1].New || !got[2].New {
		t.Errorf("got %+v", got)
	}
}

// TestWinsOfAnEarlierVersionAreSeen fails when an update says again what somebody has seen, or when the old name of a
// goal still speaks for another one after the first visit.
func TestWinsOfAnEarlierVersionAreSeen(t *testing.T) {
	f, n := household(t)
	reached := func(id string) domain.Goal {
		return domain.Goal{ID: id, Name: "Trip", Kind: domain.GoalKindMilestone, DoneAt: day(time.March, 1)}
	}
	kerneltest.Seed(t, f, kernel.Goals, reached("a"))
	f.Store.Write(t, "appkv", "cashflux:wins-seen", "goal:Trip\nnetworth:1000000\nnospend:14")
	isNew := func() (out []string) {
		wins, err := n.Wins(t.Context())
		if err != nil || len(wins) < 3 {
			t.Fatalf("%+v, %v", wins, err)
		}
		for _, w := range wins {
			if w.New {
				out = append(out, w.Key)
			}
		}
		return out
	}
	if got := isNew(); len(got) != 0 {
		t.Errorf("said again: %q", got)
	}
	if _, err := n.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Goals, reached("b"))
	if got := isNew(); !slices.Equal(got, []string{"reached:b"}) {
		t.Errorf("new are %q, not only the second goal", got)
	}
}

// Alerts stored by older versions, or damaged, never keep the page from opening.
func TestOldAndDamagedData(t *testing.T) {
	f, n := household(t)
	f.Store.Write(t, "appkv", "cashflux:notify:feed", `[{"id":"default-stale@checking@2026-W11","title":"","body":"Only a body","at":5,"severity":"warning"}]`)
	f.Store.Write(t, "appkv", "cashflux:notify:routes", `nonsense`)
	f.Store.Write(t, "appkv", "cashflux:notify:lastSeen", `nonsense`)
	p := page(t, n, notifications.Lens{})
	if len(p.Entries) != 1 || p.Entries[0].Alerts[0].Title.String() != "Only a body" || !p.Entries[0].Alerts[0].Body.Empty() || !p.LastVisit.IsZero() {
		t.Errorf("got %+v", p)
	}
	if got := p.Entries[0].Alerts[0]; got.Action != (notifications.Action{Kind: notifications.ConfirmBalance, ID: "checking"}) || got.Link != "/accounts" {
		t.Errorf("got %+v", got)
	}
	f.Unreadable("a damaged list keeps no alert away")
	for _, name := range []string{"cashflux:notify:feed", "cashflux:notify:delivered", "cashflux:notifhistory"} {
		f.Store.Write(t, "appkv", name, `{"`)
	}
	f.Store.Write(t, "settingskv", "cashflux:lastBackupAt", `nonsense`)
	f.Store.Write(t, "settingskv", "cashflux:backupCadence", `off`)
	if raised := check(t, n); len(raised.New) != 5 {
		t.Errorf("raised %v", alertIDs(raised.New))
	}
}

func TestPaidBillIsNoNews(t *testing.T) {
	f, n := checked(t)
	f.Store.Write(t, "appkv", "cashflux:occurrences:paid", `{"recurring:rent|2026-03-20":1773891000}`)
	if check(t, n); slices.Contains(ids(page(t, n, notifications.Lens{})), bill) {
		t.Error("the alert outlived the payment")
	}
}

// Reading and checking fail as a whole when a record cannot be read.
func TestUnreadableRecords(t *testing.T) {
	for _, table := range []string{"accounts", "transactions", "budgets", "tasks", "goals", "members", "recurring", "settings"} {
		f, n := checked(t)
		id := "broken"
		if table == "settings" {
			id = "app"
		}
		f.Unreadable("checking fails as a whole when a record cannot be read")
		f.Store.Write(t, table, id, "not a record")
		failed := 0
		for _, run := range []func() error{
			func() error { _, err := n.Check(t.Context()); return err },
			func() error { _, err := n.Preview(t.Context(), "default-large"); return err },
			func() error { _, err := n.Wins(t.Context()); return err },
			func() error { _, err := n.Page(t.Context(), notifications.Lens{}); return err },
		} {
			if err := run(); err != nil {
				failed++
			}
		}
		if failed == 0 {
			t.Errorf("%s: nothing noticed", table)
		}
	}
}

// A household in Tokyo reads "noticed on 19 March" also on a computer that is set to New York.
func TestTimesAreThoseOfTheHousehold(t *testing.T) {
	f, n := household(t)
	at := kerneltest.Now.In(time.FixedZone("UTC+9", 9*60*60))
	f.Clock.Set(at)
	check(t, n)
	if _, err := n.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	board, err := n.Alerts(t.Context(), notifications.View{})
	if err != nil {
		t.Fatal(err)
	}
	past, err := n.History(t.Context(), notifications.Search{})
	if err != nil {
		t.Fatal(err)
	}
	times := []time.Time{board.LastVisit, page(t, n, notifications.Lens{}).LastVisit}
	for _, group := range board.Groups {
		for _, entry := range group.Entries {
			for _, a := range entry.Alerts {
				times = append(times, a.RaisedAt)
			}
		}
	}
	for _, a := range past.Alerts {
		times = append(times, a.RaisedAt)
	}
	if len(times) < 5 {
		t.Fatalf("only %d times", len(times))
	}
	for _, got := range times {
		if !got.Equal(at) || got.Day() != at.Day() || got.Hour() != at.Hour() {
			t.Errorf("%v is not %v", got, at)
		}
	}
}
