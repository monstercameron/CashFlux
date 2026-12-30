// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func workedJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// entryOf is what the history has of a command with these changes.
func entryOf(id, command string, changes ...kernel.Change) auditlog.Entry {
	return auditlog.Entry{ID: id, At: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC), Command: command, Changes: kernel.Describe(changes)}
}

func workedGoal(aside int64, moves []domain.GoalMove, spent ...domain.GoalSpending) domain.Goal {
	return domain.Goal{ID: "g", Name: "Repairs", CategoryID: "c", IsSinkingFund: true, Moves: moves, Spent: spent,
		CurrentAmount: money.New(0, "USD"), Allocations: []domain.GoalAllocation{{AccountID: "sav", Amount: money.New(aside, "USD")}}}
}

func workedSpent(id string, amount, back int64) domain.GoalSpending {
	e := domain.GoalSpending{TransactionID: id, AccountID: "sav", Amount: money.New(amount, "USD")}
	if back > 0 {
		e.Returned = []domain.GoalReturn{{Day: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(back, "USD")}}
	}
	return e
}

func TestWhatTheAppWorkedOut(t *testing.T) {
	const share = "loan-interest-car-2026-05"
	goal := func(before, after domain.Goal) kernel.Change {
		return kernel.Change{Table: goalTable, ID: "g", Before: workedJSON(t, before), After: workedJSON(t, after)}
	}
	row := func(id string, amount int64, category string) json.RawMessage {
		return workedJSON(t, domain.Transaction{ID: id, AccountID: "car", Amount: money.New(amount, "USD"), CategoryID: category})
	}
	corrected := domain.Transaction{ID: share, AccountID: "car", Amount: money.New(-80, "USD"), ShareSource: domain.ShareByPerson}
	payment := kernel.Change{Table: transactionTable, ID: "p", After: row("p", 400, "")}
	waits := domain.GoalSpending{TransactionID: "p", Pending: true}
	out := []domain.GoalMove{{ID: "o", Kind: domain.GoalMoveOut, AccountID: "sav", Amount: money.New(100, "USD")}}
	renamed := workedGoal(400, nil, workedSpent("p", 100, 0))
	renamed.Name = "House"
	saved := workedGoal(500, nil)
	saved.Contributions = []domain.GoalContribution{{ID: "s", Amount: money.New(100, "USD")}}
	for name, c := range map[string]struct {
		changes []kernel.Change
		key     string
		want    workedOut
	}{
		"interest with a payment":            {[]kernel.Change{payment, {Table: transactionTable, ID: share, After: row(share, -90, "")}}, share, followed},
		"interest that follows a payment":    {[]kernel.Change{payment, {Table: transactionTable, ID: share, Before: row(share, -90, ""), After: row(share, -80, "")}}, share, followed},
		"interest that somebody corrects":    {[]kernel.Change{{Table: transactionTable, ID: share, Before: row(share, -90, ""), After: workedJSON(t, corrected)}}, share, 0},
		"interest that somebody deletes":     {[]kernel.Change{{Table: transactionTable, ID: share, Before: row(share, -90, "")}}, share, 0},
		"interest with another category":     {[]kernel.Change{payment, {Table: transactionTable, ID: share, Before: row(share, -90, ""), After: row(share, -90, "x")}}, share, 0},
		"a purchase took":                    {[]kernel.Change{goal(workedGoal(500, nil), workedGoal(400, nil, workedSpent("p", 100, 0)))}, "g", followed},
		"a day came":                         {[]kernel.Change{goal(workedGoal(500, nil, waits), workedGoal(400, nil, workedSpent("p", 100, 0)))}, "g", dayCame},
		"a purchase took and it was renamed": {[]kernel.Change{goal(workedGoal(500, nil), renamed)}, "g", 0},
		"somebody saved":                     {[]kernel.Change{goal(workedGoal(400, nil), saved)}, "g", 0},
		"somebody took money out":            {[]kernel.Change{goal(workedGoal(500, nil), workedGoal(400, out))}, "g", 0},
		// The goal holds as much as before: 1.00 came back from a purchase, and 1.00 went out.
		"money out while as much came back": {[]kernel.Change{goal(workedGoal(400, nil, workedSpent("p", 100, 0)), workedGoal(400, out, workedSpent("p", 100, 100)))}, "g", 0},
		"that is taken back":                {[]kernel.Change{goal(workedGoal(400, out, workedSpent("p", 100, 100)), workedGoal(400, nil, workedSpent("p", 100, 0)))}, "g", 0},
	} {
		table := transactionTable
		if c.key == "g" {
			table = goalTable
		}
		if got := workedOutChanges(entryOf("e", "test", c.changes...))[RecordKey{Table: table, ID: c.key}]; got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
		if got := workedOutChanges(entryOf("e", repairCommand, c.changes...)); len(got) != 0 {
			t.Errorf("%s: an entry of sync itself is nobody's work, and has %v", name, got)
		}
	}
}

