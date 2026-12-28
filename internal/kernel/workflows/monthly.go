// SPDX-License-Identifier: MIT

package workflows

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/savings"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// The two monthly transfers that exist once live in the household's preferences, where Accounts carries
// them out when the app starts. Here they are read as workflows. The transactions of a month have ids
// that follow from the month alone, so whoever comes second finds that the money has moved.
const (
	roundUpKey    = transfer.MonthlyRoundUp
	spareMoneyKey = transfer.MonthlySweep
)

// The texts of the transactions, as Accounts writes them.
const (
	roundUpDescription    = "Round-up savings"
	spareMoneyDescription = "Surplus sweep"
)

// leftOutField is the preference with the months whose change the last round-up left out.
const leftOutField = "roundUpLeftOut"

// rememberedMonths is how far back the moves of the two are looked for.
const rememberedMonths = 36

func isMonthly(id string) bool { return id == RoundUpID || id == SpareMoneyID }

// roundUpSizes are what a payment can be rounded up to.
var roundUpSizes = []int{1, 5, 10}

// sizeOf returns the size of a step in minor units, or 0 when it is none of roundUpSizes.
func sizeOf(step int64, code string, in currency.Units) int {
	for _, size := range roundUpSizes {
		if int64(size)*sweep.Unit(code, in) == step {
			return size
		}
	}
	return 0
}

// monthly returns the two as workflows, those that have been set up. unit is sweep.Unit for the account
// that the round-ups come from.
func monthly(p prefs.Prefs, unit int64, today time.Time) []workflow.Workflow {
	var out []workflow.Workflow
	if p.RoundUpFromAccountID != "" || p.RoundUpToAccountID != "" {
		step := p.RoundUpGranularityMinor
		if step <= 0 {
			step = unit
		}
		out = append(out, monthlyWorkflow(RoundUpID, p.RoundUpName, p.RoundUpEnabled,
			nextMonthly(today, p.RoundUpLastPeriod, !p.RoundUpEnabled || p.RoundUpLastPeriod == ""),
			workflow.Action{Kind: ActionRoundUp, TransferFromAccountID: p.RoundUpFromAccountID, TransferToAccountID: p.RoundUpToAccountID, Step: step}))
	}
	if p.SweepFromAccountID != "" || p.SweepToAccountID != "" {
		out = append(out, monthlyWorkflow(SpareMoneyID, "", p.SweepEnabled, nextMonthly(today, p.SweepLastPeriod, !p.SweepEnabled),
			workflow.Action{Kind: ActionSpareMoney, TransferFromAccountID: p.SweepFromAccountID, TransferToAccountID: p.SweepToAccountID,
				TransferAmount: max(0, p.SweepBufferMinor)}))
	}
	return out
}

func monthlyWorkflow(id, name string, on bool, next time.Time, action workflow.Action) workflow.Workflow {
	return workflow.Workflow{ID: id, Name: name, Enabled: on, Actions: []workflow.Action{action},
		Trigger: workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: next}}
}

// nextMonthly returns the day one of the two is next carried out: today while this month is open, and
// otherwise the first of the next. New round-ups wait for the first whole month, and so does one of the
// two that is off, because turning it on leaves the open month out.
func nextMonthly(today time.Time, lastPeriod string, waits bool) time.Time {
	if waits || lastPeriod == savings.PeriodKey(today, "monthly") {
		return dateutil.MonthStart(today).AddDate(0, 1, 0)
	}
	return dateutil.CalendarDayUTC(today)
}

// monthlyProblem says why one of the two cannot run as it is, and the field, or "".
func (h household) monthlyProblem(a workflow.Action) (field, code string) {
	from, haveFrom := h.accounts[a.TransferFromAccountID]
	to, haveTo := h.accounts[a.TransferToAccountID]
	switch {
	case a.TransferFromAccountID == "":
		return "fromAccountId", ProblemTransferFrom
	case a.TransferToAccountID == "":
		return "toAccountId", ProblemTransferTo
	case !haveFrom:
		return "fromAccountId", ProblemAccountGone
	case !haveTo:
		return "toAccountId", ProblemAccountGone
	case from.ID == to.ID:
		return "toAccountId", ProblemTransferSame
	case !transfer.CanReceive(from), a.Kind == ActionSpareMoney && !transfer.CanSend(from):
		return "fromAccountId", ProblemAccountUnusable
	case !transfer.CanReceive(to):
		return "toAccountId", ProblemAccountUnusable
	}
	if _, _, err := transfer.Amounts(from, to, 1, 0, h.rates); errors.Is(err, transfer.ErrNoRate) {
		return "toAccountId", ProblemNoRate
	}
	if a.Kind == ActionRoundUp && h.roundsInGoals {
		return "kind", ProblemRoundUpTwice
	}
	return "", ""
}

