// SPDX-License-Identifier: MIT

// Package healthscore computes a deterministic, explainable 0–100 financial-health
// score for a household from a handful of already-derived signals (savings rate,
// emergency-fund months, debt-payment burden, budget adherence, credit utilization,
// and net-worth trend).
//
// It is pure (no syscall/js, no I/O) so it unit-tests on native Go and runs the same
// in the wasm build. The UI layer assembles Inputs from the ledger/reports/budgeting
// packages; this package owns only the model: factor scoring, weighting with
// proportional re-normalization when a factor is inapplicable, banding, and the
// plain-English next steps. Everything here is reproducible and explainable — no AI,
// no black box (see SPEC §determinism & explainability).
package healthscore

import (
	"fmt"
	"math"
	"sort"
)

// Band is the qualitative tier a score falls into. NoData is returned when fewer
// than two factors are applicable, so the UI can show "not enough yet" instead of a
// misleading number.
type Band string

const (
	BandExcellent Band = "Excellent"
	BandGood      Band = "Good"
	BandFair      Band = "Fair"
	BandNeedsWork Band = "Needs work"
	BandCritical  Band = "Critical"
	BandNoData    Band = "Not enough data"
)

// minApplicable is the fewest factors that must be present to produce a real score;
// below this the result is BandNoData (one factor isn't a "health" picture).
const minApplicable = 2

// negativeCashFlowPenalty is a flat deduction (C261) applied to the overall score
// when the household's trailing savings rate is negative. It is a soft nudge, not
// a hard floor: a deficit shouldn't be invisible just because the savings factor
// alone already scored 0, but neither should it cliff the headline to "Critical"
// when the rest of the picture is strong. Subtracted after the weighted average.
const negativeCashFlowPenalty = 15

// NegativeCashFlowPenalty exposes the deficit deduction so the engine surface's
// health_penalty atom (and the health_score formula molecule built on it) uses
// the model's own constant rather than duplicating it.
const NegativeCashFlowPenalty = negativeCashFlowPenalty

// Inputs are the pre-derived signals, one per factor, each paired with a flag for
// whether that factor applies to this household. A factor that doesn't apply (e.g.
// no credit cards) is dropped and its weight redistributed — it is NOT scored zero.
type Inputs struct {
	// Unavailable records failed factor derivations by stable factor key. A failed
	// factor is excluded independently, even when another shares its applicability
	// flag (for example savings and debt both depend on income).
	Unavailable map[string]error
	// Skipped names, by factor key, those that say nothing about this household although their flags
	// below would let them count.
	Skipped map[string]bool
	// TooSoon says that there is no whole month of records yet. There is no score then, whatever else is
	// known: a day-old household is neither healthy nor in trouble.
	TooSoon bool

	// SavingsRatePct is the trailing-average savings rate (income kept), as a whole
	// percent; may be negative when spending exceeds income. Applies iff HasIncome.
	SavingsRatePct int
	HasIncome      bool
	// SpentOnly says that no money came in during the months looked at. The savings factor then counts
	// as nothing kept, and the debt factor as nothing to pay the debts from, instead of leaving the
	// score: losing all income must not raise it (#557).
	SpentOnly bool
	// Overspent says that more went out than came in, also when the rate rounds to 0%.
	Overspent bool

	// EmergencyMonths is liquid cash ÷ average monthly spending. Applies iff HasLiquidData.
	EmergencyMonths float64
	HasLiquidData   bool

	// ObligationRatioPct is the sum of liability minimum payments ÷ monthly income,
	// as a whole percent. Honestly NOT a full DTI (only minimums are modelled).
	// Applies iff HasIncome; when there are no liabilities it scores 100 (zero debt
	// is good — it is applicable, not dropped).
	ObligationRatioPct int
	HasLiabilities     bool

	// BudgetAdherencePct is the share of budgets within their limit. Applies iff HasBudgets.
	BudgetAdherencePct int
	HasBudgets         bool
	// BudgetAdherenceWindow names which period the caller measured adherence
	// over. Three days into a month every budget is trivially within its limit,
	// so scoring the current period there reads "100% — excellent" when the
	// honest answer is "ask again next week" (C344). A caller that falls back to
	// the last completed period says so here; the zero value is the current one.
	BudgetAdherenceWindow Window

	// AggUtilizationPct is aggregate revolving utilization (total card balance ÷ total
	// limit), as a whole percent. Applies iff HasCredit.
	AggUtilizationPct int
	HasCredit         bool

	// NWTrendPct is the trailing net-worth change expressed as a percentage
	// (e.g. +5.0 = up 5%, -10.0 = down 10%). Applies iff HasNWTrend is true;
	// when false the factor is excluded from the weighted score and its weight
	// redistributed proportionally across the remaining applicable factors.
	// The UI layer derives this from ledger.NetWorthSeries.
	NWTrendPct float64
	HasNWTrend bool
}

