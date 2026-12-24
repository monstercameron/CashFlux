// SPDX-License-Identifier: MIT

package store

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The last three years of the sample, month 24 of the story to the one the reader is in. They hold what
// makes three years of a household differ from each other: a year of spending freely, a second and longer
// time without work with bills that did not wait for it, and a win that put the savings back.
const (
	sampleRecent = 24 // the first of these months, July 2023 as written

	// Marcus was without work from month 43 to month 47, February to June 2025 as written. The car was
	// financed the month before.
	sampleSecondLayoff, sampleSecondHire = 43, 48

	// From this month on, the last three whole months and the present one, some imported payments still
	// wait for a category. Older ones have been filed, as in a household that looks after its records.
	sampleUnfiled = 57
)

// sampleWobble is a small hash of a word and a month, from 0 to n-1. It is the same on every run and does
// not repeat from month to month, so that charts move the way they do in life.
func sampleWobble(salt string, i int, n int64) int64 {
	h := uint32(2166136261)
	for _, c := range salt {
		h = (h ^ uint32(c)) * 16777619 //#nosec G115 -- FNV-1a hash: modular uint32 overflow is the intended behavior
	}
	h = (h ^ uint32(i)) * 16777619 //#nosec G115 -- FNV-1a hash: modular uint32 overflow is intended
	h = (h ^ (h >> 13)) * 16777619
	return int64(h % uint32(n)) //#nosec G115 -- n is a small positive chart count; no overflow
}

// samplePlaces are where the household goes for the same thing. The first of each is the usual one, and
// the only one before the recent years.
var samplePlaces = map[string][]string{
	"grocery":  {"Greenfield Market", "Greenfield Market", "Corner Harvest", "Aldi", "Trader Joe's"},
	"dinner":   {"Trattoria Nove", "El Camino Taqueria", "Trattoria Nove", "The Copper Pot", "Golden Wok"},
	"date":     {"Sushi Hana", "Saffron House", "Sushi Hana", "Bistro Lumen"},
	"takeout":  {"DoorDash", "DoorDash", "Pizza Norte", "Uber Eats"},
	"gas":      {"Shell", "Shell", "Chevron", "BP"},
	"fun":      {"Cineplex", "Bowl and Arcade", "Cineplex", "Riverside Theater"},
	"shopping": {"Northside Goods", "Target", "Northside Goods", "IKEA"},
}

// samplePlace is where they went for something in a month.
func samplePlace(what string, i int) string {
	places := samplePlaces[what]
	if i < sampleRecent {
		return places[0]
	}
	return places[sampleWobble("place-"+what, i, int64(len(places)))]
}

// sampleErrand is something small that is bought now and then. It costs up to spread cents more than
// amount.
type sampleErrand struct {
	payee, desc, category, member string
	amount, spread                int64
}

var sampleErrands = []sampleErrand{
	{"Main Street Barbers", "Haircut", "cat-health", "m-marcus", 3200, 1500},
	{"Paper Lantern Books", "Books", "cat-entertainment", "m-priya", 1800, 2600},
	{"City Food Bank", "Donation", "cat-gifts", "m-priya", 2500, 2500},
	{"Bishop's Hardware", "Light bulbs and paint", "cat-housing", "m-marcus", 1900, 4200},
	{"Quick Lube", "Oil change", "cat-transport", "m-marcus", 4900, 2500},
	{"Metro Transit", "Day passes", "cat-transport", "m-priya", 900, 900},
	{"Alvarez Family Practice", "Doctor's visit", "cat-health", "m-priya", 3000, 2000},
	{"Bloom and Stem", "Flowers for Mom", "cat-gifts", "m-marcus", 3200, 2200},
	{"Threads and Co", "Clothes", "cat-shopping", "m-priya", 4200, 5200},
	{"Sunny Day Toys", "Birthday present", "cat-gifts", "m-priya", 2200, 2400},
	{"Parkside Climbing", "Afternoon at the climbing hall", "cat-entertainment", "m-marcus", 2600, 1600},
	{"Post Office", "Stamps and a parcel", "cat-shopping", "m-priya", 900, 1400},
	{"Skillshelf", "Online course", "cat-education", "m-marcus", 1900, 2600},
	{"Fresh Press Cleaners", "Dry cleaning", "cat-shopping", "m-marcus", 1600, 1400},
	{"Museum of Modern Life", "Tickets", "cat-entertainment", "m-priya", 2800, 1200},
}

