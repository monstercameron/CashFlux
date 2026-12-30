// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package household_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/household"
)

type fixedOpen struct {
	household.API
	change func(*household.PersonDetails)
}

func (f fixedOpen) Open(ctx context.Context, id string) (household.Details, error) {
	d, err := f.API.Open(ctx, id)
	if err == nil && d.Person != nil && f.change != nil {
		f.change(d.Person)
	}
	return d, err
}

// Regression test for R7-specialist-9-6: the person drawer states personal and shared counts
// together ("4 accounts, and 7 shared") so the link matches every row it opens.
func TestPersonDrawerLinksIncludeSharedCounts(t *testing.T) {
	api := fixedOpen{
		API: page.Example(),
		change: func(p *household.PersonDetails) {
			p.Accounts, p.SharedAccounts = 4, 7
			p.Budgets, p.SharedBudgets = 2, 8
			p.Goals, p.Tasks = 1, 14
		},
	}
	s := open(t, api, "/household?open=marcus")
	s.WaitFor("theirs links with shared counts", has(s,
		"4 accounts, and 7 shared",
		"2 budgets, and 8 shared",
		"1 goal",
		"14 open to-dos",
	))

	// A person with only shared accounts/budgets shows "7 shared accounts" and "8 shared budgets".
	sharedOnly := fixedOpen{
		API: page.Example(),
		change: func(p *household.PersonDetails) {
			p.Accounts, p.SharedAccounts = 0, 7
			p.Budgets, p.SharedBudgets = 0, 8
			p.Goals, p.Tasks = 0, 0
		},
	}
	s = open(t, sharedOnly, "/household?open=theo")
	s.WaitFor("shared-only links", has(s,
		"7 shared accounts",
		"8 shared budgets",
	))
}

func TestADateInAnOwnFieldIsWrittenOut(t *testing.T) {
	s := open(t, fixedOpen{API: page.Example(), change: func(p *household.PersonDetails) {
		p.Fields = []customfields.Def{{ID: "f", EntityType: "member", Key: "pass", Label: "Passport until", Type: customfields.TypeDate}}
		p.Custom = map[string]any{"pass": "2029-01-05"}
	}}, "/household?open=marcus")
	s.WaitFor("the date", has(s, "Passport until", "Jan 5, 2029"))
}
