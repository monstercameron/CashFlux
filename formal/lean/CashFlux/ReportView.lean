/-
SPDX-License-Identifier: MIT

Report-view money arithmetic: bucketed net cash-flow conservation, savings-rate rounding and hero
bar clamping, category/tag/custom-field share and width percentages, top-12 histogram remainder
conservation, budget adherence ten-percent tolerance, and investment return half-even rounding.
Go: internal/reportview (series.go, hero_model.go, rows.go, presentation.go, budgets.go).
-/
import CashFlux.Rounding

namespace CashFlux.ReportView

/-! ### Net cash flow and bucket conservation -/

/-- Net cash flow of a period: income less spending. -/
def netFlow (income expense : Int) : Int := income - expense

/-- Total income across reporting buckets `(income, expense)`. -/
def totalIncome (buckets : List (Int × Int)) : Int := (buckets.map Prod.fst).sum

/-- Total spending across reporting buckets `(income, expense)`. -/
def totalExpense (buckets : List (Int × Int)) : Int := (buckets.map Prod.snd).sum

/-- Per-bucket net flows across reporting buckets. -/
def bucketNets (buckets : List (Int × Int)) : List Int :=
  buckets.map fun b => netFlow b.1 b.2

/-- **Net flow reconciles**: net plus spending equals income, to the cent. -/
theorem netFlow_reconciles (income expense : Int) :
    netFlow income expense + expense = income := by
  unfold netFlow; omega

/-- **Net flow sign**: surplus is non-negative when spending does not exceed income, and strictly
negative when spending exceeds income. -/
theorem netFlow_sign (income expense : Int) :
    (expense ≤ income → 0 ≤ netFlow income expense) ∧
    (income < expense → netFlow income expense < 0) := by
  unfold netFlow
  constructor <;> intro h <;> omega

/-- **Bucketed net-flow conservation**: total income minus total spending across all buckets
equals the sum of the individual bucket net flows. -/
theorem netFlow_conserves (buckets : List (Int × Int)) :
    netFlow (totalIncome buckets) (totalExpense buckets) = (bucketNets buckets).sum := by
  induction buckets with
  | nil => simp [netFlow, totalIncome, totalExpense, bucketNets]
  | cons b rest ih =>
    simp only [netFlow, totalIncome, totalExpense, bucketNets, List.map_cons, List.sum_cons] at ih ⊢
    omega

/-! ### Savings rate and hero bar clamping -/

/-- Whole-percent savings rate rounded half away from zero, matching `ledger.SavingsRate` and
`reports.SavingsRates`. Non-positive income yields `0`. -/
def savingsRate (income expense : Int) : Int :=
  if income ≤ 0 then 0 else CashFlux.round ((income - expense) * 100) income.natAbs

/-- Clamps a whole-percent rate into `[0, 100]`, matching `BuildHeroSummary.KeptRateClamped`. -/
def clampPct (pct : Int) : Int := min (max pct 0) 100

/-- Non-positive income has a zero savings rate. -/
theorem savingsRate_nonpos_income (income expense : Int) (h : income ≤ 0) :
    savingsRate income expense = 0 := by
  unfold savingsRate
  rw [ite_eq_left h]

/-- Zero spending against positive income keeps 100% of income. -/
theorem savingsRate_zero_expense (income : Int) (h : 0 < income) :
    savingsRate income 0 = 100 := by
  unfold savingsRate
  rw [ite_eq_right (by omega)]
  have hcast : (income - 0) * 100 = 100 * (income.natAbs : Int) := by omega
  rw [hcast]
  exact CashFlux.round_exact 100 income.natAbs (by omega)

/-- Spending equal to positive income gives a 0% savings rate. -/
theorem savingsRate_equal (income : Int) (h : 0 < income) :
    savingsRate income income = 0 := by
  unfold savingsRate
  rw [ite_eq_right (by omega)]
  have hzero : (income - income) * 100 = 0 * (income.natAbs : Int) := by omega
  rw [hzero]
  exact CashFlux.round_exact 0 income.natAbs (by omega)

/-- **Savings-rate monotonicity in spending**: higher spending never raises the savings rate. -/
theorem savingsRate_mono_expense (income e1 e2 : Int) (h : e1 ≤ e2) :
    savingsRate income e2 ≤ savingsRate income e1 := by
  unfold savingsRate
  by_cases hi : income ≤ 0
  · rw [ite_eq_left hi, ite_eq_left hi]; omega
  · rw [ite_eq_right hi, ite_eq_right hi]
    exact CashFlux.round_mono income.natAbs (by omega)

