// SPDX-License-Identifier: MIT

package reports

import (
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

var (
	exampleToday = exampleDay(2026, time.December, 22)
	exampleFirst = exampleDay(2024, time.January, 1)
)

func exampleDay(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func usdOf(cents int64) *money.Money { m := usd(cents); return &m }

// payment is a made-up transaction. Its cents are what counts, in dollars.
type payment struct {
	id, name, category, part, account, member, tag string
	class                                          reports.LineKind
	day                                            time.Time
	cents                                          int64
	in, transfer                                   bool
	// paid is the amount in another currency, and without a rate it is in no figure.
	paid     *money.Money
	noRate   bool
	returned int64
}

// habit is a payment that comes again: on some days of the month, every so many months.
type habit struct {
	payment
	days  []int
	every int
	// before is what it was in earlier years, in percent of now; 0 for not at all.
	before int64
}

var exampleCategories = map[string]string{
	"housing": "Housing", "rent": "Rent", "power": "Power and water", "food": "Groceries", "dining": "Dining out", "car": "Car", "health": "Health",
	"school": "School trips, music lessons and sports for the twins", "streaming": "Streaming", "supplies": "Office supplies", "software": "Software for work",
	"clients": "Lunch with clients", "courses": "Courses", "fees": "Bank fees and interest", "books": "Books", "clothes": "Clothes", "travel": "Travel", "gifts": "Gifts",
	"salary": "Salary", "freelance": "Freelance work", "refund": "Tax refund",
}

// exampleLines are the categories that can be deducted, with the key of their line of the tax form.
var exampleLines = map[string]string{"supplies": "22", "software": "27a", "clients": "24b", "courses": ""}

type exampleAccount struct {
	id, name, bank string
	kind           reports.AccountKind
}

var exampleAccounts = []exampleAccount{
	{"checking", "Everyday Checking", "Harbor Bank", "checking"},
	{"card", "Travel Card", "Harbor Bank", "credit_card"},
	{"joint", "Joint Savings", "Summit Credit Union", "savings"},
}

var exampleHabits = []habit{
	{payment{name: "Lumen Studio, payroll", category: "salary", account: "checking", member: "nora", cents: 4_250_00, in: true}, []int{1}, 1, 96},
	{payment{name: "Ferry & Sons", category: "freelance", account: "checking", member: "ben", cents: 1_450_00, in: true}, []int{12}, 1, 80},
	{payment{name: "Maple Street Apartments", category: "housing", part: "rent", account: "joint", class: reports.Bills, cents: 1_200_00}, []int{1}, 1, 98},
	{payment{name: "City Power & Water", category: "housing", part: "power", account: "joint", class: reports.Bills, cents: 110_00}, []int{8}, 1, 98},
	{payment{name: "Green Market", category: "food", account: "checking", tag: "family", class: reports.Everyday, cents: 165_00}, []int{4, 11, 18, 25}, 1, 101},
	{payment{name: "Luigi's", category: "dining", account: "card", member: "ben", class: reports.Everyday, cents: 104_00}, []int{6, 20}, 1, 76},
	{payment{name: "Corner Café", category: "dining", account: "card", member: "nora", class: reports.Everyday, cents: 69_00}, []int{3, 13, 19}, 1, 78},
	{payment{name: "Northside Fuel", category: "car", account: "card", member: "ben", class: reports.Everyday, cents: 58_00}, []int{9, 21}, 1, 104},
	{payment{name: "Beacon Car Insurance", category: "car", account: "checking", class: reports.NowAndThen, cents: 420_00}, []int{14}, 6, 100},
	{payment{name: "Harbor Pharmacy", category: "health", account: "card", member: "nora", class: reports.Everyday, cents: 45_00}, []int{16}, 2, 100},
	{payment{name: "Lakeside School", category: "school", account: "joint", tag: "family", class: reports.Bills, cents: 140_00}, []int{5}, 1, 100},
	{payment{name: "Streamline", category: "streaming", account: "card", class: reports.Bills, cents: 27_99}, []int{2}, 1, 85},
	{payment{name: "Paper & Ink", category: "supplies", account: "card", member: "ben", class: reports.Everyday, cents: 85_00}, []int{10}, 1, 100},
	{payment{name: "Draftline", category: "software", account: "card", member: "ben", class: reports.Bills, cents: 62_00}, []int{7}, 1, 100},
	{payment{name: "The Long Table", category: "clients", account: "card", member: "ben", class: reports.Everyday, cents: 45_00}, []int{17, 22}, 1, 100},
	{payment{name: "Open Evening School", category: "courses", account: "checking", member: "ben", class: reports.NowAndThen, cents: 190_00}, []int{15}, 3, 0},
	{payment{name: "Harbor Bank interest", category: "fees", account: "card", class: reports.NowAndThen, cents: 17_85}, []int{15}, 1, 60},
	{payment{name: "Librairie du Canal", category: "books", account: "card", member: "nora", class: reports.Everyday, cents: 25_92}, []int{12}, 1, 100},
}

func exampleOnce() []payment {
	hotel, transfer := money.New(640_00, "CHF"), payment{name: "Transfer 4471", account: "checking", class: reports.NoValue, cents: 600_00, transfer: true}
	first, second := transfer, transfer
	first.day, second.day = exampleDay(2026, 3, 27), exampleDay(2026, 10, 23)
	return []payment{
		first, second,
		{name: "IRS", category: "refund", account: "checking", day: exampleDay(2026, 4, 9), cents: 2_160_00, in: true},
		{name: "Northern Lights Airways", category: "travel", account: "card", tag: "coast", class: reports.NowAndThen, day: exampleDay(2026, 7, 18), cents: 1_284_00},
		{name: "Dune House", category: "travel", account: "card", tag: "coast", class: reports.NowAndThen, day: exampleDay(2026, 7, 26), cents: 640_00},
		{name: "Grand Hotel Edelweiss", category: "travel", account: "card", class: reports.NowAndThen, day: exampleDay(2024, 8, 14), paid: &hotel, noRate: true},
		{name: "Outfitters", category: "clothes", account: "card", member: "nora", class: reports.Everyday, day: exampleDay(2026, 9, 14), cents: 120_00, returned: 60_00},
		{name: "Outfitters", category: "clothes", account: "card", member: "ben", class: reports.Everyday, day: exampleDay(2025, 9, 20), cents: 310_00},
		{name: "Wren & Co", category: "gifts", account: "card", tag: "family", class: reports.NowAndThen, day: exampleDay(2026, 12, 14), cents: 240_00},
		{name: "Dr. Osei, dentist", category: "health", account: "checking", member: "ben", class: reports.NowAndThen, day: exampleDay(2026, 5, 6), cents: 380_00},
	}
}

// examplePayments are three years of a household, oldest first.
func examplePayments() []payment {
	out := exampleOnce()
	for month := exampleFirst; !month.After(exampleToday); month = month.AddDate(0, 1, 0) {
		for _, h := range exampleHabits {
			for _, day := range h.days {
				p := h.payment
				p.day = month.AddDate(0, 0, day-1)
				if month.Year() < exampleToday.Year() {
					p.cents = p.cents * h.before / 100
				}
				if p.class == reports.Everyday { // no two trips to the shop cost the same
					p.cents += p.cents * int64((day*7+int(month.Month())*5)%23-11) / 100
				}
				if p.category == "books" {
					euros := money.New(p.cents*100/108, "EUR")
					p.paid = &euros
				}
				if int(month.Month())%h.every == 0 && p.cents > 0 && !p.day.After(exampleToday) {
					out = append(out, p)
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b payment) int { return a.day.Compare(b.day) })
	for i := range out {
		out[i].id = "payment-" + strconv.Itoa(i)
	}
	return out
}

func accountOf(p payment) exampleAccount {
	return exampleAccounts[slices.IndexFunc(exampleAccounts, func(a exampleAccount) bool { return a.id == p.account })]
}

func exampleCopies() []reports.Copy {
	return []reports.Copy{{
		ID: "copy-2025", Name: "Year-end 2025", Kept: exampleDay(2026, 1, 3),
		In: usd(62_880_00), Out: usd(36_410_00), Left: usd(26_470_00),
		Categories: []reports.Line{{ID: "housing", Name: "Housing", Amount: usd(15_405_60)}, {ID: "food", Name: "Groceries", Amount: usd(7_840_00)}},
		Shops:      []reports.Line{{ID: "shop:green market", Name: "Green Market", Amount: usd(7_840_00)}},
	}}
}
