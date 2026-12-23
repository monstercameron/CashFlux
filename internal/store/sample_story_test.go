// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// everyKindOfDay is the 1st, the 15th and the last day of every month of a year, because property
// tax, home insurance and presents move through the story with the month it is loaded in.
func everyKindOfDay() []time.Time {
	var out []time.Time
	for m := time.July; m < time.July+12; m++ {
		out = append(out, time.Date(2027, m, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, m, 15, 0, 0, 0, 0, time.UTC), time.Date(2027, m+1, 0, 0, 0, 0, 0, time.UTC))
	}
	return out
}

func cents(t *testing.T, text string) int64 {
	t.Helper()
	v, err := strconv.ParseFloat(strings.NewReplacer("$", "", ",", "").Replace(text), 64)
	if err != nil {
		t.Fatalf("%q is no amount", text)
	}
	return int64(math.Round(v * 100))
}

// What the saved insights, the notes and the chats say holds on every day, or it would be the first
// thing somebody checks and finds wrong (#686).
func TestTheTextsOfTheSampleHold(t *testing.T) {
	for _, now := range everyKindOfDay() {
		ds, name := SampleDatasetAt(now), now.Format(time.DateOnly)
		say := func(ok bool, sentence string, figures ...any) {
			t.Helper()
			if !ok {
				t.Errorf("on %s this does not hold: %s (%v)", name, sentence, figures)
			}
		}
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		// sum adds up some months, counted back from the one now is in.
		sum := func(from, until int, keep func(domain.Transaction) bool) (total int64) {
			first, end := month.AddDate(0, -from, 0), month.AddDate(0, 1-until, 0)
			for _, tx := range ds.Transactions {
				if !tx.Date.Before(first) && tx.Date.Before(end) && keep(tx) {
					total += tx.Amount.Amount
				}
			}
			return total
		}
		in := func(category string) func(domain.Transaction) bool {
			return func(tx domain.Transaction) bool { return tx.CategoryID == category }
		}
		balances, err := ledger.Balances(ds.Accounts, ds.Transactions)
		if err != nil {
			t.Fatal(err)
		}
		checking, savings := balances["acct-checking"].Amount, balances["acct-hysa"].Amount
		say(checking*100 > (checking+savings)*55, "most of the cushion is in checking", checking, savings)
		out := -sum(12, 1, func(tx domain.Transaction) bool { return tx.AccountID == "acct-checking" && tx.Amount.IsNegative() }) / 12
		say(checking-out > 1_500_000-480_000, "what checking has above a month would fund the emergency goal", checking, out)

		var dining int64
		for back := 1; back <= 12; back++ {
			over := -sum(back, back, in("cat-dining")) - 30000
			dining += over
			say(over > 14000 && over < 48000, "dining is 150 to 475 over its budget", back, over)
		}
		say(dining > 315000 && dining < 345000, "dining is about 3,300 over in a year", dining)

		to := func(accounts ...string) int64 {
			return sum(1, 1, func(tx domain.Transaction) bool {
				for _, id := range accounts {
					if tx.AccountID == id && tx.TransferAccountID != "" && tx.Amount.IsPositive() {
						return true
					}
				}
				return false
			})
		}
		say(to("acct-carloan-marcus", "acct-carloan-priya") == 110000, "the two car payments are 1,100")
		say(to("acct-carloan-marcus", "acct-carloan-priya", "acct-studentloan", "acct-card") > 160000, "debts take over 1,600 a month")
		say(sum(41, 38, func(tx domain.Transaction) bool { return strings.HasSuffix(tx.ID, "xfer-drawdown-out") }) == -180000, "1,800 was taken out of savings the first time")
		say(sum(17, 13, func(tx domain.Transaction) bool { return strings.HasSuffix(tx.ID, "xfer-drawdown-out") }) == -600000, "6,000 was taken out of savings the second time")
		say(sum(29, 26, in("cat-investing-income")) == 1_330_000, "the streak brought 13,300")
		say(sum(60, 0, func(tx domain.Transaction) bool { return strings.HasPrefix(tx.ID, "tx-cardown") }) == -480000, "the cars took 4,800 down, less than the 8,000")

		// The lowest day of some months, counted back from the one now is in.
		low := func(account string, from, until int) int64 {
			for _, a := range ds.Accounts {
				if a.ID == account {
					return sampleStory{txns: ds.Transactions}.lowest(account, a.OpeningBalance.Amount, month.AddDate(0, -from, 0), month.AddDate(0, 1-until, -1))
				}
			}
			return 0
		}
		say(low("acct-hysa", 41, 38)/10000 == 77, "savings went down to 7,700", low("acct-hysa", 41, 38))
		lowest := low("acct-checking", 17, 13)
		text := "checking went down to about " + sampleHundreds(lowest)
		insight := ""
		for _, i := range ds.SavedInsights {
			insight += i.Text
		}
		say(strings.Contains(insight, text) && lowest > 100_000, text)

		shop := in("cat-business-income")
		say(sum(6, 1, shop)/6 > 107_000 && sum(6, 1, shop)/6 < 113_000, "the shop makes about 1,100 a month", sum(6, 1, shop)/6)
		say(sum(56, 53, shop)/4 > 13_000 && sum(56, 53, shop)/4 < 15_000, "it made about 140 in the first winter", sum(56, 53, shop)/4)
		say(-sum(41, 38, shop)*2 < sum(41, 38, in("cat-groceries")), "it paid most of the groceries of the layoff")
	}
}

