// SPDX-License-Identifier: MIT

package store

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// sampleDays are the days on which the sample is checked: the start, the middle and the end of
// a month, a leap day, the last day of a year, and an evening west of Greenwich, when the day
// of the household and the day in Greenwich are not the same.
func sampleDays() []time.Time {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 14, 30, 0, 0, time.UTC) }
	return []time.Time{
		day(2026, time.July, 1), day(2026, time.July, 4), day(2026, time.July, 15), day(2026, time.July, 28), day(2026, time.July, 31),
		day(2027, time.April, 12), day(2026, time.September, 7), day(2027, time.February, 28), day(2028, time.February, 29),
		day(2026, time.December, 31),
		time.Date(2026, time.October, 15, 21, 0, 0, 0, time.FixedZone("west", -5*3600)),
	}
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// The ledger of the sample ends today: nothing is dated later, nothing is there twice, both
// sides of a transfer are there, and only the last few days have not cleared.
func TestTheSampleEndsToday(t *testing.T) {
	for _, now := range sampleDays() {
		today, name := dayOf(now), now.Format(time.DateOnly)
		ds := SampleDatasetAt(now)
		seen := map[string]domain.Transaction{}
		var latest time.Time
		for _, tx := range ds.Transactions {
			if tx.Date.After(today) || tx.ClearedAt.After(today) {
				t.Errorf("on %s: %s is dated %s and cleared %s", name, tx.ID, tx.Date.Format(time.DateOnly), tx.ClearedAt.Format(time.DateOnly))
			}
			if _, twice := seen[tx.ID]; twice {
				t.Errorf("on %s: %s is there twice", name, tx.ID)
			}
			seen[tx.ID] = tx
			if tx.Date.After(latest) {
				latest = tx.Date
			}
			inMonth := tx.Date.Year() == today.Year() && tx.Date.Month() == today.Month()
			if inMonth && tx.Cleared != !tx.Date.After(today.AddDate(0, 0, -4)) {
				t.Errorf("on %s: %s of %s: cleared is %t", name, tx.ID, tx.Date.Format(time.DateOnly), tx.Cleared)
			}
		}
		if today.Sub(latest) > 3*24*time.Hour {
			t.Errorf("on %s: the newest entry is of %s", name, latest.Format(time.DateOnly))
		}
		for id, out := range seen {
			base, isOut := strings.CutSuffix(id, "-out")
			if out.TransferAccountID == "" || !isOut {
				continue
			}
			in, ok := seen[base+"-in"]
			if !ok || in.AccountID != out.TransferAccountID || in.TransferAccountID != out.AccountID ||
				in.Amount.Amount != -out.Amount.Amount || !in.Date.Equal(out.Date) || in.Cleared != out.Cleared {
				t.Errorf("on %s: the other side of %s does not fit: %+v", name, id, in)
			}
		}
	}
}

// By the middle of a month there is spending in every everyday category.
func TestTheSampleSpendsInTheCurrentMonth(t *testing.T) {
	for _, now := range sampleDays() {
		if now.Day() < 15 {
			continue
		}
		ds := SampleDatasetAt(now)
		parent := map[string]string{}
		for _, c := range ds.Categories {
			parent[c.ID] = c.ParentID
		}
		spent := map[string]int64{}
		for _, tx := range ds.Transactions {
			if tx.Date.Year() != now.Year() || tx.Date.Month() != now.Month() || tx.TransferAccountID != "" {
				continue
			}
			spent[tx.CategoryID] -= tx.Amount.Amount
			if top := parent[tx.CategoryID]; top != "" {
				spent[top] -= tx.Amount.Amount
			}
		}
		for _, id := range []string{"cat-groceries", "cat-dining", "cat-transport", "cat-utilities", "cat-subscriptions", "cat-housing"} {
			if spent[id] <= 0 {
				t.Errorf("on %s: nothing spent in %s", now.Format(time.DateOnly), id)
			}
		}
	}
}

// What repeats is next due after today, apart from the gym, which is late on purpose from the
// 4th on. The payment of this month is in the ledger exactly when the next one is of a later month.
func TestTheSampleHasOneLateBillAtMost(t *testing.T) {
	paidBy := map[string]string{
		"rec-salary": "salary", "rec-mortgage": "mortgage-out", "rec-hoa": "hoa", "rec-studentloan": "studentloan-out",
		"rec-subs": "subs", "rec-bizsoft": "bizsoft", "rec-gym": "gym", "rec-carpay-m": "carpay-m-out", "rec-carpay-p": "carpay-p-out",
		"rec-proptax-fall": "proptax", "rec-proptax-spring": "proptax", "rec-homeins": "homeins", "rec-insurance": "insurance",
	}
	for _, now := range sampleDays() {
		today, name := dayOf(now), now.Format(time.DateOnly)
		ds := SampleDatasetAt(now)
		inLedger := map[string]domain.Transaction{}
		for _, tx := range ds.Transactions {
			if slot, ok := strings.CutPrefix(tx.ID, "tx-2026-07-"); ok {
				inLedger[slot] = tx
			}
		}
		if len(ds.Recurring) != len(paidBy) {
			t.Fatalf("%d entries repeat, %d are checked", len(ds.Recurring), len(paidBy))
		}
		for _, r := range ds.Recurring {
			if r.ID == "rec-gym" {
				if late := r.NextDue.Before(today); late != (today.Day() > 3) || r.NextDue.Day() != 3 {
					t.Errorf("on %s: the gym is due on %s", name, r.NextDue.Format(time.DateOnly))
				}
				if _, paid := inLedger["gym"]; paid {
					t.Errorf("on %s: the late bill is paid", name)
				}
				continue
			}
			if !r.NextDue.After(today) {
				t.Errorf("on %s: %s was due on %s", name, r.Label, r.NextDue.Format(time.DateOnly))
			}
			paid, ok := inLedger[paidBy[r.ID]]
			thisMonth := r.NextDue.Year() == today.Year() && r.NextDue.Month() == today.Month()
			if ok && (thisMonth || paid.Amount != r.Amount || paid.Date.Day() != r.NextDue.Day()) && paidBy[r.ID] != "proptax" {
				t.Errorf("on %s: %s is paid on %s with %d and due on %s with %d", name, r.Label,
					paid.Date.Format(time.DateOnly), paid.Amount.Amount, r.NextDue.Format(time.DateOnly), r.Amount.Amount)
			}
			if !ok && r.Cadence == domain.CadenceMonthly && !thisMonth {
				t.Errorf("on %s: %s is not paid this month and next due on %s", name, r.Label, r.NextDue.Format(time.DateOnly))
			}
		}
	}
}

