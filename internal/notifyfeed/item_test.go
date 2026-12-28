// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

func everyRule(string) bool { return true }

func has(items []Item, id string) bool {
	return slices.ContainsFunc(items, func(i Item) bool { return i.ID == id })
}

func finding(rule, occurrence, subject string, severity notify.Severity) notify.Candidate {
	return notify.Candidate{RuleID: rule, Occurrence: occurrence, Subject: subject, Severity: severity,
		Title: copytext.Plain(occurrence), Body: copytext.Plain("as of " + occurrence)}
}

// state is what Reconcile keeps from one check to the next.
type state struct {
	items     []Item
	delivered notify.DeliveredLog
	answers   Answers
}

// check reconciles with what a check found. ages is how many days ago each payment there is happened.
func (s *state) check(t *testing.T, at time.Time, ages map[string]int, found ...notify.Candidate) []Item {
	t.Helper()
	out := Reconcile(Kept{Items: s.items, Delivered: s.delivered, Answers: s.answers}, Found{Candidates: found, ages: ages}, everyRule, at)
	s.items, s.delivered, s.answers = out.Items, out.Delivered, out.Answers
	return out.Raised
}

func TestAlertGoesWhenItIsSettled(t *testing.T) {
	near, over := finding(notify.RuleBudget, "food:near@2026-03", "food", notify.SeverityWarning), finding(notify.RuleBudget, "food:over@2026-03", "food", notify.SeverityCritical)
	var s state
	if raised := s.check(t, now, nil, near); len(raised) != 1 || len(s.items) != 1 {
		t.Fatalf("raised %+v", raised)
	}
	if raised := s.check(t, now, nil, near); len(raised) != 0 || len(s.items) != 1 {
		t.Fatalf("raised again: %+v", raised)
	}
	if raised := s.check(t, now, nil, over); len(raised) != 1 || len(s.items) != 1 || s.items[0].ID != over.ID() {
		t.Fatalf("near and over stand side by side: %+v", s.items)
	}
	s.check(t, now, nil)
	if len(s.items) != 0 || len(s.delivered) != 0 {
		t.Fatalf("still there: %+v %v", s.items, s.delivered)
	}
	if raised := s.check(t, now, nil, near); len(raised) != 1 {
		t.Error("it came back and nobody was told")
	}
}

func TestDismissalLastsWhileItHolds(t *testing.T) {
	low := finding(notify.RuleLowBalance, "lowbal:a@2026-W12", "a", notify.SeverityWarning)
	var s state
	s.check(t, now, nil, low)
	s.items = nil
	if raised := s.check(t, now, nil, low); len(raised)+len(s.items) != 0 {
		t.Errorf("a dismissed alert came back: %+v", s.items)
	}
}

func TestWhatHappenedStaysUntilItIsUndone(t *testing.T) {
	large := finding(notify.RuleLarge, "txn:sofa", "", notify.SeverityWarning)
	var s state
	s.check(t, now, map[string]int{"sofa": 0}, large)
	s.check(t, now.AddDate(0, 2, 0), map[string]int{"sofa": 61})
	if len(s.items) != 1 {
		t.Fatal("the alert went although the charge is still there")
	}
	s.check(t, now, nil)
	if len(s.items) != 0 {
		t.Error("the alert outlived its transaction")
	}
	note := Item{ID: "smart-digest:2026-03-18", At: 5}
	s.items = []Item{note}
	s.check(t, now, nil)
	if !has(s.items, note.ID) {
		t.Error("an alert from elsewhere was removed")
	}
}

