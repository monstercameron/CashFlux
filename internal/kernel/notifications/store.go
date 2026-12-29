// SPDX-License-Identifier: MIT

package notifications

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/neededrates"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/notifyfeed"
	"github.com/monstercameron/CashFlux/internal/notifyhistory"
)

// The names things are stored under. They are part of the household's data and never change.
const (
	itemsKey     = "cashflux:notify:feed"
	deliveredKey = "cashflux:notify:delivered"
	answersKey   = "cashflux:notify:answers"
	archiveKey   = "cashflux:notifhistory"
	visitKey     = "cashflux:notify:lastSeen"
	winsKey      = "cashflux:wins-seen"

	lastBackupKey    = "cashflux:lastBackupAt"
	backupCadenceKey = "cashflux:backupCadence"
)

// loadJSON reads a stored value into to. What cannot be read counts as nothing, because losing a
// list of reminders is better than a page that no longer opens.
func loadJSON(r kernel.Reader, name string, to any) error {
	raw, _, err := kernel.Value(r, kernel.Values, name)
	if err != nil {
		return err
	}
	_ = json.Unmarshal([]byte(raw), to)
	return nil
}

// saveJSON stores a value. Nothing is written for an empty value that was not there before.
func saveJSON(tx *kernel.Tx, name string, value any, empty bool) error {
	if empty {
		if raw, ok, err := kernel.Value(tx, kernel.Values, name); err != nil || !ok || raw == "" {
			return err
		}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("store %s: %w", name, err)
	}
	return kernel.SetValue(tx, kernel.Values, name, string(data))
}

func loadItems(r kernel.Reader) ([]notifyfeed.Item, error) {
	var items []notifyfeed.Item
	err := loadJSON(r, itemsKey, &items)
	return items, err
}

// keepWhose leaves an alert that was for somebody who is gone in their name, when it would only change to
// whoever is meant by it now. Reading it already tells who that is, and an Undo can bring the person back.
func keepWhose(r kernel.Reader, was, next []notifyfeed.Item) error {
	whose := make(map[string]string, len(was))
	for _, item := range was {
		whose[item.ID] = item.MemberID
	}
	for i, item := range next {
		before := whose[item.ID]
		if before == "" || before == item.MemberID {
			continue
		}
		now, err := kernel.Successor(r, kernel.Members.Table(), before)
		if err != nil {
			return err
		}
		if now == item.MemberID {
			next[i].MemberID = before
		}
	}
	return nil
}

// saveItems stores the list as far as there is room for it, and what was done with the others.
func saveItems(tx *kernel.Tx, items []notifyfeed.Item) error {
	if items == nil {
		items = []notifyfeed.Item{}
	}
	answers, err := loadAnswers(tx)
	if err != nil {
		return err
	}
	was := maps.Clone(answers)
	items = answers.Trim(items, tx.Now())
	if !maps.EqualFunc(was, answers, notifyfeed.Answer.Same) {
		if err := saveAnswers(tx, answers); err != nil {
			return err
		}
	}
	return saveJSON(tx, itemsKey, items, len(items) == 0)
}

func loadAnswers(r kernel.Reader) (notifyfeed.Answers, error) {
	var list []notifyfeed.Answer
	if err := loadJSON(r, answersKey, &list); err != nil {
		return nil, err
	}
	answers := make(notifyfeed.Answers, len(list))
	for _, answer := range list {
		answers[answer.ID] = answer
	}
	return answers, nil
}

func saveAnswers(tx *kernel.Tx, answers notifyfeed.Answers) error {
	return saveJSON(tx, answersKey, answers.List(), len(answers) == 0)
}

func loadArchive(r kernel.Reader) (notifyhistory.Archive, error) {
	var past notifyhistory.Archive
	err := loadJSON(r, archiveKey, &past)
	return past, err
}

func saveArchive(tx *kernel.Tx, past notifyhistory.Archive) error {
	return saveJSON(tx, archiveKey, past, len(past.Items) == 0)
}

// archive puts alerts into the history.
func archive(tx *kernel.Tx, items []notifyfeed.Item) error {
	if len(items) == 0 {
		return nil
	}
	past, err := loadArchive(tx)
	if err != nil {
		return err
	}
	routes, err := loadRoutes(tx)
	if err != nil {
		return err
	}
	records := make([]notifyhistory.Record, 0, len(items))
	for _, item := range items {
		title, _ := wording(item)
		records = append(records, notifyhistory.Record{
			ID: item.ID, Severity: string(severityOf(item.Severity)), Message: title.String(), MessageText: title,
			Route: notify.RouteFor(routes, item.ID), At: item.At, Read: item.Read,
		})
	}
	past.AddAll(records)
	return saveArchive(tx, past)
}

func loadRoutes(r kernel.Reader) ([]notify.Route, error) {
	raw, _, err := kernel.Value(r, kernel.Values, notify.RoutesKey)
	if err != nil {
		return nil, err
	}
	routes, err := notify.ParseRoutes(raw)
	if err != nil {
		return notify.DefaultRoutes(), nil
	}
	return routes, nil
}

// lastVisit returns when the person last looked, as the clock of now shows it, or the zero time.
func lastVisit(r kernel.Reader, now time.Time) (time.Time, error) {
	raw, _, err := kernel.Value(r, kernel.Values, visitKey)
	if err != nil {
		return time.Time{}, err
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || seconds <= 0 {
		return time.Time{}, nil
	}
	return moment(seconds, now), nil
}

// moment is a stored time as the household's clock shows it, so that a day named from it is the right
// one. The computer may be set to another zone.
func moment(seconds int64, now time.Time) time.Time { return time.Unix(seconds, 0).In(now.Location()) } // moment: when an alert was seen or put off

func loadSeenWins(r kernel.Reader) ([]string, error) {
	raw, _, err := kernel.Value(r, kernel.Values, winsKey)
	var keys []string
	for _, key := range strings.Split(raw, "\n") {
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, key)
		}
	}
	return keys, err
}

