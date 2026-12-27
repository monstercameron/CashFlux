/-
SPDX-License-Identifier: MIT

End-of-period movement and month-close arithmetic:
- Leftover sweep (`leftover.go`, `budgeting.ComputeSweepWithRates`, `goals.EarmarkRoom`/`Earmark`):
  eligibility filtering, all-or-nothing rate guard, per-budget non-overgiving, room capping,
  conservation of account earmarks + free room, and exact undo inverse;
- Month closing (`closing.go`, `monthclose.CopyBoosts`):
  Over / Left partition conservation, saving-budget isolation, invalid-rate propagation,
  idempotent raise copy with exact undo inverse, and AdjustPreview totals.

Reuses `CashFlux.Budgets` (`adjusted`).
Go: internal/kernel/budgets/leftover.go, internal/kernel/budgets/closing.go,
internal/budgeting/sweep.go, internal/monthclose/monthclose.go.
-/
import CashFlux.Budgets

namespace CashFlux.BudgetsClosing

/-! ### Leftover sweep (`leftover.go` + `budgeting.ComputeSweepWithRates`) -/

/-- One budget examined for a month-close leftover sweep. -/
structure SweepItem where
  participates : Bool
  alreadySwept : Bool
  isSaving : Bool
  rollover : Bool
  isMonthly : Bool
  isEnvelope : Bool
  missingRate : Bool
  remaining : Int      -- converted remaining in base currency (when !missingRate)
  deriving DecidableEq, Repr

/-- Whether a budget is eligible to participate in a leftover sweep.
Mirrors `SweepConfig.eligibleForSweep` in `internal/budgeting/sweep.go` and `excluded` in `leftover.go`. -/
def SweepItem.eligible (b : SweepItem) : Bool :=
  b.participates && !b.alreadySwept && !b.isSaving && !b.rollover && b.isMonthly && !b.isEnvelope

/-- What one budget contributes to the sweep: `0` when ineligible or non-positive, else `remaining`. -/
def SweepItem.gives (b : SweepItem) : Int :=
  if b.eligible && decide (0 < b.remaining) then b.remaining else 0

/-- Evaluate a leftover sweep across budgets when `enabled = true` and `pooled = false`.
Returns `none` if any eligible budget has a missing exchange rate (all-or-nothing guard).
Mirrors `ComputeSweepWithRates` + `leftover.go`. -/
def sweepFound (enabled pooled : Bool) (items : List SweepItem) : Option Int :=
  if !enabled || pooled then some 0
  else if items.any (fun b => b.eligible && b.missingRate) then none
  else some ((items.map SweepItem.gives).sum)

/-- **No budget gives more than it has**, and ineligible or overspent budgets give nothing. -/
theorem sweepItem_gives_bounds (b : SweepItem) :
    0 ≤ b.gives ∧ b.gives ≤ max 0 b.remaining ∧
    (b.eligible = false → b.gives = 0) ∧
    (b.remaining ≤ 0 → b.gives = 0) := by
  unfold SweepItem.gives
  refine ⟨?_, ?_, ?_, ?_⟩
  · split
    · rename_i h; simp only [Bool.and_eq_true, decide_eq_true_eq] at h; omega
    · omega
  · split
    · rename_i h; simp only [Bool.and_eq_true, decide_eq_true_eq] at h; omega
    · omega
  · intro he; simp [he]
  · intro hr
    have hdec : decide (0 < b.remaining) = false := decide_eq_false (by omega)
    simp [hdec]

/-- **All-or-nothing rate guard.** If any eligible budget lacks an exchange rate while the
sweep is active, `sweepFound` withholds the entire plan (`none`). -/
theorem sweepFound_fails_on_missing (items : List SweepItem) (b : SweepItem)
    (hmem : b ∈ items) (helig : b.eligible = true) (hmiss : b.missingRate = true) :
    sweepFound true false items = none := by
  unfold sweepFound
  have hany : items.any (fun x => x.eligible && x.missingRate) = true := by
    rw [List.any_eq_true]
    exact ⟨b, hmem, by simp [helig, hmiss]⟩
  simp [hany]