// While a payment is recent its alert says what holds now, or goes. After that it stays as it was.
func TestAnAlertFollowsARecentPayment(t *testing.T) {
	sofa := func(change func(*Input), at time.Time) Found {
		return Find(input(func(in *Input) {
			in.Now = at
			in.Transactions = []domain.Transaction{
				spent("sofa", "Sofas", day(time.March, 1), usd(-80000)),
				{ID: "pay", AccountID: "a", Payee: "Acme", Date: day(time.March, 17), Amount: usd(300000)},
			}
			if change != nil {
				change(in)
			}
		}))
	}
	refunded := func(minor int64) func(*Input) {
		return func(in *Input) {
			in.Activity = slices.Clone(in.Transactions)
			in.Activity[0].Amount = usd(-80000 + minor)
		}
	}
	first := Reconcile(Kept{}, sofa(nil, now), everyRule, now)
	late := now.AddDate(0, 0, 40)
	for _, tc := range []struct {
		name   string
		at     time.Time
		change func(*Input)
		want   map[string]int64
	}{
		{"nothing happened", now, nil, map[string]int64{"sofa": 80000, "pay": 300000}},
		{"part came back", now, refunded(20000), map[string]int64{"sofa": 60000, "pay": 300000}},
		{"most came back", now, refunded(60000), map[string]int64{"pay": 300000}},
		{"all came back", now, refunded(80000), map[string]int64{"pay": 300000}},
		{"the pay was a typing mistake", now, func(in *Input) { in.Transactions[1].Amount = usd(5000) }, map[string]int64{"sofa": 80000}},
		{"moved ahead", now, func(in *Input) { in.Transactions[0].Date = now.AddDate(0, 0, 5) }, map[string]int64{"pay": 300000}},
		{"no rate any more", now, func(in *Input) { in.Transactions[0].Amount = money.New(-80000, "CHF") }, map[string]int64{"sofa": 80000, "pay": 300000}},
		{"no rate and all came back", now, func(in *Input) {
			in.Transactions[0].Amount = money.New(-80000, "CHF")
			in.Activity = slices.Clone(in.Transactions)
			in.Activity[0].Amount = money.Zero("CHF")
		}, map[string]int64{"pay": 300000}},
		{"a rate is missing elsewhere", now, func(in *Input) {
			refunded(60000)(in)
			in.Accounts = append(in.Accounts, checking(money.New(100, "CHF"), func(a *domain.Account) { a.ID = "swiss" }))
		}, map[string]int64{"pay": 300000}},
		{"long ago", late, nil, map[string]int64{"sofa": 80000, "pay": 300000}},
		{"long ago and most came back", late, refunded(60000), map[string]int64{"sofa": 80000, "pay": 300000}},
		{"long ago and left out", late, func(in *Input) { in.Transactions[0].ExcludeFromReports = true }, map[string]int64{"pay": 300000}},
		{"long ago and deleted", late, func(in *Input) { in.Transactions = in.Transactions[1:] }, map[string]int64{"pay": 300000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := map[string]int64{}
			for _, item := range Reconcile(first.Kept, sofa(tc.change, tc.at), everyRule, tc.at).Items {
				if notify.Lasting(item.Rule()) {
					got[notify.ParseTarget(item.ID).ID] = item.Amount.Amount
				}
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("alerts about %v, want %v", got, tc.want)
			}
		})
	}
}

// An account in a currency without a rate can only be told to be overdrawn, and that ends with the deposit.
func TestAnOverdraftEndsWithoutARate(t *testing.T) {
	found := func(minor int64) Found {
		return Find(input(func(in *Input) { in.Accounts = []domain.Account{checking(money.New(minor, "CHF"))} }))
	}
	low := func(out Outcome) int {
		n := 0
		for _, item := range out.Items {
			if item.Rule() == notify.RuleLowBalance {
				n++
			}
		}
		return n
	}
	first := Reconcile(Kept{}, found(-5000), everyRule, now)
	if low(first) != 1 {
		t.Fatalf("got %+v", first.Items)
	}
	if after := Reconcile(first.Kept, found(5000), everyRule, now); low(after) != 0 {
		t.Errorf("still told to be overdrawn: %+v", after.Items)
	}
}