func ruleConfig(r kernel.Reader) (notify.RuleConfig, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, notify.RuleConfigKey())
	return notify.UnmarshalRuleConfig(raw), err
}

// findInput loads everything the rules look at.
func findInput(r kernel.Reader, now time.Time) (notifyfeed.Input, error) {
	in := notifyfeed.Input{Now: now}
	view, err := kernelread.Budgets(r, now)
	if err != nil {
		return in, err
	}
	in.Activity = *view.Ledger
	in.Transactions, in.Rates, in.WeekStart = view.Transactions, view.Rates, view.Period.WeekStart
	if in.Links, err = kernel.List(r, kernel.TxnLinks); err != nil {
		return in, err
	}
	budgets, err := kernelread.LiveBudgets(r)
	if err != nil {
		return in, err
	}
	if everyday, ok := view.EverydayBudget(); ok {
		in.Budgets = append(in.Budgets, everyday)
	}
	for _, b := range budgeting.OneByOne(budgets, view.HouseholdMethod) {
		if !view.Period.Begun(b) {
			continue
		}
		in.Budgets = append(in.Budgets, budgeting.EvaluateViewBudget(budgeting.WithDirectionOf(b, view.Period.Anchor), view))
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return in, err
	}
	in.Windows = kernelread.FreshnessWindows(household)
	if in.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return in, err
	}
	if in.Tasks, err = kernel.List(r, kernel.Tasks); err != nil {
		return in, err
	}
	if in.Config, err = ruleConfig(r); err != nil {
		return in, err
	}
	if err = listDues(r, now, view, &in); err != nil {
		return in, err
	}
	if in.Missing, err = neededrates.Of(r, now); err != nil {
		return in, err
	}
	return in, backups(r, &in)
}

// listDues fills in the bills that are behind and those due as many days from today as the household wants to hear
// ahead, the income that has not come in and the accounts that lack money in those days. It uses what view has read, so that the ledger is not copied again.
func listDues(r kernel.Reader, now time.Time, view budgeting.ViewInput, in *notifyfeed.Input) error {
	debts, err := kernelread.ReadDebtsShared(r, now, view.Accounts, view.Transactions, view.Recurring)
	if err != nil {
		return err
	}
	book, err := dues.ReadFromDebts(r, now, debts)
	if err != nil {
		return err
	}
	last := book.Today.AddDate(0, 0, max(notifyfeed.BillLead(in.Config), 0))
	ahead, err := book.Ahead(last)
	if err != nil {
		return err
	}
	for _, d := range ahead {
		if d.BillID != "" && d.State != dues.Waiting {
			amount, err := d.Amount.AbsChecked()
			if err != nil {
				return fmt.Errorf("bill %s amount: %w", d.BillID, err)
			}
			of, _ := book.Account(d.Whose()) // nobody's without an account
			in.Bills = append(in.Bills, notifyfeed.Bill{ID: d.BillID, Name: d.Name, Day: d.Day, Amount: amount, MemberID: of.SoloOwner(), Collected: d.PaidByBiller})
		}
	}
	absent, err := book.Absent()
	if err != nil {
		return err
	}
	for _, d := range absent {
		of, _ := book.Account(d.AccountID)
		in.Absent = append(in.Absent, notifyfeed.Income{Name: d.Name, Day: d.Day, Amount: d.Amount, Value: d.Value, MemberID: of.SoloOwner()})
	}
	return listLacks(book, last, in)
}

// listLacks fills in the accounts that will run short by a day and the cards over their limit. Those below zero are found
// with the low balances.
func listLacks(book dues.Book, last time.Time, in *notifyfeed.Input) error {
	troubles, err := book.Troubles(last)
	if err != nil {
		return err
	}
	for _, t := range troubles {
		lack := notifyfeed.Lack{ID: t.Account.ID, Name: t.Account.Name, Amount: t.Amount, Day: t.Day, Cause: t.Cause,
			Limit: t.Account.CreditLimit, MemberID: t.Account.SoloOwner()}
		switch t.Kind {
		case dues.RunningShort:
			in.Short = append(in.Short, lack)
		case dues.OverLimit:
			in.OverLimit = append(in.OverLimit, lack)
		}
	}
	return nil
}

func backups(r kernel.Reader, in *notifyfeed.Input) error {
	cadence, ok, err := kernel.Value(r, kernel.SettingValues, backupCadenceKey)
	if err != nil {
		return err
	}
	in.Backup = backup.DefaultCadence
	if ok && cadence != "" {
		in.Backup = backup.ParseCadence(cadence)
	}
	last, _, err := kernel.Value(r, kernel.SettingValues, lastBackupKey)
	if err != nil {
		return err
	}
	if at, err := time.Parse(time.RFC3339, last); err == nil {
		in.LastBackup = at
	}
	answers, err := loadAnswers(r)
	if err != nil {
		return err
	}
	items, err := loadItems(r)
	in.Refused = answers.LastRefused(notify.RuleBackup, items)
	return err
}

func severityOf(stored string) Severity {
	if s := Severity(stored); slices.Contains([]Severity{Warning, Critical}, s) {
		return s
	}
	return Info
}