// After 90 days the history has no values any more. What somebody did to a goal does not become work of the app.
func TestWhatTheAppWorkedOutLongAgo(t *testing.T) {
	out := []domain.GoalMove{{ID: "o", Kind: domain.GoalMoveOut, AccountID: "sav", Amount: money.New(100_00, "USD")}}
	saved := workedGoal(600_00, nil)
	saved.Contributions = []domain.GoalContribution{{ID: "s", Amount: money.New(100_00, "USD")}}
	for name, c := range map[string]struct {
		command string
		after   domain.Goal
		want    workedOut
	}{
		"a purchase took":                      {"transactions.add", workedGoal(400_00, nil, workedSpent("p", 100_00, 0)), followed},
		"somebody took money out":              {"goals.take-out", workedGoal(400_00, out), 0},
		"and a purchase took as well":          {"goals.take-out", workedGoal(300_00, out, workedSpent("p", 100_00, 0)), 0},
		"somebody saved":                       {"goals.set-aside", saved, 0},
		"money for it came with another thing": {"budgets.close", saved, 0},
		"its account was removed":              {"accounts.remove", workedGoal(0, nil), 0},
	} {
		e := entryOf("e", c.command, kernel.Change{Table: goalTable, ID: "g", Before: workedJSON(t, workedGoal(500_00, nil)), After: workedJSON(t, c.after)})
		if got := workedOutChanges(e.WithoutValues())[RecordKey{Table: goalTable, ID: "g"}]; got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// Nobody has to choose between two records that the app worked out. The side whose command did something to it
// has more to say than the one where only a day came, and what a person did stays before both.
func TestWhoGivesWay(t *testing.T) {
	key := RecordKey{Table: goalTable, ID: "g"}
	waits := domain.GoalSpending{TransactionID: "p", Pending: true}
	before := workedGoal(500, nil, waits)
	came := workedGoal(400, nil, workedSpent("p", 100, 0))
	took := workedGoal(350, nil, workedSpent("p", 100, 0), workedSpent("q", 50, 0))
	renamed := before
	renamed.Name = "House"
	side := func(id string, after domain.Goal) []store.RecordChange {
		change := kernel.Change{Table: goalTable, ID: "g", Before: workedJSON(t, before), After: workedJSON(t, after)}
		return []store.RecordChange{
			{Table: goalTable, ID: "g", Before: change.Before, After: change.After},
			{Table: auditLogTable, ID: id, After: workedJSON(t, entryOf(id, "test", change))},
		}
	}
	for name, c := range map[string]struct {
		here, there domain.Goal
		asks, mine  bool
	}{
		"both followed":                    {here: took, there: took},
		"a day came on both":               {here: came, there: came},
		"only a day came there":            {here: took, there: came, mine: true},
		"only a day came here":             {here: came, there: took},
		"somebody renamed it here":         {here: renamed, there: took, mine: true},
		"somebody renamed it there":        {here: took, there: renamed},
		"somebody renamed it here, a day":  {here: renamed, there: came, mine: true},
		"both renamed it, and have to say": {here: renamed, there: renamed, asks: true},
	} {
		colliding := map[RecordKey]struct{}{key: {}}
		remote, rewrite := settleWorkedOut(side("mine", c.here), side("theirs", c.there), colliding)
		if asks := len(colliding) > 0; asks != c.asks {
			t.Errorf("%s: somebody has to choose %v, want %v", name, asks, c.asks)
			continue
		}
		if c.asks {
			continue
		}
		applied := slices.ContainsFunc(remote, func(r store.RecordChange) bool { return r.Table == goalTable })
		if again, ok := rewrite[key]; !ok || (again != nil) != c.mine || applied == c.mine {
			t.Errorf("%s: this device sends %v and takes theirs %v, want its own %v", name, again, applied, c.mine)
		} else if c.mine && string(again.Before) != string(workedJSON(t, c.there)) {
			t.Errorf("%s: it sends its own without saying what it replaces", name)
		}
	}
}

func TestTheSideOfACommandThatStays(t *testing.T) {
	k := RecordKey{Table: goalTable, ID: "g"}
	of := func(how workedOut) map[string]map[RecordKey]workedOut {
		if how == 0 {
			return nil
		}
		return map[string]map[RecordKey]workedOut{"e": {k: how}}
	}
	audit := RecordKey{Table: auditLogTable, ID: "e"}
	for name, c := range map[string]struct {
		local, server, stale workedOut
		decided              map[RecordKey]MergePreference
		want                 MergePreference
	}{
		"both followed":            {local: followed, server: followed, want: PreferServer},
		"only a day there":         {local: followed, server: dayCame, want: PreferLocal},
		"only a day here":          {local: dayCame, server: followed, want: PreferServer},
		"only here":                {local: followed, want: PreferLocal},
		"only there":               {server: followed, want: PreferServer},
		"what was here goes":       {local: followed, decided: map[RecordKey]MergePreference{audit: PreferServer}, want: PreferServer},
		"another choice took it":   {stale: followed, want: PreferServer},
		"somebody has a say in it": {local: followed, server: followed, decided: map[RecordKey]MergePreference{k: PreferLocal}, want: PreferLocal},
	} {
		choice := maps.Clone(c.decided)
		if choice == nil {
			choice = map[RecordKey]MergePreference{}
		}
		chooseWorkedOut(choice, of(c.local), of(c.server), of(c.stale))
		if choice[k] != c.want {
			t.Errorf("%s: %v, want %v", name, choice[k], c.want)
		}
	}
}
