/-
SPDX-License-Identifier: MIT

Headline totals for the Budgets page: unassigned income, saving-vs-spending partition,
pooled carry-in rate completeness, whole-month scaling conservation (month, quarter, year),
and sub-month rounding bounds.

Go: internal/kernel/budgets/totals.go (unassigned, spending, savings, income),
internal/budgetview/window_plan.go (WindowPlan),
internal/budgetplan/projection.go (ScaleMonthlyIncome).
-/
import CashFlux.Rounding

namespace CashFlux.BudgetsTotals

/-- A money total paired with whether any exchange rate was missing (`kernel.Total`). -/
structure Total where
  amount : Int
  missing : Bool
  deriving DecidableEq, Repr

def Total.complete (t : Total) : Bool := !t.missing

/-- Unassigned income for zero-based ("Plan everything") budgeting.
Returns `none` (Go: `nil`) whenever income categories are gone with zero income, any of the
four totals has a missing exchange rate, or `income + carriedIn ≤ 0`.
Mirrors `unassigned` in `internal/kernel/budgets/totals.go`. -/
def unassigned (income carriedIn planned saved : Total) (incomeCategoriesGone : Bool) : Option Int :=
  if incomeCategoriesGone && income.amount == 0 then none
  else if !income.complete || !carriedIn.complete || !planned.complete || !saved.complete then none
  else
    let free := income.amount + carriedIn.amount
    if free ≤ 0 then none
    else some (free - planned.amount - saved.amount)

/-- **Zero-based conservation.** Whenever `unassigned` is known, every cent of income and
carried-in money is accounted for: `income + carriedIn = planned + saved + unassigned`. -/
theorem unassigned_conserves (income carriedIn planned saved : Total) (gone : Bool) (u : Int)
    (h : unassigned income carriedIn planned saved gone = some u) :
    income.amount + carriedIn.amount = planned.amount + saved.amount + u := by
  unfold unassigned at h
  split at h
  · contradiction
  · split at h
    · contradiction
    · dsimp only at h
      split at h
      · contradiction
      · cases h; omega

/-- **Missing rates never produce a fake zero.** If any of `income`, `carriedIn`, `planned`,
or `saved` has a missing exchange rate, `unassigned` is `none`. -/
theorem unassigned_none_when_incomplete (income carriedIn planned saved : Total) (gone : Bool)
    (h : income.missing = true ∨ carriedIn.missing = true ∨ planned.missing = true ∨ saved.missing = true) :
    unassigned income carriedIn planned saved gone = none := by
  unfold unassigned
  split
  · rfl
  · have hinc : (!income.complete || !carriedIn.complete || !planned.complete || !saved.complete) = true := by
      rcases h with h1 | h2 | h3 | h4
      · simp [Total.complete, h1]
      · simp [Total.complete, h2]
      · simp [Total.complete, h3]
      · simp [Total.complete, h4]
    rw [ite_eq_left hinc]

/-- **No income pool never produces a fake zero.** When `income + carriedIn ≤ 0`, `unassigned`
is `none`. -/
theorem unassigned_none_when_no_pool (income carriedIn planned saved : Total) (gone : Bool)
    (h : income.amount + carriedIn.amount ≤ 0) :
    unassigned income carriedIn planned saved gone = none := by
  unfold unassigned
  split
  · rfl
  · split
    · rfl
    · dsimp only
      rw [ite_eq_left h]

/-- **Deleted income categories leave unassigned unknown when income is zero**, even when
money was carried in. -/
theorem unassigned_none_when_categories_gone (income carriedIn planned saved : Total)
    (h0 : income.amount = 0) :
    unassigned income carriedIn planned saved true = none := by
  unfold unassigned
  simp [h0]

/-- **Exact sign trichotomy.** When `unassigned = some u`, its sign matches the exact
comparison between `planned + saved` and `income + carriedIn`. -/
theorem unassigned_sign_iff (income carriedIn planned saved : Total) (gone : Bool) (u : Int)
    (h : unassigned income carriedIn planned saved gone = some u) :
    (u = 0 ↔ planned.amount + saved.amount = income.amount + carriedIn.amount) ∧
    (0 < u ↔ planned.amount + saved.amount < income.amount + carriedIn.amount) ∧
    (u < 0 ↔ income.amount + carriedIn.amount < planned.amount + saved.amount) := by
  have hc := unassigned_conserves income carriedIn planned saved gone u h
  exact ⟨by omega, by omega, by omega⟩