// A yearly bill is planned for the month in which the ledger has it.
func TestTheYearlyBillsOfTheSampleKeepTheirMonth(t *testing.T) {
	want := map[string]string{"rec-proptax-fall": "10-12", "rec-proptax-spring": "04-12", "rec-homeins": "09-07"}
	desc := map[string]string{"rec-proptax-fall": "Property tax", "rec-proptax-spring": "Property tax", "rec-homeins": "Home insurance"}
	for _, now := range sampleDays() {
		ds := SampleDatasetAt(now)
		for _, r := range ds.Recurring {
			day, yearly := want[r.ID]
			if !yearly {
				continue
			}
			before := false
			for _, tx := range ds.Transactions {
				before = before || strings.HasPrefix(tx.Desc, desc[r.ID]) && tx.Date.Equal(r.NextDue.AddDate(-1, 0, 0))
			}
			if r.NextDue.Format("01-02") != day || !before {
				t.Errorf("on %s: %s is due on %s; paid a year before: %t", now.Format(time.DateOnly), r.Label, r.NextDue.Format(time.DateOnly), before)
			}
		}
	}
}

// The goals agree with the accounts on every day: a goal to pay off a loan has what is still
// owed left to go, and the goals of an account claim no more than it holds.
func TestTheGoalsOfTheSampleAgreeWithTheLedger(t *testing.T) {
	for _, now := range sampleDays() {
		ds := SampleDatasetAt(now)
		balances, err := ledger.Balances(ds.Accounts, ds.Transactions)
		if err != nil {
			t.Fatal(err)
		}
		loans := map[string]string{"goal-studentloan": "acct-studentloan", "goal-car": "acct-carloan-marcus"}
		claimed := map[string]int64{}
		for _, g := range ds.Goals {
			if loan := loans[g.ID]; loan != "" && g.TargetAmount.Amount-g.CurrentAmount.Amount != -balances[loan].Amount {
				t.Errorf("on %s: %s has %d to go, the loan is at %d", now.Format(time.DateOnly), g.Name, g.TargetAmount.Amount-g.CurrentAmount.Amount, balances[loan].Amount)
			}
			if loan := loans[g.ID]; loan != "" && g.AccountID != loan {
				t.Errorf("%s does not name its loan, so the same payment could count twice (#734)", g.Name)
			} else if g.AccountID != "" && loan == "" {
				claimed[g.AccountID] += g.CurrentAmount.Amount
			}
		}
		for id, sum := range claimed {
			if sum > balances[id].Amount {
				t.Errorf("on %s: the goals claim %d, %s holds %d", now.Format(time.DateOnly), sum, id, balances[id].Amount)
			}
		}
		for _, id := range []string{"acct-checking", "acct-hysa", "acct-cash", "acct-bizchecking"} {
			if balances[id].Amount < 0 {
				t.Errorf("on %s: %s is at %d", now.Format(time.DateOnly), id, balances[id].Amount)
			}
		}
		for _, a := range ds.Accounts {
			if a.BalanceAsOf.After(dayOf(now)) {
				t.Errorf("on %s: %s was confirmed on %s", now.Format(time.DateOnly), a.Name, a.BalanceAsOf.Format(time.DateOnly))
			}
			if a.ID == "acct-card" && -balances[a.ID].Amount > a.CreditLimit.Amount {
				t.Errorf("on %s: the card is at %d", now.Format(time.DateOnly), balances[a.ID].Amount)
			}
		}
	}
}

// Nothing in the sample points at an entry that is not there yet, and the same day always gives
// the same data.
func TestTheSampleIsWholeOnEveryDay(t *testing.T) {
	for _, now := range sampleDays() {
		ds := SampleDatasetAt(now)
		entries := map[string]bool{}
		for _, tx := range ds.Transactions {
			entries[tx.ID] = true
		}
		for _, task := range ds.Tasks {
			if task.RelatedType == domain.RelatedTransaction && !entries[task.RelatedID] {
				t.Errorf("on %s: %q is about %s, which is not there", now.Format(time.DateOnly), task.Title, task.RelatedID)
			}
		}
		if !reflect.DeepEqual(ds, SampleDatasetAt(now)) || !reflect.DeepEqual(ds, SampleDatasetAt(dayOf(now))) {
			t.Errorf("on %s: the same day gave other data", now.Format(time.DateOnly))
		}
	}
}
