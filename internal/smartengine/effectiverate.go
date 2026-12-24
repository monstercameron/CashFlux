// SPDX-License-Identifier: MIT

package smartengine

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/realizedrate"
	"github.com/monstercameron/CashFlux/internal/smart"
)

func init() {
	register("SMART-A13", a13EffectiveRate)
}

// interestWords are the category names that count as interest received.
//
// Matching on the household's own CATEGORY rather than on payee text is the
// whole safeguard: a category is something somebody chose deliberately, while a
// payee line is whatever the bank's processor wrote, and "INT ADJ REV" appears
// on plenty of things that are not interest. If a household files interest
// somewhere this does not match, the detector stays quiet — which is the correct
// failure for a feature whose output is an accusation about a bank.
var interestWords = []string{"interest", "dividend", "yield"}

// paysInterest reports whether the return recorded on an account of this type is interest. What a
// fund or a share returns is mostly its price, so its dividends alone would always look too low.
func paysInterest(t domain.AccountType) bool {
	switch t {
	case domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto, domain.TypeProperty, domain.TypeVehicle:
		return false
	}
	return true
}

// a13EffectiveRate — EC-6. Compares what an interest-bearing asset account
// ACTUALLY paid, from its own postings, against the rate recorded on it.
//
// A rate you were promised and a rate you received are different facts, and
// nothing in the app checked the second. A "high-yield" account quietly paying
// 0.4% costs a household more than most of the things it does flag.
//
// Everything is worked out in the money of the account, so that neither the rate nor the
// accusation depends on an exchange rate.
func a13EffectiveRate(in Input) []smart.Insight {
	catIsInterest := map[string]bool{}
	for _, c := range in.Categories {
		name := strings.ToLower(c.Name)
		for _, w := range interestWords {
			if strings.Contains(name, w) {
				catIsInterest[c.ID] = true
				break
			}
		}
	}
	if len(catIsInterest) == 0 {
		return nil // nothing is filed as interest, so there is nothing to measure
	}

	byAccount := map[string][]realizedrate.Posting{}
	changes := map[string][]realizedrate.Change{}
	for _, t := range in.Transactions {
		changes[t.AccountID] = append(changes[t.AccountID], realizedrate.Change{Date: t.Date, Minor: t.Amount.Amount})
		// Interest left out of the reports was still paid, so it counts here.
		if !catIsInterest[t.CategoryID] || t.IsTransfer() || t.Amount.Amount <= 0 {
			continue // interest RECEIVED; a charge is a different story
		}
		byAccount[t.AccountID] = append(byAccount[t.AccountID], realizedrate.Posting{Date: t.Date, Minor: t.Amount.Amount})
	}

	var out []smart.Insight
	for _, a := range in.Accounts {
		if a.Archived || a.Class == domain.ClassLiability || a.ExpectedReturnAPR <= 0 || !paysInterest(a.Type) {
			continue // no stated rate means no promise to check
		}
		postings := byAccount[a.ID]
		if len(postings) < realizedrate.MinPostings {
			continue
		}
		// The balance also makes sure that all of the account is in one currency.
		bal, err := ledger.BalanceThrough(a, in.Transactions, in.Now)
		if err != nil {
			continue
		}
		res := realizedrate.Measure(byAccount[a.ID], a.OpeningBalance.Amount, changes[a.ID], in.Now)
		gap, under := realizedrate.Shortfall(res, a.ExpectedReturnAPR)
		if !under {
			continue
		}
		insight := smart.Insight{
			Feature:  "SMART-A13",
			Page:     smart.PageAccounts,
			Key:      "SMART-A13:" + a.ID,
			Severity: smart.SeverityWarn,
		}.
			WithTitle("smart.a13.title", "%s isn't paying what it says", a.Name).
			WithDetail("smart.a13.detail",
				"%s is recorded at %s, but the %s of interest it actually posted over the last %s works out at %s a year — about %s short.",
				a.Name, fmtPct(a.ExpectedReturnAPR), in.amount(money.New(res.TotalMinor, bal.Currency)),
				plural(int64(res.Days), "day"), fmtPct(res.AnnualPct), fmtPct(gap)).
			WithPrepared(smart.Prepared{
				// Stated, because an unstated assumption is what makes a correct
				// number feel wrong.
				Assumptions:    []string{"Measured against the average balance over that time. The amount for a year uses today's balance."},
				AssumptionKeys: []string{"smart.a13.assumeAverage"},
			}).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/accounts", RelatedType: "account", RelatedID: a.ID}.
				WithLabel("smart.a13.action", "Open accounts"))
		// The gap in money terms, on the balance sitting there now. Declared as
		// annual so the "what to do next" ranking can weigh it (WF-SM3).
		if short, err := yearShort(bal, gap); err == nil {
			if short, err = in.Rates.Convert(short, in.Base); err == nil {
				insight = insight.WithAnnualAmount(short)
			}
		}
		out = append(out, insight)
	}
	return out
}

// yearShort is what a balance misses in a year at gapPct percent less than promised.
func yearShort(balance money.Money, gapPct float64) (money.Money, error) {
	rate, err := money.Percent(gapPct)
	if err != nil {
		return money.Money{}, err
	}
	amount, err := rate.Of(max(balance.Amount, 0), money.RoundHalfAwayFromZero)
	return money.New(amount, balance.Currency), err
}
