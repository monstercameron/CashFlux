// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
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
	// of a week or a month, large/unusual charges, and paychecks read from it.
	Activity budgeting.NettedLedger
	// Links holds transaction links so linked refunds are never treated as paychecks.
	Links   []domain.TxnLink
	Tasks   []domain.Task
	Budgets []budgeting.ViewBudget
	// Bills is what has to be paid, by day: each bill that is behind once, by its first open due date,
	// and what is due up to BillLead days from today.
	Bills []Bill
	// Absent is the income that was due and has not come in, the earliest first, as on Bills and Home.
	Absent []Income
	// Short is the accounts that cannot pay what leaves them up to BillLead days from today, the soonest first, and
	// OverLimit the cards that owe more than their limit, as on Home and Bills.
	Short, OverLimit []Lack
	// Missing holds the currencies without an exchange rate that the household is asked for, as on Home.
	Missing    []string
	Windows    freshness.Windows
	Rates      currency.Rates
	WeekStart  time.Weekday
	Backup     backup.Cadence
	LastBackup time.Time
	// Refused is what somebody did with the reminder of a backup that they dismissed last: see Answers.LastRefused.
	Refused Answer
}

// Bill is one due date that is not dealt with.
type Bill struct {
	ID, Name string
	// Day is a plain day.
	Day time.Time
	// Amount is what has to be paid, above zero.
	Amount money.Money
	// MemberID is whose bill it is. Empty means everyone's.
	MemberID string
	// Collected means that the biller takes the money, so nobody has to pay it.
	Collected bool
}

// Lack is an account that lacks money.
type Lack struct {
	ID, Name string
	// Amount is what is missing, above zero and in the currency of the account.
	Amount money.Money
	// Day is the plain day on which it will be missing, and Cause the largest payment of that day.
	Day   time.Time
	Cause string
	// Limit is that of a card.
	Limit money.Money
	// MemberID is whose account it is. Empty means everyone's.
	MemberID string
}

// Income is one due date of an income.
type Income struct {
	Name string
	// Day is a plain day.
	Day time.Time
	// Amount is above zero, in the currency of the income. Value is the same in the household's, nil without an
	// exchange rate.
	Amount money.Money
	Value  *money.Money
	// MemberID is whose income it is. Empty means everyone's.
	MemberID string
}

// BillLead returns how many days before the due day the household wants to hear about a bill.
func BillLead(c notify.RuleConfig) int {
	f := finder{Input: Input{Config: c}}
	return int(f.threshold(notify.RuleBillDue))
}

// Found is what is worth knowing right now.
type Found struct {
	// Candidates is in a fixed order: by rule, then the newest first.
	Candidates []notify.Candidate
	// ages holds how many days ago each payment happened that counts for something, by its id. A payment
	// of a later day has an age below zero.
	ages map[string]int
	// unjudged holds the alerts about which nobody can say whether they are still so, by rule and by what
	// they are about: a budget that could not be worked out, and whatever lacks an
	// exchange rate.
	unjudged map[string]bool
}

func about(ruleID, subject string) string { return ruleID + "@" + subject }

// window is how many days an alert about a payment follows what holds now.
func window(ruleID string) int {
	if ruleID == notify.RulePaycheck {
		return paycheckDays
	}
	return recentDays
}

// holds reports whether what an alert says is still so, or cannot be said not to be. An alert about a
// payment says what holds now for as long as the payment is recent: a refund or a correction changes it or
// ends it. After that it stays as it is, because it was right, until the payment is deleted or left out.
func (f Found) holds(id string, current map[string]notify.Candidate) bool {
	if _, ok := current[id]; ok {
		return true
	}
	rule, _, _ := strings.Cut(id, "@")
	switch {
	case rule == notify.RuleBudget:
		return f.unjudged[about(rule, aboutBudget(id))]
	case rule == notify.RuleDigest:
		return f.unjudged[about(rule, "")]
	case !notify.Lasting(rule):
		return f.unjudged[about(rule, notify.ParseTarget(id).ID)]
	}
	target := notify.ParseTarget(id)
	if target.Kind != notify.TargetTxn {
		return true
	}
	age, counts := f.ages[target.ID]
	return counts && (age > window(rule) || age >= 0 && f.unjudged[about(rule, target.ID)])
}

