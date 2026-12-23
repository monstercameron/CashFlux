// SPDX-License-Identifier: MIT

package appstate

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waterfall"
)

// This file implements the read + write sides of the payday waterfall (GL1): when
// income lands, propose funding goals in priority order until each goal's monthly
// quota is met, cascading the remainder. It composes the pure waterfall package
// (ordering + XC7 cap), the part of the month that goalplan works out, and the same
// virtual-earmark write path as the leftover sweep (XC6). No syscall/js — the
// wasm layer calls in, renders the preview card, and persists on approval.
//
// It reconciles with the R19 automated-savings plan (C183-C188): R19's workflow
// ActionTransfer MOVES money between accounts on a schedule; this waterfall is the
// approve-first, trigger-and-ordering layer that only writes virtual earmarks and
// never auto-commits. The two share the goal-funding intent but not the write:
// R19 posts transfer transactions, the waterfall reserves balance in place.

// waterfallStampKVKey is the SetKV key holding the RFC3339 timestamp of the last
// income date the user handled via the waterfall, so a handled paycheck stops
// re-proposing.
const waterfallStampKVKey = "gl1.waterfall.lastHandled"

// waterfallWindowDays bounds how far back "income that just landed" reaches when
// there is no handled stamp yet (a fresh install or the seeded sample). Without
// it, the since-stamp detector sums EVERY income transaction in the ledger — years
// of paychecks — and proposes funding goals from an absurd, clearly-broken pool
// (e.g. "$385,373 just landed"). One month captures the most recent real paycheck.
const waterfallWindowDays = 35

// WaterfallProposal is the preview a caller renders: the priority-ordered funding
// lines, the income that triggered it, and the remainder left after every quota.
type WaterfallProposal struct {
	// IncomeMinor is the income detected since the last handled waterfall, in base
	// currency minor units — the pool being distributed.
	IncomeMinor int64
	// IncomeCount, IncomeFrom, IncomeTo describe the detected income entries (#61).
	IncomeCount int
	IncomeFrom  time.Time
	IncomeTo    time.Time
	// IncomeMissing are the currencies of income that is not in IncomeMinor, because they have no
	// exchange rate. Sorted.
	IncomeMissing []string
	// Currency is the base currency the amounts are expressed in.
	Currency string
	// Lines are the per-goal funding proposals in priority order.
	Lines []WaterfallLine
	// RemainderMinor is income left unallocated after every reachable quota.
	RemainderMinor int64
	// FundedMinor is the total proposed across all lines.
	FundedMinor int64
	// Shortfalls are the goals whose quota this payday does NOT cover, with what
	// each is short (EC-12).
	Shortfalls []WaterfallShortfall
	// Skipped lists funding-order goals that could not receive a payday earmark
	// and why (#63).
	Skipped []WaterfallSkipped
}

// WaterfallSkipReason explains why a funding-order goal was not included in the
// payday earmark proposal (#63).
type WaterfallSkipReason string

const (
	SkipNoLinkedAccount  WaterfallSkipReason = "no_linked_account"
	SkipLiabilityAccount WaterfallSkipReason = "liability_account"
	SkipNoFreeBalance    WaterfallSkipReason = "no_free_balance"
	SkipNoMonthlyQuota   WaterfallSkipReason = "no_monthly_quota"
	SkipNoRate           WaterfallSkipReason = "no_rate" // see WaterfallSkipped.Currency
)

// WaterfallSkipped records one funding-order goal excluded from the proposal (#63).
type WaterfallSkipped struct {
	GoalID      string
	GoalName    string
	AccountName string
	Reason      WaterfallSkipReason
	// Currency is the one that lacks an exchange rate, with SkipNoRate.
	Currency string
}

// WaterfallShortfall is one goal that came up short this payday.
type WaterfallShortfall struct {
	GoalID, GoalName string
	// ShortMinor is how much of its quota went unfunded.
	ShortMinor int64
	// RemainingMinor and QuotaMinor let the caller work out how much later this
	// lands without re-deriving the goal.
	RemainingMinor, QuotaMinor int64
}

// WaterfallLine is one goal's proposed funding in the preview.
type WaterfallLine struct {
	GoalID      string
	GoalName    string
	AccountID   string
	AmountMinor int64
}

// HasProposal reports whether the proposal has any income to distribute and at
// least one fundable goal — the gate the /goals card uses before rendering.
func (p WaterfallProposal) HasProposal() bool {
	return p.IncomeMinor > 0 && len(p.Lines) > 0
}

