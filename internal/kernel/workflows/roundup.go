// SPDX-License-Identifier: MIT

package workflows

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/savings"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// newRoundUp is the round-up before anybody has set it up.
func newRoundUp(today time.Time) Draft {
	return Draft{ID: RoundUpID, On: true, Actions: []Action{{Kind: ActionRoundUp, Step: roundUpSizes[0]}},
		Start: Start{Kind: workflow.TriggerScheduled, Every: domain.CadenceMonthly, FirstDay: rounding.NextRun(today, "", true)}}
}

func hasRoundUp(p prefs.Prefs) bool {
	return p.RoundUpFromAccountID != "" || p.RoundUpToAccountID != ""
}

// stampRoundUp covers what the form of the round-up shows. The month it last ran in is not part of it.
func stampRoundUp(p prefs.Prefs) (kernel.Stamp, error) {
	return made.StampOf([]any{p.RoundUpName, p.RoundUpEnabled, p.RoundUpFromAccountID, p.RoundUpToAccountID, p.RoundUpGranularityMinor})
}

// roundUp turns the form of the round-up into preferences and says what is wrong with it. It has one
// action, one rhythm and no condition, so most of a draft can only be as the form gave it.
func (d desk) roundUp(draft Draft, before prefs.Prefs) (map[string]any, kernel.Problems) {
	var problems kernel.Problems
	name := strings.TrimSpace(draft.Name)
	if utf8.RuneCountInString(name) > longestName {
		problems.Add("name", ProblemNameLong)
	}
	if draft.Start.Kind != workflow.TriggerScheduled {
		problems.Add("start.kind", ProblemRoundUp)
	} else if draft.Start.Every != domain.CadenceMonthly {
		problems.Add("start.every", ProblemRoundUp)
	}
	if draft.Only != nil {
		problems.Add("only.name", ProblemRoundUp)
	} else if strings.TrimSpace(draft.Formula) != "" {
		problems.Add("formula", ProblemRoundUp)
	}
	if len(draft.Actions) != 1 || draft.Actions[0].Kind != ActionRoundUp || draft.ID != RoundUpID {
		problems.Add("actions", ProblemRoundUp)
		return nil, problems
	}
	action := draft.Actions[0]
	if !slices.Contains(roundUpSizes, action.Step) {
		problems.Add(actionField(0, "step"), ProblemRoundUp)
	}
	if field, code := d.home.monthlyProblem(action.record()); code != "" && (draft.On || code != ProblemRoundUpTwice) {
		problems.Add(actionField(0, field), code)
	}
	last, ok := lastPeriod(dateutil.CalendarDayUTC(draft.Start.FirstDay), d.today, before)
	if !ok {
		problems.Add("start.firstDay", ProblemRoundUp)
	}
	left := before.RoundUpLeftOut
	if last != before.RoundUpLastPeriod {
		left = ""
	}
	return map[string]any{
		"roundUpName": name, "roundUpEnabled": draft.On, "roundUpFromAccountId": action.FromAccountID, "roundUpToAccountId": action.ToAccountID,
		"roundUpGranularityMinor": int64(action.Step) * sweep.Unit(d.home.accounts[action.FromAccountID].Currency, d.home.rates.TwoDecimals), "roundUpLastPeriod": last,
		leftOutField: left,
	}, problems
}

// lastPeriod returns the month that has to count as done for the round-up to run next on a day. It is
// false for a day on which it cannot: only today and the first of a month are possible.
func lastPeriod(first, today time.Time, before prefs.Prefs) (string, bool) {
	next := dateutil.MonthStart(today).AddDate(0, 1, 0)
	switch {
	case (before.RoundUpEnabled || before.RoundUpLastPeriod == "") &&
		first.Equal(rounding.NextRun(today, before.RoundUpLastPeriod, before.RoundUpLastPeriod == "")):
		return before.RoundUpLastPeriod, true
	case first.Equal(next):
		return savings.PeriodKey(today, "monthly"), true
	case first.Equal(today) && today.Day() == 1:
		return savings.PeriodKey(today.AddDate(0, 0, -1), "monthly"), true
	}
	return "", false
}

// setMonthlyOn turns one of the two monthly workflows on or off. The month it was off in is left out.
func setMonthlyOn(tx *kernel.Tx, id string, on bool) error {
	w, err := readFlow(tx, id, tx.Today())
	if err != nil || w.Enabled == on {
		return err
	}
	h, err := readHousehold(tx)
	if err != nil {
		return err
	}
	enabled, last := "roundUpEnabled", "roundUpLastPeriod"
	if id == SpareMoneyID {
		enabled, last = "sweepEnabled", "sweepLastPeriod"
	}
	changes := map[string]any{enabled: on}
	if on {
		if field, code := h.monthlyProblem(w.Actions[0]); code != "" {
			return refused(actionField(0, field), code)
		}
		changes[last] = savings.PeriodKey(tx.Today(), "monthly")
		if id == RoundUpID {
			changes[leftOutField] = "" // nothing is moved for the months it was off
		}
	}
	return setPreferences(tx, changes)
}

// addRoundUp sets the round-up up. Doing the same twice is fine.
func addRoundUp(tx *kernel.Tx, draft Draft) error {
	p, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	d, err := readDesk(tx, tx.Now(), tx.Today())
	if err != nil {
		return err
	}
	changes, problems := d.roundUp(draft, p)
	if err := problems.Err(); err != nil {
		return err
	}
	if hasRoundUp(p) {
		same := p.RoundUpName == changes["roundUpName"] && p.RoundUpEnabled == draft.On && p.RoundUpFromAccountID == draft.Actions[0].FromAccountID &&
			p.RoundUpToAccountID == draft.Actions[0].ToAccountID && p.RoundUpGranularityMinor == changes["roundUpGranularityMinor"]
		if !same {
			return kernel.ErrExists
		}
		return nil
	}
	return setPreferences(tx, changes)
}

func editRoundUp(tx *kernel.Tx, edit Edit) error {
	p, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	if !hasRoundUp(p) {
		return kernel.ErrNotFound
	}
	stamp, err := stampRoundUp(p)
	if err != nil {
		return err
	}
	if stamp != edit.Stamp {
		return kernel.ErrConflict
	}
	d, err := readDesk(tx, tx.Now(), tx.Today())
	if err != nil {
		return err
	}
	changes, problems := d.roundUp(edit.Draft, p)
	if err := problems.Err(); err != nil {
		return err
	}
	return setPreferences(tx, changes)
}

// removeRoundUp forgets the round-up. What it moved stays.
func removeRoundUp(tx *kernel.Tx) error {
	p, err := kernelread.Preferences(tx)
	if err != nil {
		return err
	}
	if !hasRoundUp(p) {
		return kernel.ErrNotFound
	}
	return setPreferences(tx, map[string]any{"roundUpName": "", "roundUpEnabled": false, "roundUpFromAccountId": "", "roundUpToAccountId": "",
		"roundUpGranularityMinor": 0, "roundUpLastPeriod": "", leftOutField: ""})
}
