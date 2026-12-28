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
	rent := func(days ...time.Time) []Bill {
		var out []Bill
		for _, due := range days {
			out = append(out, Bill{ID: "recurring:rent", Name: "Rent", Amount: usd(90000), Day: due})
		}
		return out
	}
	pay := func(due time.Time) Income {
		amount := usd(215000)
		return Income{Name: "Paycheck", Day: due, Amount: amount, Value: &amount}
	}
	budget := func(id string, period domain.Period, state budgeting.State, change ...func(*budgeting.ViewBudget)) budgeting.ViewBudget {
		b := budgeting.ViewBudget{Valid: true, Budget: domain.Budget{ID: id, Name: id, Period: period, Limit: usd(1000)}, Start: day(time.March, 15),
			Status: budgeting.Status{State: state, Limit: usd(1000), Spent: usd(950), Remaining: usd(50), Percent: 95}}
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
		}, []string{"checking@2026-W12: warning: Checking has an old balance / It's been 59 days since the balance was confirmed."}},
		{"a balance that was never confirmed", notify.RuleStale, func(in *Input) {
			in.Accounts = []domain.Account{checking(usd(50000), func(a *domain.Account) { a.BalanceAsOf = time.Time{} })}
		}, []string{"checking@2026-W12: warning: Checking has an old balance / The balance hasn't been confirmed yet."}},
		{"an archived account", notify.RuleStale, func(in *Input) {
			in.Accounts = []domain.Account{checking(usd(50000), func(a *domain.Account) { a.BalanceAsOf, a.Archived = time.Time{}, true })}
		}, nil},
		{"a bill in time", notify.RuleBillDue, func(in *Input) { in.Bills = rent(day(time.March, 25)) },
			[]string{"recurring:rent@2026-03-25: warning: Pay Rent / Due in 7 days."}},
		{"a bill due on the household's day", notify.RuleBillDue, func(in *Input) { in.Bills = rent(day(time.March, 18)) },
			[]string{"recurring:rent@2026-03-18: critical: Pay Rent / Due today."}},
		{"a bill that is too far away", notify.RuleBillDue, func(in *Input) { in.Bills = rent(day(time.April, 2)) }, nil},
		{"a bill that is late and its next two due dates", notify.RuleBillDue, func(in *Input) {
			in.Bills = rent(day(time.March, 17), day(time.March, 24), day(time.March, 31))
		}, []string{
			"recurring:rent@2026-03-17: critical: Pay Rent / Overdue by 1 day.",
			"recurring:rent@2026-03-24: warning: Pay Rent / Due in 6 days.",
		}},
		{"a bill that the biller collects", notify.RuleBillDue, func(in *Input) {
			in.Bills = []Bill{{ID: "recurring:tv", Name: "TV", Amount: usd(900), Day: day(time.March, 19), Collected: true}}
		}, []string{"recurring:tv@2026-03-19: critical: TV will be collected / Due tomorrow."}},
		{"pay that has not come in", notify.RulePayAbsent, func(in *Input) { in.Absent = []Income{pay(day(time.March, 6))} },
			[]string{"pay@2026-03-06: warning: Paycheck has not come in yet / You expected $2,150.00 12 days ago."}},
		{"the pay of two days", notify.RulePayAbsent, func(in *Input) { in.Absent = []Income{pay(day(time.February, 20)), pay(day(time.March, 6))} },
			[]string{"pay@2026-03-06: warning: 2 payments to you have not come in yet / $4,300.00 together."}},
		{"pay without an exchange rate", notify.RulePayAbsent, func(in *Input) {
			in.Absent = []Income{pay(day(time.February, 20)), {Name: "Side job", Day: day(time.March, 6), Amount: money.New(100, "CHF")}}
		}, []string{"pay@2026-03-06: warning: 2 payments to you have not come in yet / Say in Bills whether they came."}},
		{"accounts that run short", notify.RuleRunsShort, func(in *Input) {
			in.Short = []Lack{{ID: "a", Name: "Joint", Amount: usd(1500), Day: day(time.March, 18)}, {ID: "b", Name: "Mine", Amount: money.New(2000, "EUR"), Day: day(time.March, 19)}, {ID: "c", Name: "Yours", Amount: usd(1), Day: day(time.March, 25)}}
		}, []string{"a@2026-W12: critical: Joint may be short by $15.00 / Not enough for what has to be paid today",
			"b@2026-W12: critical: Mine may be short by €20.00 / Not enough for what has to be paid tomorrow",
			"c@2026-W12: critical: Yours may be short by $0.01 / Not enough for what has to be paid in 7 days"}},
		{"a card over its limit", notify.RuleOverLimit, func(in *Input) {
			in.OverLimit = []Lack{{ID: "visa", Name: "Visa", Amount: usd(2500), Limit: usd(100000)}}
		}, []string{"visa@2026-W12: critical: Visa is $25.00 over its limit / The limit is $1,000.00"}},
		{"budgets near and over", notify.RuleBudget, func(in *Input) {
			in.Budgets = []budgeting.ViewBudget{
				budget("food", domain.PeriodMonthly, budgeting.StateNear), budget("fuel", domain.PeriodWeekly, budgeting.StateOver),
				budget("fine", domain.PeriodMonthly, budgeting.StateOK),
				budget("broken", domain.PeriodMonthly, budgeting.StateOver, func(b *budgeting.ViewBudget) { b.Valid = false }),
				budget("holiday", domain.PeriodMonthly, budgeting.StateOver, func(b *budgeting.ViewBudget) { b.Budget.Direction = domain.DirectionSave }),
			}
		}, []string{
			"food:near@2026-03: warning: food is near its limit / $9.50 of $10.00 spent",
			"fuel:over@2026-03-15: critical: fuel is over budget / $9.50 of $10.00 spent",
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
			"txn:sofa: warning: Large payment to Sofas / More than the $500.00 you set",
			"txn:euros: warning: Large payment / More than the $500.00 you set",
		}},
		{"an unusual charge", notify.RuleUnusual, func(in *Input) {
			for i := range 6 {
				in.Transactions = append(in.Transactions, spent("t"+string(rune('0'+i)), "Water", day(time.January, 5+i), usd(-2000)))
			}
			in.Transactions = append(in.Transactions, spent("leak", "Water", day(time.March, 10), usd(-9000)))
		}, []string{"unusual:leak: warning: Unusual charge at Water / Usually around $20.00"}},
		{"a paycheck in another currency", notify.RulePaycheck, func(in *Input) {
			in.Transactions = []domain.Transaction{
				spent("pay", "Employer", day(time.March, 18), money.New(30000, "EUR")), spent("yen", "Friend", day(time.March, 18), money.New(60000, "JPY")),
				spent("last", "Employer", day(time.March, 14), usd(90000)),
			}
		}, []string{
			"paycheck:pay: info: Your paycheck arrived / From Employer",
			"paycheck:yen: info: Your paycheck arrived / From Friend",
		}},
		{"a low balance in another currency", notify.RuleLowBalance, func(in *Input) {
			in.Accounts = []domain.Account{
				checking(money.New(4000, "EUR")),
				checking(money.New(6000, "EUR"), func(a *domain.Account) { a.ID = "enough" }),
				checking(money.New(-23050, "CHF"), func(a *domain.Account) { a.ID = "swiss" }),
				checking(usd(0), func(a *domain.Account) { a.ID, a.Class = "loan", domain.ClassLiability }),
			}
		}, []string{
			"lowbal:checking@2026-W12: warning: Checking is running low / Below the $100.00 you set",
			"lowbal:swiss@2026-W12: critical: Checking is overdrawn by CHF230.50 / Its balance is below zero",
		}},
		{"the week that ended on Saturday", notify.RuleDigest, func(in *Input) {
			in.Transactions = []domain.Transaction{
				spent("in", "Employer", day(time.March, 14), usd(500)), spent("out", "Shop", day(time.March, 8), usd(-300)),
				spent("this week", "Shop", day(time.March, 15), usd(-700)),
			}
		}, []string{"digest@2026-W12: info: Your week in review / $5.00 came in, $3.00 went out"}},
		{"the month that ended", notify.RuleDigest, func(in *Input) {
			in.Config.DigestCadence = notify.DigestMonthly
			in.Transactions = []domain.Transaction{spent("out", "Shop", day(time.February, 28), usd(-300))}
		}, []string{"digest@2026-03: info: Your month in review / $0.00 came in, $3.00 went out"}},
		{"a backup that never happened", notify.RuleBackup, func(in *Input) {
			in.LastBackup, in.Transactions = time.Time{}, []domain.Transaction{spent("t", "Shop", day(time.January, 1), usd(-1))}
		}, []string{"backup@first: info: Back up your data / You haven't exported a backup yet. A quick export keeps your data safe."}},
		{"a weekly backup", notify.RuleBackup, func(in *Input) {
			in.Backup, in.LastBackup = backup.Weekly, now.AddDate(0, 0, -9)
			in.Transactions = []domain.Transaction{spent("t", "Shop", day(time.January, 1), usd(-1))}
		}, []string{"backup@2026-03-10: info: Back up your data / It's been 9 days since your last export. A quick backup keeps your data safe."}},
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
		in.Missing = []string{"CHF"}
		in.Accounts = []domain.Account{checking(usd(100)), checking(money.New(100, "CHF"), func(a *domain.Account) { a.ID = "swiss" })}
		in.Transactions = []domain.Transaction{
			spent("sofa", "Sofas", day(time.March, 1), usd(-60000)), spent("watch", "Watches", day(time.March, 1), money.New(-900000, "CHF")),
			spent("old", "Watches", day(time.January, 1), money.New(-900000, "SEK")),
		}
	}))
	want := []string{"CHF: warning: Add an exchange rate for CHF / Without a rate for CHF, some totals and alerts can't be worked out."}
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
	kept := Reconcile(Kept{Items: []Item{{ID: "default-low-balance@lowbal:swiss@2026-W12", At: 1}, {ID: "default-stale@swiss@2026-W12", At: 1}}}, found, everyRule, now)
	if !has(kept.Items, "default-low-balance@lowbal:swiss@2026-W12") || has(kept.Items, "default-stale@swiss@2026-W12") {
		t.Errorf("kept %+v", kept.Items)
	}
}