// The tables of the shop page say what the ledger says, and their parts add up.
func TestTheTablesOfTheShopAgreeWithTheLedger(t *testing.T) {
	now := time.Date(2027, time.March, 15, 0, 0, 0, 0, time.UTC)
	ds := SampleDatasetAt(now)
	table := map[string][][]string{}
	for _, a := range ds.Artifacts {
		if _, twice := table[a.ID]; twice {
			t.Errorf("%s is there twice", a.ID)
		}
		table[a.ID] = a.Rows
	}
	income, costs := map[string]int64{}, map[string]int64{}
	for _, tx := range ds.Transactions {
		switch label := tx.Date.Format("Jan 2006"); tx.CategoryID {
		case "cat-business-income":
			income[label] += tx.Amount.Amount
		case "cat-business-expense":
			costs[label] -= tx.Amount.Amount
		}
	}
	if len(table["art-shop-pnl"]) != 6 || table["art-shop-pnl"][5][0] != "Feb 2027" {
		t.Fatalf("the months are %v", table["art-shop-pnl"])
	}
	for i, row := range table["art-shop-pnl"] {
		in, supplies, software, net := cents(t, row[1]), cents(t, row[2]), cents(t, row[3]), cents(t, row[4])
		if in != income[row[0]] || supplies+software != costs[row[0]] || in-supplies-software != net {
			t.Errorf("%v: %d came in and %d went out", row, income[row[0]], costs[row[0]])
		}
		if share := net * 100 / in; share < 80 || share > 86 {
			t.Errorf("%s: a net margin of %d%%", row[0], share)
		}
		sales := table["art-shop-sales"][i]
		if sales[0] != row[0] || sales[1] != row[1] || sales[3] != row[4] {
			t.Errorf("two tables differ: %v, %v", sales, row)
		}
	}
	last := table["art-shop-sales"][5]
	for id, want := range map[string]int64{"art-shop-channels": cents(t, last[1]), "art-shop-costs": costs[last[0]]} {
		column, sum := map[string]int{"art-shop-channels": 2, "art-shop-costs": 1}[id], int64(0)
		for _, row := range table[id] {
			sum += cents(t, row[column])
		}
		if sum != want {
			t.Errorf("%s adds up to %d, want %d", id, sum, want)
		}
	}
	orders := 0
	for _, row := range table["art-shop-channels"] {
		n, _ := strconv.Atoi(row[1])
		orders += n
	}
	if strconv.Itoa(orders) != last[2] {
		t.Errorf("%d orders by channel, %s in the month", orders, last[2])
	}
}

// No text names a year or month of the calendar the story was written in.
func TestNoTextKeepsTheWrittenCalendar(t *testing.T) {
	ds := SampleDatasetAt(time.Date(2040, time.March, 31, 0, 0, 0, 0, time.UTC))
	for i := range ds.Transactions {
		ds.Transactions[i].ID = "" // Ids keep the calendar they were written with.
	}
	texts, err := json.Marshal([]any{ds.Goals, ds.Tasks, ds.SavedInsights, ds.CustomPages, ds.Conversations, ds.Documents, ds.Artifacts, ds.Holdings})
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range regexp.MustCompile(`.{30}\b20(2\d|3[0-4])\b.{10}`).FindAllString(string(texts), -1) {
		if !strings.Contains(found, `"tx-`) {
			t.Errorf("%s", found)
		}
	}
}