// monthly works out one of the two monthly transfers of this month.
func (e *engine) monthly(effect *workflow.Effect) (step, error) {
	h, err := e.household()
	if err != nil {
		return nil, err
	}
	action := workflow.Action{Kind: effect.Kind, TransferFromAccountID: effect.TransferFromAccountID, TransferToAccountID: effect.TransferToAccountID}
	if _, problem := h.monthlyProblem(action); problem != "" {
		effect.TransferAmount = 0
		fail(effect, problem)
		return nil, nil
	}
	key, field, description, work := roundUpKey, "roundUpLastPeriod", roundUpDescription, e.roundUps
	if effect.Kind == ActionSpareMoney {
		key, field, description, work = spareMoneyKey, "sweepLastPeriod", spareMoneyDescription, e.spare
	}
	month := savings.PeriodKey(e.today, "monthly")
	effect.DedupeKey = key + "|" + month
	amount, problem, err := work(h, *effect)
	if err != nil {
		return nil, err
	}
	effect.TransferAmount = amount
	if moved, err := e.moved(effect.DedupeKey); err != nil || moved {
		skip(effect, ProblemAlreadyMoved)
		return nil, err
	}
	switch {
	case problem != "":
		fail(effect, problem)
		return nil, nil
	case amount == 0:
		skip(effect, ProblemNothingToMove)
		return nil, nil
	}
	var left []time.Time
	if effect.Kind == ActionRoundUp {
		if left, err = leftOut(e.r, effect.Step, e.today); err != nil {
			return nil, err
		}
	}
	book, err := e.book(h, effect, effect.DedupeKey, description)
	if err != nil || book == nil {
		return nil, err
	}
	return func() error {
		if err := book(); err != nil {
			return err
		}
		changes := map[string]any{field: month}
		if effect.Kind == ActionRoundUp {
			changes[leftOutField] = rounding.Written(left)
		}
		return setPreferences(e.tx, changes)
	}, nil
}

// leftOut returns the months whose change the round-up never moves.
func leftOut(r kernel.Reader, step int64, today time.Time) ([]time.Time, error) {
	p, err := kernelread.Preferences(r)
	if err != nil {
		return nil, err
	}
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	return rounding.LeftOut(r, all, p, step, today)
}

// roundUps adds up what rounding the payments of last month comes to.
func (e *engine) roundUps(_ household, effect workflow.Effect) (int64, string, error) {
	all, err := kernel.List(e.r, kernel.Transactions)
	if err != nil {
		return 0, "", err
	}
	amount, err := rounding.Monthly(e.r, all, effect.TransferFromAccountID, effect.Step, e.today)
	if err != nil {
		return 0, ProblemNoBalance, nil // The payments are too large to add up.
	}
	return amount, "", nil
}

// spare works out what an account holds above what it should keep and what is set aside in it.
func (e *engine) spare(h household, effect workflow.Effect) (int64, string, error) {
	var goals []domain.Goal
	var earmarks []domain.Earmark
	all, err := kernel.List(e.r, kernel.Transactions)
	if err == nil {
		goals, err = goalbook.All(e.r, e.today)
	}
	if err == nil {
		earmarks, err = kernel.List(e.r, kernel.Earmarks)
	}
	if err != nil {
		return 0, "", err
	}
	from := h.accounts[effect.TransferFromAccountID]
	// The amount to keep is entered in the household's currency.
	keep, err := h.rates.Convert(money.New(effect.TransferAmount, h.base), from.Currency)
	if err != nil {
		return 0, ProblemNoRate, nil
	}
	held, err := ledger.BalanceThrough(from, all, dateutil.CalendarDayUTC(e.today))
	if err != nil {
		return 0, ProblemNoBalance, nil
	}
	aside, err := sweep.Reserved(from, goals, earmarks, slices.Collect(maps.Values(h.accounts)), all, h.rates, e.today)
	if err != nil {
		return 0, ProblemNoBalance, nil
	}
	amount, err := sweep.Excess(held.Amount, keep.Amount, aside.Amount)
	if err != nil {
		return 0, ProblemNoBalance, nil
	}
	return amount, "", nil
}