/-- **Found is non-negative and equals the exact sum of per-budget contributions.** -/
theorem sweepFound_conserves (enabled pooled : Bool) (items : List SweepItem) (found : Int)
    (h : sweepFound enabled pooled items = some found) :
    0 ≤ found ∧
    (enabled = true → pooled = false → found = (items.map SweepItem.gives).sum) := by
  have hsumNN : ∀ l : List SweepItem, 0 ≤ (l.map SweepItem.gives).sum := by
    intro l
    induction l with
    | nil => simp
    | cons x xs ih =>
      have hx := (sweepItem_gives_bounds x).1
      simp only [List.map_cons, List.sum_cons]
      omega
  unfold sweepFound at h
  cases enabled <;> cases pooled
  · simp only [Bool.not_false, Bool.true_or, ↓reduceIte] at h
    cases h; exact ⟨by omega, fun he _ => by contradiction⟩
  · simp only [Bool.not_false, Bool.true_or, ↓reduceIte] at h
    cases h; exact ⟨by omega, fun he _ => by contradiction⟩
  · simp only [Bool.not_true, Bool.false_or, Bool.false_eq_true, ↓reduceIte] at h
    split at h
    · contradiction
    · cases h; exact ⟨hsumNN items, fun _ _ => rfl⟩
  · simp only [Bool.not_true, Bool.false_or, ↓reduceIte] at h
    cases h; exact ⟨by omega, fun _ hp => by contradiction⟩

/-- Account earmark state before/after moving leftover money to a goal. -/
structure EarmarkState where
  earmarked : Int
  room : Int
  deriving DecidableEq, Repr

/-- Result of moving `found` leftover against an account with `room` available.
Mirrors `leftover.go:167-169` (`Amount = min(Found, room)`) and `MoveLeftover` (`goals.Earmark`). -/
def moveLeftover (found : Int) (st : EarmarkState) : Int × Int × EarmarkState :=
  let moved := max 0 (min found st.room)
  let unmoved := found - moved
  (moved, unmoved, ⟨st.earmarked + moved, st.room - moved⟩)

/-- Arithmetic undo of `moveLeftover`: subtracts `moved` from `earmarked` and returns it to `room`. -/
def undoMoveLeftover (moved : Int) (st : EarmarkState) : EarmarkState :=
  ⟨st.earmarked - moved, st.room + moved⟩

