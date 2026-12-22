// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/taskrecur"
)

const (
	// staleTaskDays is how long after its due day a to-do keeps reminding. After that it is a
	// backlog, and nagging about it teaches people to ignore every alert.
	staleTaskDays = 30
	// recentDays is how far back charges are looked at.
	recentDays = 30
	// paycheckDays is how long an arrived paycheck is news.
	paycheckDays = 3
)

// Input is the data Find looks at. Now is in the household's time zone.
type Input struct {
	Now          time.Time
	Config       notify.RuleConfig
	Accounts     []domain.Account
	Transactions []domain.Transaction
	// Activity is Transactions with each refund counted where its purchase was made. The summary
	// of a week or a month adds it up.
	Activity  budgeting.NettedLedger
	Recurring []domain.Recurring
	Tasks     []domain.Task
	Budgets   []budgeting.ViewBudget
	// Paid reports whether a bill due on a day was marked as paid.
	Paid       func(billID string, due time.Time) bool
	Windows    freshness.Windows
	Rates      currency.Rates
	WeekStart  time.Weekday
	Backup     backup.Cadence
	LastBackup time.Time
}

// Found is what is worth knowing right now.
type Found struct {
	// Candidates is in a fixed order: by rule, then the newest first.
	Candidates []notify.Candidate
	// Missing holds the currencies without an exchange rate. Findings that need one are left out.
	Missing []string

	transactions map[string]bool
}

// needsRates reports whether a rule may have missed something because a rate is missing.
func needsRates(ruleID string) bool {
	switch ruleID {
	case notify.RuleBudget, notify.RuleLowBalance, notify.RuleLarge, notify.RuleUnusual, notify.RulePaycheck, notify.RuleDigest:
		return true
	}
	return false
}

// holds reports whether what an alert says is still so, or cannot be said not to be.
func (f Found) holds(id string, current map[string]notify.Candidate) bool {
	if _, ok := current[id]; ok {
		return true
	}
	rule, _, _ := strings.Cut(id, "@")
	if len(f.Missing) > 0 && needsRates(rule) {
		return true
	}
	if !notify.Lasting(rule) {
		return false
	}
	target := notify.ParseTarget(id)
	return target.Kind != notify.TargetTxn || f.transactions[target.ID]
}

// Find runs every rule over the data. Rules that are switched off are run too, because an alert
// they raised earlier still has to be followed.
func Find(in Input) Found {
	f := finder{Input: in, today: dateutil.DayStart(in.Now)}
	f.found.transactions = make(map[string]bool, len(in.Transactions))
	for _, txn := range in.Transactions {
		f.found.transactions[txn.ID] = true
	}
	f.found.Missing = f.missing()
	for _, rule := range []func(){
		f.missingRates, f.staleBalances, f.billsDue, f.budgets, f.taskReminders, f.digest,
		f.largeCharges, f.unusualCharges, f.backupDue, f.lowBalances, f.paychecks,
	} {
		rule()
	}
	return f.found
}

type finder struct {
	Input
	today time.Time
	found Found
}

func (f *finder) add(c notify.Candidate) {
	if c.MemberID == "" {
		c.MemberID = f.Config.MemberFor(c.RuleID)
	}
	if c.At.IsZero() {
		c.At = f.Now
	}
	f.found.Candidates = append(f.found.Candidates, c)
}

// missing returns the currencies in use that cannot be converted.
func (f *finder) missing() []string {
	used := make(map[string]bool)
	for _, a := range f.Accounts {
		if !a.Archived {
			used[a.Currency] = true
		}
	}
	since := f.today.AddDate(0, 0, -recentDays)
	for _, txn := range f.Transactions {
		if !dateutil.DayStart(txn.Date).Before(since) {
			used[txn.Amount.Currency] = true
		}
	}
	for _, b := range f.Budgets {
		used[b.Budget.Limit.Currency] = true
	}
	delete(used, "")
	maps.DeleteFunc(used, func(code string, _ bool) bool {
		_, err := f.Rates.Convert(money.New(0, code), f.Rates.Base)
		return err == nil
	})
	return slices.Sorted(maps.Keys(used))
}

func (f *finder) missingRates() {
	for _, code := range f.found.Missing {
		f.add(notify.Candidate{
			RuleID: notify.RuleMissingRate, Occurrence: code, Severity: notify.SeverityWarning,
			Title: say("notify.missingRateTitle", code), Body: say("notify.missingRateBody", code),
		})
	}
}

func (f *finder) staleBalances() {
	for _, a := range freshness.StaleAccounts(f.Accounts, f.Windows, f.Now) {
		if a.Archived {
			continue
		}
		body, observed := say("notify.staleBodyNever"), say("why.staleNever")
		if days := freshness.DaysSinceUpdate(a, f.Now); days >= 0 {
			body, observed = say("notify.staleBody", days), say("why.staleDays", days)
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleStale, Severity: notify.SeverityWarning,
			Occurrence: a.ID + "@" + notify.WeekKey(f.Now), Subject: a.ID,
			Title: say("notify.staleTitle", a.Name), Body: body,
			Reason: notify.Reason{
				Trigger: say("why.stale"), Observed: observed,
				EntityLabel: copytext.Plain(a.Name), EntityHref: "/accounts",
			},
		})
	}
}