// setPreferences changes fields of the preferences and keeps all the others.
func setPreferences(tx *kernel.Tx, changes map[string]any) error {
	raw, _, err := kernel.Stored(tx, kernel.SettingValues, prefs.StorageKey)
	if err != nil {
		return err
	}
	if raw, err = prefs.WithFields(raw, changes); err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, raw)
}

// monthlyMoves returns what the two moved without a run of their own, because Accounts did it: the
// transactions of a month are the record of it. known are the runs that are stored.
func monthlyMoves(r kernel.Reader, today time.Time, known []workflow.Run) ([]workflow.Run, error) {
	recorded := map[string]bool{}
	for _, run := range known {
		for _, effect := range run.Effects {
			if effect.State == workflow.EffectDone {
				recorded[effect.DedupeKey] = true
			}
		}
	}
	var out []workflow.Run
	month := dateutil.MonthStart(today)
	for range rememberedMonths {
		for _, one := range []struct {
			key, id string
			kind    workflow.ActionKind
		}{{roundUpKey, RoundUpID, ActionRoundUp}, {spareMoneyKey, SpareMoneyID, ActionSpareMoney}} {
			key := one.key + "|" + savings.PeriodKey(month, "monthly")
			if recorded[key] {
				continue
			}
			left, ok, err := kernel.Get(r, kernel.Transactions, transfer.RowID(key, "out"))
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			out = append(out, workflow.Run{ID: left.ID, WorkflowID: one.id, Matched: true, Event: workflow.TriggerScheduled,
				At: dateutil.CalendarDayUTC(left.Date).Format(time.RFC3339),
				Effects: []workflow.Effect{{Kind: one.kind, TransferFromAccountID: left.AccountID, TransferToAccountID: left.TransferAccountID,
					TransferAmount: left.Amount.Abs().Amount, DedupeKey: key}}})
		}
		month = month.AddDate(0, -1, 0)
	}
	return out, nil
}

// roundUpUnit returns what a payment is rounded up to when the household chose no size.
func roundUpUnit(r kernel.Reader, p prefs.Prefs) (int64, error) {
	units, err := kernelread.Units(r)
	if err != nil {
		return 0, err
	}
	from, _, err := kernel.Get(r, kernel.Accounts, p.RoundUpFromAccountID)
	return sweep.Unit(from.Currency, units), err
}

// readFlows returns all workflows, the two monthly ones included.
func readFlows(r kernel.Reader, today time.Time) ([]workflow.Workflow, error) {
	flows, err := kernel.List(r, kernel.Workflows)
	if err != nil {
		return nil, err
	}
	p, err := kernelread.Preferences(r)
	if err != nil {
		return nil, err
	}
	unit, err := roundUpUnit(r, p)
	if err != nil {
		return nil, err
	}
	return append(flows, monthly(p, unit, today)...), nil
}

// readFlow returns one workflow, or kernel.ErrNotFound.
func readFlow(r kernel.Reader, id string, today time.Time) (workflow.Workflow, error) {
	if !isMonthly(id) {
		return kernel.Require(r, kernel.Workflows, id)
	}
	p, err := kernelread.Preferences(r)
	if err != nil {
		return workflow.Workflow{}, err
	}
	unit, err := roundUpUnit(r, p)
	if err != nil {
		return workflow.Workflow{}, err
	}
	both := monthly(p, unit, today)
	i := slices.IndexFunc(both, func(w workflow.Workflow) bool { return w.ID == id })
	if i < 0 {
		return workflow.Workflow{}, kernel.ErrNotFound
	}
	return both[i], nil
}
