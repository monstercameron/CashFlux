// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// now is a Wednesday evening west of UTC, when it is already Thursday there.
var now = time.Date(2026, time.March, 18, 22, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func checking(balance money.Money, change ...func(*domain.Account)) domain.Account {
	a := domain.Account{ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: balance.Currency, OpeningBalance: balance, BalanceAsOf: day(time.March, 18)}
	for _, c := range change {
		c(&a)
	}
	return a
}

func spent(id, payee string, at time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "other", Payee: payee, Date: at, Amount: amount}
}

// input is a household without anything worth an alert.
func input(change func(*Input)) Input {
	in := Input{
		Now: now, Config: notify.DefaultRuleConfig(), Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2, "JPY": 0.01})},
		Windows: freshness.DefaultWindows(), WeekStart: time.Sunday, Backup: backup.Monthly, LastBackup: now,
	}
	change(&in)
	if in.Activity == nil {
		in.Activity = in.Transactions
	}
	return in
}

// told returns the findings of a rule as "occurrence: title / body".
func told(found Found, rule string) []string {
	var out []string
	for _, c := range found.Candidates {
		if c.RuleID == rule {
			out = append(out, c.Occurrence+": "+c.Severity.String()+": "+c.Title.String()+" / "+c.Body.String())
		}
	}
	return out
}