/-! ### Saving vs spending partition (no double counting) -/

/-- One evaluated budget row as seen by `totals.go` (`spending` and `savings`). -/
structure BudgetItem where
  isSaving : Bool
  trackingOnly : Bool
  valid : Bool
  monthlyBase : Int
  pooledRollover : Int
  pooledRolloverMissing : Bool
  deriving DecidableEq, Repr

/-- Monthly spending plan total (`totals.go:spending` + `budgetview.WindowPlan` on a whole month):
includes only valid, non-tracking, non-saving budgets. -/
def plannedMonthly (items : List BudgetItem) : Int :=
  items.foldl (fun acc b =>
    if !b.isSaving && !b.trackingOnly && b.valid then acc + b.monthlyBase else acc) 0

/-- Monthly saved total (`totals.go:savings` on a whole month): savings accounts plus valid,
non-tracking saving budgets. -/
def savedMonthly (items : List BudgetItem) (accountsMonthly : List Int) : Int :=
  accountsMonthly.sum +
  items.foldl (fun acc b =>
    if b.isSaving && !b.trackingOnly && b.valid then acc + b.monthlyBase else acc) 0

/-- What one budget adds to the carry-in, negative when it was over: saving and tracking-only budgets never carry in. -/
def BudgetItem.carriesIn (b : BudgetItem) : Int :=
  if !b.isSaving && !b.trackingOnly then b.pooledRollover else 0

/-- What the month before handed on (`totals.go:carriedIn`, see `BudgetsClosing.handedOn`): what its budgets
had left together, never less than nothing, without saving and tracking-only budgets. It is incomplete when one of
the others has no figures for want of an exchange rate. -/
def carriedInTotal (items : List BudgetItem) : Total :=
  ⟨max 0 (items.foldl (fun acc b => acc + b.carriesIn) 0),
   items.any (fun b => !b.isSaving && !b.trackingOnly && b.pooledRolloverMissing)⟩

private theorem foldl_add_shift {α : Type} (l : List α) (f : α → Int) (init : Int) :
    l.foldl (fun acc x => acc + f x) init = init + l.foldl (fun acc x => acc + f x) 0 := by
  induction l generalizing init with
  | nil => simp
  | cons x rest ih =>
    simp only [List.foldl_cons]
    rw [ih (init + f x), ih (0 + f x)]
    omega

private theorem foldl_cond_shift {α : Type} (l : List α) (p : α → Bool) (f : α → Int) (init : Int) :
    l.foldl (fun acc x => if p x then acc + f x else acc) init =
    init + l.foldl (fun acc x => if p x then acc + f x else acc) 0 := by
  induction l generalizing init with
  | nil => simp
  | cons x rest ih =>
    simp only [List.foldl_cons]
    cases p x
    · simp only [Bool.false_eq_true, ↓reduceIte]
      exact ih init
    · simp only [↓reduceIte]
      rw [ih (init + f x), ih (0 + f x)]; omega

/-- **No budget is counted twice (or dropped) between Planned and Saved.**
For any mix of spending, saving, tracking-only, and invalid budgets, `plannedMonthly + savedMonthly`
equals the exact sum of all valid non-tracking budgets plus savings accounts. -/
theorem no_double_count_saving_vs_planned (items : List BudgetItem) (accountsMonthly : List Int) :
    plannedMonthly items + savedMonthly items accountsMonthly =
    accountsMonthly.sum +
      ((items.filter (fun b => !b.trackingOnly && b.valid)).map BudgetItem.monthlyBase).sum := by
  suffices h : items.foldl (fun acc b => if !b.isSaving && !b.trackingOnly && b.valid then acc + b.monthlyBase else acc) 0 +
      items.foldl (fun acc b => if b.isSaving && !b.trackingOnly && b.valid then acc + b.monthlyBase else acc) 0 =
      ((items.filter (fun b => !b.trackingOnly && b.valid)).map BudgetItem.monthlyBase).sum by
    unfold plannedMonthly savedMonthly; omega
  induction items with
  | nil => simp
  | cons b rest ih =>
    simp only [List.foldl_cons]
    rw [foldl_cond_shift rest (fun x => !x.isSaving && !x.trackingOnly && x.valid) BudgetItem.monthlyBase]
    rw [foldl_cond_shift rest (fun x => x.isSaving && !x.trackingOnly && x.valid) BudgetItem.monthlyBase]
    rcases b with ⟨isSav, isTrk, isVal, mBase, pRoll, pMiss⟩
    cases isSav <;> cases isTrk <;> cases isVal <;> simp at ih ⊢ <;> omega

