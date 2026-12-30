// SPDX-License-Identifier: MIT

// Package attribution is the E1 "what changed, and why" engine: it decomposes
// the movement of a window of activity — typically "since your last visit" —
// into a small set of ranked, evidence-carrying findings, so a surface (the
// dashboard card first) can answer "what changed / why / how much" in seconds
// instead of making the user diff accounts and transactions by hand.
//
// The decomposition reuses the app's canonical conventions so its numbers agree
// with every other surface: windows are half-open [Since, Until) and a balance
// "as of" a cutoff counts transactions strictly before it (ledger.NetWorthSeries);
// liabilities contribute the magnitude of their balance (ledger.NetWorth);
// income/spending follow PeriodTotals semantics (non-transfer, CountsInReports).
// Balance-update adjustment rows are identified by the caller-supplied
// IsAdjustment predicate (the same seam ledger.BalanceProvenance uses), so the
// "cash flow vs balance adjustments" split matches what the app itself posted.
//
// The headline decomposition always sums exactly: the residual between the true
// net-worth delta and the flow + adjustments parts is reported as PartOther
// (report-excluded transactions, cross-currency transfer asymmetry, and the
// liability sign edge cases live there), never silently dropped — determinism
// and explainability over false precision.
//
// Pure Go, no syscall/js; unit-tested on native Go. All output amounts are
// signed base-currency minor units (negative = money out / net worth down).
package attribution

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Kind identifies what a finding is about, so the view can pick an icon and
// phrase the sentence. Values are stable (persisted in dismiss keys).
type Kind string

const (
	// KindNetWorth is the pinned headline: the window's net-worth movement,
	// decomposed into flow / adjustments / other parts.
	KindNetWorth Kind = "networth"
	// KindAccount is the single account whose balance moved the most, with its
	// own flow-vs-adjustment split.
	KindAccount Kind = "account"
	// KindCategory is the category that concentrated the most spending.
	KindCategory Kind = "category"
	// KindIncome is income that landed in the window.
	KindIncome Kind = "income"
	// KindLargeTxn is one unusually large single expense (≥ LargeTxnShare of
	// the window's spending).
	KindLargeTxn Kind = "largetxn"
	// KindNewPayee is a merchant seen for the first time ever in this window.
	KindNewPayee Kind = "newpayee"
)

// PartKind labels one component of a finding's "why" decomposition.
type PartKind string

const (
	// PartFlow is ordinary cash flow: income minus spending, excluding
	// balance-adjustment rows.
	PartFlow PartKind = "flow"
	// PartAdjustments is the net effect of update-balance adjustment rows
	// (manual reconciles, investment revaluations entered as balance sets).
	PartAdjustments PartKind = "adjustments"
	// PartOther is the exact residual to the true delta: report-excluded
	// transactions, FX transfer asymmetry, liability sign edge cases.
	PartOther PartKind = "other"
	// PartIncome / PartSpending split PartFlow when a view wants both sides.
	PartIncome   PartKind = "income"
	PartSpending PartKind = "spending"
)

// Part is one signed component of a finding's decomposition, in base minor units.
type Part struct {
	Kind        PartKind
	AmountMinor int64
}

// Item is one ranked finding. Identifier fields are structured (IDs + names),
// not display strings — the UI phrases and links them. TxnIDs is the evidence:
// the specific transactions behind the number, largest-impact first.
type Item struct {
	Kind        Kind
	AccountID   string
	AccountName string
	CategoryID  string // KindCategory: may be "" (uncategorized spend)
	Payee       string // KindNewPayee / KindLargeTxn
	AmountMinor int64  // signed headline impact in base minor units
	Parts       []Part // KindNetWorth / KindAccount decomposition
	Count       int    // contributing transactions (KindNewPayee: new payees seen)
	TxnIDs      []string
}

// Report is the full attribution of one window.
type Report struct {
	Since, Until time.Time
	Base         string

	NetDeltaMinor    int64 // true net-worth movement over the window
	IncomeMinor      int64 // ≥0, PeriodTotals semantics, excluding adjustments
	SpendingMinor    int64 // ≥0, PeriodTotals semantics, excluding adjustments
	AdjustmentsMinor int64 // signed net-worth effect of adjustment rows
	OtherMinor       int64 // signed exact residual (see package doc)
	TxnCount         int   // transactions dated inside the window

	Items []Item // ranked, KindNetWorth pinned first, capped at TopN
}