/-- **Nothing is created or lost when moving leftover**, and moved never exceeds either
what budgets had (`found`) or what the account can hold (`room`). -/
theorem moveLeftover_conserves (found : Int) (st : EarmarkState)
    (hf : 0 ≤ found) (hr : 0 ≤ st.room) :
    let (moved, unmoved, st') := moveLeftover found st
    0 ≤ moved ∧ moved ≤ found ∧ moved ≤ st.room ∧
    moved + unmoved = found ∧
    0 ≤ st'.room ∧
    st'.earmarked + st'.room = st.earmarked + st.room := by
  unfold moveLeftover
  dsimp only
  omega

/-- **Undo gives back exactly what was there.** Applying `undoMoveLeftover` after
`moveLeftover` restores the exact prior `(earmarked, room)` state. -/
theorem moveLeftover_undo_exact (found : Int) (st : EarmarkState) :
    let (moved, _, st') := moveLeftover found st
    undoMoveLeftover moved st' = st := by
  unfold moveLeftover undoMoveLeftover
  cases st
  simp only
  congr 1 <;> omega

/-! ### Month closing partition (`closing.go`) -/

/-- One budget row examined by `service.Closing`. -/
structure ClosingItem where
  isSaving : Bool
  valid : Bool
  remaining : Int      -- remaining in base currency (when valid)
  deriving DecidableEq, Repr

/-- Output of `Closing` partition across spending budgets. -/
structure ClosingOut where
  overTotal : Int
  leftTotal : Int
  missing : Bool
  deriving DecidableEq, Repr

/-- Partition budgets into `OverTotal` (sum of `-remaining` for `remaining < 0`) and
`Left` (sum of `remaining` for `remaining ≥ 0`), skipping saving budgets and flagging
missing rates on both totals when any non-saving budget is invalid.
Mirrors `closing.go:63-80`. -/
def closingStep (acc : ClosingOut) (b : ClosingItem) : ClosingOut :=
  if b.isSaving then acc
  else if !b.valid then { acc with missing := true }
  else if b.remaining < 0 then { acc with overTotal := acc.overTotal + (-b.remaining) }
  else { acc with leftTotal := acc.leftTotal + b.remaining }

def closingTotals (items : List ClosingItem) : ClosingOut :=
  items.foldl closingStep ⟨0, 0, false⟩

private theorem closingStep_add (a b : ClosingOut) (x : ClosingItem) :
    closingStep ⟨a.overTotal + b.overTotal, a.leftTotal + b.leftTotal, a.missing || b.missing⟩ x =
    let s := closingStep b x
    ⟨a.overTotal + s.overTotal, a.leftTotal + s.leftTotal, a.missing || s.missing⟩ := by
  unfold closingStep
  cases x.isSaving <;> cases x.valid
  all_goals simp only [Bool.not_true, Bool.not_false, Bool.false_eq_true, ↓reduceIte]
  · simp [Bool.or_true]
  · split <;> simp <;> omega

private theorem foldl_closingStep_shift (a : ClosingOut) (items : List ClosingItem) :
    ∀ b : ClosingOut,
      items.foldl closingStep ⟨a.overTotal + b.overTotal, a.leftTotal + b.leftTotal, a.missing || b.missing⟩ =
      let s := items.foldl closingStep b
      ⟨a.overTotal + s.overTotal, a.leftTotal + s.leftTotal, a.missing || s.missing⟩ := by
  induction items with
  | nil => intro b; rfl
  | cons x xs ih =>
    intro b
    simp only [List.foldl_cons]
    rw [closingStep_add a b x]
    exact ih (closingStep b x)

private theorem closingTotals_cons (x : ClosingItem) (xs : List ClosingItem) :
    closingTotals (x :: xs) =
    let h := closingStep ⟨0, 0, false⟩ x
    let t := closingTotals xs
    ⟨h.overTotal + t.overTotal, h.leftTotal + t.leftTotal, h.missing || t.missing⟩ := by
  unfold closingTotals
  simp only [List.foldl_cons]
  have hz : closingStep ⟨0, 0, false⟩ x =
      ⟨(closingStep ⟨0, 0, false⟩ x).overTotal + 0,
       (closingStep ⟨0, 0, false⟩ x).leftTotal + 0,
       (closingStep ⟨0, 0, false⟩ x).missing || false⟩ := by
    cases closingStep ⟨0, 0, false⟩ x
    simp
  conv => lhs; rw [hz]
  exact foldl_closingStep_shift _ xs ⟨0, 0, false⟩

/-- **Closing conservation.** Across all valid spending budgets,
`Left - OverTotal = sum(remaining)`, with `0 ≤ OverTotal` and `0 ≤ Left`. -/
theorem closingTotals_conserves (items : List ClosingItem) :
    let c := closingTotals items
    0 ≤ c.overTotal ∧ 0 ≤ c.leftTotal ∧
    c.leftTotal - c.overTotal =
      ((items.filter (fun b => !b.isSaving && b.valid)).map ClosingItem.remaining).sum := by
  induction items with
  | nil => simp [closingTotals]
  | cons x xs ih =>
    dsimp only at ih ⊢
    rw [closingTotals_cons x xs]
    rcases x with ⟨isSav, isVal, rem⟩
    cases isSav <;> cases isVal
    · simp only [closingStep, Bool.not_false, Bool.and_false, Bool.false_eq_true, ↓reduceIte,
        List.filter_cons, Int.zero_add]
      omega
    · simp only [closingStep, Bool.not_false, Bool.not_true, Bool.and_true, Bool.false_eq_true,
        ↓reduceIte, List.filter_cons, List.map_cons, List.sum_cons]
      split <;> dsimp only <;> omega
    · simp only [closingStep, Bool.not_true, Bool.false_and, Bool.false_eq_true, ↓reduceIte,
        List.filter_cons, Int.zero_add]
      omega
    · simp only [closingStep, Bool.not_true, Bool.false_and, Bool.false_eq_true, ↓reduceIte,
        List.filter_cons, Int.zero_add]
      omega

/-- **Saving budgets are isolated from Closing Over/Left totals.** -/
theorem closingTotals_saving_isolated (x : ClosingItem) (xs : List ClosingItem)
    (hs : x.isSaving = true) :
    closingTotals (x :: xs) = closingTotals xs := by
  unfold closingTotals
  simp [closingStep, hs]

/-- **Any invalid spending budget marks Closing totals incomplete.** -/
theorem closingTotals_invalid_marks_missing (items : List ClosingItem) (x : ClosingItem)
    (hmem : x ∈ items) (hspend : x.isSaving = false) (hinv : x.valid = false) :
    (closingTotals items).missing = true := by
  induction items with
  | nil => simp at hmem
  | cons y ys ih =>
    rw [closingTotals_cons y ys]
    rcases List.mem_cons.mp hmem with rfl | htail
    · simp [closingStep, hspend, hinv]
    · simp [ih htail]

/-! ### Copying raises (`monthclose.CopyBoosts` / `CopyRaises`) and Undo -/

/-- State of a budget's reviewed period top-up and next period's boost/top-up. -/
structure RaiseState where
  lastTopup : Int
  nextBoost : Int
  nextTopup : Int
  deriving DecidableEq, Repr

/-- Amount `monthclose.CopyBoosts` copies into the next period. -/
def copyRaiseAmount (s : RaiseState) : Int :=
  if 0 < s.lastTopup ∧ s.nextBoost = 0 ∧ s.nextTopup = 0 then s.lastTopup else 0

/-- Apply `CopyRaises` (`WithPeriodBoostChecked(target, amount)`). -/
def applyCopyRaise (s : RaiseState) : Int × RaiseState :=
  let amt := copyRaiseAmount s
  (amt, ⟨s.lastTopup, s.nextBoost + amt, s.nextTopup + amt⟩)

/-- Arithmetic undo of `CopyRaises`. -/
def undoCopyRaise (amt : Int) (s : RaiseState) : RaiseState :=
  ⟨s.lastTopup, s.nextBoost - amt, s.nextTopup - amt⟩

/-- **CopyRaises is non-negative, never stacks, and is idempotent.** -/
theorem applyCopyRaise_idempotent (s : RaiseState) :
    let (amt, s1) := applyCopyRaise s
    0 ≤ amt ∧ amt ≤ max 0 s.lastTopup ∧
    copyRaiseAmount s1 = 0 ∧
    (applyCopyRaise s1).2 = s1 := by
  unfold applyCopyRaise copyRaiseAmount
  dsimp only
  split
  · rename_i h
    have h2 : ¬(0 < s.lastTopup ∧ s.nextBoost + s.lastTopup = 0 ∧ s.nextTopup + s.lastTopup = 0) := by omega
    simp only [h2, ↓reduceIte, Int.add_zero]
    exact ⟨by omega, by omega, trivial, trivial⟩
  · rename_i h
    simp only [Int.add_zero, h, ↓reduceIte]
    exact ⟨by omega, by omega, trivial, trivial⟩

/-- **Undo of CopyRaises gives back exactly what was there.** -/
theorem applyCopyRaise_undo_exact (s : RaiseState) :
    let (amt, s1) := applyCopyRaise s
    undoCopyRaise amt s1 = s := by
  unfold applyCopyRaise undoCopyRaise
  cases s
  simp only
  congr 1 <;> omega

/-! ### AdjustPreview totals (`closing.go:AdjustPreview.addUp`) -/

/-- One line in `AdjustPreview.Changes`. -/
structure PreviewLine where
  period : Nat
  currency : Nat
  before : Int
  after : Int
  deriving DecidableEq, Repr

/-- Compute `(Before, After)` totals when all lines share the first line's period and currency,
else `none`. Mirrors `AdjustPreview.addUp` in `internal/kernel/budgets/closing.go`. -/
def previewTotals : List PreviewLine → Option (Int × Int)
  | [] => none
  | first :: rest =>
    if rest.all (fun l => l.period == first.period && l.currency == first.currency) then
      some (first.before + (rest.map PreviewLine.before).sum,
            first.after + (rest.map PreviewLine.after).sum)
    else
      none

/-- **AdjustPreview conserves the sum of per-budget deltas** whenever totals are shown. -/
theorem previewTotals_conserves_deltas (lines : List PreviewLine) (totBefore totAfter : Int)
    (h : previewTotals lines = some (totBefore, totAfter)) :
    totAfter - totBefore = (lines.map (fun l => l.after - l.before)).sum := by
  have hsum : ∀ ls : List PreviewLine,
      (ls.map PreviewLine.after).sum - (ls.map PreviewLine.before).sum =
      (ls.map (fun l => l.after - l.before)).sum := by
    intro ls
    induction ls with
    | nil => simp
    | cons x xs ih => simp only [List.map_cons, List.sum_cons]; omega
  cases lines with
  | nil => simp [previewTotals] at h
  | cons first rest =>
    simp only [previewTotals] at h
    split at h
    · cases h
      have hr := hsum rest
      simp only [List.map_cons, List.sum_cons]
      omega
    · contradiction

/-- **Mixed periods or currencies never produce a combined total.** -/
theorem previewTotals_none_on_mismatch (first other : PreviewLine) (rest : List PreviewLine)
    (hmem : other ∈ rest)
    (hmis : other.period ≠ first.period ∨ other.currency ≠ first.currency) :
    previewTotals (first :: rest) = none := by
  unfold previewTotals
  have hall : rest.all (fun l => l.period == first.period && l.currency == first.currency) = false := by
    cases ha : rest.all (fun l => l.period == first.period && l.currency == first.currency)
    · rfl
    · rw [List.all_eq_true] at ha
      have h1 := ha other hmem
      simp only [Bool.and_eq_true, beq_iff_eq] at h1
      omega
  simp [hall]

end CashFlux.BudgetsClosing