func TestRules(t *testing.T) {
	recurring := func(due time.Time) []domain.Recurring {
		return []domain.Recurring{{ID: "rent", Label: "Rent", AccountID: "other", Amount: usd(-90000), Cadence: domain.CadenceMonthly, NextDue: due}}
	}
	budget := func(id string, period domain.Period, state budgeting.State, change ...func(*budgeting.ViewBudget)) budgeting.ViewBudget {
		b := budgeting.ViewBudget{Valid: true, Budget: domain.Budget{ID: id, Name: id, Period: period, Limit: usd(1000)}, Start: day(time.March, 15),
			Status: budgeting.Status{State: state, Limit: usd(1000), Spent: usd(950), Percent: 95}}
		for _, c := range change {
			c(&b)
		}
		return b
	}
	task := func(due time.Time, change ...func(*domain.Task)) domain.Task {
		tk := domain.Task{ID: "call", Title: "Call the bank", Status: domain.StatusOpen, Due: due, ReminderLeadDays: 3}
		for _, c := range change {
			c(&tk)
		}
		return tk
	}
	for _, tc := range []struct {
		name, rule string
		change     func(*Input)
		want       []string
	}{
		{"a quiet household", "", func(*Input) {}, nil},
		{"an old balance", notify.RuleStale, func(in *Input) {
			in.Accounts = []domain.Account{checking(usd(50000), func(a *domain.Account) { a.BalanceAsOf = day(time.January, 18) })}
		}, []string{"checking@2026-W12: warning: Checking needs an update / It's been 59 days since the balance was confirmed."}},
		{"a balance that was never confirmed", notify.RuleStale, func(in *Input) {
			in.Accounts = []domain.Account{checking(usd(50000), func(a *domain.Account) { a.BalanceAsOf = time.Time{} })}
		}, []string{"checking@2026-W12: warning: Checking needs an update / The balance hasn't been confirmed yet."}},
		{"an archived account", notify.RuleStale, func(in *Input) {
			in.Accounts = []domain.Account{checking(usd(50000), func(a *domain.Account) { a.BalanceAsOf, a.Archived = time.Time{}, true })}
		}, nil},
		{"a bill in time", notify.RuleBillDue, func(in *Input) { in.Recurring = recurring(day(time.March, 25)) },
			[]string{"recurring:rent@2026-03-25: warning: Rent is due soon / Due in 7 days."}},
		{"a bill due on the household's day", notify.RuleBillDue, func(in *Input) { in.Recurring = recurring(day(time.March, 18)) },
			[]string{"recurring:rent@2026-03-18: critical: Rent is due soon / Due today."}},
		{"a bill that is too far away", notify.RuleBillDue, func(in *Input) { in.Recurring = recurring(day(time.April, 2)) }, nil},
		{"a bill marked as paid", notify.RuleBillDue, func(in *Input) {
			in.Recurring = recurring(day(time.March, 25))
			in.Paid = func(id string, due time.Time) bool { return id == "recurring:rent" && due.Equal(day(time.March, 25)) }
		}, nil},
		{"budgets near and over", notify.RuleBudget, func(in *Input) {
			in.Budgets = []budgeting.ViewBudget{
				budget("food", domain.PeriodMonthly, budgeting.StateNear), budget("fuel", domain.PeriodWeekly, budgeting.StateOver),
				budget("fine", domain.PeriodMonthly, budgeting.StateOK),
				budget("broken", domain.PeriodMonthly, budgeting.StateOver, func(b *budgeting.ViewBudget) { b.Valid = false }),
				budget("holiday", domain.PeriodMonthly, budgeting.StateOver, func(b *budgeting.ViewBudget) { b.Budget.Direction = domain.DirectionSave }),
			}
		}, []string{
			"food:near@2026-03: warning: food is near its limit / You're close to this budget's limit.",
			"fuel:over@2026-03-15: critical: fuel is over budget / You've spent more than this budget's limit.",
		}},
		{"a reminder in time", notify.RuleTaskReminder, func(in *Input) { in.Tasks = []domain.Task{task(day(time.March, 20))} },
			[]string{"call@2026-03-20: warning: To-do: Call the bank / Due in 2 days."}},
		{"a reminder for yesterday", notify.RuleTaskReminder, func(in *Input) { in.Tasks = []domain.Task{task(day(time.March, 17))} },
			[]string{"call@2026-03-17: critical: To-do: Call the bank / Overdue by 1 day."}},
		{"a reminder nobody acted on", notify.RuleTaskReminder, func(in *Input) { in.Tasks = []domain.Task{task(day(time.February, 1))} }, nil},
		{"a large charge", notify.RuleLarge, func(in *Input) {
			in.Transactions = []domain.Transaction{
				spent("sofa", "Sofas", day(time.March, 1), usd(-60000)), spent("euros", "", day(time.March, 2), money.New(-25000, "EUR")),
				spent("small", "Shop", day(time.March, 2), usd(-49999)), spent("old", "Shop", day(time.February, 1), usd(-90000)),
				spent("tomorrow", "Shop", day(time.March, 19), usd(-90000)),
			}
		}, []string{
			"txn:sofa: warning: Large charge: $600.00 / Sofas — a bigger-than-usual transaction.",
			"txn:euros: warning: Large charge: $500.00 / A transaction — a bigger-than-usual transaction.",
		}},
		{"an unusual charge", notify.RuleUnusual, func(in *Input) {
			for i := range 6 {
				in.Transactions = append(in.Transactions, spent("t"+string(rune('0'+i)), "Water", day(time.January, 5+i), usd(-2000)))
			}
			in.Transactions = append(in.Transactions, spent("leak", "Water", day(time.March, 10), usd(-9000)))
		}, []string{"unusual:leak: warning: Unusual charge at Water / $90.00 — well above the usual $20.00 here. Worth a look."}},
		{"a paycheck in another currency", notify.RulePaycheck, func(in *Input) {
			in.Transactions = []domain.Transaction{
				spent("pay", "Employer", day(time.March, 18), money.New(30000, "EUR")), spent("yen", "Friend", day(time.March, 18), money.New(60000, "JPY")),
				spent("last", "Employer", day(time.March, 14), usd(90000)),
			}
		}, []string{
			"paycheck:pay: info: Your paycheck landed — $600.00 / Employer just arrived in your account.",
			"paycheck:yen: info: Your paycheck landed — $600.00 / Friend just arrived in your account.",
		}},
		{"a low balance in another currency", notify.RuleLowBalance, func(in *Input) {
			in.Accounts = []domain.Account{
				checking(money.New(4000, "EUR")),
				checking(money.New(6000, "EUR"), func(a *domain.Account) { a.ID = "enough" }),
				checking(usd(0), func(a *domain.Account) { a.ID, a.Class = "loan", domain.ClassLiability }),
			}
		}, []string{"lowbal:checking@2026-W12: warning: Checking balance is low / Current balance is €40.00 — below your alert floor."}},
		{"the week that ended on Saturday", notify.RuleDigest, func(in *Input) {
			in.Transactions = []domain.Transaction{
				spent("in", "Employer", day(time.March, 14), usd(500)), spent("out", "Shop", day(time.March, 8), usd(-300)),
				spent("this week", "Shop", day(time.March, 15), usd(-700)),
			}
		}, []string{"digest@2026-W12: info: Your week in review / Last week: $5.00 in, $3.00 out."}},
		{"the month that ended", notify.RuleDigest, func(in *Input) {
			in.Config.DigestCadence = notify.DigestMonthly
			in.Transactions = []domain.Transaction{spent("out", "Shop", day(time.February, 28), usd(-300))}
		}, []string{"digest@2026-03: info: Your month in review / Last month: $0.00 in, $3.00 out."}},
		{"a backup that never happened", notify.RuleBackup, func(in *Input) {
			in.LastBackup, in.Transactions = time.Time{}, []domain.Transaction{spent("t", "Shop", day(time.January, 1), usd(-1))}
		}, []string{"backup@2026-03: info: Back up your data / You haven't exported a backup yet. A quick export keeps your data safe."}},
		{"a weekly backup", notify.RuleBackup, func(in *Input) {
			in.Backup, in.LastBackup = backup.Weekly, now.AddDate(0, 0, -9)
			in.Transactions = []domain.Transaction{spent("t", "Shop", day(time.January, 1), usd(-1))}
		}, []string{"backup@2026-W12: info: Back up your data / It's been 9 days since your last export. A quick backup keeps your data safe."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found := Find(input(tc.change))
			if tc.rule == "" && len(found.Candidates) != 0 {
				t.Errorf("got %+v", found.Candidates)
			}
			if got := told(found, tc.rule); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// One amount without an exchange rate costs that amount's own alert and nothing else.
func TestMissingRate(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Accounts = []domain.Account{checking(usd(100)), checking(money.New(100, "CHF"), func(a *domain.Account) { a.ID = "swiss" })}
		in.Transactions = []domain.Transaction{
			spent("sofa", "Sofas", day(time.March, 1), usd(-60000)), spent("watch", "Watches", day(time.March, 1), money.New(-900000, "CHF")),
			spent("old", "Watches", day(time.January, 1), money.New(-900000, "SEK")),
		}
	}))
	if want := []string{"CHF"}; !slices.Equal(found.Missing, want) {
		t.Errorf("missing %v, want %v", found.Missing, want)
	}
	want := []string{"CHF: warning: Add an exchange rate for CHF / Without a rate for CHF, some alerts about balances and spending can't be worked out."}
	if got := told(found, notify.RuleMissingRate); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if got := told(found, notify.RuleLarge); len(got) != 1 || !strings.HasPrefix(got[0], "txn:sofa") {
		t.Errorf("large charges: %q", got)
	}
	if got := told(found, notify.RuleLowBalance); len(got) != 1 || !strings.HasPrefix(got[0], "lowbal:checking") {
		t.Errorf("low balances: %q", got)
	}
	// An alert that cannot be worked out now is kept until it can.
	kept := Reconcile([]Item{{ID: "default-low-balance@lowbal:swiss@2026-W12", At: 1}, {ID: "default-stale@swiss@2026-W12", At: 1}},
		notify.NewDeliveredLog(), found, everyRule, now)
	if !has(kept.Items, "default-low-balance@lowbal:swiss@2026-W12") || has(kept.Items, "default-stale@swiss@2026-W12") {
		t.Errorf("kept %+v", kept.Items)
	}
}

func TestAnAccountWithTwoCurrencies(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Accounts = []domain.Account{checking(usd(100)), checking(usd(100), func(a *domain.Account) { a.ID = "good" })}
		in.Transactions = []domain.Transaction{{ID: "x", AccountID: "checking", Date: day(time.March, 1), Amount: money.New(5, "EUR")}}
	}))
	if got := told(found, notify.RuleLowBalance); len(got) != 1 || !strings.HasPrefix(got[0], "lowbal:good") {
		t.Errorf("got %q", got)
	}
}