// Factor is one scored dimension, with everything the UI needs to explain it: the
// current value, its 0–100 score, its share of the overall score after
// re-normalization, and the target the user is aiming for.
type Factor struct {
	Key             string
	Label           string
	Value           string // human display of the current value, e.g. "12%", "2.3 mo"
	Score           int    // 0–100
	ContributionPct int    // this factor's weight share of the overall score (post re-normalize)
	// Weight is the EXACT post-renormalization weight fraction this factor's score
	// is multiplied by in the overall average (ContributionPct is its rounded
	// display twin). Zero when the factor is inapplicable — and zero for every
	// factor in the BandNoData case — so
	// round(Σ Score×Weight) − penalty, clamped to 0–100, reproduces Result.Score
	// exactly. This is what lets the score live as a real formula over the factor
	// variables in the engine surface (see engineenv's health_score molecule).
	Weight float64
	Target string // plain-English goal, e.g. "20% or more"
	// TargetMet reports whether the CURRENT VALUE satisfies the stated Target
	// (computed from the raw inputs, not the score), so the UI can fuse value and
	// target into one met/unmet statement instead of showing parallel numbers.
	TargetMet  bool
	Applicable bool
	// Window names the span the Value was measured over, as a stable key the UI
	// maps to copy — never display text, so it survives translation.
	//
	// It exists because two right answers to one question read as a
	// contradiction: the dashboard's 60% savings rate (the selected period) and
	// this model's 31% (the trailing three full months) are both correct, and
	// neither said so (C342). A renderer that shows Value without Window is
	// showing a number nobody can reconcile.
	Window Window
}

// Window is the span a factor's value was measured over.
type Window string

const (
	// WindowTrailing3Mo is an average across the last three FULL calendar months,
	// deliberately excluding the current partial one so a score does not swing on
	// the 2nd of the month.
	WindowTrailing3Mo Window = "trailing3mo"
	// WindowCurrentPeriod is the period the household is currently in.
	WindowCurrentPeriod Window = "currentPeriod"
	// WindowAsOfToday is a position read right now, not an average of anything.
	WindowAsOfToday Window = "asOfToday"
	// WindowPriorPeriod is the last COMPLETED period — what a surface falls back
	// to while the current one is too young to read.
	WindowPriorPeriod Window = "priorPeriod"
)

// Step is one prioritized, plain-English action drawn from the weakest factors.
// TimeFraming is optional context the UI/builder may fill (e.g. "~8 months away");
// the model leaves it empty when it can't be derived from the score alone.
type Step struct {
	// Key is the stable factor identifier (e.g. "savings", "debt", "utilization"),
	// so the UI can map a step to the screen where the user acts on it without
	// matching the human-facing Factor label (which is localized/reworded).
	Key         string
	Factor      string
	Action      string
	Target      string
	TimeFraming string
}

// Result is the full, explainable output: the overall score + band, every factor
// (applicable or not), the prioritized steps, and a NegativeCashFlow flag the UI
// surfaces as a warning WITHOUT distorting the aggregate math.
type Result struct {
	Score            int
	Band             Band
	Factors          []Factor
	Steps            []Step
	NegativeCashFlow bool
	ApplicableCount  int
}

