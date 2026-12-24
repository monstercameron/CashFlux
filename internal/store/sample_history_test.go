// SPDX-License-Identifier: MIT

package store

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The last three years hold what the charts and comparisons are there to show: months that cost more than
// they brought in, a time without pay, wins and large purchases.
func TestTheLastThreeYearsDiffer(t *testing.T) {
	for _, now := range everyKindOfDay() {
		ds := SampleDatasetAt(now)
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		first := month.AddDate(0, -36, 0)
		net, paid := map[string]int64{}, map[string]bool{}
		large, wins := 0, 0
		payees := map[string]bool{}
		for _, tx := range ds.Transactions {
			if tx.Date.Before(first) || !tx.Date.Before(month) || tx.TransferAccountID != "" || tx.Amount.Currency != "USD" {
				continue
			}
			in := tx.Date.Format("2006-01")
			net[in] += tx.Amount.Amount
			paid[in] = paid[in] || tx.CategoryID == "cat-salary" && tx.Desc == "Paycheck (net)"
			payees[tx.Payee] = true
			if tx.Amount.Amount <= -100_000 {
				large++
			}
			for _, tag := range tx.Tags {
				if tag == "windfall" || tag == "hot-streak" || tag == "lucky" {
					wins++
				}
			}
		}
		losing := 0
		for _, sum := range net {
			if sum < 0 {
				losing++
			}
		}
		if len(net) != 36 || len(paid)-count(paid) != 5 {
			t.Errorf("on %s: %d months, %d of them without a paycheck", now.Format(time.DateOnly), len(net), len(paid)-count(paid))
		}
		if losing < 4 || losing > 9 || large < 15 || wins < 6 || len(payees) < 60 {
			t.Errorf("on %s: %d months cost more than they brought in, %d large purchases, %d wins, %d names", now.Format(time.DateOnly), losing, large, wins, len(payees))
		}
	}
}

func count(set map[string]bool) int {
	n := 0
	for _, in := range set {
		if in {
			n++
		}
	}
	return n
}

// No account of the household was ever below zero in these years, and the card never above its limit, in
// whatever month the sample is loaded: tax and insurance move through the story with it.
func TestTheLastThreeYearsAreAffordable(t *testing.T) {
	for _, now := range everyKindOfDay() {
		ds := SampleDatasetAt(now)
		from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -36, 0)
		for _, a := range ds.Accounts {
			low := sampleStory{txns: ds.Transactions}.lowest(a.ID, a.OpeningBalance.Amount, from, dayOf(now))
			switch a.ID {
			case "acct-checking", "acct-hysa", "acct-cash":
				if low < 0 {
					t.Errorf("on %s: %s went down to %d", now.Format(time.DateOnly), a.Name, low)
				}
			case "acct-card":
				if -low > a.CreditLimit.Amount {
					t.Errorf("on %s: the card went to %d", now.Format(time.DateOnly), low)
				}
			}
		}
	}
}

// Every payment has a category, except for a few of the latest imports, so that there is something to
// file when somebody tries it.
func TestOnlyTheLatestImportsWaitForACategory(t *testing.T) {
	for _, now := range everyKindOfDay() {
		ds := SampleDatasetAt(now)
		since := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -3, 0)
		waiting := 0
		for _, tx := range ds.Transactions {
			if tx.CategoryID != "" || tx.TransferAccountID != "" || len(tx.Splits) > 0 {
				continue
			}
			waiting++
			if tx.Date.Before(since) {
				t.Errorf("on %s: %s of %s has no category", now.Format(time.DateOnly), tx.ID, tx.Date.Format(time.DateOnly))
			}
		}
		if waiting < 8 || waiting > 24 {
			t.Errorf("on %s: %d wait for a category", now.Format(time.DateOnly), waiting)
		}
	}
}

// Every event has a category of the household, or an account that the money went to.
func TestEveryEventHasAPlace(t *testing.T) {
	categories := map[string]domain.CategoryKind{}
	for _, c := range SampleDatasetAt(sampleAuthoredNow).Categories {
		categories[c.ID] = c.Kind
	}
	for _, e := range sampleEvents {
		if want := map[bool]domain.CategoryKind{true: domain.KindIncome, false: domain.KindExpense}[e.amount > 0]; e.into == "" && categories[e.category] != want {
			t.Errorf("%s is in %q", e.id, e.category)
		}
	}
	for _, e := range sampleErrands {
		if categories[e.category] != domain.KindExpense {
			t.Errorf("%s is in %q", e.desc, e.category)
		}
	}
}