/-- **Savings-rate bounds when saving**: with `0 ≤ expense ≤ income` and `0 < income`, the rate
lies in `[0, 100]`. -/
theorem savingsRate_bounds_saved (income expense : Int)
    (hi : 0 < income) (he0 : 0 ≤ expense) (hei : expense ≤ income) :
    0 ≤ savingsRate income expense ∧ savingsRate income expense ≤ 100 := by
  have hlo := savingsRate_mono_expense income expense income hei
  have hhi := savingsRate_mono_expense income 0 expense he0
  rw [savingsRate_equal income hi] at hlo
  rw [savingsRate_zero_expense income hi] at hhi
  exact ⟨hlo, hhi⟩

/-- **Savings-rate sign when overspending**: spending at least income never gives a positive
savings rate. -/
theorem savingsRate_nonpos_overspent (income expense : Int)
    (hi : 0 < income) (hover : income ≤ expense) :
    savingsRate income expense ≤ 0 := by
  have h := savingsRate_mono_expense income income expense hover
  rw [savingsRate_equal income hi] at h
  exact h

/-- **Savings-rate rounding accuracy**: within half a percentage point of the exact ratio. -/
theorem savingsRate_accurate (income expense : Int) (hi : 0 < income) :
    2 * (savingsRate income expense * income - (income - expense) * 100) ≤ income ∧
    -income ≤ 2 * (savingsRate income expense * income - (income - expense) * 100) := by
  unfold savingsRate
  rw [ite_eq_right (by omega)]
  have hacc := CashFlux.round_accurate ((income - expense) * 100) income.natAbs (by omega)
  have hnat : (income.natAbs : Int) = income := by omega
  rw [hnat] at hacc
  exact hacc

/-- Clamped hero savings rate always lies in `[0, 100]`. -/
theorem clampPct_bounds (pct : Int) : 0 ≤ clampPct pct ∧ clampPct pct ≤ 100 := by
  unfold clampPct; omega

/-- Clamping leaves rates already in `[0, 100]` unchanged. -/
theorem clampPct_id (pct : Int) (hlo : 0 ≤ pct) (hhi : pct ≤ 100) : clampPct pct = pct := by
  unfold clampPct; omega

/-- Clamping maps any overspent savings rate to `0` on the hero progress bar. -/
theorem clampPct_overspent (income expense : Int) (hi : 0 < income) (hover : income ≤ expense) :
    clampPct (savingsRate income expense) = 0 := by
  have h := savingsRate_nonpos_overspent income expense hi hover
  unfold clampPct; omega

/-- Clamping preserves order. -/
theorem clampPct_mono (a b : Int) (h : a ≤ b) : clampPct a ≤ clampPct b := by
  unfold clampPct; omega

/-! ### Share, bar width, and period-change percentages -/

/-- Integer quotient truncated toward zero for positive divisor `d`, matching `money.MulDiv` with
`RoundTowardZero`. -/
def truncDiv (n : Int) (d : Nat) : Int :=
  if n < 0 then -((n.natAbs / d : Nat) : Int) else ((n.natAbs / d : Nat) : Int)

/-- Whole-percent share or bar width truncated toward zero, matching `reportRatio` in
`internal/reportview/rows.go`. Returns `0` when `total ≤ 0`. -/
def reportRatio (amount total : Int) : Int :=
  if total ≤ 0 then 0 else truncDiv (amount * 100) total.natAbs

/-- Histogram bar width with a 1% visible floor, matching `CategoryRow.HistogramPercent` and
`TagRow.WidthPercent`. -/
def histogramWidth (amount maxAmt : Int) : Int :=
  max (reportRatio amount maxAmt) 1

/-- Whole-percent period-over-period change for a tag with positive prior spend, truncated toward
zero, matching `BuildTagRows`. Returns `0` when `prior ≤ 0`. -/
def tagDeltaPercent (amount prior : Int) : Int :=
  if prior ≤ 0 then 0 else truncDiv ((amount - prior) * 100) prior.natAbs

theorem truncDiv_mono {a b : Int} (d : Nat) (h : a ≤ b) : truncDiv a d ≤ truncDiv b d := by
  unfold truncDiv
  split <;> split
  · have : b.natAbs / d ≤ a.natAbs / d := Nat.div_le_div_right (by omega)
    omega
  · exact Int.le_trans (Int.neg_nonpos_of_nonneg (Int.natCast_nonneg _)) (Int.natCast_nonneg _)
  · omega
  · have : a.natAbs / d ≤ b.natAbs / d := Nat.div_le_div_right (by omega)
    omega

