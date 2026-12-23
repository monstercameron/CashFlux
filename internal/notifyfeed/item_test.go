// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"encoding/json"
	"fmt"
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
}

func (s *state) check(t *testing.T, at time.Time, transactions []string, found ...notify.Candidate) []Item {
	t.Helper()
	f := Found{Candidates: found, transactions: map[string]bool{}}
	for _, id := range transactions {
		f.transactions[id] = true
	}
	out := Reconcile(s.items, s.delivered, f, everyRule, at)
	s.items, s.delivered = out.Items, out.Delivered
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
	s.check(t, now, []string{"sofa"}, large)
	s.check(t, now.AddDate(0, 2, 0), []string{"sofa"})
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
	out := Reconcile(nil, nil, Found{Candidates: []notify.Candidate{low}}, off, now)
	if len(out.Items)+len(out.Raised)+len(out.Delivered) != 0 {
		t.Errorf("got %+v", out)
	}
	if out := Reconcile(nil, out.Delivered, Found{Candidates: []notify.Candidate{low}}, everyRule, now); len(out.Raised) != 1 {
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
	kept := Trim(items)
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

// Whatever happens in whatever order: an alert stands once, a dismissed one stays away while it
// holds, one that is over goes, and one that is new is told about.
func TestReconcileAlongRandomPaths(t *testing.T) {
	random := uint32(1)
	next := func(n int) int {
		random = random*1664525 + 1013904223
		return int(random>>16) % n
	}
	ids := []string{"a", "b", "c"}
	holds, dismissed := map[string]bool{}, map[string]bool{}
	var s state
	for step := range 20000 {
		id := ids[next(len(ids))]
		c := finding(notify.RuleBudget, id+":near@2026-03", id, notify.SeverityWarning)
		switch next(4) {
		case 0:
			holds[id] = !holds[id]
			if !holds[id] {
				// It has to be over at a check for the dismissal to be forgotten.
				s.check(t, now, nil, current(holds, ids)...)
				delete(dismissed, id)
			}
		case 1:
			if has(s.items, c.ID()) {
				s.items = slices.DeleteFunc(s.items, func(i Item) bool { return i.ID == c.ID() })
				dismissed[id] = true
			}
		default:
			s.check(t, now, nil, current(holds, ids)...)
			for _, other := range ids {
				standing := has(s.items, notify.DedupeKey(notify.RuleBudget, other+":near@2026-03"))
				if want := holds[other] && !dismissed[other]; standing != want {
					t.Fatalf("step %d: alert %s stands: %v, want %v", step, other, standing, want)
				}
			}
			if len(s.items) > len(ids) {
				t.Fatalf("step %d: %+v", step, s.items)
			}
		}
	}
}

func current(holds map[string]bool, ids []string) []notify.Candidate {
	var out []notify.Candidate
	for _, id := range ids {
		if holds[id] {
			out = append(out, finding(notify.RuleBudget, id+":near@2026-03", id, notify.SeverityWarning))
		}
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
	if raised := s.check(t, now, nil, found(usd(-23050))...); len(raised) != 1 || *s.items[0].Amount != usd(-23050) || s.items[0].Title != "Checking is overdrawn" || s.items[0].Read {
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