// stands is holds for an alert that is on the page. That an account is overdrawn is found without an exchange
// rate, so such an alert never waits for one.
func (f Found) stands(item Item, current map[string]notify.Candidate) bool {
	if _, ok := current[item.ID]; !ok && item.Rule() == notify.RuleLowBalance && item.Severity == notify.SeverityCritical.String() {
		return false
	}
	return f.holds(item.ID, current)
}

// Find runs every rule over the data. Rules that are switched off are run too, because an alert
// they raised earlier still has to be followed.
func Find(in Input) Found {
	f := finder{Input: in, today: dateutil.DayStart(in.Now)}
	for _, link := range in.Links {
		if link.Kind == domain.TxnLinkRefundPair && len(link.TxnIDs) == 2 {
			if f.refunds == nil {
				f.refunds = make(map[string]bool)
			}
			f.refunds[link.TxnIDs[1]] = true
		}
	}
	f.found.unjudged = make(map[string]bool)
	f.age()
	for _, rule := range []func(){
		f.missingRates, f.staleBalances, f.billsDue, f.budgets, f.taskReminders, f.digest,
		f.largeCharges, f.unusualCharges, f.backupDue, f.lowBalances, f.short, f.overLimit, f.paychecks, f.payAbsent,
	} {
		rule()
	}
	return f.found
}

type finder struct {
	Input
	today   time.Time
	refunds map[string]bool
	found   Found
}

// age notes how long ago every payment happened that an alert can be about. What is left out of reports, moves
// money between accounts or only corrects a balance is none, and money back is no pay.
func (f *finder) age() {
	f.found.ages = make(map[string]int, len(f.Transactions))
	for i := range f.Transactions {
		txn := &f.Transactions[i]
		if !txn.CountsInReports() || txn.IsBalanceCheckpoint() || txn.IsTransfer() || txn.Amount.IsZero() ||
			txn.IsIncome() && (txn.IsMoneyBack() || f.refunds[txn.ID]) {
			continue
		}
		f.found.ages[txn.ID] = f.daysAgo(txn)
	}
	// What is left of a payment after its refund is what needs a rate.
	txns := f.activity()
	for i := range txns {
		if _, rated := f.base(txns[i].Amount); !rated {
			for _, rule := range []string{notify.RuleLarge, notify.RuleUnusual, notify.RulePaycheck} {
				f.found.unjudged[about(rule, txns[i].ID)] = true
			}
		}
	}
}

func (f *finder) daysAgo(txn *domain.Transaction) int {
	return dateutil.DaysBetween(dateutil.DayStart(txn.Date), f.today)
}

func (f *finder) activity() []domain.Transaction {
	if f.Activity != nil {
		return f.Activity
	}
	return f.Transactions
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

func (f *finder) missingRates() {
	for _, code := range f.Missing {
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
			Occurrence: a.ID + "@" + notify.WeekKey(f.Now), Subject: a.ID, MemberID: a.SoloOwner(),
			Title: say("notify.oldBalanceTitle", a.Name), Body: body,
			Reason: notify.Reason{
				Trigger: say("why.stale"), Observed: observed,
				EntityLabel: copytext.Plain(a.Name), EntityHref: "/accounts",
			},
		})
	}
}

// owner returns the member a budget belongs to, or "" for one that is everyone's.
func owner(id string) string {
	if id == domain.GroupOwnerID {
		return ""
	}
	return id
}

// billsDue reports each bill that is behind until it is dealt with, and the next due date of every
// bill in reach. The one after that is told when it is the next one.
func (f *finder) billsDue() {
	lead := BillLead(f.Config)
	next := make(map[string]bool)
	for _, b := range f.Bills {
		days := dateutil.DaysBetween(f.today, b.Day)
		if days > lead || days >= 0 && next[b.ID] {
			continue
		}
		next[b.ID] = next[b.ID] || days >= 0
		severity, title := notify.SeverityWarning, "notify.payTitle"
		if days <= 1 {
			severity = notify.SeverityCritical
		}
		if b.Collected {
			title = "notify.collectedTitle"
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleBillDue, Severity: severity, Due: b.Day, Amount: &b.Amount, MemberID: b.MemberID,
			Occurrence: b.ID + "@" + b.Day.Format(time.DateOnly),
			Title:      say(title, b.Name), Body: DueText(days),
			Reason: notify.Reason{
				Trigger: say("why.billDue"), Threshold: leadText("why.billLead", lead),
				EntityLabel: copytext.Plain(b.Name), EntityHref: "/bills",
			},
		})
	}
}