func (f *finder) billsDue() {
	lead := int(f.threshold(notify.RuleBillDue))
	upcoming := bills.FilterPaid(bills.UpcomingAll(f.Accounts, f.Recurring, f.Now), func(b bills.Bill) bool {
		return f.Paid != nil && slices.ContainsFunc(b.Identities(), func(id string) bool { return f.Paid(id, b.Named()) })
	}, f.Transactions)
	for _, b := range upcoming {
		if b.DaysUntil > lead {
			continue
		}
		severity := notify.SeverityWarning
		if b.DaysUntil <= 1 {
			severity = notify.SeverityCritical
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleBillDue, Severity: severity, Due: b.DueDate,
			Occurrence: b.AccountID + "@" + b.DueDate.Format(time.DateOnly),
			Title:      say("notify.billTitle", b.Name), Body: DueText(b.DaysUntil),
			Reason: notify.Reason{
				Trigger: say("why.billDue"), Threshold: say("why.billLead", lead), Observed: DueText(b.DaysUntil),
				EntityLabel: copytext.Plain(b.Name), EntityHref: "/bills",
			},
		})
	}
}

// budgets reports budgets the way the Budgets page shows them. Reaching a savings budget is good
// news, so those are left out.
func (f *finder) budgets() {
	for _, b := range f.Budgets {
		status := b.Status
		over := status.State == budgeting.StateOver
		if !b.Valid || b.Budget.IsSaving() || (!over && status.State != budgeting.StateNear) {
			continue
		}
		period := notify.DayKey(b.Start)
		if b.Budget.Period == domain.PeriodMonthly || b.Budget.Period == "" {
			period = notify.MonthKey(b.Start)
		}
		c := notify.Candidate{
			RuleID: notify.RuleBudget, Severity: notify.SeverityWarning,
			Occurrence: b.Budget.ID + ":" + string(status.State) + "@" + period, Subject: b.Budget.ID,
			Title: say("notify.budgetNearTitle", b.Budget.Name), Body: say("notify.budgetNearBody"),
			Reason: notify.Reason{
				Trigger: say("why.budget"), Threshold: say("why.budgetLimit", amount(status.Limit)),
				Observed:    say("why.budgetSpent", amount(status.Spent), status.Percent),
				EntityLabel: copytext.Plain(b.Budget.Name), EntityHref: "/budgets",
			},
		}
		if over {
			c.Severity = notify.SeverityCritical
			c.Title, c.Body = say("notify.budgetOverTitle", b.Budget.Name), say("notify.budgetOverBody")
		}
		f.add(c)
	}
}

func (f *finder) taskReminders() {
	for _, t := range f.Tasks {
		days := dateutil.DaysBetween(f.today, dateutil.DayStart(t.Due))
		if !taskrecur.ReminderDue(t, f.Now) || days < -staleTaskDays {
			continue
		}
		severity := notify.SeverityWarning
		if days <= 0 {
			severity = notify.SeverityCritical
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleTaskReminder, Severity: severity, Due: dateutil.DayStart(t.Due), MemberID: t.MemberID,
			Occurrence: t.ID + "@" + t.Due.Format(time.DateOnly),
			Title:      say("notify.taskTitle", t.Title), Body: DueText(days),
			Reason: notify.Reason{
				Trigger: say("why.task"), Threshold: say("why.taskLead", t.ReminderLeadDays), Observed: DueText(days),
				EntityLabel: copytext.Plain(t.Title), EntityHref: "/todo",
			},
		})
	}
}

func (f *finder) backupDue() {
	if len(f.Transactions) == 0 || !backup.Due(f.Backup, f.LastBackup, f.Now) {
		return
	}
	period := notify.MonthKey(f.Now)
	if f.Backup == backup.Weekly {
		period = notify.WeekKey(f.Now)
	}
	body := say("notify.backupBodyNever")
	if !f.LastBackup.IsZero() {
		body = say("notify.backupBody", backup.DaysSince(f.LastBackup, f.Now))
	}
	f.add(notify.Candidate{
		RuleID: notify.RuleBackup, Severity: notify.SeverityInfo, Occurrence: "backup@" + period, Subject: "backup",
		Title: say("notify.backupTitle"), Body: body,
	})
}

// threshold returns the level a rule watches: the household's own, or the rule's default.
func (f *finder) threshold(ruleID string) int64 {
	if standard := notify.StandardLimit(ruleID, f.Rates.Base); standard > 0 {
		return notify.EffectiveThreshold(ruleID, f.Config, standard)
	}
	for _, r := range notify.DefaultRules() {
		if r.ID == ruleID {
			return notify.EffectiveThreshold(ruleID, f.Config, int64(r.Threshold))
		}
	}
	return 0
}

// DueText says how far away a due day is.
func DueText(days int) copytext.Text {
	switch {
	case days < -1:
		return say("notifications.overdueDays", -days)
	case days == -1:
		return say("notifications.overdueOneDay")
	case days == 0:
		return say("notify.billBodyToday")
	case days == 1:
		return say("notify.billBodyTomorrow")
	default:
		return say("notify.billBody", days)
	}
}

// say returns a text with its key, its arguments and the English source text.
func say(key string, args ...any) copytext.Text {
	return copytext.OfKey(key, i18n.Source(key, args...), args...)
}

func amount(m money.Money) string {
	return money.FormatAccounting(m.Amount, currency.Decimals(m.Currency), currency.Symbol(m.Currency))
}