// Figures in the evidence are amounts and days people can read, never raw minor units.
func TestEvidence(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Config.Members = map[string]string{notify.RuleLowBalance: "ana"}
		in.Accounts = []domain.Account{checking(money.New(4000, "EUR"))}
		in.Tasks = []domain.Task{{ID: "call", Title: "Call", Status: domain.StatusOpen, Due: day(time.March, 15), ReminderLeadDays: 2, MemberID: "ben"}}
	}))
	for _, c := range found.Candidates {
		got := c.MemberID + ": " + c.Reason.Threshold.String() + " " + c.Reason.Observed.String()
		want := map[string]string{
			notify.RuleLowBalance:   "ana: Your floor is $100.00. The balance is €40.00.",
			notify.RuleTaskReminder: "ben: Reminds 2 days before it is due. Overdue by 3 days.",
		}[c.RuleID]
		if got != want {
			t.Errorf("%s: got %q, want %q", c.RuleID, got, want)
		}
	}
	if len(found.Candidates) != 2 {
		t.Errorf("got %+v", found.Candidates)
	}
}

// A rule with a threshold of nothing looks for nothing.
func TestThresholds(t *testing.T) {
	in := input(func(in *Input) {
		in.Config.Thresholds = map[string]int64{notify.RuleLarge: 100}
		in.Transactions = []domain.Transaction{spent("a", "Shop", day(time.March, 1), usd(-150))}
	})
	if got := told(Find(in), notify.RuleLarge); len(got) != 1 {
		t.Errorf("the household's own threshold was ignored: %q", got)
	}
	f := finder{Input: in}
	if got := f.threshold("no such rule"); got != 0 {
		t.Errorf("got %d", got)
	}
}

// What a refund pays back is counted with its purchase, as on every page. In the summary of the week it
// arrived in, it is neither income nor spending.
func TestDigestCountsARefundWithItsPurchase(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Transactions = []domain.Transaction{
			spent("jacket", "Shop", day(time.February, 3), usd(-12000)),
			spent("pay", "Work", day(time.March, 10), usd(500)),
			spent("back", "Shop", day(time.March, 11), usd(12000)),
		}
		in.Activity = budgeting.NewNettedLedger(in.Transactions, []domain.TxnLink{{ID: "r", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "back"}, Amount: usd(12000)}})
	}))
	want := []string{"digest@2026-W12: info: Your week in review / Last week: $5.00 in, $0.00 out."}
	if got := told(found, notify.RuleDigest); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