// waterfallLastHandled returns the timestamp of the last handled waterfall, or the
// zero time when none is recorded (so the first run considers all income).
func (a *App) waterfallLastHandled() time.Time {
	raw, ok := a.GetKV(waterfallStampKVKey)
	if !ok || raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		a.log.Warn("payday waterfall: bad stamp, treating as unset", "value", raw, "err", err)
		return time.Time{}
	}
	return t
}

type waterfallIncomeSummary struct {
	total int64
	count int
	from  time.Time
	to    time.Time
	// missing are the currencies without a rate. Income in them is not in total.
	missing []string
}

// incomeSinceStamp sums income transactions dated strictly after stamp and no
// later than now (excluding future-dated income — #61), converted to base.
func (a *App) incomeSinceStamp(stamp, now time.Time, base string, rates currency.Rates) waterfallIncomeSummary {
	var out waterfallIncomeSummary
	for _, t := range a.Transactions() {
		if !t.IsIncome() || t.IsTransfer() {
			continue
		}
		if !t.Date.After(stamp) || t.Date.After(now) {
			continue
		}
		worth, err := rates.Convert(t.Amount, base)
		if err != nil {
			a.log.Warn("payday waterfall: income left out", "transaction", t.ID, "err", err)
			if !slices.Contains(out.missing, t.Amount.Currency) {
				out.missing = append(out.missing, t.Amount.Currency)
			}
			continue
		}
		if !worth.IsPositive() {
			continue
		}
		total, err := money.Add(out.total, worth.Amount)
		if err != nil {
			a.log.Warn("payday waterfall: income left out", "transaction", t.ID, "err", err)
			continue
		}
		out.total = total
		out.count++
		if out.from.IsZero() || t.Date.Before(out.from) {
			out.from = t.Date
		}
		if out.to.IsZero() || t.Date.After(out.to) {
			out.to = t.Date
		}
	}
	slices.Sort(out.missing)
	return out
}

// WaterfallPlan builds the payday funding proposal from live state: it detects
// income since the last handled waterfall, ranks the fundable goals in their
// stored order (the priority source the /goals list controls), computes each
// goal's part of this month via goalplan.Of, caps every account at its real
// free balance (XC7), and runs the pure waterfall. `now` anchors the pace math.
func (a *App) WaterfallPlan(now time.Time) WaterfallProposal {
	base := a.baseCurrency()
	rates := currency.Rates{Base: base, Rates: a.Settings().FXRates}
	// Clamp the detection floor to the recent past so a never-handled waterfall (fresh
	// install / sample data) proposes funding from the LAST paycheck, not the sum of
	// all historical income. Once the user handles one, the stamp advances past this
	// window and the since-stamp semantics take over unchanged.
	floor := a.waterfallLastHandled()
	if windowStart := now.AddDate(0, 0, -waterfallWindowDays); floor.Before(windowStart) {
		floor = windowStart
	}
	summary := a.incomeSinceStamp(floor, now, base, rates)

	proposal := a.waterfallProposalFor(now, summary.total, base, rates)
	proposal.IncomeCount = summary.count
	proposal.IncomeFrom = summary.from
	proposal.IncomeTo = summary.to
	proposal.IncomeMissing = summary.missing
	return proposal
}

// WaterfallPreview builds the same funding proposal for a HYPOTHETICAL income —
// the "fund from next paycheck" preview (#65). Nothing is detected, stamped, or
// written; the caller supplies the expected paycheck in base minor units.
func (a *App) WaterfallPreview(now time.Time, incomeMinor int64) WaterfallProposal {
	base := a.baseCurrency()
	rates := currency.Rates{Base: base, Rates: a.Settings().FXRates}
	return a.waterfallProposalFor(now, incomeMinor, base, rates)
}

// EstimatedNextPaycheckMinor guesses the size of the next paycheck: the largest
// single income transaction of the last 45 days, in base minor units (0 when
// there is none). A deliberate floor-not-forecast — the preview labels itself
// as an estimate.
func (a *App) EstimatedNextPaycheckMinor(now time.Time) int64 {
	base := a.baseCurrency()
	rates := currency.Rates{Base: base, Rates: a.Settings().FXRates}
	floor := now.AddDate(0, 0, -45)
	var best int64
	for _, t := range a.Transactions() {
		if !t.IsIncome() || t.IsTransfer() || t.Date.Before(floor) || t.Date.After(now) {
			continue
		}
		if worth, err := rates.Convert(t.Amount, base); err == nil {
			best = max(best, worth.Amount)
		}
	}
	return best
}