// payAbsent reports the income that has not come in as one alert, however much of it there is. A dismissed one stays
// away until the pay of another day is missing.
func (f *finder) payAbsent() {
	if len(f.Absent) == 0 {
		return
	}
	first, last, count := f.Absent[0], f.Absent[len(f.Absent)-1], len(f.Absent)
	c := notify.Candidate{
		RuleID: notify.RulePayAbsent, Severity: notify.SeverityWarning, MemberID: first.MemberID,
		Occurrence: "pay@" + last.Day.Format(time.DateOnly), Subject: "pay",
		Title:  say("notify.payAbsentTitle", first.Name),
		Body:   say("notify.payAbsentBody", f.amount(first.Amount), dateutil.DaysBetween(first.Day, f.today)),
		Reason: notify.Reason{Trigger: say("why.payAbsent"), EntityHref: "/recurring?open=check"},
	}
	if count == 1 {
		c.Amount = &first.Amount
		c.Reason.EntityLabel = copytext.Plain(first.Name)
		f.add(c)
		return
	}
	c.Title, c.Body = say("notify.payAbsentSeveralTitle", count), say("notify.payAbsentAsk")
	sum := money.Zero(f.Rates.Base)
	for _, d := range f.Absent {
		if d.MemberID != c.MemberID {
			c.MemberID = "" // It is about several people.
		}
		var err error
		if d.Value == nil {
			err = currency.ErrUnknownRate
		} else {
			sum, err = sum.Add(*d.Value)
		}
		if err != nil {
			f.add(c) // It says how many without a sum.
			return
		}
	}
	c.Amount, c.Body = &sum, say("notify.payAbsentSeveralBody", f.amount(sum))
	f.add(c)
}

// budgets reports budgets the way the Budgets page shows them: a bill of the budget that was paid by
// transfer is spent too. Reaching a savings budget is good news, so those are left out.
func (f *finder) budgets() {
	for _, b := range f.Budgets {
		if !b.Valid {
			f.found.unjudged[about(notify.RuleBudget, b.Budget.ID)] = true
		}
		status := b.Status.Stands()
		over := status.State == budgeting.StateOver
		near := status.State == budgeting.StateNear
		if !f.Now.IsZero() && !b.End.IsZero() {
			standing, _ := budgeting.ViewStanding(b, f.Now)
			over = over || standing == budgeting.OverLimit
			near = budgeting.NeedsLook(standing) && !over
		}
		if !b.Valid || b.Budget.IsSaving() || (!over && !near) {
			continue
		}
		state := status.State
		if over {
			state = budgeting.StateOver
		} else if near {
			state = budgeting.StateNear
		}
		period := notify.DayKey(b.Start)
		if every := budgeting.RhythmOn(b.Budget, b.Start); every == domain.PeriodMonthly || every == "" {
			period = notify.MonthKey(b.Start)
		}
		left := status.Remaining.Abs()
		c := notify.Candidate{
			RuleID: notify.RuleBudget, Severity: notify.SeverityWarning, MemberID: owner(b.Budget.OwnerID), Amount: &left,
			Occurrence: budgetAlert(b.Budget.ID, state, period), Subject: b.Budget.ID,
			Title: say("notify.budgetNearTitle", b.Budget.Name), Body: say("notify.spentOf", f.amount(status.Spent), f.amount(status.Limit)),
			Reason: notify.Reason{
				Trigger: say("why.budget"), Threshold: say("why.budgetLimit", f.amount(status.Limit)),
				Observed:    say("why.budgetSpent", f.amount(status.Spent), status.Percent),
				EntityLabel: copytext.Plain(b.Budget.Name), EntityHref: "/budgets",
			},
		}
		if over {
			c.Severity, c.Title = notify.SeverityCritical, say("notify.budgetOverTitle", b.Budget.Name)
		}
		if b.Budget.ID == budgeting.EverydayID {
			c.Title, c.Reason.EntityLabel = say("notify.everydayNearTitle"), say("notify.everyday")
			if over {
				c.Title = say("notify.everydayOverTitle")
			}
		}
		f.add(c)
	}
}

