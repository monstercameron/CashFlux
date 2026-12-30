/-
SPDX-License-Identifier: MIT

Whole-budget summary arithmetic ("all spending budgets as one"):
- Limit, Spent, Left, Bills, PaidByTransfer, free, PerDay (floor daily guidance),
  EndsWith, and Lasts;
- runsOutAfter: first remaining day whose cumulative running total exceeds Limit;
- what was added to one period, or carried into it, counts in a window as the limit of that period does
  (budgeting.RaiseInWindow);
- wholeLimit across multiple overlapping periods (carry-in counted only on the first period).

Go: internal/kernel/budgets/whole.go (whole, spendWhole, runsOutAfter, wholeLimit).
-/
import CashFlux.Rounding

namespace CashFlux.BudgetsWhole

/-! ### Whole summary figures and daily guidance (`whole`, `spendWhole`) -/

/-- Computed summary figures of `Whole` (`internal/kernel/budgets/whole.go`). -/
structure WholeOut where
  limit : Int
  spent : Int
  left : Int
  bills : Int
  paidByTransfer : Int
  free : Int
  perDay : Int
  endsWith : Int
  lasts : Bool
  deriving DecidableEq, Repr

/-- Core arithmetic of `picture.whole` and `picture.spendWhole`.
Caller guarantee (`whole.go:20`, `standing.go:75`): `whole` runs only in `Current` phase
(`from ≤ today ≤ to`), so `daysLeft = days - day ≥ 0` and `daysLeft + 1 ≥ 1`. -/
def evalWhole (limit spent bills paidByTransfer projected : Int) (daysLeft : Nat) : WholeOut :=
  let left := limit - spent
  let endsWith := limit - projected
  let lasts := decide (0 ≤ endsWith)
  let pbt := max paidByTransfer 0
  let free := left - bills - pbt
  let perDay : Int := ((max free 0).toNat / (daysLeft + 1) : Nat)
  ⟨limit, spent, left, bills, pbt, free, perDay, endsWith, lasts⟩

/-- **Conservation of Whole figures.**
1. `spent + left = limit`
2. `projected + endsWith = limit`
3. `bills + max(paidByTransfer, 0) + free = left`
4. `spent + bills + max(paidByTransfer, 0) + free = limit` -/
theorem evalWhole_conserves (limit spent bills paidByTransfer projected : Int) (daysLeft : Nat) :
    let w := evalWhole limit spent bills paidByTransfer projected daysLeft
    w.spent + w.left = w.limit ∧
    projected + w.endsWith = w.limit ∧
    w.bills + w.paidByTransfer + w.free = w.left ∧
    w.spent + w.bills + w.paidByTransfer + w.free = w.limit := by
  simp only [evalWhole]
  omega

/-- **Lasts characterization.** `lasts` holds iff `endsWith ≥ 0`, i.e., `projected ≤ limit`. -/
theorem evalWhole_lasts_iff (limit spent bills paidByTransfer projected : Int) (daysLeft : Nat) :
    let w := evalWhole limit spent bills paidByTransfer projected daysLeft
    (w.lasts = true ↔ 0 ≤ w.endsWith) ∧
    (w.lasts = true ↔ projected ≤ limit) := by
  simp only [evalWhole, decide_eq_true_eq]
  exact ⟨trivial, by omega⟩