// waterfallProposalFor runs the pure waterfall over the given income pool: goals
// in FUNDING order (explicit FundingOrder, then Priority, then stored order —
// the sequence the /goals funding-priority control edits, #65), paused goals
// excluded (a pause means "stop contributing", so payday must not fund them),
// every account capped at its real free balance (XC7).
func (a *App) waterfallProposalFor(now time.Time, income int64, base string, rates currency.Rates) WaterfallProposal {
	proposal := WaterfallProposal{IncomeMinor: income, Currency: base, RemainderMinor: income}
	if income <= 0 {
		return proposal
	}

	allGoals := a.Goals()
	accts := a.Accounts()
	acctByID := make(map[string]domain.Account, len(accts))
	for _, ac := range accts {
		acctByID[ac.ID] = ac
	}
	skip := func(g domain.Goal, account string, reason WaterfallSkipReason, code string) {
		proposal.Skipped = append(proposal.Skipped, WaterfallSkipped{GoalID: g.ID, GoalName: g.Name, AccountName: account, Reason: reason, Currency: code})
	}

	// Per-account free balance (XC7): real balance minus every existing earmark.
	free := waterfall.AccountFree{}
	quotas := make([]waterfall.GoalQuota, 0, len(allGoals))
	remainingOf := map[string]int64{}
	for _, g := range goals.FundingOrdered(allGoals) {
		if g.Archived || !g.IsFinancial() || g.IsPaused(now) {
			continue
		}
		plan, err := goalplan.Of(g, rates, now)
		if err != nil {
			a.log.Warn("payday waterfall: goal left out", "goal", g.ID, "err", err)
			continue
		}
		if plan.Reached() {
			continue
		}
		linked := g.LinkedAccountIDs()
		if len(linked) == 0 {
			skip(g, "", SkipNoLinkedAccount, "")
			continue
		}
		acctID := linked[0]
		acc := acctByID[acctID]
		if acc.Class == domain.ClassLiability {
			skip(g, acc.Name, SkipLiabilityAccount, "")
			continue
		}
		if !plan.Known() {
			skip(g, acc.Name, SkipNoRate, plan.Missing[0])
			continue
		}
		if plan.Part != nil && plan.Needs.IsZero() {
			continue // It has its part of this month, so Goals asks for nothing more.
		}
		quota, err := rates.Convert(plan.Needs, base)
		remaining, bad := rates.Convert(plan.ToGo, base)
		if err = errors.Join(err, bad); err != nil {
			a.log.Warn("payday waterfall: goal left out", "goal", g.ID, "err", err)
			continue
		}
		if !quota.IsPositive() {
			skip(g, acc.Name, SkipNoMonthlyQuota, "")
			continue
		}
		quotaMinor := quota.Amount
		if _, seen := free[acctID]; !seen {
			var missing string
			if free[acctID], missing = a.freeToEarmark(acc, allGoals, base, rates); missing != "" {
				delete(free, acctID)
				skip(g, acc.Name, SkipNoRate, missing)
				continue
			}
		}
		if free[acctID] <= 0 {
			skip(g, acc.Name, SkipNoFreeBalance, "")
			continue
		}
		remainingOf[g.ID] = remaining.Amount
		quotas = append(quotas, waterfall.GoalQuota{
			GoalID:     g.ID,
			Name:       g.Name,
			QuotaMinor: quotaMinor,
			AccountID:  acctID,
		})
	}

	plan := waterfall.Compute(income, quotas, free)
	// EC-12: what the priority order costs. A goal funded below its quota — or
	// not at all — never appears in Lines, so without this the preview shows only
	// the winners and the reader cannot see who paid.
	funded := make(map[string]int64, len(plan.Lines))
	for _, l := range plan.Lines {
		funded[l.GoalID] = l.AmountMinor
	}
	for _, q := range quotas {
		short := q.QuotaMinor - funded[q.GoalID]
		if short <= 0 {
			continue
		}
		proposal.Shortfalls = append(proposal.Shortfalls, WaterfallShortfall{
			GoalID: q.GoalID, GoalName: q.Name, ShortMinor: short,
			RemainingMinor: remainingOf[q.GoalID], QuotaMinor: q.QuotaMinor,
		})
	}
	proposal.RemainderMinor = plan.RemainderMinor
	proposal.FundedMinor = plan.FundedMinor
	for _, l := range plan.Lines {
		proposal.Lines = append(proposal.Lines, WaterfallLine{
			GoalID:      l.GoalID,
			GoalName:    l.Name,
			AccountID:   l.AccountID,
			AmountMinor: l.AmountMinor,
		})
	}
	return proposal
}