theorem truncDiv_exact (q : Int) (d : Nat) (hd : 0 < d) :
    truncDiv (q * (d : Int)) d = q := by
  have habs : (q * (d : Int)).natAbs = q.natAbs * d := by
    rw [Int.natAbs_mul, Int.natAbs_natCast]
  have hdiv : q.natAbs * d / d = q.natAbs := by
    have h := Nat.add_mul_div_right 0 q.natAbs hd
    rw [Nat.zero_add, Nat.div_eq_of_lt hd, Nat.zero_add] at h
    exact h
  unfold truncDiv
  rw [habs, hdiv]
  by_cases hq : q < 0
  · have hpos : 0 < (-q) * (d : Int) := Int.mul_pos (by omega) (by omega)
    rw [Int.neg_mul] at hpos
    rw [ite_eq_left (by omega)]
    omega
  · have hnonneg : 0 ≤ q * (d : Int) := Int.mul_nonneg (by omega) (by omega)
    rw [ite_eq_right (by omega)]
    omega

theorem reportRatio_nonpos_total (amount total : Int) (h : total ≤ 0) :
    reportRatio amount total = 0 := by
  unfold reportRatio
  rw [ite_eq_left h]

theorem reportRatio_zero (total : Int) : reportRatio 0 total = 0 := by
  unfold reportRatio
  by_cases h : total ≤ 0
  · rw [ite_eq_left h]
  · rw [ite_eq_right h]
    have hz : (0 : Int) * 100 = 0 * (total.natAbs : Int) := by omega
    rw [hz]
    exact truncDiv_exact 0 total.natAbs (by omega)

theorem reportRatio_self (total : Int) (h : 0 < total) : reportRatio total total = 100 := by
  unfold reportRatio
  rw [ite_eq_right (by omega)]
  have hcast : total * 100 = 100 * (total.natAbs : Int) := by omega
  rw [hcast]
  exact truncDiv_exact 100 total.natAbs (by omega)

/-- **Share monotonicity**: a larger amount never produces a smaller share or bar width. -/
theorem reportRatio_mono (a b total : Int) (h : a ≤ b) :
    reportRatio a total ≤ reportRatio b total := by
  unfold reportRatio
  by_cases ht : total ≤ 0
  · rw [ite_eq_left ht, ite_eq_left ht]; omega
  · rw [ite_eq_right ht, ite_eq_right ht]
    exact truncDiv_mono total.natAbs (by omega)

theorem reportRatio_nonneg (amount total : Int) (ha : 0 ≤ amount) :
    0 ≤ reportRatio amount total := by
  have h := reportRatio_mono 0 amount total ha
  rw [reportRatio_zero] at h
  exact h

theorem reportRatio_le_100 (amount total : Int) (hle : amount ≤ total) :
    reportRatio amount total ≤ 100 := by
  by_cases ht : total ≤ 0
  · rw [reportRatio_nonpos_total amount total ht]; omega
  · have h := reportRatio_mono amount total total hle
    rw [reportRatio_self total (by omega)] at h
    exact h

/-- **Exact truncation bounds**: for non-negative `amount` and positive `total`, `reportRatio` is
the exact floor of `100 * amount / total`. -/
theorem reportRatio_bounds (amount total : Int) (ha : 0 ≤ amount) (ht : 0 < total) :
    reportRatio amount total * total ≤ amount * 100 ∧
    amount * 100 < (reportRatio amount total + 1) * total := by
  unfold reportRatio truncDiv
  rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  have hdm := Nat.div_add_mod (amount * 100).natAbs total.natAbs
  have hlt := Nat.mod_lt (amount * 100).natAbs (show 0 < total.natAbs by omega)
  have hna : ((amount * 100).natAbs : Int) = amount * 100 := by omega
  have hnt : (total.natAbs : Int) = total := by omega
  have hmul : (((amount * 100).natAbs / total.natAbs : Nat) : Int) * total
      = ((total.natAbs * ((amount * 100).natAbs / total.natAbs) : Nat) : Int) := by
    rw [Int.natCast_mul, hnt, Int.mul_comm]
  rw [Int.add_mul, Int.one_mul, hmul]
  constructor <;> omega