// The usual charge changes with the payments, and so does what an alert says about it.
func TestAnUnusualChargeStaysToldToItsLastDay(t *testing.T) {
	found := func(at time.Time, minor int64, code string) Found {
		return Find(input(func(in *Input) {
			in.Now = at
			for i := range 6 {
				in.Transactions = append(in.Transactions, spent(fmt.Sprint("usual", i), "Power Co", day(time.January, 1+i), usd(-5000)))
			}
			in.Transactions[0].Amount.Currency = code
			in.Transactions = append(in.Transactions, spent("high", "Power Co", day(time.March, 1), usd(minor)))
		}))
	}
	start := day(time.March, 2)
	first := Reconcile(Kept{}, found(start, -40000, "USD"), everyRule, start)
	for _, tc := range []struct {
		name  string
		at    time.Time
		minor int64
		code  string
		want  bool
	}{
		{"now", start, -40000, "USD", true},
		{"corrected", start, -5000, "USD", false},
		{"nobody knows what is usual", start, -40000, "CHF", true},
		{"corrected, whatever is usual", start, -500, "CHF", false},
		{"last day", start.AddDate(0, 0, 29), -40000, "USD", true},
		{"the day after", start.AddDate(0, 0, 30), -40000, "USD", true},
		{"corrected after that", start.AddDate(0, 0, 30), -5000, "USD", true},
	} {
		for _, zone := range []*time.Location{time.UTC, time.FixedZone("west", -8*3600), time.FixedZone("east", 9*3600)} {
			at := time.Date(tc.at.Year(), tc.at.Month(), tc.at.Day(), 12, 0, 0, 0, zone)
			got := has(Reconcile(first.Kept, found(at, tc.minor, tc.code), everyRule, at).Items, notify.RuleUnusual+"@unusual:high")
			if got != tc.want {
				t.Errorf("%s, %s: told %v, want %v", tc.name, zone, got, tc.want)
			}
		}
	}
}

func TestDueAlertGrowsUrgent(t *testing.T) {
	bill := finding(notify.RuleBillDue, "rent@2026-04-01", "", notify.SeverityWarning)
	bill.Due, bill.Body = day(time.April, 1), DueText(14)
	var s state
	s.check(t, now, nil, bill)
	s.items[0].Read, s.items[0].SnoozedUntil = true, now.AddDate(0, 1, 0).Unix()
	bill.Body = DueText(5)
	if raised := s.check(t, now.AddDate(0, 0, 9), nil, bill); len(raised) != 0 || s.items[0].Body != "Due in 5 days." || !s.items[0].Read {
		t.Errorf("got %+v, raised %+v", s.items, raised)
	}
	bill.Body, bill.Severity = DueText(1), notify.SeverityCritical
	later := now.AddDate(0, 0, 13)
	raised := s.check(t, later, nil, bill)
	if len(raised) != 1 || s.items[0].Severity != "critical" || s.items[0].Read || s.items[0].SnoozedUntil != 0 || s.items[0].At != later.Unix() {
		t.Errorf("got %+v, raised %+v", s.items, raised)
	}
}

func TestSnoozeOutlivesTheWeek(t *testing.T) {
	week := func(w string, severity notify.Severity) notify.Candidate {
		return finding(notify.RuleStale, "a@"+w, "a", severity)
	}
	var s state
	s.check(t, now, nil, week("2026-W12", notify.SeverityWarning))
	until := now.AddDate(0, 0, 30).Unix()
	s.items[0].SnoozedUntil = until
	next := now.AddDate(0, 0, 7)
	if raised := s.check(t, next, nil, week("2026-W13", notify.SeverityWarning)); len(raised) != 0 || len(s.items) != 1 || s.items[0].SnoozedUntil != until {
		t.Errorf("the snooze was lost: %+v, raised %+v", s.items, raised)
	}
	if raised := s.check(t, now.AddDate(0, 0, 35), nil, week("2026-W17", notify.SeverityWarning)); len(raised) != 1 || s.items[0].SnoozedUntil != 0 {
		t.Errorf("the snooze never ended: %+v", s.items)
	}
}

func TestDisabledRuleRaisesNothing(t *testing.T) {
	low := finding(notify.RuleLowBalance, "lowbal:a@2026-W12", "a", notify.SeverityWarning)
	off := func(string) bool { return false }
	out := Reconcile(Kept{}, Found{Candidates: []notify.Candidate{low}}, off, now)
	if len(out.Items)+len(out.Raised)+len(out.Delivered) != 0 {
		t.Errorf("got %+v", out)
	}
	if out := Reconcile(out.Kept, Found{Candidates: []notify.Candidate{low}}, everyRule, now); len(out.Raised) != 1 {
		t.Error("switched on, the rule stays silent")
	}
}