/-- **PerDay never promises more than is left, and is maximal.**
- `perDay ≥ 0` always.
- When `free ≤ 0`, `perDay = 0`.
- When `free ≥ 0`, `perDay * (daysLeft + 1) ≤ free < (perDay + 1) * (daysLeft + 1)`. -/
theorem evalWhole_perDay_bounds (limit spent bills paidByTransfer projected : Int) (daysLeft : Nat) :
    let w := evalWhole limit spent bills paidByTransfer projected daysLeft
    0 ≤ w.perDay ∧
    (w.free ≤ 0 → w.perDay = 0) ∧
    (0 ≤ w.free →
      w.perDay * ((daysLeft + 1 : Nat) : Int) ≤ w.free ∧
      w.free < (w.perDay + 1) * ((daysLeft + 1 : Nat) : Int)) := by
  simp only [evalWhole]
  refine ⟨Int.natCast_nonneg _, ?_, ?_⟩
  · intro hle
    have hmax : max (limit - spent - bills - max paidByTransfer 0) 0 = 0 := by omega
    rw [hmax]
    simp
  · intro hge
    generalize hf : limit - spent - bills - max paidByTransfer 0 = f at hge ⊢
    have hmax : max f 0 = f := by omega
    rw [hmax]
    have hpos : 0 < daysLeft + 1 := Nat.succ_pos daysLeft
    have h1 : f.toNat / (daysLeft + 1) * (daysLeft + 1) ≤ f.toNat :=
      Nat.div_mul_le_self f.toNat (daysLeft + 1)
    have h2 : f.toNat < (f.toNat / (daysLeft + 1) + 1) * (daysLeft + 1) := by
      rw [Nat.add_mul, Nat.one_mul]
      exact Nat.lt_div_mul_add hpos
    have hfn : (f.toNat : Int) = f := by omega
    have h1i : ((f.toNat / (daysLeft + 1) * (daysLeft + 1) : Nat) : Int) ≤ (f.toNat : Int) :=
      Int.ofNat_le.mpr h1
    have h2i : (f.toNat : Int) < (((f.toNat / (daysLeft + 1) + 1) * (daysLeft + 1) : Nat) : Int) :=
      Int.ofNat_lt.mpr h2
    rw [Int.natCast_mul, hfn] at h1i
    rw [Int.natCast_mul, Int.natCast_add, Int.natCast_one, hfn] at h2i
    exact ⟨h1i, h2i⟩

/-- **PerDay monotonicity.** More free money never lowers `perDay`. -/
theorem evalWhole_perDay_mono_limit {l1 l2 : Int} (spent bills pbt projected : Int) (daysLeft : Nat)
    (h : l1 ≤ l2) :
    (evalWhole l1 spent bills pbt projected daysLeft).perDay ≤
    (evalWhole l2 spent bills pbt projected daysLeft).perDay := by
  simp only [evalWhole]
  have hle : (max (l1 - spent - bills - max pbt 0) 0).toNat ≤
      (max (l2 - spent - bills - max pbt 0) 0).toNat := by omega
  exact Int.ofNat_le.mpr (Nat.div_le_div_right hle)

/-! ### Day it runs out (`runsOutAfter`) -/

/-- One remaining day in `[today, p.to)`: the sum of non-smoothed open bill parts falling on that
day (day 0 also includes late bills in `[p.from, today)`), and `elapsedNum = next - now` (positive
ticks out of total remaining ticks `den = p.to - now`). -/
structure DayStep where
  billDue : Int
  elapsedNum : Nat
  deriving DecidableEq, Repr

/-- Running total `other` (remaining spend since today) at the end of day `i` in `steps`. -/
def otherAt (rest initBills : Int) (den : Nat) (steps : List DayStep) (i : Nat) : Int :=
  let cumBills := initBills + ((steps.take (i + 1)).map DayStep.billDue).sum
  let num := (steps[i]?.map DayStep.elapsedNum).getD 0
  round (rest * (num : Int)) den + cumBills

/-- Recursive scan mirroring the `for day := today; day.Before(p.to)` loop of `runsOutAfter`. -/
def scanRunsOut (rest left : Int) (den : Nat) : Nat → Int → List DayStep → Option Nat
  | _, _, [] => none
  | idx, accBills, s :: more =>
    let bills' := accBills + s.billDue
    let other := round (rest * (s.elapsedNum : Int)) den + bills'
    if other > left then some idx
    else scanRunsOut rest left den (idx + 1) bills' more

/-- First day offset (`0` = today, `1` = tomorrow, ...) whose running total exceeds `limit`,
or `none` when it never exceeds `limit`. Mirrors `picture.runsOutAfter`. -/
def runsOutAfter (spent left bills paidByTransfer projected : Int) (den : Nat)
    (steps : List DayStep) : Option Nat :=
  let pbt := max paidByTransfer 0
  let rest := projected - spent - bills - pbt
  scanRunsOut rest left den 0 pbt steps

/-- Full `Whole.RunsOut` logic: `none` whenever `Lasts`, otherwise `runsOutAfter`. -/
def wholeRunsOut (limit spent bills paidByTransfer projected : Int) (den : Nat)
    (steps : List DayStep) : Option Nat :=
  if limit - projected ≥ 0 then none
  else runsOutAfter spent (limit - spent) bills paidByTransfer projected den steps

