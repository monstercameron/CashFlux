// SPDX-License-Identifier: MIT

package goals

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The made-up household. It is December 22, 2026 there for good.
var exampleToday = exampleDay(2026, 12, 22)

const (
	checking = "checking"
	savings  = "savings"
	club     = "club"
	euros    = "euros"
)

func exampleDay(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(minor int64) *money.Money { m := money.New(minor, "USD"); return &m }
func eur(minor int64) *money.Money { m := money.New(minor, "EUR"); return &m }

// exampleGoal is a goal as the example keeps it. Amounts held are in the currency of the account.
type exampleGoal struct {
	goals.Draft
	held             map[string]int64
	since            int64 // set aside since the first of the month
	entries          []goals.Entry
	paused, finished time.Time
	bill             *goals.Choice
	done, streak     int
	steps            []goals.Step
}

// exampleAccount is an account with what bills still take out of it this month.
type exampleAccount struct {
	id, name, currency string
	balance, bills     int64
}

func exampleAccounts() []*exampleAccount {
	return []*exampleAccount{
		{checking, "Everyday Checking", "USD", 431_118, 112_640},
		{savings, "Rainy Day Savings", "USD", 7_512_000, 0},
		{club, "Holiday Club", "USD", 52_000, 0},
		{euros, "Euro Savings", "EUR", 214_000, 0},
	}
}

func exampleNames() (members, categories []goals.Choice) {
	return []goals.Choice{{ID: "maya", Name: "Maya"}, {ID: "sam", Name: "Sam"}},
		[]goals.Choice{{ID: "repairs", Name: "Car: Repairs"}, {ID: "gifts", Name: "Gifts"}, {ID: "travel", Name: "Travel"}}
}

func exampleGoals() []*exampleGoal {
	saving := func(id, name, account string, target *money.Money, day time.Time, held map[string]int64) *exampleGoal {
		return &exampleGoal{Draft: goals.Draft{ID: id, Name: name, Measure: goals.Money, Currency: target.Currency, Target: target, Day: day, AccountID: account, OwnerID: goals.Shared}, held: held}
	}
	other := func(id, name string, measure goals.Measure, day time.Time) *exampleGoal {
		return &exampleGoal{Draft: goals.Draft{ID: id, Name: name, Measure: measure, Currency: "USD", Day: day, OwnerID: "sam"}}
	}

	laptop := saving("laptop", "New laptop", checking, usd(150_000), exampleDay(2026, 12, 15), map[string]int64{checking: 118_000})
	laptop.OwnerID = "maya"
	kitchen := saving("kitchen", "Kitchen renovation with new cabinets and appliances", savings, usd(1_800_000), exampleDay(2027, 12, 31), map[string]int64{savings: 630_000})
	japan := saving("japan", "Japan trip", savings, usd(500_000), exampleDay(2027, 6, 1), map[string]int64{savings: 200_000, "": 120_000})
	japan.Note = "Two weeks in Kyoto and Tokyo, once the cherry blossom crowds are gone."
	japan.entries = []goals.Entry{
		{ID: "j4", Kind: goals.EntryRoundUp, Day: exampleDay(2026, 11, 28), Account: "Rainy Day Savings", Amount: *usd(1_142), CanTakeBack: true},
		{ID: "j3", Kind: goals.EntryAside, Day: exampleDay(2026, 11, 27), Account: "Rainy Day Savings", Amount: *usd(98_858), CanTakeBack: true},
		{ID: "j2", Kind: goals.EntryAside, Day: exampleDay(2026, 10, 30), Account: "Rainy Day Savings", Amount: *usd(100_000), CanTakeBack: true},
		{ID: "j1", Kind: goals.EntryBefore, Day: exampleDay(2026, 8, 3), Amount: *usd(120_000)},
	}
	insurance := saving("insurance", "Car insurance", checking, usd(102_000), exampleDay(2027, 4, 15), map[string]int64{checking: 42_000})
	insurance.bill = &goals.Choice{ID: "insurance", Name: "Car insurance"}
	porto := saving("porto", "Summer in Porto", euros, eur(200_000), exampleDay(2027, 8, 1), map[string]int64{euros: 95_000})
	porto.since = 15_000
	emergency := saving("emergency", "Emergency fund", savings, usd(1_200_000), time.Time{}, map[string]int64{savings: 465_000})
	emergency.Monthly, emergency.Idea = usd(20_000), goals.IdeaEmergency
	emergency.Growth = new(int)
	*emergency.Growth = 425
	home := saving("home", "Home down payment", savings, usd(14_000_000), time.Time{}, map[string]int64{savings: 5_248_050})
	swiss := saving("ski", "Ski week in Zermatt", "", &money.Money{Amount: 240_000, Currency: "CHF"}, exampleDay(2027, 2, 6), map[string]int64{savings: 40_000})
	bike := saving("bike", "Cargo bike", savings, usd(420_000), exampleDay(2027, 9, 1), map[string]int64{savings: 90_000})
	bike.paused = exampleDay(2027, 4, 1)
	tires := saving("tires", "Winter tires", club, usd(60_000), exampleDay(2026, 11, 30), map[string]int64{club: 60_000})
	washer := saving("washer", "Washing machine", checking, usd(75_000), exampleDay(2026, 10, 1), nil)
	washer.finished = exampleDay(2026, 10, 3)

	papers := other("papers", "Get our papers in order", goals.Steps, exampleDay(2027, 3, 1))
	papers.steps = []goals.Step{{TaskID: "passports", Title: "Renew the passports"}, {TaskID: "deeds", Title: "Scan the deeds"}, {TaskID: "will", Title: "Look up what a will costs", Done: true}}
	call := other("pension", "Ask for my pension statement", goals.Once, time.Time{})
	quiet := other("weekends", "A weekend without spending", goals.Checks, time.Time{})
	twelve := 12
	quiet.Count, quiet.Rhythm, quiet.done, quiet.streak = &twelve, goals.Monthly, 7, 4
	return []*exampleGoal{laptop, kitchen, japan, insurance, porto, emergency, home, swiss, bike, tires, washer, papers, call, quiet}
}
