// SPDX-License-Identifier: MIT

package notifications_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

func board(t *testing.T, n notifications.API, view notifications.View) notifications.Board {
	t.Helper()
	b, err := n.Alerts(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lines writes a board as one text for each entry: severity, kind and ids.
func lines(b notifications.Board) []string {
	var out []string
	for _, g := range b.Groups {
		for _, e := range g.Entries {
			text := string(g.Severity) + " " + string(e.Kind)
			for _, a := range e.Alerts {
				text += " " + a.ID
			}
			out = append(out, text)
		}
	}
	return out
}

func alert(t *testing.T, b notifications.Board, id string) notifications.Alert {
	t.Helper()
	for _, g := range b.Groups {
		for _, e := range g.Entries {
			for _, a := range e.Alerts {
				if a.ID == id {
					return a
				}
			}
		}
	}
	t.Fatalf("%s is not among %v", id, lines(b))
	return notifications.Alert{}
}

func TestAlerts(t *testing.T) {
	f, n := checked(t)
	b := board(t, n, notifications.View{})
	want := []string{"critical taskDue " + call, "warning billDue " + bill, "warning balanceLow " + low, "warning largeCharge " + sofa, "info paycheck " + pay}
	got := lines(b)
	slices.Sort(got[2:4])
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if b.Unseen != 5 || !b.LastVisit.IsZero() || !b.Today.Equal(day(time.March, 18)) || !b.CanEdit || len(b.Members) != 2 || len(b.Hidden)+len(b.Missing) != 0 {
		t.Errorf("got %+v", b)
	}
	rent := alert(t, b, bill)
	if rent.About.ID != "recurring:rent" || !rent.About.Day.Equal(day(time.March, 20)) || rent.Amount == nil || !rent.Amount.IsPositive() || rent.Late || rent.New {
		t.Errorf("got %+v", rent)
	}
	if ana := board(t, n, notifications.View{MemberID: "ana"}); len(ana.Groups) != 2 {
		t.Errorf("Ana sees %q", lines(ana))
	}
	f.Identity.Become(domain.RoleViewer)
	if board(t, n, notifications.View{}).CanEdit {
		t.Error("a viewer may edit")
	}
}

// A late bill keeps its alert until it is paid (#544).
func TestALateBillStays(t *testing.T) {
	f, n := checked(t)
	f.Clock.Set(kerneltest.Now.Add(72 * time.Hour))
	check(t, n)
	late := alert(t, board(t, n, notifications.View{}), bill)
	if late.Severity != notifications.Critical || !late.Late || late.Body.String() != "Overdue by 1 day." {
		t.Errorf("got %+v", late)
	}
	f.Store.Write(t, "appkv", "cashflux:occurrences:paid", `{"recurring:rent|2026-03-20":1773891000}`)
	check(t, n)
	if got := lines(board(t, n, notifications.View{})); slices.ContainsFunc(got, func(s string) bool { return s == "critical billDue "+bill }) {
		t.Errorf("the alert outlived the payment: %q", got)
	}
}

// The balance in an alert is the one of today, and running below zero is news (#545).
func TestABalanceFollows(t *testing.T) {
	f, n := checked(t)
	if _, err := n.Visit(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(kerneltest.Now.Add(time.Hour))
	before := alert(t, board(t, n, notifications.View{}), low)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "rent", AccountID: "checking", Payee: "Rent", Date: day(time.March, 18), Amount: usd(-31050)})
	check(t, n)
	b := board(t, n, notifications.View{})
	after := alert(t, b, low)
	if after.Kind != notifications.Overdrawn || after.Severity != notifications.Critical || !after.New || before.New || after.Amount.Amount != before.Amount.Amount-31050 {
		t.Errorf("before %+v\nafter  %+v", before, after)
	}
	if b.Unseen != 1 || b.LastVisit.IsZero() {
		t.Errorf("got %+v", b)
	}
	if since := board(t, n, notifications.View{Since: kerneltest.Now.Add(2 * time.Hour)}); alert(t, since, low).New || since.Unseen != 1 {
		t.Errorf("got %+v", since)
	}
}

func TestSeveralOfAKind(t *testing.T) {
	f, n := household(t)
	for _, id := range []string{"a", "b"} {
		kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: id, AccountID: "savings", Payee: "Shop", Date: day(time.March, 3), Amount: usd(-70000)})
		kerneltest.Seed(t, f, kernel.Tasks, domain.Task{ID: id, Title: id, Status: domain.StatusOpen, Due: day(time.March, 17), ReminderLeadDays: 1})
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: id, Name: id, Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(-100), BalanceAsOf: day(time.March, 18)})
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "c", Name: "c", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(-100), BalanceAsOf: day(time.March, 18)})
	check(t, n)
	sizes := map[notifications.Kind][]int{}
	for _, g := range board(t, n, notifications.View{}).Groups {
		count := 0
		for _, e := range g.Entries {
			sizes[e.Kind] = append(sizes[e.Kind], len(e.Alerts))
			count += len(e.Alerts)
		}
		if count != g.Count {
			t.Errorf("%s: %d alerts, Count says %d", g.Severity, count, g.Count)
		}
	}
	if !slices.Equal(sizes[notifications.TaskDue], []int{3}) || !slices.Equal(sizes[notifications.LargeCharge], []int{3}) || !slices.Equal(sizes[notifications.Overdrawn], []int{1, 1, 1}) {
		t.Errorf("got %v", sizes)
	}
}