type factorDef struct {
	key, label, target string
	window             Window
	weight             float64
	applicable         bool
	rawScore           int
	value              string
	targetMet          bool
}

// Weight allocation (must sum to 1.0 when all factors are applicable):
//
//	savings      0.25  — primary wealth-building signal
//	emergency    0.25  — resilience; most immediately actionable
//	debt         0.20  — obligation burden; structural risk
//	budget       0.10  — (reduced from 0.15) tactical adherence
//	utilization  0.10  — (reduced from 0.15) credit-health proxy
//	nw-trend     0.10  — trajectory signal: is the household moving forward?
//
// Budget and utilization were each trimmed 0.05 to make room for the net-worth-trend
// factor. They are high-frequency tactical signals; the trend factor adds a longer-
// horizon strategic view that rounds out the picture without duplicating existing
// dimensions. Re-normalization over applicable factors still distributes weight
// correctly whenever any factor is absent.

// budgetWindow reports which period the budget-adherence factor was measured
// over, defaulting to the current one when the caller did not say.
func budgetWindow(in Inputs) Window {
	if in.BudgetAdherenceWindow != "" {
		return in.BudgetAdherenceWindow
	}
	return WindowCurrentPeriod
}

// Evaluate runs the deterministic model. The overall score is the weighted average
// of applicable factor scores, with inapplicable factors dropped and their weight
// redistributed proportionally across the rest (so the weights of applicable factors
// always sum to 1). Fewer than two applicable factors, or no whole month of records,
// yields BandNoData.
func Evaluate(in Inputs) Result {
	hasFlow := in.HasIncome || in.SpentOnly
	savings, debt := 0, 0
	if in.HasIncome {
		savings = savingsScore(in.SavingsRatePct)
	}
	if in.HasIncome || !in.HasLiabilities {
		debt = obligationScore(in.ObligationRatioPct, in.HasLiabilities)
	}
	defs := []factorDef{
		{
			key: "savings", label: "Savings rate", target: "20% or more", weight: 0.25,
			window:     WindowTrailing3Mo,
			applicable: hasFlow, rawScore: savings,
			value:     savingsValue(in),
			targetMet: in.HasIncome && in.SavingsRatePct >= goodKept,
		},
		{
			key: "emergency", label: "Emergency fund", target: "3–6 months", weight: 0.25,
			window:     WindowTrailing3Mo,
			applicable: in.HasLiquidData, rawScore: emergencyScore(tenths(in.EmergencyMonths)),
			value:     fmt.Sprintf("%.1f mo", in.EmergencyMonths),
			targetMet: tenths(in.EmergencyMonths) >= goodReserve,
		},
		{
			key: "debt", label: "Debt payments", target: "36% of income or less", weight: 0.20,
			window:     WindowTrailing3Mo,
			applicable: hasFlow, rawScore: debt,
			value:     obligationValue(in),
			targetMet: !in.HasLiabilities || in.HasIncome && in.ObligationRatioPct <= goodPayments,
		},
		{
			key: "budget", label: "Budget adherence", target: "100% on track", weight: 0.10,
			window:     budgetWindow(in),
			applicable: in.HasBudgets, rawScore: clampPct(in.BudgetAdherencePct),
			value:     fmt.Sprintf("%d%%", clampPct(in.BudgetAdherencePct)),
			targetMet: clampPct(in.BudgetAdherencePct) >= 100,
		},
		{
			key: "utilization", label: "Credit utilization", target: "30% or less", weight: 0.10,
			window:     WindowAsOfToday,
			applicable: in.HasCredit, rawScore: utilizationScore(in.AggUtilizationPct),
			value:     fmt.Sprintf("%d%%", clampPct(in.AggUtilizationPct)),
			targetMet: in.AggUtilizationPct <= goodCards,
		},
		{
			key: "nw-trend", label: "Net-worth trend", target: "growing 5% or more", weight: 0.10,
			window:     WindowTrailing3Mo,
			applicable: in.HasNWTrend, rawScore: nwTrendScore(tenths(in.NWTrendPct)),
			value:     fmt.Sprintf("%.1f%%", in.NWTrendPct),
			targetMet: tenths(in.NWTrendPct) >= goodWorth,
		},
	}

	// Sum of weights of applicable factors (the denominator for re-normalization).
	var applWeight float64
	applCount := 0
	for i := range defs {
		if in.Unavailable[defs[i].key] != nil {
			defs[i].applicable = false
			defs[i].targetMet = false
		}
		if in.Skipped[defs[i].key] {
			defs[i].applicable, defs[i].targetMet = false, false
		}
		d := defs[i]
		if d.applicable {
			applWeight += d.weight
			applCount++
		}
	}

	enough := applCount >= minApplicable && applWeight > 0 && !in.TooSoon
	res := Result{
		NegativeCashFlow: hasFlow && in.Unavailable["savings"] == nil && (in.Overspent || in.SavingsRatePct < 0),
		ApplicableCount:  applCount,
		Factors:          make([]Factor, 0, len(defs)),
	}

	for _, d := range defs {
		f := Factor{Key: d.key, Label: d.label, Value: d.value, Target: d.target,
			TargetMet: d.targetMet, Applicable: d.applicable, Window: d.window}
		if d.applicable {
			f.Score = d.rawScore
			if applWeight > 0 {
				f.ContributionPct = int(math.Round(d.weight / applWeight * 100))
				// Exact weight only when a real score will be produced; in the
				// NoData case every weight is zero so the formula identity
				// (round(Σ Score×Weight) − penalty) also lands on 0.
				if enough {
					f.Weight = d.weight / applWeight
				}
			}
		} else {
			f.Value = "—"
		}
		res.Factors = append(res.Factors, f)
	}

	if !enough {
		res.Band = BandNoData
		return res
	}

	res.Score = res.average()

	// Soft penalty for running a deficit (C261): negative cash flow already zeroes
	// the savings factor, but a flat deduction on top keeps a structural shortfall
	// from hiding behind strong emergency-fund or utilization scores — without the
	// double-penalty cliff a hard floor would impose.
	if res.NegativeCashFlow {
		res.Score = clampPct(res.Score - negativeCashFlowPenalty)
	}

	res.Band = BandFor(res.Score)
	res.Steps = buildSteps(defs)
	return res
}