/-- **Isolation.** A saving budget never alters `plannedMonthly`; a spending budget never alters
`savedMonthly`; a tracking-only budget alters neither. -/
theorem partition_isolation (b : BudgetItem) (rest : List BudgetItem) (accounts : List Int) :
    (b.isSaving = true → plannedMonthly (b :: rest) = plannedMonthly rest) ∧
    (b.isSaving = false → savedMonthly (b :: rest) accounts = savedMonthly rest accounts) ∧
    (b.trackingOnly = true →
      plannedMonthly (b :: rest) = plannedMonthly rest ∧
      savedMonthly (b :: rest) accounts = savedMonthly rest accounts) := by
  refine ⟨?_, ?_, ?_⟩
  · intro hs
    unfold plannedMonthly
    simp only [List.foldl_cons, hs, Bool.not_true, Bool.false_and, Bool.false_eq_true, ↓reduceIte]
  · intro hs
    unfold savedMonthly
    simp only [List.foldl_cons, hs, Bool.false_and, Bool.false_eq_true, ↓reduceIte]
  · intro ht
    constructor
    · unfold plannedMonthly
      simp only [List.foldl_cons, ht, Bool.not_true, Bool.and_false, Bool.false_and, Bool.false_eq_true, ↓reduceIte]
    · unfold savedMonthly
      simp only [List.foldl_cons, ht, Bool.not_true, Bool.and_false, Bool.false_and, Bool.false_eq_true, ↓reduceIte]

/-- **Saving and tracking-only budgets never contribute to pooled carry-in.** -/
theorem carriedIn_saving_and_tracking_isolated (b : BudgetItem) (rest : List BudgetItem)
    (h : b.isSaving = true ∨ b.trackingOnly = true) :
    carriedInTotal (b :: rest) = carriedInTotal rest := by
  unfold carriedInTotal BudgetItem.carriesIn
  rcases h with hs | ht
  · simp [hs]
  · simp [ht]

/-- **Carried-in missing rate propagates.** If any non-saving, non-tracking budget's pooled
rollover failed due to a missing exchange rate, `carriedInTotal` is incomplete, which forces
`unassigned` to `none`. -/
theorem carriedIn_missing_propagates (items : List BudgetItem) (b : BudgetItem)
    (hmem : b ∈ items) (hspend : b.isSaving = false) (htrk : b.trackingOnly = false)
    (hmiss : b.pooledRolloverMissing = true) :
    (carriedInTotal items).missing = true := by
  unfold carriedInTotal
  simp only [List.any_eq_true]
  exact ⟨b, hmem, by simp [hspend, htrk, hmiss]⟩

/-! ### Scaling a monthly plan across calendar segments (`ScaleMonthlyIncome` and `WindowPlan`) -/

/-- One calendar-month segment covered by a view window `[from, to)`. -/
structure MonthSeg where
  days : Nat
  monthDays : Nat
  deriving DecidableEq, Repr

/-- Scale a monthly amount across calendar-month segments.
Mirrors `budgetplan.ScaleMonthlyIncome` in `internal/budgetplan/projection.go`. -/
def scaleMonthly (monthly : Int) (segs : List MonthSeg) : Int :=
  segs.foldl (fun acc seg => acc + round (monthly * (seg.days : Int)) seg.monthDays) 0

/-- Total a list of constant monthly-equivalent spending budgets across calendar-month segments.
Mirrors `budgetview.WindowPlan` in `internal/budgetview/window_plan.go`. -/
def windowPlan (limits : List Int) (segs : List MonthSeg) : Int :=
  segs.foldl (fun acc seg =>
    acc + limits.foldl (fun bacc lim =>
      bacc + if seg.days < seg.monthDays then round (lim * (seg.days : Int)) seg.monthDays else lim) 0) 0