theorem reportRatio_sum_mul_le (xs : List Int) (total : Int)
    (hxs : ∀ x ∈ xs, 0 ≤ x) (ht : 0 < total) :
    (xs.map fun x => reportRatio x total).sum * total ≤ xs.sum * 100 := by
  induction xs with
  | nil => simp
  | cons x rest ih =>
    have hx := hxs x List.mem_cons_self
    have hrest := ih (fun y hy => hxs y (List.mem_cons_of_mem _ hy))
    have hb := (reportRatio_bounds x total hx ht).1
    simp only [List.map_cons, List.sum_cons]
    rw [Int.add_mul, Int.add_mul]
    omega

/-- **Share sum bound**: for non-negative category, merchant, or tag amounts whose sum does not
exceed `total`, the sum of their truncated whole-percent shares never exceeds `100`. -/
theorem reportRatio_sum_le_100 (xs : List Int) (total : Int)
    (hxs : ∀ x ∈ xs, 0 ≤ x) (ht : 0 < total) (hsum : xs.sum ≤ total) :
    (xs.map fun x => reportRatio x total).sum ≤ 100 := by
  have hmul := reportRatio_sum_mul_le xs total hxs ht
  have hlt : (xs.map fun x => reportRatio x total).sum * total < 101 * total := by omega
  have h := Int.lt_of_mul_lt_mul_right hlt (by omega)
  omega

/-- **Histogram bar width bounds**: for any amount up to `maxAmt`, the display bar width lies in
`[1, 100]`. -/
theorem histogramWidth_bounds (amount maxAmt : Int) (hle : amount ≤ maxAmt) :
    1 ≤ histogramWidth amount maxAmt ∧ histogramWidth amount maxAmt ≤ 100 := by
  have h := reportRatio_le_100 amount maxAmt hle
  unfold histogramWidth
  omega

theorem tagDeltaPercent_nonpos_prior (amount prior : Int) (h : prior ≤ 0) :
    tagDeltaPercent amount prior = 0 := by
  unfold tagDeltaPercent
  rw [ite_eq_left h]

theorem tagDeltaPercent_same (prior : Int) (h : 0 < prior) :
    tagDeltaPercent prior prior = 0 := by
  unfold tagDeltaPercent
  rw [ite_eq_right (by omega)]
  have hz : (prior - prior) * 100 = 0 * (prior.natAbs : Int) := by omega
  rw [hz]
  exact truncDiv_exact 0 prior.natAbs (by omega)

theorem tagDeltaPercent_zero (prior : Int) (h : 0 < prior) :
    tagDeltaPercent 0 prior = -100 := by
  unfold tagDeltaPercent
  rw [ite_eq_right (by omega)]
  have hcast : (0 - prior) * 100 = (-100) * (prior.natAbs : Int) := by omega
  rw [hcast]
  exact truncDiv_exact (-100) prior.natAbs (by omega)

theorem tagDeltaPercent_double (prior : Int) (h : 0 < prior) :
    tagDeltaPercent (2 * prior) prior = 100 := by
  unfold tagDeltaPercent
  rw [ite_eq_right (by omega)]
  have hcast : (2 * prior - prior) * 100 = 100 * (prior.natAbs : Int) := by omega
  rw [hcast]
  exact truncDiv_exact 100 prior.natAbs (by omega)

theorem tagDeltaPercent_mono (a b prior : Int) (h : a ≤ b) :
    tagDeltaPercent a prior ≤ tagDeltaPercent b prior := by
  unfold tagDeltaPercent
  by_cases hp : prior ≤ 0
  · rw [ite_eq_left hp, ite_eq_left hp]; omega
  · rw [ite_eq_right hp, ite_eq_right hp]
    exact truncDiv_mono prior.natAbs (by omega)

/-! ### Category histogram top-12 and remainder conservation -/

/-- Largest non-negative amount in a list (or `0` when empty), matching `CategoryReview.MaxMinor`. -/
def maxList (xs : List Int) : Int := xs.foldl max 0

/-- Positive category amounts that enter the histogram or its collapsed remainder. -/
def positiveAmounts (xs : List Int) : List Int := xs.filter fun x => decide (0 < x)

/-- Splits a list into its first `n` elements and the remaining tail. -/
def splitFirst : Nat → List Int → List Int × List Int
  | 0, l => ([], l)
  | _ + 1, [] => ([], [])
  | n + 1, x :: rest =>
    let p := splitFirst n rest
    (x :: p.1, p.2)

/-- First 12 positive category rows shown directly in the histogram (`BuildCategoryReviewCompleted`). -/
def histogramTop (xs : List Int) : List Int := (splitFirst 12 (positiveAmounts xs)).1