/-- **When it lasts, it never reports a run-out day.** -/
theorem wholeRunsOut_none_when_lasts (limit spent bills paidByTransfer projected : Int) (den : Nat)
    (steps : List DayStep) (hlasts : projected ≤ limit) :
    wholeRunsOut limit spent bills paidByTransfer projected den steps = none := by
  unfold wholeRunsOut
  rw [ite_eq_left (by omega)]

private theorem take_succ_cons {α : Type} (x : α) (xs : List α) (n : Nat) :
    (x :: xs).take (n + 1) = x :: xs.take n := rfl

private theorem scanRunsOut_spec (rest left : Int) (den : Nat) (steps : List DayStep) :
    ∀ (idx : Nat) (acc : Int),
      (∀ d, scanRunsOut rest left den idx acc steps = some d →
        idx ≤ d ∧ d - idx < steps.length ∧
        otherAt rest acc den steps (d - idx) > left ∧
        ∀ j, j < d - idx → otherAt rest acc den steps j ≤ left) ∧
      (scanRunsOut rest left den idx acc steps = none ↔
        ∀ j, j < steps.length → otherAt rest acc den steps j ≤ left) := by
  induction steps with
  | nil =>
    intro idx acc
    constructor
    · intro d h; simp [scanRunsOut] at h
    · simp [scanRunsOut]
  | cons s more ih =>
    intro idx acc
    obtain ⟨ihSome, ihNone⟩ := ih (idx + 1) (acc + s.billDue)
    have h0 : otherAt rest acc den (s :: more) 0 =
        round (rest * (s.elapsedNum : Int)) den + (acc + s.billDue) := by
      simp only [otherAt, List.take_succ_cons, List.take_zero, List.map_cons, List.map_nil,
        List.sum_cons, List.sum_nil, List.getElem?_cons_zero, Option.map_some, Option.getD_some]
      omega
    have hsucc : ∀ k, otherAt rest acc den (s :: more) (k + 1) =
        otherAt rest (acc + s.billDue) den more k := by
      intro k
      unfold otherAt
      rw [take_succ_cons, List.map_cons, List.sum_cons]
      simp only [List.getElem?_cons_succ]
      omega
    constructor
    · intro d h
      unfold scanRunsOut at h
      dsimp only at h
      split at h
      · rename_i hgt
        cases h
        refine ⟨Nat.le_refl _, by simp, ?_, ?_⟩
        · simp only [Nat.sub_self, h0]; exact hgt
        · intro j hj; omega
      · rename_i hle
        obtain ⟨hge, hlt, hgt', hall⟩ := ihSome d h
        have hsub : d - idx = (d - (idx + 1)) + 1 := by omega
        refine ⟨by omega, by simp only [List.length_cons]; omega, ?_, ?_⟩
        · rw [hsub, hsucc]; exact hgt'
        · intro j hj
          cases j with
          | zero => rw [h0]; omega
          | succ k => rw [hsucc]; exact hall k (by omega)
    · unfold scanRunsOut
      dsimp only
      split
      · rename_i hgt
        constructor
        · intro h; contradiction
        · intro hall
          have hzero := hall 0 (by simp)
          rw [h0] at hzero
          omega
      · rename_i hle
        rw [ihNone]
        constructor
        · intro hall j hj
          cases j with
          | zero => rw [h0]; omega
          | succ k => rw [hsucc]; exact hall k (by simp only [List.length_cons] at hj; omega)
        · intro hall k hk
          rw [← hsucc k]
          exact hall (k + 1) (by simp only [List.length_cons]; omega)

/-- **Exact specification of `runsOutAfter`.**
1. If `runsOutAfter` returns `some d`, then `d < steps.length`, day `d`'s running total
   strictly exceeds `limit` (`spent + otherAt d > limit`), and every earlier day `j < d`
   stays at or below `limit`.
