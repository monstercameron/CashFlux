/-
SPDX-License-Identifier: MIT

Recurring bill price-increase detection, exact delta conservation, basis-point
threshold monotonicity, annualized cost impact, cross-period budget raises, and
budget impact percentages.
Go: Delta, ExceedsThreshold, YearlyDelta, AnnualImpact, Raise, Preview, and
PreviewChecked in internal/pricecreep.
-/
import CashFlux.Rounding

namespace CashFlux.PriceCreep

/-- Exact per-occurrence price change: `current - previous`. -/
def delta (previous current : Int) : Int := current - previous

/-- Basis-point threshold alert: reports whether `current` exceeds `previous` by
strictly more than `thresholdBps` basis points (`100` = 1%, `0` = any strict
increase). Returns `false` when `previous ≤ 0`, `thresholdBps < 0`, or
`current ≤ previous`. -/
def exceedsThreshold (previous current thresholdBps : Int) : Bool :=
  if previous ≤ 0 ∨ thresholdBps < 0 ∨ current ≤ previous then false
  else decide ((current - previous) * 10000 > previous * thresholdBps)

/-- Annualized cost change for `periodsPerYear` occurrences per year. -/
def yearlyDelta (d : Int) (periodsPerYear : Nat) : Int := d * (periodsPerYear : Int)

/-- Annualized cost impact of a recurring price move from `previous` to `current`. -/
def annualImpact (previous current : Int) (periodsPerYear : Nat) : Int :=
  yearlyDelta (delta previous current) periodsPerYear

/-- Per-budget-period raise when a recurring item moves from `previous` to
`current` at `fromPeriods` occurrences per year against a budget with `toPeriods`
periods per year, rounded once half away from zero. -/
def periodRaise (previous current : Int) (fromPeriods toPeriods : Nat) : Int :=
  CashFlux.round (delta previous current * (fromPeriods : Int)) toPeriods

/-- Whole budget usage percentage `round (100 * n / d)` half away from zero, or
`0` when `d ≤ 0`. -/
def pct (n d : Int) : Int :=
  if d ≤ 0 then 0 else CashFlux.round (n * 100) d.toNat

/-- Budget usage percentage before accepting `deltaMonthly`. -/
def beforePct (spent limit : Int) : Int := pct spent limit

/-- Budget usage percentage after accepting `deltaMonthly`. -/
def afterPct (spent deltaMonthly limit : Int) : Int := pct (spent + deltaMonthly) limit

/-- Suggested new budget limit that absorbs `deltaMonthly`. -/
def suggestedLimit (limit deltaMonthly : Int) : Int := limit + deltaMonthly

/-- Suggested new budget limit returned by `Preview`: `limit + deltaMonthly`
when `limit > 0`, else `0`. -/
def previewSuggestedLimit (limit deltaMonthly : Int) : Int :=
  if limit ≤ 0 then 0 else suggestedLimit limit deltaMonthly

/-! ### Exact delta conservation -/

/-- **Exact delta conservation.** Adding the delta back to `previous` recovers
`current` to the minor unit. -/
theorem delta_conservation (previous current : Int) :
    previous + delta previous current = current := by
  unfold delta; omega

/-- An unchanged price has zero delta. -/
theorem delta_same (price : Int) : delta price price = 0 := by
  unfold delta; omega

/-- Delta is strictly positive if and only if `current` strictly exceeds `previous`. -/
theorem delta_pos_iff (previous current : Int) :
    0 < delta previous current ↔ previous < current := by
  unfold delta; omega

/-- Delta is non-decreasing in the current price. -/
theorem delta_mono_current (previous : Int) {c1 c2 : Int} (h : c1 ≤ c2) :
    delta previous c1 ≤ delta previous c2 := by
  unfold delta; omega

/-! ### Threshold alerts: no false alerts and monotonicity -/

/-- **No false alert when the price did not rise.** An unchanged or lower bill is
never flagged. -/
theorem exceedsThreshold_of_le (previous current thresholdBps : Int) (h : current ≤ previous) :
    exceedsThreshold previous current thresholdBps = false := by
  unfold exceedsThreshold
  rw [ite_eq_left (Or.inr (Or.inr h))]