/-- Collapsed remainder sum beyond the first 12 positive category rows (`CategoryReview.RestMinor`). -/
def histogramRest (xs : List Int) : Int := (splitFirst 12 (positiveAmounts xs)).2.sum

theorem splitFirst_sum : ∀ (n : Nat) (l : List Int),
    (splitFirst n l).1.sum + (splitFirst n l).2.sum = l.sum
  | 0, _ => by simp [splitFirst]
  | _ + 1, [] => by simp [splitFirst]
  | n + 1, x :: rest => by
    have ih := splitFirst_sum n rest
    simp only [splitFirst, List.sum_cons]
    omega

theorem splitFirst_length : ∀ (n : Nat) (l : List Int),
    (splitFirst n l).1.length ≤ n
  | 0, _ => by simp [splitFirst]
  | _ + 1, [] => by simp [splitFirst]
  | n + 1, _ :: rest => by
    have ih := splitFirst_length n rest
    simp only [splitFirst, List.length_cons]
    omega

theorem splitFirst_rest_empty : ∀ (n : Nat) (l : List Int),
    l.length ≤ n → (splitFirst n l).2 = []
  | 0, [], _ => rfl
  | 0, _ :: _, h => by simp at h
  | _ + 1, [], _ => rfl
  | n + 1, _ :: rest, h => by
    simp only [List.length_cons] at h
    exact splitFirst_rest_empty n rest (by omega)

/-- **Histogram remainder conservation**: the top-12 bars plus the collapsed remainder equal the
total of all positive category amounts, to the cent. -/
theorem category_histogram_conserves (xs : List Int) :
    (histogramTop xs).sum + histogramRest xs = (positiveAmounts xs).sum :=
  splitFirst_sum 12 (positiveAmounts xs)

/-- At most 12 rows are shown directly in the histogram. -/
theorem category_histogram_length (xs : List Int) : (histogramTop xs).length ≤ 12 :=
  splitFirst_length 12 (positiveAmounts xs)

/-- When at most 12 positive categories exist, the collapsed remainder is zero. -/
theorem category_rest_zero_when_le_12 (xs : List Int) (h : (positiveAmounts xs).length ≤ 12) :
    histogramRest xs = 0 := by
  unfold histogramRest
  rw [splitFirst_rest_empty 12 (positiveAmounts xs) h]
  rfl

/-! ### Custom-field unvalued dominance and conservation -/

/-- Grand total of custom-field rows `(isUnvalued, amount)`. -/
def cfTotal (rows : List (Bool × Int)) : Int := (rows.map Prod.snd).sum

/-- Total spent on unvalued (`Value == ""`) custom-field rows. -/
def cfNoValue (rows : List (Bool × Int)) : Int := ((rows.filter fun r => r.1).map Prod.snd).sum

/-- Total spent on valued (`Value != ""`) custom-field rows. -/
def cfValued (rows : List (Bool × Int)) : Int := ((rows.filter fun r => !r.1).map Prod.snd).sum

/-- Whether the unvalued bucket is dominant (at least 70% of total while valued rows exist),
matching `BuildCustomFieldReview.DominantUnvalued`. -/
def cfDominant (rows : List (Bool × Int)) : Bool :=
  rows.any (fun r => !r.1) && decide (70 ≤ reportRatio (cfNoValue rows) (cfTotal rows))

/-- **Custom-field conservation**: unvalued plus valued spending equals grand total, to the cent. -/
theorem customField_conserves (rows : List (Bool × Int)) :
    cfNoValue rows + cfValued rows = cfTotal rows := by
  induction rows with
  | nil => simp [cfNoValue, cfValued, cfTotal]
  | cons r rest ih =>
    obtain ⟨u, amt⟩ := r
    unfold cfNoValue cfValued cfTotal at ih ⊢
    cases u <;> simp <;> omega

theorem cfNoValue_nonneg (rows : List (Bool × Int)) (h : ∀ r ∈ rows, 0 ≤ r.2) :
    0 ≤ cfNoValue rows := by
  induction rows with
  | nil => simp [cfNoValue]
  | cons r rest ih =>
    obtain ⟨u, amt⟩ := r
    have hr : 0 ≤ amt := h (u, amt) List.mem_cons_self
    have hrest := ih (fun x hx => h x (List.mem_cons_of_mem _ hx))
    unfold cfNoValue at hrest ⊢
    cases u <;> simp <;> omega