// The entry in another currency is in no balance, and hides none.
func TestAnAccountWithTwoCurrencies(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Accounts = []domain.Account{checking(usd(100)), checking(usd(100), func(a *domain.Account) { a.ID = "good" })}
		in.Transactions = []domain.Transaction{{ID: "x", AccountID: "checking", Date: day(time.March, 1), Amount: money.New(5, "EUR")}}
	}))
	if got := told(found, notify.RuleLowBalance); len(got) != 2 || !strings.HasPrefix(got[0], "lowbal:checking") || !strings.HasPrefix(got[1], "lowbal:good") {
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
			notify.RuleTaskReminder: "ben: Reminds you 2 days before it is due. ",
		}[c.RuleID]
		if got != want {
			t.Errorf("%s: got %q, want %q", c.RuleID, got, want)
		}
	}
	if len(found.Candidates) != 2 {
		t.Errorf("got %+v", found.Candidates)
	}
}

// The day of a bill or a to-do stands in the alert already, so the reason says only how early it comes.
func TestHowEarlyAnAlertComes(t *testing.T) {
	for days, want := range map[int]string{0: "Reminds you on the day it is due.", 1: "Reminds you 1 day before it is due.", 5: "Reminds you 5 days before it is due."} {
		if got := leadText("why.taskLead", days).String(); got != want {
			t.Errorf("%d days: got %q, want %q", days, got, want)
		}
	}
	for days, want := range map[int]string{0: "Alerts start on the day it is due.", 1: "Alerts start 1 day ahead.", 3: "Alerts start 3 days ahead."} {
		if got := leadText("why.billLead", days).String(); got != want {
			t.Errorf("%d days: got %q, want %q", days, got, want)
		}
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
		in.Activity = budgeting.NewNettedLedgerWithLater(in.Transactions, []domain.TxnLink{{ID: "r", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "back"}, Amount: usd(12000)}})
	}))
	want := []string{"digest@2026-W12: info: Your week in review / $5.00 came in, $0.00 went out"}
	if got := told(found, notify.RuleDigest); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// The amount of an alert is that of the record, in its own currency.