/-- **Zero-prior safety.** A zero or negative baseline price never triggers an alert. -/
theorem exceedsThreshold_nonpos_previous (previous current thresholdBps : Int)
    (h : previous ≤ 0) :
    exceedsThreshold previous current thresholdBps = false := by
  unfold exceedsThreshold
  rw [ite_eq_left (Or.inl h)]

/-- Negative basis-point thresholds never trigger an alert. -/
theorem exceedsThreshold_neg_bps (previous current thresholdBps : Int)
    (h : thresholdBps < 0) :
    exceedsThreshold previous current thresholdBps = false := by
  unfold exceedsThreshold
  rw [ite_eq_left (Or.inr (Or.inl h))]

/-- Exact characterization of when a price increase triggers an alert. -/
theorem exceedsThreshold_true_iff (previous current thresholdBps : Int) :
    exceedsThreshold previous current thresholdBps = true ↔
      0 < previous ∧ 0 ≤ thresholdBps ∧ previous < current ∧
      (current - previous) * 10000 > previous * thresholdBps := by
  unfold exceedsThreshold
  by_cases hp : previous ≤ 0
  · rw [ite_eq_left (Or.inl hp)]
    constructor
    · intro hf; cases hf
    · intro ⟨hpos, _, _, _⟩; omega
  · by_cases hbps : thresholdBps < 0
    · rw [ite_eq_left (Or.inr (Or.inl hbps))]
      constructor
      · intro hf; cases hf
      · intro ⟨_, hnn, _, _⟩; omega
    · by_cases hle : current ≤ previous
      · rw [ite_eq_left (Or.inr (Or.inr hle))]
        constructor
        · intro hf; cases hf
        · intro ⟨_, _, hlt, _⟩; omega
      · have hnot : ¬(previous ≤ 0 ∨ thresholdBps < 0 ∨ current ≤ previous) :=
          fun hc => hc.elim hp (fun hc2 => hc2.elim hbps hle)
        rw [ite_eq_right hnot]
        simp only [decide_eq_true_eq]
        constructor
        · intro hgt; exact ⟨by omega, by omega, by omega, hgt⟩
        · intro ⟨_, _, _, hgt⟩; exact hgt