2. `runsOutAfter` returns `none` iff every day stays at or below `limit`. -/
theorem runsOutAfter_spec (limit spent bills paidByTransfer projected : Int) (den : Nat)
    (steps : List DayStep) :
    let pbt := max paidByTransfer 0
    let rest := projected - spent - bills - pbt
    (∀ d, runsOutAfter spent (limit - spent) bills paidByTransfer projected den steps = some d →
      d < steps.length ∧
      spent + otherAt rest pbt den steps d > limit ∧
      ∀ j, j < d → spent + otherAt rest pbt den steps j ≤ limit) ∧
    (runsOutAfter spent (limit - spent) bills paidByTransfer projected den steps = none ↔
      ∀ j, j < steps.length → spent + otherAt rest pbt den steps j ≤ limit) := by
  obtain ⟨hSome, hNone⟩ := scanRunsOut_spec
    (projected - spent - bills - max paidByTransfer 0) (limit - spent) den steps 0 (max paidByTransfer 0)
  dsimp only
  constructor
  · intro d hd
    obtain ⟨_, hlt, hgt, hall⟩ := hSome d hd
    simp only [Nat.sub_zero] at hlt hgt hall
    exact ⟨hlt, by omega, fun j hj => by have := hall j hj; omega⟩
  · unfold runsOutAfter
    dsimp only
    rw [hNone]
    constructor <;> intro h j hj <;> have := h j hj <;> omega

/-- **Completeness: if it runs out without smoothed shortfall, a run-out day is guaranteed.**
On the final day (`elapsedNum = den > 0`), all non-smoothed bills have landed and the pace
fraction is exact (`1`), so `spent + otherAt last = projected - smoothed`. Whenever
`projected - smoothed > limit` (in particular whenever `smoothed = 0` and `!Lasts`),
`runsOutAfter` returns `some d` for some `d < steps.length`. -/
theorem runsOutAfter_finds_day (limit spent unsmoothed smoothed paidByTransfer projected : Int)
    (den : Nat) (steps : List DayStep)
    (hden : 0 < den)
    (hne : 0 < steps.length)
    (hsum : (steps.map DayStep.billDue).sum = unsmoothed)
    (hlast : ∃ s, steps[steps.length - 1]? = some s ∧ s.elapsedNum = den)
    (hover : limit < projected - smoothed) :
    ∃ d, runsOutAfter spent (limit - spent) (unsmoothed + smoothed) paidByTransfer projected den steps = some d := by
  obtain ⟨_, hNone⟩ := runsOutAfter_spec limit spent (unsmoothed + smoothed) paidByTransfer projected den steps
  cases hres : runsOutAfter spent (limit - spent) (unsmoothed + smoothed) paidByTransfer projected den steps with
  | some d => exact ⟨d, rfl⟩
  | none =>
    have hall := hNone.mp hres
    have hle := hall (steps.length - 1) (by omega)
    obtain ⟨s, hs, hnum⟩ := hlast
    have htake : steps.take (steps.length - 1 + 1) = steps := by
      rw [show steps.length - 1 + 1 = steps.length by omega, List.take_length]
    unfold otherAt at hle
    rw [htake, hsum, hs] at hle
    simp only [Option.map_some, Option.getD_some, hnum] at hle
    rw [round_exact _ den hden] at hle
    omega

/-- **Monotonicity of running total across days.** When `rest ≥ 0`, all bill parts are
non-negative, and `elapsedNum` increases with day index, `otherAt` is non-decreasing. -/
theorem otherAt_mono (rest initBills : Int) (den : Nat) (steps : List DayStep)
    (hrest : 0 ≤ rest)
    (hbills : ∀ s ∈ steps, 0 ≤ s.billDue)
    (hinc : ∀ (i j : Nat) (s1 s2 : DayStep), i ≤ j → steps[i]? = some s1 → steps[j]? = some s2 → s1.elapsedNum ≤ s2.elapsedNum)
    (i j : Nat) (hij : i ≤ j) (hj : j < steps.length) :
    otherAt rest initBills den steps i ≤ otherAt rest initBills den steps j := by
  have hi : i < steps.length := Nat.lt_of_le_of_lt hij hj
  have hgetI : steps[i]? = some steps[i] := List.getElem?_eq_getElem hi
  have hgetJ : steps[j]? = some steps[j] := List.getElem?_eq_getElem hj
  have hnum := hinc i j steps[i] steps[j] hij hgetI hgetJ
  have hmul : rest * (steps[i].elapsedNum : Int) ≤ rest * (steps[j].elapsedNum : Int) :=
    Int.mul_le_mul_of_nonneg_left (Int.ofNat_le.mpr hnum) hrest
  have hround := round_mono den hmul
  have htake : ((steps.take (i + 1)).map DayStep.billDue).sum ≤
      ((steps.take (j + 1)).map DayStep.billDue).sum := by
    have hnonneg : ∀ x ∈ steps.map DayStep.billDue, 0 ≤ x := by
      intro x hx
      rw [List.mem_map] at hx
      obtain ⟨s, hs, rfl⟩ := hx
      exact hbills s hs
    have hsplit : steps.take (j + 1) = steps.take (i + 1) ++ (steps.drop (i + 1)).take (j - i) := by
      have h1 := List.take_add (l := steps) (i := i + 1) (j := j - i)
      rw [show i + 1 + (j - i) = j + 1 by omega] at h1
      exact h1
    rw [hsplit, List.map_append, List.sum_append]
    suffices hnn : 0 ≤ (((steps.drop (i + 1)).take (j - i)).map DayStep.billDue).sum by omega
    have hmem : ∀ s ∈ (steps.drop (i + 1)).take (j - i), 0 ≤ s.billDue := fun s hs =>
      hbills s (List.mem_of_mem_drop (List.mem_of_mem_take hs))
    clear hsplit hnonneg hround hmul hnum hgetI hgetJ hi hj hij hinc hbills hrest
    generalize (steps.drop (i + 1)).take (j - i) = tail at hmem ⊢
    induction tail with
    | nil => simp
    | cons t ts iht =>
      have ht := hmem t (by simp)
      have hts := iht (fun x hx => hmem x (by simp [hx]))
      simp only [List.map_cons, List.sum_cons]
      omega
  unfold otherAt
  rw [hgetI, hgetJ]
  simp only [Option.map_some, Option.getD_some]
  omega