/-- **Whole-month scaling is exact multiplication.** For any list of `k` full calendar months
(a month `k = 1`, a quarter `k = 3`, or a year `k = 12`), `scaleMonthly` multiplies by `k`
with zero rounding error. -/
theorem scaleMonthly_whole_months (monthly : Int) (segs : List MonthSeg)
    (hwhole : ∀ s ∈ segs, s.days = s.monthDays ∧ 0 < s.monthDays) :
    scaleMonthly monthly segs = monthly * (segs.length : Int) := by
  induction segs with
  | nil => simp [scaleMonthly]
  | cons s rest ih =>
    obtain ⟨hd, hpos⟩ := hwhole s (by simp)
    have hrest := ih (fun x hx => hwhole x (by simp [hx]))
    unfold scaleMonthly at hrest ⊢
    simp only [List.foldl_cons, List.length_cons]
    rw [foldl_add_shift rest (fun seg => round (monthly * (seg.days : Int)) seg.monthDays)]
    rw [hd, round_exact monthly s.monthDays hpos]
    rw [hrest, Int.natCast_add, Int.mul_add, Int.natCast_one, Int.mul_one]
    omega

/-- **Whole-month WindowPlan is exact multiplication.** Across `k` full calendar months with
constant limits, `windowPlan` equals `limits.sum * k` with zero rounding error. -/
theorem windowPlan_whole_months (limits : List Int) (segs : List MonthSeg)
    (hwhole : ∀ s ∈ segs, s.days = s.monthDays ∧ 0 < s.monthDays) :
    windowPlan limits segs = limits.sum * (segs.length : Int) := by
  have hsum : ∀ l : List Int, l.foldl (fun acc x => acc + x) 0 = l.sum := by
    intro l
    induction l with
    | nil => rfl
    | cons a as iha =>
      simp only [List.foldl_cons, List.sum_cons]
      rw [foldl_add_shift as (fun x => x) (0 + a)]
      omega
  induction segs with
  | nil => simp [windowPlan]
  | cons s rest ih =>
    obtain ⟨hd, _⟩ := hwhole s (by simp)
    have hrest := ih (fun x hx => hwhole x (by simp [hx]))
    unfold windowPlan at hrest ⊢
    simp only [List.foldl_cons, List.length_cons]
    rw [foldl_add_shift rest]
    have hnlt : ¬(s.days < s.monthDays) := by omega
    simp only [hnlt, ↓reduceIte, hsum]
    rw [hrest, Int.natCast_add, Int.mul_add, Int.natCast_one, Int.mul_one]
    omega

/-- **An exactly full monthly plan stays exactly full for a month, quarter, and year.**
Whenever `income = limits.sum + saved` with `0 < income`, scaling across any non-empty sequence
of full calendar months (`k = 1`, `k = 3`, `k = 12`, ...) preserves `unassigned = some 0`. -/
theorem full_plan_stays_full_whole_months (income saved : Int) (limits : List Int) (segs : List MonthSeg)
    (hpos : 0 < income)
    (hfull : income = limits.sum + saved)
    (hne : 0 < segs.length)
    (hwhole : ∀ s ∈ segs, s.days = s.monthDays ∧ 0 < s.monthDays) :
    unassigned
      ⟨scaleMonthly income segs, false⟩
      ⟨0, false⟩
      ⟨windowPlan limits segs, false⟩
      ⟨scaleMonthly saved segs, false⟩
      false = some 0 := by
  rw [scaleMonthly_whole_months income segs hwhole]
  rw [windowPlan_whole_months limits segs hwhole]
  rw [scaleMonthly_whole_months saved segs hwhole]
  have hgt : 0 < income * (segs.length : Int) := Int.mul_pos hpos (Int.natCast_pos.mpr hne)
  have hbal : income * (segs.length : Int) =
      limits.sum * (segs.length : Int) + saved * (segs.length : Int) := by
    rw [hfull, Int.add_mul]
  unfold unassigned
  simp only [Total.complete, Bool.false_and, Bool.not_false, Bool.not_true, Bool.or_self,
    Bool.false_eq_true, ↓reduceIte, Int.add_zero, hbal]
  split
  · omega
  · congr 1; omega