func TestTrimKeepsWhatMatters(t *testing.T) {
	var items []Item
	for i := range Limit + 10 {
		items = append(items, Item{ID: fmt.Sprint("info", i), At: int64(1000 - i)})
	}
	items = append(items, Item{ID: "old but critical", Severity: "critical", At: 1})
	var bills int
	for ; bills < Limit+11; bills++ {
		items = append(items, Item{ID: fmt.Sprintf("%s@rent%d@2026-04-01", notify.RuleBillDue, bills), Severity: "critical", At: 2000})
	}
	kept := Answers{}.Trim(items, now)
	if len(kept) != Limit+bills || !has(kept, "old but critical") || !has(kept, "info0") || has(kept, "info59") {
		t.Errorf("kept %d: %+v", len(kept), kept)
	}
}

// The stored form is read by other parts of the app and by older data.
func TestStoredForm(t *testing.T) {
	c := finding(notify.RuleBillDue, "rent@2026-04-01", "", notify.SeverityWarning)
	c.Due = day(time.April, 1)
	data, err := json.Marshal(NewItem(c, now))
	want := `{"id":"default-bill-due@rent@2026-04-01","title":"rent@2026-04-01","body":"as of rent@2026-04-01","at":1773891000,"severity":"warning","dueAt":1775001600,"titleT":{"text":"rent@2026-04-01"},"bodyT":{"text":"as of rent@2026-04-01"},"reason":{"Trigger":{},"Threshold":{},"Observed":{},"EntityLabel":{},"EntityHref":""}}`
	if err != nil || string(data) != want {
		t.Errorf("got  %s\nwant %s (%v)", data, want, err)
	}
}