// Input configures one attribution pass.
type Input struct {
	Accounts []domain.Account
	Txns     []domain.Transaction
	Rates    currency.Rates
	// Since / Until bound the half-open window [Since, Until).
	Since, Until time.Time
	// IsAdjustment identifies update-balance adjustment rows (nil = none).
	IsAdjustment func(domain.Transaction) bool
	// TopN caps Items (0 = DefaultTopN).
	TopN int
}

// DefaultTopN is the finding cap when Input.TopN is zero — the "top 3 things
// that changed" the 20-second dashboard read is built around.
const DefaultTopN = 3

// LargeTxnShare is the minimum share of the window's spending a single expense
// must reach to earn its own KindLargeTxn finding (avoids echoing every routine
// purchase back as "news").
const LargeTxnShare = 0.30

// evidenceCap bounds TxnIDs per finding.
const evidenceCap = 3

// Compute runs the attribution. A window with no activity and no movement
// yields a Report with zero Items.
func Compute(in Input) (Report, error) {
	if in.IsAdjustment == nil {
		in.IsAdjustment = func(domain.Transaction) bool { return false }
	}
	rep := Report{Since: in.Since, Until: in.Until, Base: in.Rates.Base}
	moves, err := rep.countAccounts(in)
	if err != nil {
		return Report{}, err
	}
	seen, err := rep.countWindow(in)
	if err != nil {
		return Report{}, err
	}
	fresh, err := newPayees(in)
	if err != nil {
		return Report{}, err
	}
	flow, err := money.Sub(rep.IncomeMinor, rep.SpendingMinor)
	if err != nil {
		return Report{}, fmt.Errorf("attribution: net cash flow: %w", err)
	}
	if rep.OtherMinor, err = money.Sub(rep.NetDeltaMinor, flow); err != nil {
		return Report{}, fmt.Errorf("attribution: residual after cash flow: %w", err)
	}
	if rep.OtherMinor, err = money.Sub(rep.OtherMinor, rep.AdjustmentsMinor); err != nil {
		return Report{}, fmt.Errorf("attribution: residual after balance adjustments: %w", err)
	}
	items := slices.Concat(rep.headline(flow), topAccount(moves), rep.spentAndEarned(seen), topPayee(fresh))
	rep.Items = ranked(items)
	if most := in.most(); len(rep.Items) > most {
		rep.Items = rep.Items[:most]
	}
	return rep, nil
}

func (in Input) most() int {
	if in.TopN <= 0 {
		return DefaultTopN
	}
	return in.TopN
}

// ranked puts the net-worth headline first and everything else by absolute impact, tie-broken by Kind
// then first evidence id, so that the order is total.
//
// One issue = one finding: when two findings cite exactly the same evidence set they are the same story
// wearing different labels (e.g. one account's only activity IS the top category's activity), and only
// the higher-ranked one stays. Evidence-free findings (the headline) always stay.
func ranked(items []Item) []Item {
	slices.SortStableFunc(items, func(a, b Item) int {
		if pinned := a.Kind == KindNetWorth; pinned != (b.Kind == KindNetWorth) {
			if pinned {
				return -1
			}
			return 1
		}
		return cmp.Or(larger(a.AmountMinor, b.AmountMinor), cmp.Compare(a.Kind, b.Kind), cmp.Compare(firstID(a), firstID(b)))
	})
	told := map[string]bool{}
	return slices.DeleteFunc(items, func(it Item) bool {
		if len(it.TxnIDs) == 0 {
			return false
		}
		evidence := strings.Join(slices.Sorted(slices.Values(it.TxnIDs)), "|")
		again := told[evidence]
		told[evidence] = true
		return again
	})
}

// larger orders two amounts by their size, the largest first.
func larger(a, b int64) int { return cmp.Compare(abs64(b), abs64(a)) }

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func firstID(it Item) string {
	if len(it.TxnIDs) > 0 {
		return it.TxnIDs[0]
	}
	return it.AccountID + it.CategoryID + it.Payee
}