// weights100 are the weights of the factors, in hundredths.
var weights100 = map[string]int{
	"savings": 25, "emergency": 25, "debt": 20, "budget": 10, "utilization": 10, "nw-trend": 10,
}

// average is the weighted average of the factors that count, rounded once.
func (r Result) average() int {
	sum, whole := 0, 0
	for _, f := range r.Factors {
		if f.Applicable {
			sum += f.Score * weights100[f.Key]
			whole += weights100[f.Key]
		}
	}
	if whole == 0 {
		return 0
	}
	return (2*sum + whole) / (2 * whole)
}

// BandFor maps a 0–100 score to its tier (five tiers; "Critical" distinguishes a
// dire score from a merely weak one so the coaching copy can match the urgency).
//
// Exported so /credit's parallel scale can be asserted against it directly: the
// two used to disagree about what "Good" meant by fifteen points (C354).
func BandFor(score int) Band {
	switch {
	case score >= 80:
		return BandExcellent
	case score >= 60:
		return BandGood
	case score >= 40:
		return BandFair
	case score >= 25:
		return BandNeedsWork
	default:
		return BandCritical
	}
}

// buildSteps returns up to three actions drawn from the lowest-scoring applicable
// factors (a perfect factor needs no step). Stable order: lowest score first.
func buildSteps(defs []factorDef) []Step {
	type cand struct {
		def factorDef
	}
	var cands []cand
	for _, d := range defs {
		if d.applicable && d.rawScore < 90 {
			cands = append(cands, cand{d})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].def.rawScore < cands[j].def.rawScore })
	if len(cands) > 3 {
		cands = cands[:3]
	}
	steps := make([]Step, 0, len(cands))
	for _, c := range cands {
		steps = append(steps, Step{Key: c.def.key, Factor: c.def.label, Action: stepAction(c.def.key), Target: c.def.target})
	}
	return steps
}

