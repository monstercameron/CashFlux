// SPDX-License-Identifier: MIT

// Package vitals derives the household's POSITION metrics — the balance-sheet
// vital signs the Annual Review's "Where you stand" section reads out: cash-flow
// capacity (income, spending, surplus, savings rate, discretionary), the liquid
// cushion (essential month, coverage, fund target and gap, runway after debt
// service), and the obligation picture (debt totals, required payments, payment
// share of income, weighted rate, interest drag, payoff horizon, utilization).
//
// It is pure (no syscall/js, no I/O) so it unit-tests on native Go and runs the
// same in the wasm build. The UI layer assembles Inputs from already-derived
// figures (trailing monthly averages, the essential-month basis, liquid cash,
// the debt list); this package owns only the arithmetic and the judgment bands,
// so every figure is reproducible and explainable — no black boxes.
//
// All amounts are integer minor units of ONE currency (the caller converts to
// base first). Percentages are whole percents unless noted; month figures are
// tenths of a month so "5.3 mo" survives integer math.
package vitals

import (
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// Tone is a judgment band matching the report's tone vocabulary. The empty tone
// means "no judgment applies" (a context figure, neither good nor bad).
type Tone string

const (
	ToneNone Tone = ""
	ToneUp   Tone = "up"
	ToneWarn Tone = "warn"
	ToneDown Tone = "down"
)

// Debt is one liability's position inputs. Balance is the positive amount owed.
type Debt struct {
	Name         string
	BalanceMinor int64
	AprPercent   float64
	// RateUnknown marks a debt with no rate entered, which is not a rate of 0%:
	// it stays out of the average rate and out of the payoff horizon.
	RateUnknown     bool
	MinPaymentMinor int64
	// IsMortgage marks a mortgage balance, split out of the ex-mortgage total.
	IsMortgage bool
	// InPayoff marks debts the payoff horizon simulates (the app's default is
	// every liability except a mortgage, honouring an explicit override).
	InPayoff bool
}

// Cards is the aggregate revolving-credit position.
type Cards struct {
	// HasCards is true when at least one active credit card exists — utilization
	// is inapplicable (not zero) without one.
	HasCards     bool
	BalanceMinor int64 // total owed on the cards that have a limit (positive)
	LimitMinor   int64 // total credit limit
	// NoLimit names the cards that are in neither total, because they have no limit.
	NoLimit []string
}

// Inputs are the pre-derived signals the metrics are computed from.
type Inputs struct {
	// IncomeMonthlyMinor / ExpenseMonthlyMinor are trailing monthly averages of
	// non-transfer income and spending (both positive). MonthsAveraged records
	// how many active months fed the average, for the UI's honesty line.
	IncomeMonthlyMinor  int64
	ExpenseMonthlyMinor int64
	MonthsAveraged      int

	// EssentialMonthlyMinor is the cost of one essential month (fixed recurring
	// commitments + trailing essential spend — the emergencyfund basis).
	EssentialMonthlyMinor int64

	// LiquidMinor is the household's liquid cash (cash-type account balances).
	LiquidMinor int64

	Debts []Debt
	Cards Cards

	// FundMonths is the emergency-fund horizon the target is sized to; values
	// outside 1–24 fall back to 6 (the app's standard fuller fund).
	FundMonths int
}

// Result is the full, explainable output. Every judged figure carries its Tone;
// Has* flags mark applicability so the UI never renders a fake zero.
type Result struct {
	// Error marks an unavailable calculation. Consumers must not present the
	// zero fields of a failed result as measured financial figures.
	Error error
	// ── Cash flow capacity ──
	HasIncome bool // any income in the averaged window
	// IncomeMonthlyMinor / ExpenseMonthlyMinor / LiquidMinor echo the inputs so a
	// renderer works from one struct and the figures reconcile by construction.
	IncomeMonthlyMinor  int64
	ExpenseMonthlyMinor int64
	LiquidMinor         int64
	SurplusMonthlyMinor int64 // income − spending (signed)
	SurplusAnnualMinor  int64 // surplus × 12 — the year-end picture at this pace
	SurplusTone         Tone
	SavingsRatePct      int // surplus as % of income, clamped to ±100
	SavingsTone         Tone
	// DiscretionaryMinor is what's left after spending AND required debt
	// minimums: surplus − minimum payments (signed).
	DiscretionaryMinor int64
	DiscretionaryTone  Tone

	// ── The cushion ──
	HasCushion            bool  // essential month is known and positive
	EssentialMonthlyMinor int64 // echoed from inputs (the basis of every cushion figure)
	CoverageMonthsTenths  int64 // liquid ÷ essential month, in tenths of a month
	CoverageTone          Tone
	FundMonths            int   // the horizon the target below is sized to
	FundTargetMinor       int64 // FundMonths × essential month
	FundGapMinor          int64 // target − liquid; positive = short, negative = past it
	// RunwayAfterDebtTenths is liquid ÷ (average spending + required debt
	// minimums), in tenths of a month — how long the cash lasts if income
	// stopped but the bills and minimums kept coming. -1 when that burn is zero.
	RunwayAfterDebtTenths int64
	RunwayTone            Tone

	// ── Debt & credit ──
	HasDebts               bool
	TotalDebtMinor         int64 // Σ balances (positive)
	ExMortgageMinor        int64 // Σ balances excluding mortgages
	HasMortgage            bool
	MinPaymentsMinor       int64 // Σ required monthly minimums
	AnnualDebtServiceMinor int64 // minimums × 12
	// PaymentShareOfIncomePct is required minimums as % of monthly income (the
	// minimums-only DTI the health score also uses). Applicable iff HasIncome.
	PaymentShareOfIncomePct int
	PaymentShareTone        Tone
	// WeightedAprPercent is the balance-weighted average APR across all debts
	// (zero-rate balances count — they genuinely dilute the blended cost).
	WeightedAprPercent float64
	WeightedAprTone    Tone
	// RateLeftOut names the debts whose rate is not known.
	RateLeftOut []string
	// InterestDragMonthlyMinor is Σ balance × APR ÷ 12 — the monthly cost of
	// standing still.
	InterestDragMonthlyMinor int64
	// Payoff horizon at minimums only (no extra), avalanche order, over the
	// payoff-included debts. PayoffNeverClears is the honest "minimums alone
	// never clear this" verdict when the simulation can't make progress.
	PayoffApplicable  bool
	PayoffMonths      int
	PayoffNeverClears bool
	PayoffTone        Tone
	// PayoffLeftOut names the debts of the plan that the horizon cannot count,
	// because their rate or their minimum payment is not known.
	PayoffLeftOut []string

	// ── Revolving credit ──
	HasCards           bool
	CardBalanceMinor   int64
	CardLimitMinor     int64
	CardAvailableMinor int64 // limit − balance, floored at 0
	UtilizationPct     int   // balance as % of limit, as carduse gives it; 0 when no limit
	HasUtilization     bool  // a positive limit exists to measure against
	UtilizationTone    Tone
	// CardsNoLimit names the cards that the figures above do not count.
	CardsNoLimit []string
}

// Judgment thresholds. Each is the published target its metric's meter ticks at.
const (
	// SavingsTargetPct is the savings-rate target (20%+, the healthscore target).
	SavingsTargetPct = 20
	// PaymentShareTargetPct is the DTI comfort ceiling (36%, common underwriting).
	PaymentShareTargetPct = 36
	// paymentShareCriticalPct is where the burden turns critical (43%).
	paymentShareCriticalPct = 43
	// UtilizationTargetPct is the utilization ceiling (30%; under 10% is cleanest).
	UtilizationTargetPct = 30
	// utilizationHighPct is where utilization turns critical.
	utilizationHighPct = 60
	// CoverageTargetTenths is the full-cushion coverage target (6.0 months).
	CoverageTargetTenths = 60
	// coverageFloorTenths is the minimum acceptable coverage (3.0 months).
	coverageFloorTenths = 30
	// aprLowPercent / aprHighPercent band the blended borrowing cost.
	aprLowPercent  = 5.0
	aprHighPercent = 10.0
	// defaultFundMonths is the fund horizon used when Inputs.FundMonths is unset.
	defaultFundMonths = 6
	// discretionaryWarnPctOfIncome: a positive-but-thin buffer (under this % of
	// income) reads as a tight month, not a healthy one.
	discretionaryWarnPctOfIncome = 10
)

// Evaluate derives every position metric from the inputs. Deterministic.
// Error marks unavailable arithmetic; new callers should use EvaluateChecked.
func Evaluate(in Inputs) Result {
	r, _ := EvaluateChecked(in)
	return r
}

// EvaluateChecked derives position metrics with checked integer arithmetic.
// On failure it returns only Error; no partial amount can look like a total.
func EvaluateChecked(in Inputs) (Result, error) {
	calc := checkedCalculation{}
	r := Result{
		HasIncome:             in.IncomeMonthlyMinor > 0,
		IncomeMonthlyMinor:    in.IncomeMonthlyMinor,
		ExpenseMonthlyMinor:   in.ExpenseMonthlyMinor,
		LiquidMinor:           in.LiquidMinor,
		EssentialMonthlyMinor: in.EssentialMonthlyMinor,
	}

	// ── Cash flow ──
	r.SurplusMonthlyMinor = calc.sub("monthly surplus", in.IncomeMonthlyMinor, in.ExpenseMonthlyMinor)
	r.SurplusAnnualMinor = calc.mul("annual surplus", r.SurplusMonthlyMinor, 12)
	r.SurplusTone = signTone(r.SurplusMonthlyMinor)
	if r.HasIncome {
		rate := calc.ratio("savings rate", r.SurplusMonthlyMinor, 100, in.IncomeMonthlyMinor, money.RoundTowardZero)
		r.SavingsRatePct = int(min(max(rate, -100), 100))
		switch {
		case r.SavingsRatePct >= SavingsTargetPct:
			r.SavingsTone = ToneUp
		case r.SavingsRatePct > 0:
			r.SavingsTone = ToneWarn
		default:
			r.SavingsTone = ToneDown
		}
	}

	// ── Debts ──
	var minPayments, total, rated, exMortgage, drag int64
	var weighted float64
	var payoffDebts []payoff.Debt
	for _, d := range in.Debts {
		bal := max(d.BalanceMinor, 0)
		total = calc.add("debt balances", total, bal)
		if d.IsMortgage {
			r.HasMortgage = true
		} else {
			exMortgage = calc.add("debt excluding mortgage", exMortgage, bal)
		}
		if d.MinPaymentMinor > 0 {
			minPayments = calc.add("minimum payments", minPayments, d.MinPaymentMinor)
		}
		if d.AprPercent > 0 && bal > 0 {
			weighted += float64(bal) * d.AprPercent
			interest := calc.roundedInterest(float64(bal) * d.AprPercent / 1200.0)
			drag = calc.add("monthly interest", drag, interest)
		}
		if bal > 0 && d.RateUnknown {
			r.RateLeftOut = append(r.RateLeftOut, d.Name)
		} else {
			rated = calc.add("debt balances with a rate", rated, bal)
		}
		switch {
		case !d.InPayoff || bal == 0:
		case d.RateUnknown || d.MinPaymentMinor <= 0:
			r.PayoffLeftOut = append(r.PayoffLeftOut, d.Name)
		default:
			payoffDebts = append(payoffDebts, payoff.Debt{
				Name: d.Name, Balance: bal, AprPercent: d.AprPercent, MinPayment: d.MinPaymentMinor,
			})
		}
	}
	r.HasDebts = total > 0
	r.TotalDebtMinor = total
	r.ExMortgageMinor = exMortgage
	r.MinPaymentsMinor = minPayments
	r.AnnualDebtServiceMinor = calc.mul("annual debt service", minPayments, 12)
	r.InterestDragMonthlyMinor = drag
	if rated > 0 {
		r.WeightedAprPercent = weighted / float64(rated)
		switch {
		case r.WeightedAprPercent < aprLowPercent:
			r.WeightedAprTone = ToneUp
		case r.WeightedAprPercent < aprHighPercent:
			r.WeightedAprTone = ToneWarn
		default:
			r.WeightedAprTone = ToneDown
		}
	}
	if r.HasIncome && r.HasDebts {
		r.PaymentShareOfIncomePct = calc.integer("payment share", calc.ratio("payment share", minPayments, 100, in.IncomeMonthlyMinor, money.RoundTowardZero))
		switch {
		case r.PaymentShareOfIncomePct < PaymentShareTargetPct:
			r.PaymentShareTone = ToneUp
		case r.PaymentShareOfIncomePct < paymentShareCriticalPct:
			r.PaymentShareTone = ToneWarn
		default:
			r.PaymentShareTone = ToneDown
		}
	}
	if len(payoffDebts) > 0 {
		if calc.err != nil {
			return failedCalculation(calc.err)
		}
		plan, ok, err := payoff.BuildPlanChecked(payoffDebts, 0, payoff.Avalanche)
		if err != nil {
			return failedCalculation(err)
		}
		r.PayoffApplicable = true
		if !ok {
			r.PayoffNeverClears = true
			r.PayoffTone = ToneDown
		} else {
			r.PayoffMonths = plan.Months
			switch {
			case plan.Months <= 24:
				r.PayoffTone = ToneUp
			case plan.Months <= 60:
				r.PayoffTone = ToneWarn
			default:
				r.PayoffTone = ToneDown
			}
		}
	}

	// Discretionary: what the month leaves after spending AND required minimums,
	// so it reconciles with the surplus row (discretionary = surplus − minimums).
	// Toned against income, not just sign — a technically-positive sliver is a
	// tight month, not a healthy one.
	r.DiscretionaryMinor = calc.sub("discretionary cash", r.SurplusMonthlyMinor, minPayments)
	switch {
	case r.DiscretionaryMinor < 0:
		r.DiscretionaryTone = ToneDown
	case r.HasIncome && r.DiscretionaryMinor < calc.ratio("discretionary warning threshold", in.IncomeMonthlyMinor, int64(discretionaryWarnPctOfIncome), 100, money.RoundAwayFromZero):
		r.DiscretionaryTone = ToneWarn
	default:
		r.DiscretionaryTone = ToneUp
	}

	// ── Cushion ──
	r.FundMonths = in.FundMonths
	if r.FundMonths < 1 || r.FundMonths > 24 {
		r.FundMonths = defaultFundMonths
	}
	if in.EssentialMonthlyMinor > 0 {
		r.HasCushion = true
		r.CoverageMonthsTenths = calc.tenths(in.LiquidMinor, in.EssentialMonthlyMinor)
		switch {
		case r.CoverageMonthsTenths >= CoverageTargetTenths:
			r.CoverageTone = ToneUp
		case r.CoverageMonthsTenths >= coverageFloorTenths:
			r.CoverageTone = ToneWarn
		default:
			r.CoverageTone = ToneDown
		}
		r.FundTargetMinor = calc.mul("emergency fund target", in.EssentialMonthlyMinor, int64(r.FundMonths))
		r.FundGapMinor = calc.sub("emergency fund gap", r.FundTargetMinor, in.LiquidMinor)
	}
	if burn := calc.add("monthly burn", in.ExpenseMonthlyMinor, minPayments); burn > 0 {
		r.RunwayAfterDebtTenths = calc.tenths(in.LiquidMinor, burn)
		switch {
		case r.RunwayAfterDebtTenths >= CoverageTargetTenths:
			r.RunwayTone = ToneUp
		case r.RunwayAfterDebtTenths >= coverageFloorTenths:
			r.RunwayTone = ToneWarn
		default:
			r.RunwayTone = ToneDown
		}
	} else {
		r.RunwayAfterDebtTenths = -1
	}

	// ── Revolving credit ──
	r.HasCards = in.Cards.HasCards
	if in.Cards.HasCards {
		r.CardBalanceMinor = in.Cards.BalanceMinor
		r.CardLimitMinor = in.Cards.LimitMinor
		r.CardsNoLimit = in.Cards.NoLimit
		if avail := calc.sub("available credit", in.Cards.LimitMinor, in.Cards.BalanceMinor); avail > 0 {
			r.CardAvailableMinor = avail
		}
		if in.Cards.LimitMinor > 0 {
			r.HasUtilization = true
			percent, _, err := carduse.Percent(in.Cards.BalanceMinor, in.Cards.LimitMinor)
			calc.take("credit utilization", 0, err)
			r.UtilizationPct = percent
			switch {
			case r.UtilizationPct <= UtilizationTargetPct:
				r.UtilizationTone = ToneUp
			case r.UtilizationPct <= utilizationHighPct:
				r.UtilizationTone = ToneWarn
			default:
				r.UtilizationTone = ToneDown
			}
		}
	}

	if calc.err != nil {
		return failedCalculation(calc.err)
	}
	return r, nil
}

// signTone maps a signed amount to up/down (zero reads as neutral-positive up:
// breaking even is not a problem state).
func signTone(v int64) Tone {
	if v < 0 {
		return ToneDown
	}
	return ToneUp
}