func TestAmounts(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Accounts = []domain.Account{checking(money.New(-23050, "EUR"), func(a *domain.Account) { a.OwnerID = "ana" })}
		in.Bills = []Bill{{ID: "loan", Name: "Loan", Amount: money.New(5000, "EUR"), Day: day(time.March, 20)}}
		in.Budgets = []budgeting.ViewBudget{{Valid: true, Budget: domain.Budget{ID: "food", OwnerID: domain.GroupOwnerID, Limit: usd(1000)}, Start: day(time.March, 1),
			Status: budgeting.Status{State: budgeting.StateOver, Limit: usd(1000), Spent: usd(4800), Remaining: usd(-3800)}}}
		in.Transactions = []domain.Transaction{
			spent("sofa", "Sofas", day(time.March, 1), money.New(-60000, "EUR")), spent("pay", "Employer", day(time.March, 17), usd(90000)),
		}
	}))
	want := map[string]string{
		notify.RuleLowBalance: "ana -€230.50", notify.RuleBillDue: " €50.00", notify.RuleBudget: " $38.00", notify.RuleLarge: " €600.00", notify.RulePaycheck: " $900.00",
	}
	for _, c := range found.Candidates {
		if got := c.MemberID + " " + (&finder{}).amount(*c.Amount); got != want[c.RuleID] {
			t.Errorf("%s: got %q, want %q", c.RuleID, got, want[c.RuleID])
		}
		delete(want, c.RuleID)
	}
	if len(want) > 0 {
		t.Errorf("not found: %v", want)
	}
}

