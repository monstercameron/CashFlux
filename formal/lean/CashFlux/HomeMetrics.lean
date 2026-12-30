/-
SPDX-License-Identifier: MIT

Home page metrics and pre-formula guards:
1. Month-to-date comparison (`internal/kernel/dashboard/month.go`, `api.go`):
   - Calendar window clamping (`March 31` -> whole February including leap years, `Jan 1` -> `Dec 1`,
     `Feb 29` -> `Jan 29`);
   - Pre-formula guards (first record after prior month start, empty prior month, missing FX rate
     in either month -> `NotCompared` with zero difference);
   - Exact comparison direction and magnitude (`compare`) and biggest-mover selection (`mover`).
2. Spending breakdown (`internal/kernel/dashboard/flow.go`):
   - Top-N category grouping with trailing `Rest` collapse;
   - Slices always sum to total spending (even with negative MoneyBack/refund categories);
   - Percentages via largest-remainder (`money.Allocate`) sum to 100 when all slices are non-negative
     and total is positive, and stay 0 when any slice is negative.
3. Coming-after 7-day bill warning (`internal/kernel/dashboard/spendable.go`):
   - Never silently hides an upcoming bill when `Spendable.Left` or `total` has a missing exchange
     rate, when `Left < total`, or when no income arrives before the first bill.

Go: internal/kernel/dashboard/month.go, flow.go, spendable.go, api.go.
-/
import CashFlux.Allocation

namespace CashFlux.HomeMetrics

open CashFlux.Allocation

/-! ### 1. Gregorian calendar helpers and previous-month window clamping -/