theorem cfValued_nonneg (rows : List (Bool × Int)) (h : ∀ r ∈ rows, 0 ≤ r.2) :
    0 ≤ cfValued rows := by
  induction rows with
  | nil => simp [cfValued]
  | cons r rest ih =>
    obtain ⟨u, amt⟩ := r
    have hr : 0 ≤ amt := h (u, amt) List.mem_cons_self
    have hrest := ih (fun x hx => h x (List.mem_cons_of_mem _ hx))
    unfold cfValued at hrest ⊢
    cases u <;> simp <;> omega

/-- **Unvalued share bounds**: when every custom-field row is non-negative, the unvalued share
always lies in `[0, 100]`. -/
theorem customField_noValue_share_bounds (rows : List (Bool × Int)) (h : ∀ r ∈ rows, 0 ≤ r.2) :
    0 ≤ reportRatio (cfNoValue rows) (cfTotal rows) ∧
    reportRatio (cfNoValue rows) (cfTotal rows) ≤ 100 := by
  have h1 := cfNoValue_nonneg rows h
  have h2 := cfValued_nonneg rows h
  have hsum := customField_conserves rows
  exact ⟨reportRatio_nonneg _ _ h1, reportRatio_le_100 _ _ (by omega)⟩

/-! ### Budget adherence ten-percent tolerance and annual progress -/

/-- Published ten-percent adherence state for a report budget cell (`budgets.go`). -/
inductive Adherence where
  | quiet
  | within
  | near
  | over
  deriving DecidableEq, Repr

/-- Classifies spending against a positive cap using the report's 10% tolerance, matching
`adherenceState` in `internal/reportview/budgets.go`. -/
def adherence (spent limit : Int) : Adherence :=
  if spent = 0 then .quiet
  else if spent ≤ limit then .within
  else if spent - limit ≤ limit / 10 then .near
  else .over

/-- Excess spending above a budget limit, or `0` when within limit (`BudgetAdherenceRow.AnnualOver`). -/
def annualOver (spent limit : Int) : Int :=
  if limit < spent then spent - limit else 0

/-- Clamped whole-percent `[0, 100]` progress against a positive limit (`annualPercent`). -/
def annualPercent (spent limit : Int) : Int :=
  if limit ≤ 0 ∨ spent ≤ 0 then 0
  else if limit ≤ spent then 100
  else reportRatio spent limit

theorem adherence_quiet (limit : Int) : adherence 0 limit = .quiet := by
  unfold adherence
  rw [ite_eq_left rfl]

theorem adherence_within (spent limit : Int) (hne : spent ≠ 0) (hle : spent ≤ limit) :
    adherence spent limit = .within := by
  unfold adherence
  rw [ite_eq_right hne, ite_eq_left hle]

/-- **Exact ten-percent tolerance**: for any positive cap and spending above it, `near` holds iff
the excess is at most 10% of the cap (`10 * (spent - limit) ≤ limit`), and `over` holds iff it
strictly exceeds 10%. -/
theorem adherence_exact_ten_percent (spent limit : Int) (hl : 0 < limit) (hover : limit < spent) :
    (adherence spent limit = .near ↔ 10 * (spent - limit) ≤ limit) ∧
    (adherence spent limit = .over ↔ limit < 10 * (spent - limit)) := by
  unfold adherence
  rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  have hiff : spent - limit ≤ limit / 10 ↔ 10 * (spent - limit) ≤ limit := by omega
  by_cases h : spent - limit ≤ limit / 10
  · rw [ite_eq_left h]
    have h10 : 10 * (spent - limit) ≤ limit := hiff.mp h
    constructor
    · constructor <;> intro _ <;> first | exact h10 | rfl
    · constructor
      · intro hc; cases hc
      · intro hc; omega
  · rw [ite_eq_right h]
    have h10 : limit < 10 * (spent - limit) := by
      have : ¬ 10 * (spent - limit) ≤ limit := fun c => h (hiff.mpr c)
      omega
    constructor
    · constructor
      · intro hc; cases hc
      · intro hc; omega
    · constructor <;> intro _ <;> first | exact h10 | rfl

theorem annualOver_nonneg (spent limit : Int) : 0 ≤ annualOver spent limit := by
  unfold annualOver; split <;> omega

/-- **Overspend conservation**: whenever spending exceeds the cap, cap plus overspend equals
spending. -/
theorem annualOver_conserves (spent limit : Int) (h : limit ≤ spent) :
    limit + annualOver spent limit = spent := by
  unfold annualOver; split <;> omega

