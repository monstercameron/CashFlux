// SPDX-License-Identifier: MIT

package workflows

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/sweep"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func readSavings(r kernel.Reader, h household, flows []workflow.Workflow) (Savings, error) {
	p, err := kernelread.Preferences(r)
	if err != nil {
		return Savings{}, err
	}
	out := Savings{
		Sweep: Sweep{Enabled: p.SweepEnabled, FromAccountID: p.SweepFromAccountID, ToAccountID: p.SweepToAccountID,
			Keep: money.New(max(0, p.SweepBufferMinor), h.base)},
		RoundUp: RoundUp{Enabled: p.RoundUpEnabled, FromAccountID: p.RoundUpFromAccountID, ToAccountID: p.RoundUpToAccountID,
			Step: sizeOf(p.RoundUpGranularityMinor, h.accounts[p.RoundUpFromAccountID].Currency, h.rates.TwoDecimals)},
		Steps: slices.Clone(roundUpSizes),
	}
	if out.RoundUp.Step == 0 {
		out.RoundUp.Step = roundUpSizes[0]
	}
	for _, w := range flows {
		if !workflow.IsPayYourselfFirst(w) {
			continue
		}
		a := h.action(w.Actions[0])
		out.Transfers = append(out.Transfers, Saving{WorkflowID: w.ID, From: a.From, To: a.To, Amount: a.Amount,
			Cadence: w.Trigger.Cadence, Enabled: w.Enabled})
	}
	return out, nil
}

func (s service) AddSaving(ctx context.Context, draft SavingDraft) (kernel.Receipt, error) {
	return s.do(ctx, "add-saving", kernel.EditRecords, func(tx *kernel.Tx) error {
		w, err := draft.workflow(tx)
		if err != nil {
			return err
		}
		if err := verify(tx, w, OldDraft{}); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Workflows, w, func(w *workflow.Workflow) { w.Trigger.NextRun = time.Time{} })
	})
}

func (d SavingDraft) workflow(tx *kernel.Tx) (workflow.Workflow, error) {
	none := workflow.Workflow{}
	h, err := readHousehold(tx)
	if err != nil {
		return none, err
	}
	if d.GoalID != "" {
		goal, err := goalbook.Require(tx, d.GoalID, tx.Today())
		if err != nil {
			return none, err
		}
		if strings.TrimSpace(d.Name) == "" {
			d.Name = goal.Name
		}
		if d.ToAccountID = goal.AccountID; d.ToAccountID == "" {
			return none, refused("to", ProblemGoalAccount)
		}
		if d.FromAccountID == "" {
			if d.FromAccountID, err = everydayAccount(tx, d.ToAccountID); err != nil {
				return none, err
			}
		}
	}
	amount := d.Amount
	if amount.ExceedsMax() {
		return none, refused("actions.0.amount", ProblemTransferAmount)
	}
	if from, ok := h.accounts[d.FromAccountID]; ok && amount.Amount != 0 && amount.Currency != from.Currency {
		if amount, err = h.rates.Convert(amount, from.Currency); err != nil {
			return none, refused("amount", ProblemNoRate)
		}
	}
	if d.Cadence == "" {
		d.Cadence = domain.CadenceMonthly
	}
	first, err := firstSaving(tx, d.Cadence)
	if err != nil {
		return none, err
	}
	return workflow.Workflow{
		ID: d.ID, Name: d.Name, Enabled: true,
		Trigger: workflow.Trigger{Kind: workflow.TriggerScheduled, Cadence: d.Cadence, NextRun: first},
		Actions: []workflow.Action{{Kind: workflow.ActionTransfer, TransferFromAccountID: d.FromAccountID,
			TransferToAccountID: d.ToAccountID, TransferAmount: amount.Amount,
			DedupeKey: "pyf:" + d.ID + ":" + workflow.PeriodPlaceholder}},
	}, nil
}

// firstSaving returns the first day of the next week for a weekly rhythm, and of the next month for
// any other.
func firstSaving(tx *kernel.Tx, cadence domain.RecurringCadence) (time.Time, error) {
	today := tx.Today()
	switch cadence {
	case domain.CadenceDaily, domain.CadenceWeekly, domain.CadenceBiweekly:
		p, err := kernelread.Preferences(tx)
		return dateutil.WeekStart(today, p.WeekStartWeekday()).AddDate(0, 0, 7), err
	default:
		return dateutil.MonthStart(today).AddDate(0, 1, 0), nil
	}
}

