// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package activity_test

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/money"
)

var (
	exampleYou  = activity.Person{ID: "priya", Name: "Priya", You: true}
	exampleAlex = activity.Person{ID: "alex", Name: "Alex"}
	exampleMia  = activity.Person{ID: "mia", Name: "Maximiliana-Alexandra"}

	exampleToday = time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
)

// exampleChange is a change with what undoing it would do.
type exampleChange struct {
	activity.Details
	plan activity.Plan
	with []string // the changes that go with it
}

func dollars(cents int64) money.Money { return money.New(cents, "USD") }

func at(daysAgo, hour, minute int) (time.Time, time.Time) {
	day := exampleToday.AddDate(0, 0, -daysAgo)
	return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute), day
}

func was(key activity.FieldKey, now, before any) activity.Field {
	return activity.Field{Key: key, Now: now, Before: before}
}

// exampleChanges are the records of a made-up household, newest first.
func exampleChanges() []*exampleChange {
	record := func(id, command string, daysAgo, hour, minute int, by activity.Person, source activity.Source, action activity.Action, kind activity.Kind, name string, state activity.State, fields ...activity.Field) *exampleChange {
		when, day := at(daysAgo, hour, minute)
		return &exampleChange{Details: activity.Details{
			Change: activity.Change{ID: id, Command: command, At: when, Day: day, By: by, Source: source, Action: action, Kind: kind, Name: name, Records: 1, State: state},
			Open:   activity.Ref{Kind: kind, ID: name}, Fields: fields,
		}}
	}
	const hand, possible = activity.ByHand, activity.Possible
	usd := func(key activity.FieldKey, now, before int64) activity.Field {
		return was(key, dollars(now), dollars(before))
	}

	cover := record("cover", "budgets.cover", 0, 14, 40, exampleYou, hand, activity.Changed, activity.Budget, "Groceries", possible, usd(activity.FieldAmount, 64000, 60000))
	cover.Records = []activity.Item{{ID: "fun", Action: activity.Changed, Kind: activity.Budget, Name: "Fun", Fields: []activity.Field{usd(activity.FieldAmount, 11000, 15000)}}}
	cover.Change.Records = 2

	budget := record("budget", "budgets.edit", 0, 14, 5, exampleAlex, hand, activity.Changed, activity.Budget, "Groceries", possible,
		usd(activity.FieldAmount, 60000, 55000), was(activity.FieldPeriod, "monthly", "weekly"), was(activity.FieldNote, "Holidays", nil))
	budget.OtherFields, budget.with = 1, []string{"cover"}

	bought := record("bought", "transactions.add", 0, 13, 12, exampleYou, hand, activity.Added, activity.Transaction, "Whole Foods", possible,
		was(activity.FieldAmount, dollars(-8420), nil), was(activity.FieldDay, exampleToday, nil), was(activity.FieldAccount, "Everyday checking", nil), was(activity.FieldCleared, false, nil))
	bought.plan.Balances = []activity.Balance{{AccountID: "checking", Account: "Everyday checking", Now: dollars(120450), After: dollars(128870)}}

	sorted := record("sorted", "", 0, 11, 30, activity.Person{}, activity.ByRule, activity.Changed, activity.Transaction, "Costco", possible, was(activity.FieldCategory, "Groceries", nil))
	sorted.Change.Records, sorted.MoreRecords = 12, 9
	for _, shop := range []string{"Trader Joe's", "Kroger"} {
		sorted.Records = append(sorted.Records, activity.Item{ID: shop, Action: activity.Changed, Kind: activity.Transaction, Name: shop, Fields: []activity.Field{was(activity.FieldCategory, "Groceries", nil)}})
	}

	undid := record("undid", "", 0, 9, 40, exampleAlex, hand, activity.Undid, activity.ToDo, "Cancel the gym trial", activity.Reversal)
	undid.Reversed, undid.Open = "gym", activity.Ref{}
	gym := record("gym", "tasks.complete", 0, 9, 2, exampleYou, hand, activity.Changed, activity.ToDo, "Cancel the gym trial", activity.Undone, was(activity.FieldDone, true, false))
	gym.Change.Undone = &activity.Undoing{By: exampleAlex, At: undid.Change.At, Day: undid.Change.Day}

	rule := record("rule", "rules.add", 1, 19, 15, exampleAlex, activity.ByAssistant, activity.Added, activity.Rule, "Cafés go to Eating out", possible, was(activity.FieldCategory, "Eating out", nil))
	file := record("file", "documents.add", 1, 18, 3, exampleYou, activity.ByImport, activity.Added, activity.File, "Kontoauszug März Musterhausverwaltung Nordrhein-Westfalen.csv", possible)
	file.Records = []activity.Item{{ID: "rent", Action: activity.Added, Kind: activity.Transaction, Name: "Überweisung Musterhausverwaltung", Fields: []activity.Field{was(activity.FieldAmount, money.New(-123456789, "EUR"), nil)}}}
	file.MoreRecords = 146
	file.plan.Balances = []activity.Balance{{AccountID: "giro", Account: "Girokonto in Düsseldorf", Now: money.New(1234567890, "EUR"), After: money.New(1358024679, "EUR")}}
	file.plan.Unknown = []string{"Travel fund"}
	low, _ := money.NewRate(108, 100)
	high, _ := money.NewRate(117, 100)
	rate := record("rate", "currencies.set-rate", 1, 8, 20, exampleYou, hand, activity.Changed, activity.Setting, "EUR", possible, was(activity.FieldExchange, high, low))

	paid := record("paid", "debt.pay", 3, 20, 11, exampleMia, hand, activity.Added, activity.Transaction, "Payment to Visa", possible, was(activity.FieldAmount, dollars(-6000), nil))
	paid.plan.Balances = []activity.Balance{
		{AccountID: "checking", Account: "Everyday checking", Now: dollars(120450), After: dollars(126450)},
		{AccountID: "visa", Account: "Visa", Now: dollars(48020), After: dollars(54020), Owed: true, TypedIn: exampleToday.AddDate(0, 0, -2)},
	}
	paid.plan.Reopens = []activity.Statement{{AccountID: "checking", Account: "Everyday checking", Day: exampleToday.AddDate(0, 0, -2)}}
	apr, _ := money.NewRate(2199, 10000)
	card := record("card", "accounts.remove", 3, 12, 0, exampleAlex, hand, activity.Removed, activity.Account, "Old store card", possible,
		usd(activity.FieldBalance, 0, 0), was(activity.FieldRate, nil, apr))
	card.Fields[0].Now, card.Open = nil, activity.Ref{}
	house := record("house", "categories.add", 5, 10, 0, exampleYou, hand, activity.Added, activity.Category, "Bathroom and kitchen renovation in the old house by the lake", possible)
	house.plan.Blocked, house.plan.BlockedBy = activity.InUse, "Tile shop"
	role := record("role", "members.set-role", 20, 9, 0, exampleAlex, hand, activity.Changed, activity.Member, exampleMia.Name, activity.NotAllowed, was(activity.FieldRole, "admin", "viewer"))
	backup := record("backup", "data.restore", 34, 22, 45, exampleYou, hand, activity.Changed, activity.Other, "", activity.Fixed)
	backup.Open = activity.Ref{}
	bill := record("bill", "", 120, 7, 0, activity.Person{}, activity.ByItself, activity.Added, activity.Bill, "Rent", activity.TooOld, was(activity.FieldAmount, dollars(-185000), nil), was(activity.FieldRepeats, "monthly", nil))
	old := &exampleChange{Details: activity.Details{Change: activity.Change{ID: "old", Name: "Updated a transaction", Records: 1, State: activity.EarlierVersion, Action: activity.Changed, Kind: activity.Other}}}
	dated := &exampleChange{Details: activity.Details{Change: activity.Change{
		ID: "dated", Day: exampleToday.AddDate(0, 0, -200), By: activity.Person{Name: "Robin"}, Name: "Added 'Crib and registry items' ($450)", Records: 1,
		State: activity.EarlierVersion, Action: activity.Added, Kind: activity.Transaction,
	}}}
	return []*exampleChange{cover, budget, bought, sorted, undid, gym, rule, file, rate, paid, card, house, role, backup, bill, dated, old}
}