/-- **Annual progress bounds**: `annualPercent` always lies in `[0, 100]`. -/
theorem annualPercent_bounds (spent limit : Int) :
    0 ≤ annualPercent spent limit ∧ annualPercent spent limit ≤ 100 := by
  unfold annualPercent
  split
  · omega
  · split
    · omega
    · rename_i h1 h2
      have hlo := reportRatio_nonneg spent limit (by omega)
      have hhi := reportRatio_le_100 spent limit (by omega)
      exact ⟨hlo, hhi⟩

/-- **Annual progress equivalence**: for any positive cap, clamping before scaling matches clamping
`reportRatio spent limit` to `[0, 100]` without any intermediate overflow. -/
theorem annualPercent_eq_clamped (spent limit : Int) (hl : 0 < limit) :
    annualPercent spent limit = clampPct (reportRatio spent limit) := by
  unfold annualPercent clampPct
  by_cases hs0 : spent ≤ 0
  · rw [ite_eq_left (Or.inr hs0)]
    have hle := reportRatio_mono spent 0 limit hs0
    rw [reportRatio_zero] at hle
    omega
  · rw [ite_eq_right (by omega)]
    by_cases hge : limit ≤ spent
    · rw [ite_eq_left hge]
      have hge100 := reportRatio_mono limit spent limit hge
      rw [reportRatio_self limit hl] at hge100
      omega
    · rw [ite_eq_right hge]
      have hlo := reportRatio_nonneg spent limit (by omega)
      have hhi := reportRatio_le_100 spent limit (by omega)
      omega

/-- **Annual progress monotonicity**: higher spending never lowers the annual progress bar. -/
theorem annualPercent_mono (s1 s2 limit : Int) (hl : 0 < limit) (h : s1 ≤ s2) :
    annualPercent s1 limit ≤ annualPercent s2 limit := by
  rw [annualPercent_eq_clamped s1 limit hl, annualPercent_eq_clamped s2 limit hl]
  exact clampPct_mono _ _ (reportRatio_mono s1 s2 limit h)

/-! ### Investment return half-even tenths of a percent -/

/-- Non-negative half-to-even rounding of `n / d`, matching `money.RoundHalfEven`. -/
def roundHalfEvenNat (n d : Nat) : Nat :=
  let q := n / d
  let r := n % d
  if d < 2 * r ∨ (2 * r = d ∧ q % 2 = 1) then q + 1 else q

/-- Signed half-to-even rounding of `n / d` for positive divisor `d`. -/
def roundHalfEven (n : Int) (d : Nat) : Int :=
  if n < 0 then -(roundHalfEvenNat n.natAbs d : Int) else (roundHalfEvenNat n.natAbs d : Int)

/-- Portfolio total return in tenths of a percent, rounded half to even, matching
`BuildInvestmentReview.TotalReturnTenthsPct`. Returns `0` when `invested ≤ 0`. -/
def investReturnTenths (gain invested : Int) : Int :=
  if invested ≤ 0 then 0 else roundHalfEven (gain * 1000) invested.natAbs

theorem roundHalfEvenNat_bounds (n d : Nat) (hd : 0 < d) :
    2 * d * roundHalfEvenNat n d ≤ 2 * n + d ∧
    2 * n ≤ 2 * d * roundHalfEvenNat n d + d := by
  have hdm := Nat.div_add_mod n d
  have hlt := Nat.mod_lt n hd
  unfold roundHalfEvenNat
  dsimp only
  split
  · rename_i hinc
    rw [Nat.mul_add, Nat.mul_one, Nat.mul_assoc]
    omega
  · rename_i hno
    rw [Nat.mul_assoc]
    omega

theorem roundHalfEven_accurate (n : Int) (d : Nat) (hd : 0 < d) :
    2 * (roundHalfEven n d * (d : Int) - n) ≤ (d : Int) ∧
    -(d : Int) ≤ 2 * (roundHalfEven n d * (d : Int) - n) := by
  obtain ⟨h1, h2⟩ := roundHalfEvenNat_bounds n.natAbs d hd
  have e : 2 * d * roundHalfEvenNat n.natAbs d = 2 * (roundHalfEvenNat n.natAbs d * d) := by
    rw [Nat.mul_assoc, Nat.mul_comm d]
  rw [e] at h1 h2
  unfold roundHalfEven
  split
  · have hn : (n.natAbs : Int) = -n := by omega
    have c : (-(roundHalfEvenNat n.natAbs d : Int)) * (d : Int)
        = -((roundHalfEvenNat n.natAbs d * d : Nat) : Int) := by
      rw [Int.neg_mul, Int.natCast_mul]
    rw [c]
    constructor <;> omega
  · have hn : (n.natAbs : Int) = n := by omega
    have c : (roundHalfEvenNat n.natAbs d : Int) * (d : Int)
        = ((roundHalfEvenNat n.natAbs d * d : Nat) : Int) := by
      rw [Int.natCast_mul]
    rw [c]
    constructor <;> omega