/-- **Single-segment rounding drift bound.** For any sub-month segment, scaling `a + b`
versus scaling `a` and `b` separately differs by at most 1 minor unit. -/
theorem scaleMonthly_add_drift_one (a b : Int) (seg : MonthSeg) (hd : 0 < seg.monthDays) :
    -1 ≤ scaleMonthly (a + b) [seg] - (scaleMonthly a [seg] + scaleMonthly b [seg]) ∧
    scaleMonthly (a + b) [seg] - (scaleMonthly a [seg] + scaleMonthly b [seg]) ≤ 1 := by
  unfold scaleMonthly
  simp only [List.foldl_cons, List.foldl_nil, Int.zero_add]
  obtain ⟨ha1, ha2⟩ := round_accurate (a * (seg.days : Int)) seg.monthDays hd
  obtain ⟨hb1, hb2⟩ := round_accurate (b * (seg.days : Int)) seg.monthDays hd
  obtain ⟨hab1, hab2⟩ := round_accurate ((a + b) * (seg.days : Int)) seg.monthDays hd
  have hdist : (a + b) * (seg.days : Int) = a * (seg.days : Int) + b * (seg.days : Int) := Int.add_mul ..
  have hsub := Int.sub_mul
    (round ((a + b) * (seg.days : Int)) seg.monthDays)
    (round (a * (seg.days : Int)) seg.monthDays + round (b * (seg.days : Int)) seg.monthDays)
    (seg.monthDays : Int)
  have hadd := Int.add_mul
    (round (a * (seg.days : Int)) seg.monthDays)
    (round (b * (seg.days : Int)) seg.monthDays)
    (seg.monthDays : Int)
  have hi : (round ((a + b) * (seg.days : Int)) seg.monthDays -
      (round (a * (seg.days : Int)) seg.monthDays + round (b * (seg.days : Int)) seg.monthDays)) *
      (seg.monthDays : Int) < 2 * (seg.monthDays : Int) := by omega
  have lo : (-2) * (seg.monthDays : Int) <
      (round ((a + b) * (seg.days : Int)) seg.monthDays -
      (round (a * (seg.days : Int)) seg.monthDays + round (b * (seg.days : Int)) seg.monthDays)) *
      (seg.monthDays : Int) := by omega
  have h1 := Int.lt_of_mul_lt_mul_right hi (by omega : (0 : Int) ≤ seg.monthDays)
  have h2 := Int.lt_of_mul_lt_mul_right lo (by omega : (0 : Int) ≤ seg.monthDays)
  omega

/-- **Finding (sub-month rounding breaks exact fullness by +1 cent).**
An exactly full monthly plan ($1,000 income = $500 spending + $500 saved) scaled to a 7-day
week in a 31-day month gives $225.81 income vs $112.90 + $112.90 = $225.80, leaving +1 cent
unassigned. -/
theorem week_rounding_leaves_one_cent :
    unassigned
      ⟨scaleMonthly 100000 [⟨7, 31⟩], false⟩
      ⟨0, false⟩
      ⟨windowPlan [50000] [⟨7, 31⟩], false⟩
      ⟨scaleMonthly 50000 [⟨7, 31⟩], false⟩
      false = some 1 := by
  decide

/-- **Finding (sub-month rounding can also over-plan by 1 cent).**
An exactly full monthly plan ($2,000 income = $1,000 spending + $1,000 saved) scaled to a
7-day week in a 31-day month gives $451.61 income vs $225.81 + $225.81 = $451.62, leaving
-1 cent unassigned. -/
theorem week_rounding_over_by_one_cent :
    unassigned
      ⟨scaleMonthly 200000 [⟨7, 31⟩], false⟩
      ⟨0, false⟩
      ⟨windowPlan [100000] [⟨7, 31⟩], false⟩
      ⟨scaleMonthly 100000 [⟨7, 31⟩], false⟩
      false = some (-1) := by
  decide

/-- **Finding (per-budget rounding in WindowPlan).**
With $1,000 income split across three spending budgets ($300, $300, $400) and $0 saved,
a 7-day week in a 31-day month gives $225.81 income vs $67.74 + $67.74 + $90.32 = $225.80
planned, leaving +1 cent unassigned. -/
theorem week_windowPlan_multi_budget_drift :
    unassigned
      ⟨scaleMonthly 100000 [⟨7, 31⟩], false⟩
      ⟨0, false⟩
      ⟨windowPlan [30000, 30000, 40000] [⟨7, 31⟩], false⟩
      ⟨scaleMonthly 0 [⟨7, 31⟩], false⟩
      false = some 1 := by
  decide

end CashFlux.BudgetsTotals
