// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package loans_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/loans"
)

func TestPictureOfAllLoans(t *testing.T) {
	s := open(t, page.Example(), "&member=maya")
	says(t, s, "Family loan is gone first, in April 2029", "$5,600 to go", "$1,520 interest", "May 2029")
	s.QueryAll(`[data-way="car"] button`)[0].Click()
	s.WaitFor("the address of the loan", at(s, "account=car&member=maya&view=loans"))
	s = open(t, page.Example(), "")
	says(t, s, "You owe about $84 more than this", "Student loan ends in January 2033, with about", "Never paid off", "1 more is in the list below.", "not drawn here, because their end cannot be worked out yet.")
}

func TestSeveralTermsThatEndTooEarly(t *testing.T) {
	area := changing(func(p *loans.Page) error {
		p.Concerns = nil
		for _, id := range []string{"car", "student"} {
			p.Concerns = append(p.Concerns, loans.Concern{Kind: loans.LeftAtTerm, AccountID: id, Loan: id, Day: time.Date(2029, time.July, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(10_616_40, "USD")})
		}
		return nil
	})
	s := open(t, area, "")
	says(t, s, "The terms of 2 loans end before they are paid off. Ask your lenders what happens then.", "Its term ends in July 2029, with about $10,616 still to pay")
	if has(s, "student ends in July 2029")() {
		t.Error("a loan has a warning of its own besides the one for both")
	}
	s.Press("button", "See the first one")
	s.WaitFor("the first of them", at(s, "account=car&view=loans"))
}

func TestLoansThatAreGoneTogether(t *testing.T) {
	for want, count := range map[string]int{
		"Loan A and Loan B are gone first, in April 2029": 2,
		"The first ones are gone in April 2029":           3,
	} {
		t.Run(want, func(t *testing.T) {
			area := changing(func(p *loans.Page) error {
				p.Loans = nil
				for i := range 4 {
					row := loans.Row{AccountID: string(rune('A' + i)), Name: "Loan " + string(rune('A'+i)), State: loans.Ends, Interest: money.New(0, "USD"), Ends: p.Today.AddDate(4, 0, 0)}
					if i < count {
						row.Ends = time.Date(2029, time.April, 1+i, 0, 0, 0, 0, time.UTC)
					}
					p.Loans = append(p.Loans, row)
				}
				return nil
			})
			says(t, open(t, area, ""), want)
		})
	}
}

func TestPictureOfALoan(t *testing.T) {
	for query, want := range map[string]string{
		"&account=car":             "Interest takes $99.90 of your next payment",
		"&account=family":          "All of your next payment comes off the loan",
		"&account=store":           "At $45 a month there is always something left",
		"&account=store&extra=5":   "At $50 a month it is gone in",
		"&account=car&extra=100":   "Your next payment is $620, due Jan 1, 2027. $520.10 of it comes off the loan.",
		"&account=store&extra=1":   "No end to draw yet",
		"&account=house&extra=200": "As now",
	} {
		t.Run(query, func(t *testing.T) { says(t, open(t, page.Example(), query), want) })
	}
}

func TestHalfEveryTwoWeeks(t *testing.T) {
	s := open(t, page.Example(), "&account=car")
	says(t, s, "Paying half, $310, every two weeks ends it 2 months sooner and saves $126. That is $620 more a year.")
	s.Press("button", "Try")
	s.WaitFor("the amount in the address", at(s, "account=car&extra=51.67&view=loans"))
}

func TestWhatMoreDoesForOtherLoans(t *testing.T) {
	for query, want := range map[string]string{
		"&account=store&extra=5":        "With $5 more a month it is paid off in",
		"&account=store&extra=1":        "Even with $1 more a month it is never paid off.",
		"&account=family&extra=100":     "With $100 more a month it is paid off in July 2028, 9 months sooner. You pay",
		"&account=car&extra=1":          "With $1 more a month it is paid off in the same month, and costs $3 less interest.",
		"&account=car&extra=a%20little": "See what paying a little more would save.",
	} {
		t.Run(query, func(t *testing.T) { says(t, open(t, page.Example(), query), want) })
	}
}