theorem roundHalfEven_exact (q : Int) (d : Nat) (hd : 0 < d) :
    roundHalfEven (q * (d : Int)) d = q := by
  obtain ⟨h1, h2⟩ := roundHalfEven_accurate (q * (d : Int)) d hd
  have key : (roundHalfEven (q * (d : Int)) d - q) * (d : Int)
      = roundHalfEven (q * (d : Int)) d * (d : Int) - q * (d : Int) := Int.sub_mul ..
  have hi : (roundHalfEven (q * (d : Int)) d - q) * (d : Int) < 1 * (d : Int) := by omega
  have lo : (-1) * (d : Int) < (roundHalfEven (q * (d : Int)) d - q) * (d : Int) := by omega
  have a := Int.lt_of_mul_lt_mul_right hi (by omega)
  have b := Int.lt_of_mul_lt_mul_right lo (by omega)
  omega

theorem roundHalfEven_neg (n : Int) (d : Nat) : roundHalfEven (-n) d = -roundHalfEven n d := by
  have zero : roundHalfEvenNat 0 d = 0 := by
    unfold roundHalfEvenNat
    dsimp only
    have hq : 0 / d = 0 := Nat.zero_div d
    have hr : 0 % d = 0 := Nat.zero_mod d
    rw [hq, hr]
    split <;> omega
  unfold roundHalfEven
  rw [Int.natAbs_neg]
  rcases Int.lt_trichotomy n 0 with h | h | h
  · rw [ite_eq_right (by omega), ite_eq_left h]; omega
  · subst h; simp [zero]
  · rw [ite_eq_left (by omega), ite_eq_right (by omega)]

theorem investReturn_nonpos_invested (gain invested : Int) (h : invested ≤ 0) :
    investReturnTenths gain invested = 0 := by
  unfold investReturnTenths
  rw [ite_eq_left h]

/-- **Investment return symmetry**: opposite gain and loss round to exact opposite tenths of a
percent under half-to-even rounding. -/
theorem investReturn_neg (gain invested : Int) :
    investReturnTenths (-gain) invested = -investReturnTenths gain invested := by
  unfold investReturnTenths
  by_cases hi : invested ≤ 0
  · rw [ite_eq_left hi, ite_eq_left hi]; omega
  · rw [ite_eq_right hi, ite_eq_right hi]
    have hneg : (-gain) * 1000 = -(gain * 1000) := by omega
    rw [hneg]
    exact roundHalfEven_neg (gain * 1000) invested.natAbs

theorem investReturn_zero_gain (invested : Int) :
    investReturnTenths 0 invested = 0 := by
  have h := investReturn_neg 0 invested
  have h0 : -(0 : Int) = 0 := rfl
  rw [h0] at h
  omega

/-- Doubling an investment (`gain = invested`) yields exactly `1000` tenths of a percent (100.0%). -/
theorem investReturn_exact_100 (invested : Int) (hi : 0 < invested) :
    investReturnTenths invested invested = 1000 := by
  unfold investReturnTenths
  rw [ite_eq_right (by omega)]
  have hcast : invested * 1000 = 1000 * (invested.natAbs : Int) := by omega
  rw [hcast]
  exact roundHalfEven_exact 1000 invested.natAbs (by omega)

/-- **Investment return accuracy**: half-even tenths of a percent are within half a tenth of a
percent of the exact return. -/
theorem investReturn_accurate (gain invested : Int) (hi : 0 < invested) :
    2 * (investReturnTenths gain invested * invested - gain * 1000) ≤ invested ∧
    -invested ≤ 2 * (investReturnTenths gain invested * invested - gain * 1000) := by
  unfold investReturnTenths
  rw [ite_eq_right (by omega)]
  have hacc := roundHalfEven_accurate (gain * 1000) invested.natAbs (by omega)
  have hnat : (invested.natAbs : Int) = invested := by omega
  rw [hnat] at hacc
  exact hacc

end CashFlux.ReportView