// budgetAlert is the occurrence of an alert about a budget, and aboutBudget reads the budget from the id of the
// alert.
func budgetAlert(budgetID string, state budgeting.State, period string) string {
	return budgetID + ":" + string(state) + "@" + period
}

func aboutBudget(alertID string) string {
	_, occurrence, _ := strings.Cut(alertID, "@")
	return occurrence[:max(strings.LastIndex(occurrence, ":"), 0)]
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
				Trigger: say("why.task"), Threshold: leadText("why.taskLead", t.ReminderLeadDays),
				EntityLabel: copytext.Plain(t.Title), EntityHref: "/todo",
			},
		})
	}
}

// BackupReminder returns when the next reminder of a backup is due, which can be in the past, and whether there is one.
// It is a whole period after the last backup or after the last dismissal, whichever came later. since is that day.
func (in Input) BackupReminder() (due, since time.Time, scheduled bool) {
	since = in.LastBackup
	if refused := in.Refused.refused(); refused.After(since) {
		since = refused
	}
	due, scheduled = backup.NextDue(in.Backup, since.In(in.Now.Location())) // moment: a backup and a dismissal have a time of day
	return due, since, scheduled
}

func (f *finder) backupDue() {
	if len(f.Transactions) == 0 || !backup.Due(f.Backup, f.LastBackup, f.Now) {
		return
	}
	// The reminder is named after the day from which its period counts, which is the same on every device. A dismissed
	// one keeps its name until the next is due, so that it stays away and an Undo can bring it back.
	occurrence := "backup@first"
	switch due, since, _ := f.BackupReminder(); {
	case f.Now.Before(due):
		_, occurrence, _ = strings.Cut(f.Refused.ID, "@")
	case !since.IsZero():
		occurrence = "backup@" + since.UTC().Format(time.DateOnly)
	}
	body := say("notify.backupBodyNever")
	if !f.LastBackup.IsZero() {
		body = say("notify.backupBody", backup.DaysSince(f.LastBackup, f.Now))
	}
	f.add(notify.Candidate{
		RuleID: notify.RuleBackup, Severity: notify.SeverityInfo, Occurrence: occurrence, Subject: "backup",
		Title: say("notify.backupTitle"), Body: body,
	})
}

// threshold returns the level a rule watches: the household's own, or the rule's default.
func (f *finder) threshold(ruleID string) int64 {
	if standard := notify.StandardLimit(ruleID, f.Rates.Base, f.Rates.TwoDecimals); standard > 0 {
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

// ShortText says how far away the day is on which an account runs short.
func ShortText(days int) copytext.Text {
	switch {
	case days <= 0:
		return say("notify.shortToday")
	case days == 1:
		return say("notify.shortTomorrow")
	}
	return say("notify.shortBody", days)
}

// leadText says how many days ahead an alert comes. key has a wording of its own for no day and for one.
func leadText(key string, days int) copytext.Text {
	switch {
	case days <= 0:
		return say(key + "None")
	case days == 1:
		return say(key + "One")
	}
	return say(key, days)
}

// say returns a text with its key, its arguments and the English source text.
func say(key string, args ...any) copytext.Text {
	return copytext.OfKey(key, kerneltext.Say(key, args...), args...)
}

// amount writes an amount for a sentence, with a minus when it is below zero.
func (f *finder) amount(m money.Money) string {
	digits := money.Group(f.Rates.TwoDecimals.Plain(m))
	if plain, below := strings.CutPrefix(digits, "-"); below {
		return "-" + currency.Symbol(m.Currency) + plain
	}
	return currency.Symbol(m.Currency) + digits
}