func stepAction(key string) string {
	switch key {
	case "savings":
		return "Trim spending or add income so you keep more of what you earn"
	case "emergency":
		return "Set aside cash until you have a few months of expenses saved"
	case "debt":
		return "Pay down high-payment debts to lower your monthly obligations"
	case "budget":
		return "Bring over-budget categories back under their limits"
	case "utilization":
		return "Pay down card balances to lower your credit utilization"
	case "nw-trend":
		return "Your net worth has been declining — focus on reducing debt or growing savings"
	default:
		return "Review this area"
	}
}

// ---- factor scoring (each clamps to 0–100) ----

// tenths reads a figure with one decimal as a whole number of tenths.
func tenths(v float64) int { return int(math.Round(v * 10)) }

// between returns the score at x on the line from (x0, y0) to (x1, y1), rounded once and an exact half
// up. The scores along a line are never negative.
func between(x, x0, y0, x1, y1 int) int {
	span := x1 - x0
	return (2*(y0*span+(x-x0)*(y1-y0)) + span) / (2 * span)
}

// savingsScore: 0% and below → 0; 20%+ → 100; linear between.
func savingsScore(pct int) int { return between(min(max(pct, 0), goodKept), 0, 0, goodKept, 100) }

// emergencyScore, in tenths of a month: piecewise-linear through (0,0)(1,25)(3,60)(6,100).
func emergencyScore(months int) int {
	switch {
	case months <= 0:
		return 0
	case months < 10:
		return between(months, 0, 0, 10, 25)
	case months < goodReserve:
		return between(months, 10, 25, goodReserve, 60)
	case months < 60:
		return between(months, goodReserve, 60, 60, 100)
	default:
		return 100
	}
}

// obligationScore: no liabilities → 100 (zero debt is good); else piecewise-linear
// through (15,100)(36,50)(43,0).
func obligationScore(pct int, hasLiabilities bool) int {
	switch {
	case !hasLiabilities, pct <= 15:
		return 100
	case pct < goodPayments:
		return between(pct, 15, 100, goodPayments, 50)
	case pct < 43:
		return between(pct, goodPayments, 50, 43, 0)
	default:
		return 0
	}
}

func savingsValue(in Inputs) string {
	if !in.HasIncome {
		return "no income"
	}
	return fmt.Sprintf("%d%%", in.SavingsRatePct)
}

func obligationValue(in Inputs) string {
	switch {
	case !in.HasLiabilities:
		return "no debt"
	case !in.HasIncome:
		return "no income"
	default:
		return fmt.Sprintf("%d%%", in.ObligationRatioPct)
	}
}

// utilizationScore: piecewise-linear through (10,100)(30,70)(80,0).
func utilizationScore(pct int) int {
	switch {
	case pct <= 10:
		return 100
	case pct < goodCards:
		return between(pct, 10, 100, goodCards, 70)
	case pct < 80:
		return between(pct, goodCards, 70, 80, 0)
	default:
		return 0
	}
}

func clampPct(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// nwTrendScore maps the change of net worth, in tenths of a percent, to a score: piecewise-linear
// through (-10%,0)(2%,40)(5%,80)(10%,100).
func nwTrendScore(change int) int {
	switch {
	case change <= -100:
		return 0
	case change < 20:
		return between(change, -100, 0, 20, 40)
	case change < goodWorth:
		return between(change, 20, 40, goodWorth, 80)
	case change < 100:
		return between(change, goodWorth, 80, 100, 100)
	default:
		return 100
	}
}