/-- **Threshold monotonicity in current price.** If `(previous, current)` triggers
an alert, any higher price `current' ≥ current` also triggers an alert. -/
theorem exceedsThreshold_mono_current (previous current current' thresholdBps : Int)
    (hle : current ≤ current')
    (halert : exceedsThreshold previous current thresholdBps = true) :
    exceedsThreshold previous current' thresholdBps = true := by
  obtain ⟨hp, hbps, hlt, hgt⟩ := (exceedsThreshold_true_iff previous current thresholdBps).mp halert
  have hstep : (current - previous) * 10000 ≤ (current' - previous) * 10000 := by omega
  exact (exceedsThreshold_true_iff previous current' thresholdBps).mpr
    ⟨hp, hbps, by omega, by omega⟩

/-- **Threshold monotonicity in tolerance.** A stricter (smaller) basis-point
threshold triggers whenever a looser threshold triggers. -/
theorem exceedsThreshold_anti_bps (previous current : Int) {bps1 bps2 : Int}
    (hbps1 : 0 ≤ bps1) (hle : bps1 ≤ bps2)
    (halert : exceedsThreshold previous current bps2 = true) :
    exceedsThreshold previous current bps1 = true := by
  obtain ⟨hp, _, hlt, hgt⟩ := (exceedsThreshold_true_iff previous current bps2).mp halert
  have hm : previous * bps1 ≤ previous * bps2 :=
    Int.mul_le_mul_of_nonneg_left hle (by omega)
  exact (exceedsThreshold_true_iff previous current bps1).mpr
    ⟨hp, hbps1, hlt, by omega⟩

/-- At a zero basis-point threshold, any strict price rise over a positive baseline
triggers an alert. -/
theorem exceedsThreshold_zero_bps (previous current : Int) (hp : 0 < previous) :
    exceedsThreshold previous current 0 = true ↔ previous < current := by
  rw [exceedsThreshold_true_iff]
  constructor
  · intro ⟨_, _, hlt, _⟩; exact hlt
  · intro hlt
    refine ⟨hp, by omega, hlt, ?_⟩
    rw [Int.mul_zero]
    omega

/-! ### Exact annual impact scaling -/

/-- **Exact annual impact scaling.** The annualized cost increase equals
`delta * periodsPerYear`. -/
theorem annualImpact_eq (previous current : Int) (periodsPerYear : Nat) :
    annualImpact previous current periodsPerYear = (current - previous) * (periodsPerYear : Int) :=
  rfl

/-- Annual impact is non-negative whenever the price did not drop. -/
theorem annualImpact_nonneg (previous current : Int) (periodsPerYear : Nat)
    (h : previous ≤ current) :
    0 ≤ annualImpact previous current periodsPerYear := by
  unfold annualImpact yearlyDelta delta
  exact Int.mul_nonneg (by omega) (by omega)

/-- For a positive period count per year, annual impact is strictly positive if
and only if `current` strictly exceeds `previous`. -/
theorem annualImpact_pos_iff (previous current : Int) (periodsPerYear : Nat)
    (hp : 0 < periodsPerYear) :
    0 < annualImpact previous current periodsPerYear ↔ previous < current := by
  unfold annualImpact yearlyDelta delta
  constructor
  · intro hpos
    by_cases hle : current ≤ previous
    · have h1 : (current - previous) * (periodsPerYear : Int) ≤ 0 * (periodsPerYear : Int) :=
        Int.mul_le_mul_of_nonneg_right (by omega) (by omega)
      rw [Int.zero_mul] at h1
      omega
    · omega
  · intro hlt
    have h1 : 1 * (periodsPerYear : Int) ≤ (current - previous) * (periodsPerYear : Int) :=
      Int.mul_le_mul_of_nonneg_right (by omega) (by omega)
    rw [Int.one_mul] at h1
    omega

/-- Annual impact is non-decreasing in the current price. -/
theorem annualImpact_mono_current (previous : Int) {c1 c2 : Int} (h : c1 ≤ c2)
    (periodsPerYear : Nat) :
    annualImpact previous c1 periodsPerYear ≤ annualImpact previous c2 periodsPerYear := by
  unfold annualImpact yearlyDelta delta
  exact Int.mul_le_mul_of_nonneg_right (by omega) (by omega)

/-- Monthly, weekly, and yearly bills scale by 12, 52, and 1 respectively. -/
theorem annualImpact_monthly (previous current : Int) :
    annualImpact previous current 12 = (current - previous) * 12 := rfl

theorem annualImpact_weekly (previous current : Int) :
    annualImpact previous current 52 = (current - previous) * 52 := rfl

theorem annualImpact_yearly (previous current : Int) :
    annualImpact previous current 1 = current - previous := by
  unfold annualImpact yearlyDelta delta
  omega

/-! ### Cross-period budget raise -/

/-- **Same-cadence raise preserves exact delta.** When recurring cadence and budget
period occur equally often per year, `periodRaise` equals `delta` with zero drift. -/
theorem periodRaise_same_period (previous current : Int) (periods : Nat) (hp : 0 < periods) :
    periodRaise previous current periods periods = delta previous current :=
  CashFlux.round_exact (delta previous current) periods hp

/-- **Yearly budget raise equals exact annual impact.** Converting to a yearly
budget (`toPeriods = 1`) recovers `annualImpact` with zero rounding drift. -/
theorem periodRaise_yearly (previous current : Int) (fromPeriods : Nat) :
    periodRaise previous current fromPeriods 1 = annualImpact previous current fromPeriods := by
  unfold periodRaise annualImpact yearlyDelta
  have h := CashFlux.round_exact (delta previous current * (fromPeriods : Int)) 1 (by omega)
  have h1 : (delta previous current * (fromPeriods : Int)) * ((1 : Nat) : Int) =
      delta previous current * (fromPeriods : Int) := Int.mul_one _
  rw [h1] at h
  exact h

/-- An unchanged price requires zero budget raise. -/
theorem periodRaise_zero_delta (price : Int) (fromPeriods toPeriods : Nat) (ht : 0 < toPeriods) :
    periodRaise price price fromPeriods toPeriods = 0 := by
  unfold periodRaise delta
  have hp0 : price - price = 0 := by omega
  have hz := CashFlux.round_exact 0 toPeriods ht
  rw [Int.zero_mul] at hz
  rw [hp0, Int.zero_mul]
  exact hz

/-- Period raise is non-decreasing in the current price. -/
theorem periodRaise_mono_current (previous : Int) {c1 c2 : Int} (h : c1 ≤ c2)
    (fromPeriods toPeriods : Nat) :
    periodRaise previous c1 fromPeriods toPeriods ≤ periodRaise previous c2 fromPeriods toPeriods := by
  unfold periodRaise delta
  exact CashFlux.round_mono toPeriods (Int.mul_le_mul_of_nonneg_right (by omega) (by omega))

/-! ### Budget impact preview percentages and suggested limit -/

/-- Zero or negative budget limit yields 0% usage (zero-denominator safety). -/
theorem pct_nonpos_den (n d : Int) (hd : d ≤ 0) : pct n d = 0 := by
  unfold pct
  rw [ite_eq_left hd]

/-- **Exact percentage on integer multiples.** For any positive limit `d` and
integer `k` (including negative `k` from net refunds), `pct (k * d) d = k * 100`. -/
theorem pct_exact (k d : Int) (hd : 0 < d) : pct (k * d) d = k * 100 := by
  unfold pct
  rw [ite_eq_right (by omega)]
  have hcast : (d.toNat : Int) = d := by omega
  have heq : k * d * 100 = (k * 100) * (d.toNat : Int) := by
    rw [hcast, Int.mul_assoc k d 100, Int.mul_comm d 100, ← Int.mul_assoc k 100 d]
  rw [heq]
  exact CashFlux.round_exact (k * 100) d.toNat (by omega)

/-- **Symmetry of budget percentage.** Negating spending negates the rounded
percentage half away from zero. -/
theorem pct_neg (n d : Int) : pct (-n) d = -pct n d := by
  unfold pct
  by_cases hd : d ≤ 0
  · rw [ite_eq_left hd, ite_eq_left hd]; omega
  · rw [ite_eq_right hd, ite_eq_right hd]
    have hmul : (-n) * 100 = -(n * 100) := by omega
    rw [hmul]
    exact CashFlux.round_neg (n * 100) d.toNat

/-- **Rounding accuracy of budget percentage.** For any positive limit `d`, the
rounded percentage is within half a percentage point of the exact ratio. -/
theorem pct_accurate (n d : Int) (hd : 0 < d) :
    2 * (pct n d * d - n * 100) ≤ d ∧ -d ≤ 2 * (pct n d * d - n * 100) := by
  unfold pct
  rw [ite_eq_right (by omega)]
  have hcast : (d.toNat : Int) = d := by omega
  have h := CashFlux.round_accurate (n * 100) d.toNat (by omega)
  rw [hcast] at h
  exact h

/-- Budget percentage is non-decreasing in spending. -/
theorem pct_mono {n1 n2 : Int} (h : n1 ≤ n2) (d : Int) : pct n1 d ≤ pct n2 d := by
  unfold pct
  by_cases hd : d ≤ 0
  · rw [ite_eq_left hd, ite_eq_left hd]; omega
  · rw [ite_eq_right hd, ite_eq_right hd]
    exact CashFlux.round_mono d.toNat (by omega)

/-- **Accepting a price increase never lowers budget usage percentage.** -/
theorem afterPct_ge_beforePct (spent deltaMonthly limit : Int) (hd : 0 ≤ deltaMonthly) :
    beforePct spent limit ≤ afterPct spent deltaMonthly limit := by
  unfold beforePct afterPct
  exact pct_mono (by omega) limit

/-- **Suggested budget limit conservation.** Raising the limit by `deltaMonthly`
preserves the exact difference `suggestedLimit - limit = deltaMonthly`. -/
theorem suggestedLimit_conservation (limit deltaMonthly : Int) :
    suggestedLimit limit deltaMonthly - limit = deltaMonthly := by
  unfold suggestedLimit; omega

theorem previewSuggestedLimit_nonpos_limit (limit deltaMonthly : Int) (hl : limit ≤ 0) :
    previewSuggestedLimit limit deltaMonthly = 0 := by
  unfold previewSuggestedLimit
  rw [ite_eq_left hl]

theorem previewSuggestedLimit_pos (limit deltaMonthly : Int) (hl : 0 < limit) :
    previewSuggestedLimit limit deltaMonthly = limit + deltaMonthly := by
  unfold previewSuggestedLimit suggestedLimit
  rw [ite_eq_right (by omega)]

end CashFlux.PriceCreep