// everydayAccount returns the account money for a goal comes from: one for everyday payments if
// there is any, otherwise another one that holds cash.
func everydayAccount(r kernel.Reader, exceptID string) (string, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return "", err
	}
	other := ""
	for _, a := range accounts {
		if a.ID == exceptID || !transfer.CanSend(a) {
			continue
		}
		if a.Type == domain.TypeChecking || a.Type == domain.TypeDebit {
			return a.ID, nil
		}
		if other == "" {
			other = a.ID
		}
	}
	return other, nil
}

// checkSaving refuses a second regular transfer between the same accounts on the same schedule,
// also when the first one is off: turned on again, both would move money.
func checkSaving(r kernel.Reader, w workflow.Workflow, problems *kernel.Problems) error {
	flows, err := kernel.List(r, kernel.Workflows)
	if err != nil {
		return err
	}
	if twin, ok := workflow.FindPayYourselfFirstDuplicate(w, flows); ok {
		code := ProblemSavingExists
		if !twin.Enabled {
			code = ProblemSavingExistsOff
		}
		problems.Add("to", code)
	}
	return nil
}

func (s service) SetSweep(ctx context.Context, rule Sweep) (kernel.Receipt, error) {
	return s.setMonthly(ctx, "set-sweep", rule.Enabled, rule.FromAccountID, rule.ToAccountID, func(h household, problems *kernel.Problems) map[string]any {
		if rule.Keep.IsNegative() || rule.Keep.Currency != h.base || rule.Keep.ExceedsMax() {
			problems.Add("keep", ProblemKeep)
		}
		return map[string]any{"sweepEnabled": rule.Enabled, "sweepFromAccountId": rule.FromAccountID,
			"sweepToAccountId": rule.ToAccountID, "sweepBufferMinor": rule.Keep.Amount}
	})
}

func (s service) SetRoundUp(ctx context.Context, roundUp RoundUp) (kernel.Receipt, error) {
	return s.setMonthly(ctx, "set-round-up", roundUp.Enabled, roundUp.FromAccountID, roundUp.ToAccountID, func(h household, problems *kernel.Problems) map[string]any {
		if !slices.Contains(roundUpSizes, roundUp.Step) {
			problems.Add("step", ProblemStep)
		}
		return map[string]any{"roundUpEnabled": roundUp.Enabled, "roundUpFromAccountId": roundUp.FromAccountID,
			"roundUpToAccountId": roundUp.ToAccountID, "roundUpGranularityMinor": int64(roundUp.Step) * sweep.Unit(h.accounts[roundUp.FromAccountID].Currency, h.rates.TwoDecimals)}
	})
}

// setMonthly saves a monthly transfer in the preferences. The month it last ran in stays, so
// turning it off and on does not move money a second time.
func (s service) setMonthly(ctx context.Context, name string, enabled bool, fromID, toID string, fields func(household, *kernel.Problems) map[string]any) (kernel.Receipt, error) {
	return s.do(ctx, name, kernel.EditRecords, func(tx *kernel.Tx) error {
		h, err := readHousehold(tx)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		changes := fields(h, &problems)
		if enabled {
			h.checkAccounts(fromID, toID, &problems)
		}
		if _, sets := changes["roundUpEnabled"]; sets && enabled && h.roundsInGoals {
			problems.Add("enabled", ProblemRoundUpTwice)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		raw, _, err := kernel.Stored(tx, kernel.SettingValues, prefs.StorageKey)
		if err != nil {
			return err
		}
		if raw, err = prefs.WithFields(raw, changes); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, prefs.StorageKey, raw)
	})
}

// checkAccounts makes sure that an automatic transfer has two different accounts to work with.
func (h household) checkAccounts(fromID, toID string, problems *kernel.Problems) {
	from, haveFrom := h.accounts[fromID]
	to, haveTo := h.accounts[toID]
	switch {
	case !haveFrom:
		problems.Add("from", ProblemTransferFrom)
	case !haveTo:
		problems.Add("to", ProblemTransferTo)
	case fromID == toID:
		problems.Add("to", ProblemTransferSame)
	case !transfer.CanSend(from):
		problems.Add("from", ProblemAccountUnusable)
	case !transfer.CanReceive(to):
		problems.Add("to", ProblemAccountUnusable)
	}
}