def isLeapYear (y : Nat) : Bool :=
  (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

def daysInMonth (y m : Nat) : Nat :=
  match m with
  | 1 | 3 | 5 | 7 | 8 | 10 | 12 => 31
  | 4 | 6 | 9 | 11 => 30
  | 2 => if isLeapYear y then 29 else 28
  | _ => 30

structure Day where
  year : Nat
  month : Nat
  day : Nat
  deriving DecidableEq, Repr

def Day.valid (d : Day) : Prop :=
  1 ≤ d.year ∧ 1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ daysInMonth d.year d.month

def Day.le (a b : Day) : Bool :=
  if a.year != b.year then a.year < b.year
  else if a.month != b.month then a.month < b.month
  else a.day ≤ b.day

/-- Previous calendar month `(prevYear, prevMonth)` of `(y, m)` (for `1 ≤ m ≤ 12`). -/
def prevYearMonth (y m : Nat) : Nat × Nat :=
  if m ≤ 1 then (y - 1, 12) else (y, m - 1)

/-- Last inclusive day of the previous-month comparison window for `today`.
Mirrors `dashboard/month.go`: `sameDay := min(Before + DaysBetween(start, end), start)`,
with half-open `[Before, sameDay)` converted to inclusive `[Before, prevEnd]`. -/
def prevWindowEnd (today : Day) : Day :=
  let (py, pm) := prevYearMonth today.year today.month
  let maxD := daysInMonth py pm
  ⟨py, pm, min today.day maxD⟩

/-- **The previous-month comparison window always ends on a valid day inside the previous month.** -/
theorem prevWindowEnd_valid (today : Day) (hy : 2 ≤ today.year) (hv : today.valid) :
    (prevWindowEnd today).valid ∧
    (prevWindowEnd today).day = min today.day (daysInMonth (prevYearMonth today.year today.month).1 (prevYearMonth today.year today.month).2) := by
  obtain ⟨_, hm1, hm12, hd1, _⟩ := hv
  unfold prevWindowEnd prevYearMonth
  by_cases h1 : today.month ≤ 1
  · simp only [h1, ↓reduceIte, Day.valid, daysInMonth]
    exact ⟨⟨by omega, by omega, by omega, by omega, by omega⟩, trivial⟩
  · simp only [h1, ↓reduceIte, Day.valid]
    have hpm1 : 1 ≤ today.month - 1 := by omega
    have hpm12 : today.month - 1 ≤ 12 := by omega
    have hdim : 28 ≤ daysInMonth today.year (today.month - 1) := by
      unfold daysInMonth
      split <;> try omega
      split <;> omega
    exact ⟨⟨by omega, hpm1, hpm12, by omega, by omega⟩, trivial⟩

/-- **On March 31 (or any day past the prior month's length), the whole previous month is compared.** -/
theorem prevWindowEnd_clamps_short_month (y : Nat) :
    prevWindowEnd ⟨y, 3, 31⟩ = ⟨y, 2, daysInMonth y 2⟩ := by
  unfold prevWindowEnd prevYearMonth
  simp only [show ¬(3 ≤ 1) by omega, ↓reduceIte]
  have h2 : 3 - 1 = 2 := rfl
  rw [h2]
  have hle : daysInMonth y 2 ≤ 31 := by
    unfold daysInMonth
    by_cases hl : isLeapYear y = true <;> simp [hl]
  simp [Nat.min_eq_right hle]

/-! ### 2. Exact amount comparison, month guard, and biggest mover -/

inductive Comp where
  | notCompared
  | less
  | more
  | same
  deriving DecidableEq, Repr

/-- Exact model of `compare(earlier, later)` (`internal/kernel/dashboard/api.go:349`). -/
def compareAmt (earlier later : Int) : Comp × Nat :=
  let diff := later - earlier
  if diff < 0 then (.less, (-diff).toNat)
  else if diff > 0 then (.more, diff.toNat)
  else (.same, 0)

def Comp.signedDiff : Comp × Nat → Int
  | (.more, d) => (d : Int)
  | (.less, d) => -(d : Int)
  | (_, _) => 0

/-- **Comparison direction and magnitude reconstruct `later` from `earlier` exactly.** -/
theorem compareAmt_reconstruct (earlier later : Int) :
    earlier + Comp.signedDiff (compareAmt earlier later) = later := by
  unfold compareAmt
  dsimp only
  split
  · simp only [Comp.signedDiff]; omega
  · split
    · simp only [Comp.signedDiff]; omega
    · simp only [Comp.signedDiff]; omega

/-- **Comparison is `same` with difference 0 iff `earlier = later`.** -/
theorem compareAmt_same_iff (earlier later : Int) :
    compareAmt earlier later = (.same, 0) ↔ earlier = later := by
  unfold compareAmt
  dsimp only
  constructor
  · intro h
    split at h
    · cases h
    · split at h
      · cases h
      · omega
  · intro heq; subst heq
    simp

/-- **Swapping `earlier` and `later` preserves the magnitude and flips `more` ↔ `less`.** -/
theorem compareAmt_antisymm (a b : Int) :
    (compareAmt a b).2 = (compareAmt b a).2 ∧
    ((compareAmt a b).1 = .more ↔ (compareAmt b a).1 = .less) := by
  unfold compareAmt
  dsimp only
  by_cases hlt : a < b
  · have h1 : ¬(b - a < 0) := by omega
    have h2 : b - a > 0 := by omega
    have h3 : a - b < 0 := by omega
    simp only [h1, h2, h3, ↓reduceIte]
    exact ⟨by omega, by simp⟩
  · by_cases heq : a = b
    · subst heq; simp
    · have h1 : b - a < 0 := by omega
      have h2 : ¬(a - b < 0) := by omega
      have h3 : a - b > 0 := by omega
      simp only [h1, h2, h3, ↓reduceIte]
      exact ⟨by omega, by simp⟩

/-- Pre-formula guard of `(*facts).month` (`internal/kernel/dashboard/month.go:15`):
compares only when records began on or before `prevStart`, the prior window has at least one
transaction, and both months' spending totals have no missing exchange rates. -/
def monthCompare (beganOnOrBefore : Bool) (prevTxCount : Nat)
    (prevComplete nowComplete : Bool) (prevSpend nowSpend : Int) : Comp × Nat :=
  if !beganOnOrBefore || prevTxCount == 0 || !prevComplete || !nowComplete then
    (.notCompared, 0)
  else
    compareAmt prevSpend nowSpend

/-- **An incomplete month (missing exchange rate or late first record) is never compared.** -/
theorem monthCompare_missing_rate_never_compares
    (began : Bool) (cnt : Nat) (pc nc : Bool) (ps ns : Int)
    (h : pc = false ∨ nc = false ∨ began = false ∨ cnt = 0) :
    monthCompare began cnt pc nc ps ns = (.notCompared, 0) := by
  unfold monthCompare
  rcases h with rfl | rfl | rfl | rfl <;> simp

/-- One category's spending change `(catID, beforeSpend, nowSpend)`. -/
structure CatChange where
  id : Nat
  before : Int
  now : Int
  deriving DecidableEq, Repr

/-- Exact model of `(*facts).mover` (`internal/kernel/dashboard/month.go:42`):
picks the first category with strictly largest `|now - before| > 0`. -/
def biggestMoverAux (best : Option (Nat × Bool × Nat)) : List CatChange → Option (Nat × Bool × Nat)
  | [] => best
  | c :: rest =>
    let (cmp, diff) := compareAmt c.before c.now
    let curMax := match best with | none => 0 | some (_, _, d) => d
    if curMax < diff then
      biggestMoverAux (some (c.id, cmp == .more, diff)) rest
    else
      biggestMoverAux best rest

def biggestMover (cs : List CatChange) : Option (Nat × Bool × Nat) :=
  biggestMoverAux none cs

private theorem biggestMoverAux_ge (cs : List CatChange) (best : Option (Nat × Bool × Nat)) :
    let curMax := match best with | none => 0 | some (_, _, d) => d
    let resMax := match biggestMoverAux best cs with | none => 0 | some (_, _, d) => d
    curMax ≤ resMax ∧
    ∀ c ∈ cs, (compareAmt c.before c.now).2 ≤ resMax := by
  induction cs generalizing best with
  | nil =>
    simp [biggestMoverAux]
  | cons c rest ih =>
    unfold biggestMoverAux
    dsimp only
    by_cases h : (match best with | none => 0 | some (_, _, d) => d) < (compareAmt c.before c.now).2
    · simp only [h, ↓reduceIte]
      have hrec := ih (some (c.id, (compareAmt c.before c.now).1 == .more, (compareAmt c.before c.now).2))
      dsimp only at hrec
      refine ⟨by omega, ?_⟩
      intro x hx
      rcases List.mem_cons.mp hx with rfl | hmem
      · exact hrec.1
      · exact hrec.2 x hmem
    · simp only [h, ↓reduceIte]
      have hrec := ih best
      dsimp only at hrec
      refine ⟨hrec.1, ?_⟩
      intro x hx
      rcases List.mem_cons.mp hx with rfl | hmem
      · omega
      · exact hrec.2 x hmem

/-- **The chosen biggest mover's magnitude is at least every category's change.** -/
theorem biggestMover_maximizes (cs : List CatChange) :
    let resMax := match biggestMover cs with | none => 0 | some (_, _, d) => d
    ∀ c ∈ cs, (compareAmt c.before c.now).2 ≤ resMax :=
  (biggestMoverAux_ge cs none).2

/-! ### 3. Spending breakdown (`dashboard.breakdown`) -/

/-- Exact collapse of `(*facts).breakdown` (`internal/kernel/dashboard/flow.go:97`):
keeps the first `largest` rows and collapses the remaining rows into one trailing `Rest` slice
whenever `rows.length > largest`. -/
def collapseBreakdown (largest : Nat) (rows : List Int) : List Int :=
  if rows.length ≤ largest then rows
  else rows.take largest ++ [(rows.drop largest).sum]

/-- **Collapsing spending categories into top-N + Rest always preserves total spending exactly**,
even with negative refund/money-back categories. -/
theorem collapseBreakdown_sum (largest : Nat) (rows : List Int) :
    (collapseBreakdown largest rows).sum = rows.sum := by
  unfold collapseBreakdown
  split
  · rfl
  · simp only [List.sum_append, List.sum_cons, List.sum_nil, Int.add_zero]
    rw [← List.sum_append, List.take_append_drop]

/-- Exact model of `lookback.Shares(slices, 100)` (`internal/lookback/rows.go:184`):
returns `none` when any slice is negative or when no slice is positive; otherwise allocates 100
proportionally using `Allocation.allocate`. -/
def breakdownPercents (slices : List Int) : List Nat :=
  if slices.any (fun x => decide (x < 0)) || !slices.any (fun x => decide (0 < x)) then
    slices.map (fun _ => 0)
  else
    allocate 100 (slices.map Int.toNat)

private theorem toNat_sum_pos (xs : List Int) (hpos : ∃ x ∈ xs, 0 < x) :
    0 < (xs.map Int.toNat).sum := by
  induction xs with
  | nil => obtain ⟨_, hm, _⟩ := hpos; cases hm
  | cons a rest ih =>
    simp only [List.map_cons, List.sum_cons]
    obtain ⟨x, hx, hxp⟩ := hpos
    rcases List.mem_cons.mp hx with rfl | hmem
    · omega
    · have := ih ⟨x, hmem, hxp⟩; omega

/-- **When all collapsed slices are non-negative and at least one is positive, their percentages
add up to exactly 100.** -/
theorem breakdownPercents_sum_100 (slices : List Int)
    (hnonneg : ∀ x ∈ slices, 0 ≤ x) (hpos : ∃ x ∈ slices, 0 < x) :
    (breakdownPercents slices).sum = 100 := by
  unfold breakdownPercents
  have hnoNeg : slices.any (fun x => decide (x < 0)) = false := by
    rw [List.any_eq_false]
    intro x hx
    have := hnonneg x hx
    simp; omega
  have hhasPos : slices.any (fun x => decide (0 < x)) = true := by
    rw [List.any_eq_true]
    obtain ⟨x, hx, hxp⟩ := hpos
    exact ⟨x, hx, by simp; omega⟩
  simp only [hnoNeg, hhasPos, Bool.not_true, Bool.or_self, Bool.false_eq_true, ↓reduceIte]
  exact allocate_total 100 (slices.map Int.toNat) (toNat_sum_pos slices hpos)

/-- **If any collapsed slice is negative, breakdown never fabricates percentages summing to 100.** -/
theorem breakdownPercents_negative_all_zero (slices : List Int) (hneg : ∃ x ∈ slices, x < 0) :
    breakdownPercents slices = slices.map (fun _ => 0) := by
  unfold breakdownPercents
  have h : slices.any (fun x => decide (x < 0)) = true := by
    rw [List.any_eq_true]
    obtain ⟨x, hx, hxn⟩ := hneg
    exact ⟨x, hx, by simp; omega⟩
  simp [h]

/-! ### 4. Coming-after 7-day bill warning (`dashboard.comingAfter`) -/

/-- Exact model of `(*facts).comingAfter` (`internal/kernel/dashboard/spendable.go:200`):
returns `true` (show warning) whenever there is at least one bill in the 7 days after period end
unless BOTH `upcomingTotal` and `left` are complete (no missing exchange rates), `left ≥ total`,
AND scheduled income arrives before the first bill's due date. -/
def comingAfterWarns (upcomingCount : Nat) (upcomingTotal : Int) (upcomingComplete : Bool)
    (leftAmt : Int) (leftComplete : Bool) (incomeBefore : Bool) : Bool :=
  if upcomingCount == 0 then false
  else !(upcomingComplete && leftComplete && decide (upcomingTotal ≤ leftAmt) && incomeBefore)

/-- **Missing exchange rate in `Spendable.Left` never silently hides an upcoming bill.** -/
theorem comingAfter_incomplete_left_warns (n : Nat) (tot left : Int) (tc inc : Bool)
    (hn : 0 < n) :
    comingAfterWarns n tot tc left false inc = true := by
  unfold comingAfterWarns
  have hne : (n == 0) = false := by simp; omega
  simp [hne]

/-- **Missing exchange rate in upcoming bills never silently hides an upcoming bill.** -/
theorem comingAfter_incomplete_total_warns (n : Nat) (tot left : Int) (lc inc : Bool)
    (hn : 0 < n) :
    comingAfterWarns n tot false left lc inc = true := by
  unfold comingAfterWarns
  have hne : (n == 0) = false := by simp; omega
  simp [hne]

/-- **Insufficient `Left` cash always warns about upcoming bills.** -/
theorem comingAfter_short_warns (n : Nat) (tot left : Int) (tc lc inc : Bool)
    (hn : 0 < n) (hlt : left < tot) :
    comingAfterWarns n tot tc left lc inc = true := by
  unfold comingAfterWarns
  have hne : (n == 0) = false := by simp; omega
  have hdec : decide (tot ≤ left) = false := by simp; omega
  simp [hne, hdec]

/-- **Absence of income before the first bill always warns.** -/
theorem comingAfter_no_income_warns (n : Nat) (tot left : Int) (tc lc : Bool)
    (hn : 0 < n) :
    comingAfterWarns n tot tc left lc false = true := by
  unfold comingAfterWarns
  have hne : (n == 0) = false := by simp; omega
  simp [hne]

/-- **Complete characterization: warning is silent iff no bills are due or every guard holds.** -/
theorem comingAfter_silent_iff (n : Nat) (tot left : Int) (tc lc inc : Bool) :
    comingAfterWarns n tot tc left lc inc = false ↔
      n = 0 ∨ (tc = true ∧ lc = true ∧ tot ≤ left ∧ inc = true) := by
  unfold comingAfterWarns
  by_cases hn : n = 0
  · subst hn; simp
  · have hne : (n == 0) = false := by simp [hn]
    simp only [hne, Bool.false_eq_true, ↓reduceIte, Bool.not_eq_false',
      Bool.and_eq_true, decide_eq_true_eq, hn, false_or, and_assoc]

end CashFlux.HomeMetrics
