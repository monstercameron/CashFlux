// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waterfall"
)

// This file implements the read + write sides of the payday waterfall (GL1): when
// income lands, propose funding goals in priority order until each goal's monthly
// quota is met, cascading the remainder. It composes the pure waterfall package
// (ordering + XC7 cap), the goals pace math (MonthlyAssignment), and the same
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
)

// WaterfallSkipped records one funding-order goal excluded from the proposal (#63).
type WaterfallSkipped struct {
	GoalID      string
	GoalName    string
	AccountName string
	Reason      WaterfallSkipReason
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
		conv := convertMinor(t.Amount.Amount, t.Amount.Currency, base, rates)
		if conv <= 0 {
			continue
		}
		out.total += conv
		out.count++
		if out.from.IsZero() || t.Date.Before(out.from) {
			out.from = t.Date
		}
		if out.to.IsZero() || t.Date.After(out.to) {
			out.to = t.Date
		}
	}
	if out.total < 0 {
		out.total = 0
	}
	return out
}

// WaterfallPlan builds the payday funding proposal from live state: it detects
// income since the last handled waterfall, ranks the fundable goals in their
// stored order (the priority source the /goals list controls), computes each
// goal's monthly quota via goals.MonthlyAssignment, caps every account at its real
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
		if conv := convertMinor(t.Amount.Amount, t.Amount.Currency, base, rates); conv > best {
			best = conv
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

	// Per-account free balance (XC7): real balance minus every existing earmark.
	free := waterfall.AccountFree{}
	quotas := make([]waterfall.GoalQuota, 0, len(allGoals))
	for _, g := range goals.FundingOrdered(allGoals) {
		if g.Archived || !g.IsFinancial() || g.IsPaused(now) {
			continue
		}
		complete, err := goals.IsComplete(g)
		if err != nil || complete {
			continue
		}
		linked := g.LinkedAccountIDs()
		if len(linked) == 0 {
			proposal.Skipped = append(proposal.Skipped, WaterfallSkipped{
				GoalID: g.ID, GoalName: g.Name, Reason: SkipNoLinkedAccount,
			})
			continue
		}
		acctID := linked[0]
		acc, hasAcct := acctByID[acctID]
		if hasAcct && acc.Class == domain.ClassLiability {
			proposal.Skipped = append(proposal.Skipped, WaterfallSkipped{
				GoalID: g.ID, GoalName: g.Name, AccountName: acc.Name, Reason: SkipLiabilityAccount,
			})
			continue
		}
		m, ok, err := goals.MonthlyAssignment(g, now)
		if err != nil || !ok || m.Amount <= 0 {
			proposal.Skipped = append(proposal.Skipped, WaterfallSkipped{
				GoalID: g.ID, GoalName: g.Name, AccountName: acc.Name, Reason: SkipNoMonthlyQuota,
			})
			continue
		}
		quotaMinor := convertMinor(m.Amount, m.Currency, base, rates)
		if quotaMinor <= 0 {
			proposal.Skipped = append(proposal.Skipped, WaterfallSkipped{
				GoalID: g.ID, GoalName: g.Name, AccountName: acc.Name, Reason: SkipNoMonthlyQuota,
			})
			continue
		}
		if _, seen := free[acctID]; !seen {
			free[acctID] = a.accountFreeToEarmarkIndexed(acctID, acctByID, allGoals, base, rates)
		}
		if free[acctID] <= 0 {
			proposal.Skipped = append(proposal.Skipped, WaterfallSkipped{
				GoalID: g.ID, GoalName: g.Name, AccountName: acc.Name, Reason: SkipNoFreeBalance,
			})
			continue
		}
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
	remainingOf := map[string]int64{}
	for _, g := range allGoals {
		if rem, err := goals.CoveredRemaining(g); err == nil {
			remainingOf[g.ID] = convertMinor(rem.Amount, rem.Currency, base, rates)
		}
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

// accountFreeToEarmarkIndexed computes the account's real balance (in base
// currency minor units) minus what every goal already earmarks against it,
// using the pre-indexed account map and the per-account ledger index so
// waterfall evaluation stays O(T) overall instead of scanning the full ledger
// per linked account. Never negative.
func (a *App) accountFreeToEarmarkIndexed(acctID string, acctByID map[string]domain.Account, allGoals []domain.Goal, base string, rates currency.Rates) int64 {
	acc, ok := acctByID[acctID]
	if !ok {
		return 0
	}
	bal, err := ledger.Balance(acc, a.TransactionsByAccount(acctID))
	if err != nil {
		a.log.Warn("payday waterfall: balance lookup failed", "account", acctID, "err", err)
		return 0
	}
	balMinor := convertMinor(bal.Amount, bal.Currency, base, rates)
	free := balMinor - goals.AccountEarmarkedMinor(allGoals, acctID, "")
	if free < 0 {
		return 0
	}
	return free
}

// ApplyWaterfall writes the proposal's funding lines as virtual earmarks (merging
// into an existing earmark against the same account, matching the leftover-sweep
// write path) and stamps the waterfall as handled so it stops re-proposing. It
// never posts a transaction and never auto-commits — the caller invokes it only on
// the user's explicit approval, then persists (RequestPersist). handledUpTo is the
// income cut-off to stamp (typically the caller's `now`).
func (a *App) ApplyWaterfall(proposal WaterfallProposal, handledUpTo time.Time) error {
	if len(proposal.Lines) == 0 {
		return fmt.Errorf("appstate: waterfall: nothing to fund")
	}
	for _, line := range proposal.Lines {
		if line.AmountMinor <= 0 {
			continue
		}
		var target domain.Goal
		found := false
		for _, g := range a.Goals() {
			if g.ID == line.GoalID {
				target = g
				found = true
				break
			}
		}
		if !found {
			a.log.Warn("payday waterfall: goal vanished before apply", "goal", line.GoalID)
			continue
		}
		cur := target.TargetAmount.Currency
		if cur == "" {
			cur = proposal.Currency
		}
		amtMinor := convertMinor(line.AmountMinor, proposal.Currency, cur,
			currency.Rates{Base: a.baseCurrency(), Rates: a.Settings().FXRates})
		merged := false
		for i, al := range target.Allocations {
			if al.AccountID == line.AccountID {
				target.Allocations[i].Amount = money.New(al.Amount.Amount+amtMinor, al.Amount.Currency)
				merged = true
				break
			}
		}
		if !merged {
			target.Allocations = append(target.Allocations, domain.GoalAllocation{
				AccountID: line.AccountID,
				Amount:    money.New(amtMinor, cur),
			})
		}
		if err := a.PutGoal(target); err != nil {
			return fmt.Errorf("appstate: waterfall: save goal %q: %w", line.GoalID, err)
		}
	}
	if err := a.SetKV(waterfallStampKVKey, handledUpTo.Format(time.RFC3339)); err != nil {
		return fmt.Errorf("appstate: waterfall: stamp: %w", err)
	}
	a.log.Info("payday waterfall applied", "lines", len(proposal.Lines), "funded", proposal.FundedMinor)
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