// sampleErrandsOf are the errands of a month. Without work there are fewer.
func sampleErrandsOf(i int, month time.Time, withoutWork bool) []domain.Transaction {
	if i < sampleRecent {
		return nil
	}
	count := 4 + int(sampleWobble("errands", i, 3))
	if withoutWork {
		count = 2
	}
	out := make([]domain.Transaction, count)
	for n := range out {
		e, tag := sampleErrands[(i*7+n*4)%len(sampleErrands)], fmt.Sprintf("errand%d", n)
		day := 2 + int(sampleWobble(tag, i, 26))
		if day >= 13 && day <= 15 { // These days are kept for a weekend away, whose cost is told on its own.
			day += 4
		}
		out[n] = domain.Transaction{
			ID: fmt.Sprintf("tx-%s-%s", month.Format("2006-01"), tag), AccountID: "acct-checking",
			Date:  month.AddDate(0, 0, day-1),
			Payee: e.payee, Desc: e.desc, CategoryID: e.category, MemberID: e.member,
			Amount: money.New(-e.amount-sampleWobble("cost-"+tag, i, e.spread), "USD"),
		}
	}
	return out
}

// sampleEvent is something that happened once, with the day as the story was written. into is the account
// that a transfer goes to.
type sampleEvent struct {
	id                                 string
	year                               int
	month                              time.Month
	day                                int
	account, into                      string
	payee, desc, category, member, tag string
	amount                             int64
}