func TestDaysOfASummary(t *testing.T) {
	found := Find(input(func(in *Input) {
		in.Transactions = []domain.Transaction{spent("out", "Shop", day(time.March, 8), usd(-300))}
	}))
	if len(found.Candidates) != 1 || !found.Candidates[0].From.Equal(day(time.March, 8)) || !found.Candidates[0].To.Equal(day(time.March, 14)) {
		t.Errorf("got %+v", found.Candidates)
	}
}

// Alerts compare whole minor units in JPY (0 decimals), USD (2 decimals) and KWD (3 decimals) (#649).
func TestAlertThresholdsAcrossDecimals(t *testing.T) {
	cases := []struct {
		name      string
		base      string
		saved     int64
		below     int64
		atOrAbove int64
		wantBody  string
	}{
		{"jpy default", "JPY", 0, 49999, 50000, "More than the ¥50,000 you set"},
		{"jpy saved 3000", "JPY", 3000, 2999, 3000, "More than the ¥3,000 you set"},
		{"usd default", "USD", 0, 49999, 50000, "More than the $500.00 you set"},
		{"usd saved 125.50", "USD", 12550, 12549, 12550, "More than the $125.50 you set"},
		{"kwd default", "KWD", 0, 499999, 500000, "More than the KWD500.000 you set"},
		{"kwd saved 12.345", "KWD", 12345, 12344, 12345, "More than the KWD12.345 you set"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := notify.DefaultRuleConfig()
			if tc.saved > 0 {
				cfg.Thresholds = map[string]int64{notify.RuleLarge: tc.saved}
				cfg.LimitIn = map[string]string{notify.RuleLarge: tc.base}
			}
			in := input(func(in *Input) {
				in.Config = cfg
				in.Rates = currency.Rates{Base: tc.base}
				in.Transactions = []domain.Transaction{
					spent("below", "Small", day(time.March, 10), money.New(-tc.below, tc.base)),
					spent("hit", "Big", day(time.March, 11), money.New(-tc.atOrAbove, tc.base)),
				}
			})
			got := told(Find(in), notify.RuleLarge)
			want := []string{"txn:hit: warning: Large payment to Big / " + tc.wantBody}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// A bill of the budget that was paid by transfer is in no category, but its money is gone: the alert counts it.
func TestABillPaidByTransferCountsForItsBudget(t *testing.T) {
	alert := func(paid int64) []string {
		return told(Find(input(func(in *Input) {
			in.Budgets = []budgeting.ViewBudget{{Valid: true, Budget: domain.Budget{ID: "car", Name: "Car", Period: domain.PeriodMonthly, Limit: usd(1000)}, Start: day(time.March, 1),
				Status: budgeting.Status{State: budgeting.StateOK, Limit: usd(1000), Spent: usd(200), Remaining: usd(800), Percent: 20,
					Committed: budgeting.CommittedResult{PaidByTransfer: usd(paid)}}}}
		})), notify.RuleBudget)
	}
	for paid, want := range map[int64][]string{
		0:   nil,
		700: {"car:near@2026-03: warning: Car is near its limit / $9.00 of $10.00 spent"},
		900: {"car:over@2026-03: critical: Car is over budget / $11.00 of $10.00 spent"},
	} {
		if got := alert(paid); !slices.Equal(got, want) {
			t.Errorf("with %d paid by transfer: %q, want %q", paid, got, want)
		}
	}
}

func TestAnAlertAboutASharedAccountIsForEveryone(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*domain.Account)
		want   string
	}{
		"of one member": {func(a *domain.Account) { a.OwnerID = "ana" }, "ana"},
		"in parts":      {func(a *domain.Account) { a.OwnerID, a.OwnershipShares = "ana", map[string]int{"ana": 60, "ben": 40} }, ""},
		"shared":        {func(a *domain.Account) { a.OwnerID, a.Scope = "ana", domain.ScopeShared }, ""},
	} {
		found := Find(input(func(in *Input) {
			low := checking(usd(-5000), c.change)
			low.BalanceAsOf = day(time.January, 1)
			in.Accounts = []domain.Account{low}
		}))
		seen := map[string]bool{}
		for _, one := range found.Candidates {
			seen[one.RuleID] = true
			if one.MemberID != c.want {
				t.Errorf("%s: %s is for %q, want %q", name, one.RuleID, one.MemberID, c.want)
			}
		}
		if !seen[notify.RuleLowBalance] || !seen[notify.RuleStale] {
			t.Errorf("%s: want a low and an old balance, got %v", name, seen)
		}
	}
}

// An alert about a budget goes when the budget is in order again, also while a currency without a rate leaves
// something else open. That of a budget which cannot be worked out stays until it can. The everyday
// amount is judged without what has no rate, as the page of budgets does.
func TestABudgetAlertGoesWhileARateIsMissing(t *testing.T) {
	budget := func(id string, valid bool, noRate ...string) budgeting.ViewBudget {
		return budgeting.ViewBudget{Valid: valid, NoRate: noRate, Budget: domain.Budget{ID: id, Name: id, Period: domain.PeriodMonthly, Limit: usd(1000)}, Start: day(time.March, 1),
			Status: budgeting.Status{State: budgeting.StateOK, Limit: usd(1000), Spent: usd(200), Remaining: usd(800), Percent: 20}}
	}
	found := Find(input(func(in *Input) {
		in.Accounts = []domain.Account{checking(money.New(100, "CHF"))}
		in.Budgets = []budgeting.ViewBudget{budget("settled", true), budget("francs", false), budget("partly", true, "CHF")}
	}))
	var items []Item
	for _, id := range []string{"settled", "francs", "partly", "removed"} {
		items = append(items, Item{ID: notify.DedupeKey(notify.RuleBudget, budgetAlert(id, budgeting.StateOver, "2026-03")), At: 1, Subject: id})
	}
	var kept []string
	for _, item := range Reconcile(Kept{Items: items}, found, everyRule, now).Items {
		if item.Rule() == notify.RuleBudget {
			kept = append(kept, item.Subject)
		}
	}
	if !slices.Equal(kept, []string{"francs"}) {
		t.Errorf("kept the alerts of %v", kept)
	}
}