/-! ### What was added to one period or carried into it, in the days of a window (`budgeting.RaiseInWindow`) -/

/-- `monthParts` of `internal/budgeting/plan_spans.go`: it is divided by the days of every month. -/
def monthParts : Nat := 377580

/-- Parts of the months in the window: for each month the days that count, and the days it has. -/
def windowParts (months : List (Nat × Nat)) : Nat :=
  (months.map fun m => m.1 * (monthParts / m.2)).sum

/-- `budgeting.RaiseInWindow`: a period of a rhythm with `perYear` periods a year, which counts for `days` of the
`whole` days it would have if nothing had cut it short. -/
def raiseInWindow (by_ : Int) (perYear whole days : Nat) (months : List (Nat × Nat)) : Int :=
  round (by_ * ((perYear * whole * windowParts months : Nat) : Int)) (12 * days * monthParts)

/-- **The same part as the limit has.** In a month of `len` days the limit of a whole period counts `perYear / 12`
for the month and `d / len` of that for `d` days, and one that was cut short has only `days / whole` of it. -/
theorem raise_counts_as_limit (perYear whole days d len : Nat) (hlen : len ∣ monthParts) :
    (perYear * whole * windowParts [(d, len)]) * (12 * len * days) =
    (12 * days * monthParts) * (perYear * whole * d) := by
  obtain ⟨k, hk⟩ := hlen
  by_cases h0 : len = 0
  · subst h0; simp [monthParts] at hk
  · have hdiv : monthParts / len = k := by
      rw [hk]; exact Nat.mul_div_cancel_left k (Nat.pos_of_ne_zero h0)
    simp only [windowParts, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero, hdiv]
    rw [hk]
    ac_rfl

/-- Every month has a number of days that `monthParts` can be divided by. -/
theorem monthParts_divides : 28 ∣ monthParts ∧ 29 ∣ monthParts ∧ 30 ∣ monthParts ∧ 31 ∣ monthParts := by
  decide

/-- **Nothing is lost.** Over all months of a whole period, what was added counts in full: a month, a quarter of
three months, a year of twelve. -/
theorem raise_whole_period (by_ : Int) (perYear days k : Nat) (months : List (Nat × Nat))
    (hd : 0 < days) (hk : perYear * k = 12) (hparts : windowParts months = k * monthParts) :
    raiseInWindow by_ perYear days days months = by_ := by
  unfold raiseInWindow
  have h : perYear * days * windowParts months = 12 * days * monthParts := by
    rw [hparts, ← hk]; ac_rfl
  rw [h]
  exact round_exact _ _ (Nat.mul_pos (Nat.mul_pos (by omega) hd) (by decide))

/-- **What moves between two budgets with the same periods changes nothing together.** -/
theorem raise_move_cancels (by_ : Int) (perYear whole days : Nat) (months : List (Nat × Nat)) :
    raiseInWindow (-by_) perYear whole days months + raiseInWindow by_ perYear whole days months = 0 := by
  unfold raiseInWindow
  rw [Int.neg_mul, round_neg]
  omega

/-! ### `wholeLimit` across several overlapping periods -/