var sampleEvents = []sampleEvent{
	// Spending freely: both have work, the first raise is there, and the lucky streak makes it feel like more.
	{id: "furniture", year: 2023, month: time.August, day: 12, account: "acct-checking", payee: "Harbor and Oak Furniture", desc: "Sofa and dining table", category: "cat-shopping", member: "m-priya", tag: "big-purchase", amount: -185000},
	{id: "wedding-stay", year: 2023, month: time.October, day: 21, account: "acct-checking", payee: "Lakeview Inn", desc: "Two nights for a friend's wedding", category: "cat-travel", member: "m-priya", tag: "vacation", amount: -68000},
	{id: "wedding-gift", year: 2023, month: time.October, day: 20, account: "acct-checking", payee: "Crate and Barrel", desc: "Wedding present", category: "cat-gifts", member: "m-priya", amount: -18000},
	{id: "laptop", year: 2023, month: time.November, day: 24, account: "acct-checking", payee: "Best Buy", desc: "Laptop for the side projects", category: "cat-shopping", member: "m-marcus", tag: "big-purchase", amount: -159900},
	{id: "dentist", year: 2023, month: time.December, day: 5, account: "acct-checking", payee: "Bright Smile Dental", desc: "Crown", category: "cat-health", member: "m-marcus", amount: -94000},
	{id: "bonus-2023", year: 2023, month: time.December, day: 20, account: "acct-checking", payee: "Harbor Analytics", desc: "Yearly bonus", category: "cat-salary", member: "m-marcus", tag: "bonus", amount: 260000},
	{id: "washer", year: 2024, month: time.February, day: 17, account: "acct-checking", payee: "Appliance Depot", desc: "Washer and dryer", category: "cat-housing", member: "m-priya", tag: "big-purchase", amount: -148000},
	{id: "refund-2024", year: 2024, month: time.April, day: 15, account: "acct-checking", payee: "IRS", desc: "Tax refund", category: "cat-other-income", member: "m-marcus", tag: "tax-refund", amount: 145000},
	{id: "cabin", year: 2024, month: time.July, day: 19, account: "acct-checking", payee: "Lakefront Rentals", desc: "A week in a cabin with both families", category: "cat-travel", member: "m-marcus", tag: "vacation", amount: -165000},
	{id: "speakers", year: 2024, month: time.August, day: 30, account: "acct-checking", payee: "Best Buy", desc: "Television and speakers", category: "cat-entertainment", member: "m-marcus", tag: "big-purchase", amount: -139000},
	{id: "kitchen-1", year: 2024, month: time.September, day: 6, account: "acct-checking", payee: "Stone and Timber Kitchens", desc: "New kitchen, first payment", category: "cat-housing", member: "m-priya", tag: "renovation", amount: -320000},
	{id: "kitchen-2", year: 2024, month: time.October, day: 11, account: "acct-checking", payee: "Stone and Timber Kitchens", desc: "New kitchen, cabinets", category: "cat-housing", member: "m-priya", tag: "renovation", amount: -330000},
	{id: "kitchen-3", year: 2024, month: time.November, day: 8, account: "acct-checking", payee: "Stone and Timber Kitchens", desc: "New kitchen, last payment", category: "cat-housing", member: "m-priya", tag: "renovation", amount: -260000},
	{id: "grandparents", year: 2024, month: time.December, day: 27, account: "acct-checking", payee: "SkyJet", desc: "Flights to see the grandparents", category: "cat-travel", member: "m-priya", tag: "vacation", amount: -98000},

	// The bad year: no work for five months, and everything breaks at once.
	{id: "severance-2025", year: 2025, month: time.February, day: 3, account: "acct-checking", payee: "Harbor Analytics", desc: "Severance (6 weeks)", category: "cat-salary", member: "m-marcus", tag: "layoff", amount: 620000},
	{id: "emergency-room", year: 2025, month: time.March, day: 14, account: "acct-checking", payee: "St. Anne's Hospital", desc: "Emergency room visit", category: "cat-health", member: "m-priya", tag: "unexpected", amount: -185000},
	{id: "certificate", year: 2025, month: time.March, day: 28, account: "acct-checking", payee: "Cloud Academy", desc: "Certificate for the job search", category: "cat-education", member: "m-marcus", amount: -64000},
	{id: "burst-pipe", year: 2025, month: time.April, day: 3, account: "acct-checking", payee: "Rapid Plumbing", desc: "Burst pipe in the bathroom", category: "cat-housing", member: "m-priya", tag: "unexpected", amount: -248000},
	{id: "sold-speakers", year: 2025, month: time.April, day: 12, account: "acct-checking", payee: "Marketplace", desc: "Sold the television and speakers", category: "cat-other-income", member: "m-marcus", amount: 52000},
	{id: "new-floor", year: 2025, month: time.April, day: 22, account: "acct-checking", payee: "Bishop's Hardware", desc: "New floor after the burst pipe", category: "cat-housing", member: "m-marcus", tag: "unexpected", amount: -76000},
	{id: "transmission", year: 2025, month: time.May, day: 9, account: "acct-checking", payee: "Midtown Auto Repair", desc: "Transmission of Priya's old car", category: "cat-transport", member: "m-priya", tag: "unexpected", amount: -174000},
	{id: "pipe-claim", year: 2025, month: time.May, day: 20, account: "acct-checking", payee: "SafeHarbor Insurance", desc: "Claim for the burst pipe", category: "cat-other-income", member: "m-priya", amount: 165000},

	// Getting back up: work again, a win that nobody planned with, and what had to wait.
	{id: "signing-bonus", year: 2025, month: time.August, day: 15, account: "acct-checking", payee: "Meridian Data", desc: "Signing bonus", category: "cat-salary", member: "m-marcus", tag: "bonus", amount: 420000},
	{id: "rebuild-1", year: 2025, month: time.August, day: 16, account: "acct-checking", into: "acct-hysa", payee: "Back into savings", desc: "Back into savings", member: "m-marcus", amount: -260000},
	{id: "lottery", year: 2025, month: time.October, day: 19, account: "acct-checking", payee: "State Lottery", desc: "Lottery prize, after tax", category: "cat-other-income", member: "m-priya", tag: "windfall", amount: 2830000},
	{id: "rebuild-2", year: 2025, month: time.October, day: 20, account: "acct-checking", into: "acct-hysa", payee: "Back into savings", desc: "Back into savings", member: "m-priya", amount: -420000},
	{id: "heating", year: 2025, month: time.November, day: 15, account: "acct-checking", payee: "Comfort Air", desc: "New heating and cooling", category: "cat-housing", member: "m-priya", tag: "renovation", amount: -525000},
	{id: "island", year: 2025, month: time.December, day: 29, account: "acct-checking", payee: "Coral Bay Resort", desc: "A week on the island", category: "cat-travel", member: "m-priya", tag: "vacation", amount: -235000},
	{id: "fridge", year: 2026, month: time.January, day: 24, account: "acct-checking", payee: "Appliance Depot", desc: "Refrigerator", category: "cat-housing", member: "m-marcus", amount: -164000},
	{id: "raffle", year: 2026, month: time.March, day: 14, account: "acct-checking", payee: "Friends of the Library", desc: "First prize in the raffle", category: "cat-other-income", member: "m-priya", tag: "windfall", amount: 50000},
	{id: "refund-2026", year: 2026, month: time.April, day: 15, account: "acct-checking", payee: "IRS", desc: "Tax refund", category: "cat-other-income", member: "m-marcus", tag: "tax-refund", amount: 118000},
	{id: "seaside", year: 2026, month: time.April, day: 18, account: "acct-checking", payee: "Palmetto Beach Hotel", desc: "Last trip before the baby", category: "cat-travel", member: "m-marcus", tag: "vacation", amount: -178000},
}

// sampleEventsOn are these events as payments, with the days where they lie for the reader.
func sampleEventsOn(date func(y int, m time.Month, d int) time.Time) []domain.Transaction {
	var out []domain.Transaction
	for _, e := range sampleEvents {
		t := domain.Transaction{
			ID: "tx-event-" + e.id, AccountID: e.account, Date: date(e.year, e.month, e.day), Payee: e.payee, Desc: e.desc,
			CategoryID: e.category, Amount: money.New(e.amount, "USD"), MemberID: e.member, Cleared: true,
		}
		if e.tag != "" {
			t.Tags = []string{e.tag}
		}
		if e.into == "" {
			out = append(out, t)
			continue
		}
		in := t
		t.ID, t.TransferAccountID = t.ID+"-out", e.into
		in.ID, in.AccountID, in.TransferAccountID, in.Amount = in.ID+"-in", e.into, e.account, money.New(-e.amount, "USD")
		out = append(out, t, in)
	}
	return out
}