func TestWake(t *testing.T) {
	f, n := checked(t)
	before := f.Store.Dump()
	for id, days := range map[string]int{bill: 30, low: 1} {
		if _, err := n.Snooze(t.Context(), days, id); err != nil {
			t.Fatal(err)
		}
	}
	b := board(t, n, notifications.View{})
	if len(b.Hidden) != 2 || b.Hidden[0].ID != low || b.Unseen != 3 || !b.Hidden[0].HiddenUntil.Equal(time.Date(2026, time.March, 19, 0, 0, 0, 0, kerneltest.Now.Location())) {
		t.Errorf("got %+v", b.Hidden)
	}
	if _, err := n.Wake(t.Context(), bill, low, "gone"); err != nil {
		t.Fatal(err)
	}
	if b := board(t, n, notifications.View{}); len(b.Hidden) != 0 || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("got %+v", b.Hidden)
	}
}

// Missing rates are named also when their alert was dismissed, and by the currency in its id.
func TestMissingRates(t *testing.T) {
	f, n := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "swiss", Name: "Swiss", Type: domain.TypeSavings, Class: domain.ClassAsset, Currency: "CHF",
		OpeningBalance: money.New(500000, "CHF"), BalanceAsOf: day(time.March, 18)})
	check(t, n)
	rate := notify.RuleMissingRate + "@CHF"
	if a := alert(t, board(t, n, notifications.View{}), rate); a.Kind != notifications.RateMissing || a.About.ID != "CHF" || a.Amount != nil {
		t.Errorf("got %+v", a)
	}
	if _, err := n.Dismiss(t.Context(), rate); err != nil {
		t.Fatal(err)
	}
	if b := board(t, n, notifications.View{}); !slices.Equal(b.Missing, []string{"CHF"}) {
		t.Errorf("got %v", b.Missing)
	}
}

func TestHistorySaysWhatItWasAbout(t *testing.T) {
	f, n := checked(t)
	h, err := n.History(t.Context(), notifications.Search{Limit: 2})
	if err != nil || len(h.Alerts) != 2 || h.Found != 5 || h.Total != 5 {
		t.Errorf("got %+v, %v", h, err)
	}
	f.Store.Write(t, "appkv", "cashflux:notifhistory", `{"items":[{"id":"default-budget@food:over@2026-02","severity":"critical","message":"Food","at":200},`+
		`{"id":"default-bill-due@recurring:rent@2026-02-20","severity":"warning","message":"Rent","at":100},{"id":"default-digest@digest@2026-W08","message":"Week","at":90},{"id":"default-stale@checking@2026-W08","message":"Old","at":80},`+
		`{"id":"default-backup@backup@2026-02","message":"Backup","at":70},{"id":"default-unusual@unusual:leak","message":"Water","at":60},{"id":"default-budget@food:near@2026-01","message":"Food","at":50},{"id":"smart:1","message":"Note","at":40}]}`)
	h, err = n.History(t.Context(), notifications.Search{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range h.Alerts {
		text := string(p.Kind) + " " + p.About.ID
		if !p.About.Day.IsZero() {
			text += " " + p.About.Day.Format(time.DateOnly)
		}
		got = append(got, text)
	}
	want := []string{"budgetOver food", "billDue recurring:rent 2026-02-20", "summary ", "balanceOld checking", "backupDue ", "unusualCharge leak", "budgetNear food", "posted "}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestDaysOfASummary(t *testing.T) {
	f, n := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "shop", AccountID: "savings", Payee: "Shop", Date: day(time.March, 10), Amount: usd(-1000)})
	check(t, n)
	for _, g := range board(t, n, notifications.View{}).Groups {
		for _, e := range g.Entries {
			if a := e.Alerts[0]; e.Kind == notifications.Summary && a.About.To.Sub(a.About.From) == 6*24*time.Hour {
				return
			}
		}
	}
	t.Error("no summary of the week")
}

func TestMonthOfKeptBudgets(t *testing.T) {
	f, n := household(t)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(90000)})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bread", AccountID: "savings", CategoryID: "food", Payee: "Baker", Date: day(time.February, 10), Amount: usd(-500)})
	wins, err := n.Wins(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range wins {
		if w.Kind == notifications.BudgetsKept && w.Month.Equal(day(time.February, 1)) {
			return
		}
	}
	t.Errorf("got %+v", wins)
}