/-- One period of a budget overlapping the viewed window `[p.from, p.to)`. `raised` is `raiseInWindow` of its boost, and
`carry` that of what was carried into it. -/
structure PeriodAdj where
  valid : Bool
  raised : Int
  hasCarry : Bool
  carry : Int
  deriving DecidableEq, Repr

/-- Extra limit (what was added, and what was carried into the first period) across a budget's
overlapping periods. Mirrors the inner `for first := true` loop of `picture.wholeLimit`. -/
def wholeLimitWalk : Bool → List PeriodAdj → Int
  | _, [] => 0
  | first, p :: rest =>
    let cur :=
      if !p.valid then 0
      else p.raised + if first && p.hasCarry then p.carry else 0
    cur + wholeLimitWalk false rest

/-- Total `wholeLimit` across all spending budgets: `WindowPlan` plus what was added to each budget's periods
and first-period carry-in. Mirrors `picture.wholeLimit`. -/
def wholeLimitTotal (planned : Int) (budgets : List (List PeriodAdj)) : Int :=
  planned + (budgets.map (wholeLimitWalk true)).sum

/-- **Single full-period exactness.** For a single valid period filling the view, for which `raise_whole_period` says
that both count in full, `wholeLimitTotal` equals `planned + boost + carry` (matching
`Line.Limit = Base + Raised + CarriedIn`). -/
theorem wholeLimit_single_full (planned : Int) (p : PeriodAdj)
    (hv : p.valid = true) (boost carry : Int) (perYear days k : Nat) (months : List (Nat × Nat))
    (hd : 0 < days) (hk : perYear * k = 12) (hparts : windowParts months = k * monthParts)
    (hr : p.raised = raiseInWindow boost perYear days days months)
    (hc : p.carry = raiseInWindow carry perYear days days months) :
    wholeLimitTotal planned [[p]] =
    planned + boost + if p.hasCarry then carry else 0 := by
  rw [raise_whole_period _ perYear days k months hd hk hparts] at hr hc
  unfold wholeLimitTotal
  simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, wholeLimitWalk,
    hv, Bool.not_true, Bool.false_eq_true, ↓reduceIte, Bool.true_and, hr, hc]
  omega

/-- **Later periods never add carry-in again.** Carry-in on any period after the first
is completely ignored by `wholeLimitWalk`, because a later period's carry-in is already part
of an earlier period's limit. -/
theorem wholeLimit_later_ignores_carry (p0 p1 : PeriodAdj) (rest : List PeriodAdj)
    (hc : Bool) (c : Int) :
    wholeLimitWalk true (p0 :: { p1 with hasCarry := hc, carry := c } :: rest) =
    wholeLimitWalk true (p0 :: p1 :: rest) := by
  simp only [wholeLimitWalk, Bool.false_and, Bool.false_eq_true, ↓reduceIte]

/-- **Zero adjustments preserve WindowPlan.** When nothing was added to any overlapping period
and there is zero carry-in, `wholeLimitTotal` equals `planned`. -/
theorem wholeLimit_zero_adj (planned : Int) (budgets : List (List PeriodAdj))
    (hzero : ∀ ps ∈ budgets, ∀ p ∈ ps, p.raised = 0 ∧ p.carry = 0) :
    wholeLimitTotal planned budgets = planned := by
  have hwalk : ∀ (first : Bool) (ps : List PeriodAdj),
      (∀ p ∈ ps, p.raised = 0 ∧ p.carry = 0) →
      wholeLimitWalk first ps = 0 := by
    intro first ps hp
    induction ps generalizing first with
    | nil => rfl
    | cons p rest ih =>
      obtain ⟨hb, hc⟩ := hp p (by simp)
      have hr := ih false (fun x hx => hp x (by simp [hx]))
      unfold wholeLimitWalk
      rw [hr, hb, hc]
      cases p.valid <;> cases first <;> cases p.hasCarry <;> simp
  have hmap : (budgets.map (wholeLimitWalk true)).sum = 0 := by
    induction budgets with
    | nil => simp
    | cons ps rest ih =>
      have h1 := hwalk true ps (hzero ps (by simp))
      have h2 := ih (fun x hx => hzero x (by simp [hx]))
      simp only [List.map_cons, List.sum_cons, h1, h2]
      omega
  unfold wholeLimitTotal
  rw [hmap]
  omega

end CashFlux.BudgetsWhole