// freeToEarmark is the largest amount in the base currency that is worth no more than what an account
// holds beyond what every goal has set aside there. missing is a currency without an exchange rate, and
// nothing is known then.
func (a *App) freeToEarmark(account domain.Account, all []domain.Goal, base string, rates currency.Rates) (free int64, missing string) {
	if account.ID == "" {
		return 0, ""
	}
	for _, code := range append([]string{account.Currency}, setAsideIn(account.ID, all)...) {
		if code != "" && !rates.Has(code) {
			return 0, code
		}
	}
	room, err := a.earmarkRoom(account, all, rates)
	if err == nil {
		room, err = goals.MostWithin(room, base, rates)
	}
	if err != nil {
		a.log.Warn("payday waterfall: free balance not known", "account", account.ID, "err", err)
		return 0, ""
	}
	return room.Amount, ""
}

// setAsideIn returns the currencies in which money is set aside in an account.
func setAsideIn(accountID string, all []domain.Goal) []string {
	var codes []string
	for _, g := range all {
		for _, allocation := range g.Allocations {
			if allocation.AccountID == accountID {
				codes = append(codes, allocation.Amount.Currency)
			}
		}
	}
	return codes
}

// earmarkRoom is what an account holds beyond what goals have set aside there, in its currency.
func (a *App) earmarkRoom(account domain.Account, all []domain.Goal, rates currency.Rates) (money.Money, error) {
	balance, err := ledger.Balance(account, a.TransactionsByAccount(account.ID))
	if err != nil {
		return money.Money{}, err
	}
	return goals.EarmarkRoom(account, balance, all, rates)
}

// ApplyWaterfall sets the amounts of a proposal aside, each in the currency of what is set aside in that
// account already, or else in the one of the account. It writes them down as Goals does, so that this
// month's part is not asked for twice, and stamps the income as handled so that it stops proposing. It
// never posts a transaction. The caller invokes it only when the user approves, then persists
// (RequestPersist). handledUpTo is the income cut-off to stamp (typically the caller's now).
//
// When an amount cannot be converted, it returns the error and nothing has changed.
func (a *App) ApplyWaterfall(proposal WaterfallProposal, handledUpTo time.Time) error {
	if len(proposal.Lines) == 0 {
		return fmt.Errorf("appstate: waterfall: nothing to fund")
	}
	rates := currency.Rates{Base: a.baseCurrency(), Rates: a.Settings().FXRates}
	all, accounts := slices.Clone(a.Goals()), a.Accounts()
	var changed []int
	for _, line := range proposal.Lines {
		if line.AmountMinor <= 0 {
			continue
		}
		i := slices.IndexFunc(all, func(g domain.Goal) bool { return g.ID == line.GoalID })
		at := slices.IndexFunc(accounts, func(account domain.Account) bool { return account.ID == line.AccountID })
		if i < 0 || at < 0 {
			a.log.Warn("payday waterfall: goal or account vanished before apply", "goal", line.GoalID, "account", line.AccountID)
			continue
		}
		account := accounts[at]
		amount, err := rates.Convert(money.New(line.AmountMinor, proposal.Currency), account.Currency)
		if err != nil {
			return fmt.Errorf("appstate: waterfall: goal %q: %w", line.GoalID, err)
		}
		room, err := a.earmarkRoom(account, all, rates)
		if err != nil {
			return fmt.Errorf("appstate: waterfall: account %q: %w", line.AccountID, err)
		}
		// Rounding several amounts can come to a cent more than there is.
		amount.Amount = min(amount.Amount, room.Amount)
		if !amount.IsPositive() {
			continue
		}
		goal, err := goals.Earmark(all[i], account, amount, rates)
		if err == nil {
			goal, err = goal.RecordContributionChecked(domain.GoalContribution{AccountID: account.ID, At: handledUpTo, Amount: amount})
		}
		if err != nil {
			return fmt.Errorf("appstate: waterfall: goal %q: %w", line.GoalID, err)
		}
		all[i] = goal
		changed = append(changed, i)
	}
	for _, i := range changed {
		if err := a.PutGoal(all[i]); err != nil {
			return fmt.Errorf("appstate: waterfall: save goal %q: %w", all[i].ID, err)
		}
	}
	if err := a.SetKV(waterfallStampKVKey, handledUpTo.Format(time.RFC3339)); err != nil {
		return fmt.Errorf("appstate: waterfall: stamp: %w", err)
	}
	a.log.Info("payday waterfall applied", "lines", len(changed))
	return nil
}

// DismissWaterfall stamps the waterfall as handled without writing any earmarks —
// the "not now" path, so a dismissed paycheck stops re-nagging until fresh income
// lands. The caller persists (RequestPersist).
func (a *App) DismissWaterfall(handledUpTo time.Time) error {
	if err := a.SetKV(waterfallStampKVKey, handledUpTo.Format(time.RFC3339)); err != nil {
		return fmt.Errorf("appstate: waterfall: dismiss stamp: %w", err)
	}
	return nil
}