// What was done with an alert still counts when its reason ends and comes back the same, as an Undo does it.
// With another due date or another amount it is a new alert.
func TestAnUndoKeepsWhatWasDoneWithAnAlert(t *testing.T) {
	bill := func(minor int64, severity notify.Severity) notify.Candidate {
		amount := usd(minor)
		c := finding(notify.RuleBillDue, "rent@2026-04-01", "", severity)
		c.Due, c.Amount = day(time.April, 1), &amount
		return c
	}
	warning, critical := notify.SeverityWarning, notify.SeverityCritical
	month := now.AddDate(0, 1, 0).Unix()
	dismiss := func(s *state) { s.items = nil }
	for _, tc := range []struct {
		name   string
		do     func(*state)
		away   int // days until the reason is back
		back   notify.Candidate
		raised int
		want   []Item // what stands afterwards: Read and SnoozedUntil count
	}{
		{"dismissed", dismiss, 0, bill(900, warning), 0, nil},
		{"dismissed, and urgent by now", dismiss, 3, bill(900, critical), 0, nil},
		{"dismissed, another amount", dismiss, 0, bill(950, warning), 1, []Item{{}}},
		{"dismissed, long ago", dismiss, 91, bill(900, warning), 1, []Item{{}}},
		{"read", func(s *state) { s.items[0].Read = true }, 0, bill(900, warning), 0, []Item{{Read: true}}},
		{"read, and urgent by now", func(s *state) { s.items[0].Read = true }, 3, bill(900, critical), 1, []Item{{}}},
		{"read, another amount", func(s *state) { s.items[0].Read = true }, 0, bill(950, warning), 1, []Item{{}}},
		{"put off", func(s *state) { s.items[0].SnoozedUntil = month }, 0, bill(900, warning), 0, []Item{{SnoozedUntil: month}}},
		{"put off until a day that has passed", func(s *state) { s.items[0].SnoozedUntil = month }, 40, bill(900, warning), 1, []Item{{}}},
		{"put off, another amount", func(s *state) { s.items[0].SnoozedUntil = month }, 0, bill(950, warning), 1, []Item{{}}},
		{"nothing was done", func(*state) {}, 0, bill(900, warning), 1, []Item{{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s state
			s.check(t, now, nil, bill(900, warning))
			tc.do(&s)
			s.check(t, now, nil, bill(900, warning))
			s.check(t, now, nil)
			s.check(t, now, nil)
			if len(s.items) != 0 {
				t.Fatalf("paid and still there: %+v", s.items)
			}
			later := now.AddDate(0, 0, tc.away)
			s.check(t, later, nil)
			raised := s.check(t, later, nil, tc.back)
			if len(raised) != tc.raised || len(s.items) != len(tc.want) {
				t.Fatalf("raised %+v, standing %+v", raised, s.items)
			}
			for i, want := range tc.want {
				if got := s.items[i]; got.Read != want.Read || got.SnoozedUntil != want.SnoozedUntil {
					t.Errorf("read %v and put off until %d, want %+v", got.Read, got.SnoozedUntil, want)
				}
			}
			if again := s.check(t, later, nil, tc.back); len(again) != 0 || len(s.items) != len(tc.want) {
				t.Errorf("the next check raised %+v, standing %+v", again, s.items)
			}
		})
	}
}

// The amount may change while a dismissed alert still holds. It is dismissed for the amount it ended with.
func TestADismissedAlertFollowsItsAmount(t *testing.T) {
	low := func(minor int64) notify.Candidate {
		amount := usd(minor)
		c := finding(notify.RuleLowBalance, "lowbal:a@2026-W12", "a", notify.SeverityWarning)
		c.Amount = &amount
		return c
	}
	for _, tc := range []struct {
		back   int64
		raised int
	}{{4000, 0}, {5000, 1}} {
		var s state
		s.check(t, now, nil, low(5000))
		s.items = nil
		s.check(t, now, nil, low(5000))
		if raised := s.check(t, now, nil, low(4000)); len(raised) != 0 {
			t.Fatalf("raised %+v", raised)
		}
		s.check(t, now, nil)
		if raised := s.check(t, now, nil, low(tc.back)); len(raised) != tc.raised {
			t.Errorf("back at %d: raised %+v", tc.back, raised)
		}
	}
}

// Whatever happens in whatever order: an alert stands once, a dismissed one stays away while it
// holds and when it comes back the same, one that is over goes, and one that is new is told about.
func TestReconcileAlongRandomPaths(t *testing.T) {
	random := uint32(1)
	next := func(n int) int {
		random = random*1664525 + 1013904223
		return int(random>>16) % n
	}
	ids := []string{"a", "b", "c"}
	holds, dismissed := map[string]int64{}, map[string]int64{}
	var s state
	for step := range 20000 {
		id := ids[next(len(ids))]
		switch next(4) {
		case 0:
			// It has to be over at a check to be another alert with another amount.
			s.check(t, now, nil, current(holds, ids)...)
			if holds[id] != 0 {
				holds[id] = 0
			} else if holds[id] = int64(1 + next(2)); dismissed[id] != holds[id] {
				delete(dismissed, id)
			}
			s.check(t, now, nil, current(holds, ids)...)
		case 1:
			alert := notify.DedupeKey(notify.RuleBudget, id+":near@2026-03")
			if has(s.items, alert) {
				s.items = slices.DeleteFunc(s.items, func(i Item) bool { return i.ID == alert })
				dismissed[id] = holds[id]
			}
		default:
			s.check(t, now, nil, current(holds, ids)...)
			for _, other := range ids {
				standing := has(s.items, notify.DedupeKey(notify.RuleBudget, other+":near@2026-03"))
				if want := holds[other] != 0 && dismissed[other] == 0; standing != want {
					t.Fatalf("step %d: alert %s stands: %v, want %v", step, other, standing, want)
				}
			}
			if len(s.items) > len(ids) {
				t.Fatalf("step %d: %+v", step, s.items)
			}
		}
	}
}

// current returns a finding for each id with an amount.
func current(amounts map[string]int64, ids []string) []notify.Candidate {
	var out []notify.Candidate
	for _, id := range ids {
		if amounts[id] == 0 {
			continue
		}
		amount := usd(amounts[id])
		c := finding(notify.RuleBudget, id+":near@2026-03", id, notify.SeverityWarning)
		c.Amount = &amount
		out = append(out, c)
	}
	return out
}

// An alert never shows the figure of an earlier day (#545).
func TestFiguresFollow(t *testing.T) {
	account := checking(usd(8000))
	found := func(m money.Money) []notify.Candidate {
		account.OpeningBalance = m
		return Find(input(func(in *Input) { in.Accounts = []domain.Account{account} })).Candidates
	}
	var s state
	s.check(t, now, nil, found(usd(8000))...)
	s.items[0].Read = true
	if raised := s.check(t, now, nil, found(usd(7000))...); len(raised) != 0 || *s.items[0].Amount != usd(7000) || !s.items[0].Read {
		t.Errorf("got %+v, raised %+v", s.items, raised)
	}
	if raised := s.check(t, now, nil, found(usd(-23050))...); len(raised) != 1 || *s.items[0].Amount != usd(-23050) || s.items[0].Title != "Checking is overdrawn by $230.50" || s.items[0].Read {
		t.Errorf("got %+v, raised %+v", s.items, raised)
	}
}

func TestOneSummaryAtATime(t *testing.T) {
	week := func(key string) notify.Candidate {
		return finding(notify.RuleDigest, "digest@"+key, "digest", notify.SeverityInfo)
	}
	var s state
	s.check(t, now, nil, week("2026-W12"))
	if raised := s.check(t, now.AddDate(0, 0, 7), nil, week("2026-W13")); len(raised) != 1 || len(s.items) != 1 || s.items[0].ID != week("2026-W13").ID() {
		t.Errorf("got %+v", s.items)
	}
}

// large returns findings about n payments that happened, in any order.
func large(n int) []notify.Candidate {
	amount := usd(50000)
	found := make([]notify.Candidate, n)
	for i := range found {
		found[i] = finding(notify.RuleLarge, fmt.Sprintf("txn:p%04d", i), "", notify.SeverityWarning)
		found[i].Amount = &amount
	}
	return found
}

func sameKept(a, b state) bool {
	return maps.EqualFunc(a.answers, b.answers, Answer.Same) && maps.Equal(a.delivered, b.delivered) &&
		slices.EqualFunc(a.items, b.items, func(x, y Item) bool { return x.ID == y.ID && x.At == y.At && x.Read == y.Read })
}

// An alert for which there was no room was not dismissed. A check of the same data changes nothing.
func TestWhatHadNoRoomIsNotDismissed(t *testing.T) {
	found := large(3 * Limit)
	ages := map[string]int{}
	for i := range found {
		ages[fmt.Sprintf("p%04d", i)] = 1
	}
	var s state
	s.check(t, now, ages, found...)
	if len(s.items) != Limit || len(s.answers) != 0 {
		t.Fatalf("%d alerts and %d answers", len(s.items), len(s.answers))
	}
	for i := range 3 {
		was := state{slices.Clone(s.items), maps.Clone(s.delivered), maps.Clone(s.answers)}
		if raised := s.check(t, now.AddDate(0, 0, i), ages, found...); len(raised) != 0 || !sameKept(was, s) {
			t.Fatalf("check %d changed something: %d answers, raised %+v", i, len(s.answers), raised)
		}
	}
	// Another device that reads the payments in another order keeps the same ones.
	slices.Reverse(found)
	var other state
	other.check(t, now, ages, found...)
	for _, item := range s.items {
		if !has(other.items, item.ID) {
			t.Errorf("only one device keeps %s", item.ID)
		}
	}
}

// What was done with an alert is remembered when others take its room, also after an Undo.
func TestNoRoomForgetsNothingThatWasDone(t *testing.T) {
	early, late := large(Limit), large(3 * Limit)[Limit:]
	ages := map[string]int{}
	for i := range 3 * Limit {
		ages[fmt.Sprintf("p%04d", i)] = 1
	}
	var s state
	s.check(t, now, ages, early...)
	month := now.AddDate(0, 1, 0).Unix()
	dismissed, read, putOff := s.items[0], s.items[1].ID, s.items[2].ID
	s.answers.Dismiss(dismissed, now)
	s.items[1].Read, s.items[2].SnoozedUntil = true, month
	s.items = s.items[1:]
	later := now.Add(time.Hour)
	s.check(t, later, ages, append(early, late...)...)
	if has(s.items, read) || has(s.items, putOff) || len(s.items) != Limit {
		t.Fatalf("the earlier ones still have room: %+v", s.items)
	}
	s.check(t, later, ages, append(early, late...)...)

	s.check(t, later, map[string]int{})
	if len(s.items) != 0 {
		t.Fatalf("deleted and still there: %+v", s.items)
	}
	raised := s.check(t, later, ages, early...)
	if len(raised) != Limit-3 {
		t.Errorf("raised %d, want all but the three", len(raised))
	}
	if has(s.items, dismissed.ID) {
		t.Error("the dismissed one came back")
	}
	for _, item := range s.items {
		if item.Read != (item.ID == read) || (item.SnoozedUntil == month) != (item.ID == putOff) {
			t.Errorf("%s: read %v, put off until %d", item.ID, item.Read, item.SnoozedUntil)
		}
	}
}
