/-
SPDX-License-Identifier: MIT

End-of-period movement and month-close arithmetic:
- Leftover sweep (`leftover.go`, `budgeting.ComputeSweepWithRates`, `goals.EarmarkRoom`/`Earmark`):
  eligibility filtering (including saving and tracking-only isolation), transfer-paid bill deduction
  (`Budgets.periodLeft`), all-or-nothing rate guard, never more than the month hands on, room capping,
  conservation of account earmarks + free room, and exact undo inverse;
- What a month hands on (`together.go`): what one budget spent too much is gone for the others, a purchase
  counts once however many budgets track it, and what stays in the budgets that carry over, what goes to
  the next month and what came from nowhere add up to what is left;
- Month closing (`closing.go`, `monthclose.CopyBoosts`):
  per-period Over / Left partition across every period ending in the closed month, transfer-paid
  bill deduction, saving and tracking-only isolation, invalid-rate propagation, idempotent raise copy
  with exact undo inverse, and AdjustPreview totals.

Reuses `CashFlux.Budgets` (`adjusted`, `periodLeft`).
Go: internal/kernel/budgets/leftover.go, internal/kernel/budgets/closing.go, internal/kernel/budgets/together.go,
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
  trackingOnly : Bool
  rollover : Bool
  isMonthly : Bool
  isEnvelope : Bool
  missingRate : Bool
  limit : Int
  spent : Int
  paidByTransfer : Nat
  deriving DecidableEq, Repr

/-- What the budget's period truly left: `limit - spent - paidByTransfer`. -/
def SweepItem.trulyLeft (b : SweepItem) : Int :=
  Budgets.periodLeft (b.limit - b.spent) b.paidByTransfer

/-- Whether a budget is eligible to participate in a leftover sweep.
Mirrors `SweepConfig.eligibleForSweep` in `internal/budgeting/sweep.go` and `excluded` in `leftover.go`. -/
def SweepItem.eligible (b : SweepItem) : Bool :=
  b.participates && !b.alreadySwept && !b.isSaving && !b.trackingOnly &&
    !b.rollover && b.isMonthly && !b.isEnvelope

/-- What one budget adds to the sweep: what it has left, negative when it is over, or `0` when it takes no part. -/
def SweepItem.gives (b : SweepItem) : Int :=
  if b.eligible then b.trulyLeft else 0

/-- What one budget adds to what the month hands on: a budget that saves up, only tracks, carries over or has no
figures adds nothing. -/
def SweepItem.handsOn (b : SweepItem) : Int :=
  if b.isSaving || b.trackingOnly || b.rollover || b.isEnvelope || b.missingRate then 0 else b.trulyLeft

/-- What was moved to a goal before, for another member. -/
def SweepItem.moved (b : SweepItem) : Int :=
  if b.alreadySwept then b.handsOn else 0

/-- What the month hands on: all of it together, and never less than nothing (`Closing.Goes`). -/
def handedOn (items : List SweepItem) : Int := max 0 (items.map SweepItem.handsOn).sum

/-- Evaluate a leftover sweep across budgets when `enabled = true` and `pooled = false`: what the chosen budgets have
left together, but not more than the month still hands on.
Returns `none` if any eligible budget has a missing exchange rate (all-or-nothing guard).
Mirrors `ComputeSweepWithRates` + `canMove` in `leftover.go`. -/
def sweepFound (enabled pooled : Bool) (items : List SweepItem) : Option Int :=
  if !enabled || pooled then some 0
  else if items.any (fun b => b.eligible && b.missingRate) then none
  else some (max 0 (min (items.map SweepItem.gives).sum
    (handedOn items - max 0 (items.map SweepItem.moved).sum)))

/-- **Leftover is never more than what was really left**, and an ineligible budget gives nothing. -/
theorem sweepItem_gives_bounds (b : SweepItem) :
    b.gives ≤ max 0 b.trulyLeft ∧ b.gives ≤ max 0 (b.limit - b.spent) ∧
    (b.eligible = false → b.gives = 0) := by
  have htr : b.trulyLeft ≤ b.limit - b.spent := by
    unfold SweepItem.trulyLeft Budgets.periodLeft Budgets.afterTransfer
    omega
  unfold SweepItem.gives
  refine ⟨?_, ?_, ?_⟩
  · split <;> omega
  · split <;> omega
  · intro he; simp [he]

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

/-- **A goal never gets more than the month hands on**, less what it got before, nor more than the chosen budgets
have left together. -/
theorem sweepFound_bounds (enabled pooled : Bool) (items : List SweepItem) (found : Int)
    (h : sweepFound enabled pooled items = some found) :
    0 ≤ found ∧ found ≤ handedOn items ∧
    (0 < found → found ≤ (items.map SweepItem.gives).sum ∧
      found + max 0 (items.map SweepItem.moved).sum ≤ handedOn items) := by
  have hh : 0 ≤ handedOn items := by unfold handedOn; omega
  unfold sweepFound at h
  split at h
  · cases h; exact ⟨by omega, hh, fun hp => by omega⟩
  · split at h
    · contradiction
    · cases h
      refine ⟨by omega, by omega, fun hp => ⟨by omega, by omega⟩⟩

/-- **When all budgets take part, the goal gets exactly what the month hands on.** -/
theorem sweepFound_all (items : List SweepItem)
    (hall : ∀ b ∈ items, b.eligible = true ∧ b.missingRate = false) :
    sweepFound true false items = some (handedOn items) := by
  have hany : items.any (fun b => b.eligible && b.missingRate) = false := by
    rw [List.any_eq_false]
    intro b hb
    simp [(hall b hb).2]
  have hsame : (items.map SweepItem.gives).sum = (items.map SweepItem.handsOn).sum ∧
      (items.map SweepItem.moved).sum = 0 := by
    clear hany
    induction items with
    | nil => simp
    | cons x xs ih =>
      have hx := hall x (by simp)
      have hr := ih (fun b hb => hall b (by simp [hb]))
      have he := hx.1
      unfold SweepItem.eligible at he
      simp only [Bool.and_eq_true, Bool.not_eq_true'] at he
      have h1 : x.gives = x.handsOn := by
        unfold SweepItem.gives SweepItem.handsOn
        simp [hx.1, hx.2, he]
      have h2 : x.moved = 0 := by
        unfold SweepItem.moved
        simp [he]
      simp only [List.map_cons, List.sum_cons]
      omega
  unfold sweepFound
  simp only [hany, Bool.not_true, Bool.or_false, Bool.false_eq_true, ↓reduceIte, hsame.1, hsame.2]
  unfold handedOn
  congr 1
  omega

/-- **A cover changes nothing in what the month hands on**: what one budget gives, another one gets. -/
theorem handedOn_cover (a b : SweepItem) (rest : List SweepItem) (n : Int)
    (ha : (a.isSaving || a.trackingOnly || a.rollover || a.isEnvelope || a.missingRate) = false)
    (hb : (b.isSaving || b.trackingOnly || b.rollover || b.isEnvelope || b.missingRate) = false) :
    handedOn ({ a with limit := a.limit - n } :: { b with limit := b.limit + n } :: rest) =
      handedOn (a :: b :: rest) := by
  unfold handedOn SweepItem.handsOn SweepItem.trulyLeft Budgets.periodLeft Budgets.afterTransfer
  simp only [List.map_cons, List.sum_cons, ha, hb, Bool.false_eq_true, ↓reduceIte]
  omega

/-! ### What is left, what stays and what goes (`together.go`) -/

/-- What one budget allowed in its periods that ended, and the part of it that came from nowhere. -/
structure Allowed where
  carries : Bool
  limit : Int
  topup : Nat
  deriving DecidableEq, Repr

/-- A purchase (or a bill) and whether a budget that carries over counts it, and one that does not. -/
structure Purchase where
  amount : Int
  kept : Bool
  given : Bool
  deriving DecidableEq, Repr

/-- What budgets allowed less what is gone of them, each purchase once (`picture.leftTogether`). -/
def leftOnce (limits : List Int) (gone : List Int) : Int := limits.sum - gone.sum

def leftAll (bs : List Allowed) (ps : List Purchase) : Int :=
  leftOnce (bs.map (·.limit)) (ps.map fun p => if p.kept || p.given then p.amount else 0)

/-- What stays in the budgets that carry over (`monthEnd.stays`). -/
def leftStays (bs : List Allowed) (ps : List Purchase) : Int :=
  leftOnce (bs.map fun b => if b.carries then b.limit else 0) (ps.map fun p => if p.kept then p.amount else 0)

/-- What came from nowhere in the others, as far as it is still there (`monthEnd.added`). -/
def leftAdded (bs : List Allowed) (ps : List Purchase) : Int :=
  min (bs.map fun b => if b.carries then (0 : Int) else b.topup).sum (max 0 (leftAll bs ps - leftStays bs ps))

/-- What the next month counts as income (`monthEnd.goes`). -/
def leftGoes (bs : List Allowed) (ps : List Purchase) : Int :=
  max 0 (leftAll bs ps - leftStays bs ps - leftAdded bs ps)

/-- **The rest without the budgets that carry over is what the others allowed, less what only they count.** -/
theorem leftRest_eq (bs : List Allowed) (ps : List Purchase) :
    leftAll bs ps - leftStays bs ps =
      leftOnce (bs.map fun b => if b.carries then 0 else b.limit)
        (ps.map fun p => if p.given && !p.kept then p.amount else 0) := by
  have hb : (bs.map (·.limit)).sum = (bs.map fun b => if b.carries then b.limit else 0).sum +
      (bs.map fun b => if b.carries then 0 else b.limit).sum := by
    induction bs with
    | nil => simp
    | cons x xs ih =>
      simp only [List.map_cons, List.sum_cons]
      cases x.carries <;> simp <;> omega
  have hp : (ps.map fun p => if p.kept || p.given then p.amount else 0).sum =
      (ps.map fun p => if p.kept then p.amount else 0).sum +
      (ps.map fun p => if p.given && !p.kept then p.amount else 0).sum := by
    induction ps with
    | nil => simp
    | cons x xs ih =>
      simp only [List.map_cons, List.sum_cons]
      cases x.kept <;> cases x.given <;> simp at ih ⊢ <;> omega
  unfold leftAll leftStays leftOnce
  omega

/-- **What is left is what stays, what goes and what came from nowhere**, unless the budgets that do not carry over are
over together: then nothing goes. -/
theorem left_conserved (bs : List Allowed) (ps : List Purchase) :
    0 ≤ leftGoes bs ps ∧
    (leftStays bs ps ≤ leftAll bs ps → leftStays bs ps + leftGoes bs ps + leftAdded bs ps = leftAll bs ps) ∧
    (leftAll bs ps ≤ leftStays bs ps → leftGoes bs ps = 0) := by
  have ht : 0 ≤ (bs.map fun b => if b.carries then (0 : Int) else b.topup).sum := by
    induction bs with
    | nil => simp
    | cons x xs ih =>
      simp only [List.map_cons, List.sum_cons]
      cases x.carries <;> simp <;> omega
  unfold leftGoes leftAdded
  omega

/-- **The two cases of round 8.** $40 over in one budget is gone for the other, and a purchase that two budgets track is
gone once. -/
theorem left_round8 :
    leftGoes [⟨false, 146000, 0⟩, ⟨false, 6000, 0⟩] [⟨112416, false, true⟩, ⟨10000, false, true⟩] = 29584 ∧
    leftGoes [⟨false, 40000, 0⟩, ⟨false, 9913, 0⟩] [⟨9037, false, true⟩] = 40876 := by
  decide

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

/-! ### Month closing partition over every period ending in the month (`closing.go`) -/

/-- One evaluated period of a budget that ends within the closed month. -/
structure ClosingPeriod where
  valid : Bool
  limit : Int
  spent : Int
  paidByTransfer : Nat
  deriving DecidableEq, Repr

/-- What one period truly left: `limit - spent - paidByTransfer`. -/
def ClosingPeriod.trulyLeft (p : ClosingPeriod) : Int :=
  Budgets.periodLeft (p.limit - p.spent) p.paidByTransfer

/-- One budget examined by `service.Closing`, holding all of its periods that end within the month. -/
structure ClosingBudget where
  isSaving : Bool
  trackingOnly : Bool
  periods : List ClosingPeriod
  deriving DecidableEq, Repr

/-- The partition across spending budgets: what the periods that are over are over, and what the others have left. -/
structure ClosingOut where
  overTotal : Int
  leftTotal : Int
  missing : Bool
  deriving DecidableEq, Repr

/-- Combine one period into the closing totals, stopping on an invalid period (as `closeBudget` does). -/
def closingPeriodsStep : ClosingOut → List ClosingPeriod → ClosingOut
  | acc, [] => acc
  | acc, p :: rest =>
    if !p.valid then { acc with missing := true }
    else
      let rem := p.trulyLeft
      let next :=
        if rem < 0 then { acc with overTotal := acc.overTotal + (-rem) }
        else { acc with leftTotal := acc.leftTotal + rem }
      closingPeriodsStep next rest

/-- Partition all periods of one budget ending in the month, skipping saving and tracking-only budgets.
Mirrors `service.Closing` and `picture.closeBudget` in `internal/kernel/budgets/closing.go`. -/
def closingBudgetStep (acc : ClosingOut) (b : ClosingBudget) : ClosingOut :=
  if b.isSaving || b.trackingOnly then acc
  else closingPeriodsStep acc b.periods

def closingTotals (budgets : List ClosingBudget) : ClosingOut :=
  budgets.foldl closingBudgetStep ⟨0, 0, false⟩

/-- Valid prefix of a budget's periods evaluated before any invalid period halts the loop. -/
def validPrefix : List ClosingPeriod → List ClosingPeriod
  | [] => []
  | p :: rest => if p.valid then p :: validPrefix rest else []

/-- All evaluated periods across all non-saving, non-tracking budgets. -/
def evaluatedPeriods (budgets : List ClosingBudget) : List ClosingPeriod :=
  (budgets.filter (fun b => !b.isSaving && !b.trackingOnly)).flatMap (fun b => validPrefix b.periods)

private theorem closingPeriodsStep_shift (a : ClosingOut) (ps : List ClosingPeriod) :
    ∀ b : ClosingOut,
      closingPeriodsStep ⟨a.overTotal + b.overTotal, a.leftTotal + b.leftTotal, a.missing || b.missing⟩ ps =
      let s := closingPeriodsStep b ps
      ⟨a.overTotal + s.overTotal, a.leftTotal + s.leftTotal, a.missing || s.missing⟩ := by
  induction ps with
  | nil => intro b; rfl
  | cons p rest ih =>
    intro b
    unfold closingPeriodsStep
    cases p.valid
    · simp [Bool.or_true]
    · simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte]
      split
      · have h1 := ih { b with overTotal := b.overTotal + -p.trulyLeft }
        simpa [Int.add_assoc] using h1
      · have h1 := ih { b with leftTotal := b.leftTotal + p.trulyLeft }
        simpa [Int.add_assoc] using h1

private theorem closingBudgetStep_add (a b : ClosingOut) (x : ClosingBudget) :
    closingBudgetStep ⟨a.overTotal + b.overTotal, a.leftTotal + b.leftTotal, a.missing || b.missing⟩ x =
    let s := closingBudgetStep b x
    ⟨a.overTotal + s.overTotal, a.leftTotal + s.leftTotal, a.missing || s.missing⟩ := by
  unfold closingBudgetStep
  cases x.isSaving <;> cases x.trackingOnly
  · simp only [Bool.or_self, Bool.false_eq_true, ↓reduceIte]
    exact closingPeriodsStep_shift a x.periods b
  all_goals simp

private theorem foldl_closingBudgetStep_shift (a : ClosingOut) (bs : List ClosingBudget) :
    ∀ b : ClosingOut,
      bs.foldl closingBudgetStep ⟨a.overTotal + b.overTotal, a.leftTotal + b.leftTotal, a.missing || b.missing⟩ =
      let s := bs.foldl closingBudgetStep b
      ⟨a.overTotal + s.overTotal, a.leftTotal + s.leftTotal, a.missing || s.missing⟩ := by
  induction bs with
  | nil => intro b; rfl
  | cons x xs ih =>
    intro b
    simp only [List.foldl_cons]
    rw [closingBudgetStep_add a b x]
    exact ih (closingBudgetStep b x)

private theorem closingTotals_cons (x : ClosingBudget) (xs : List ClosingBudget) :
    closingTotals (x :: xs) =
    let h := closingBudgetStep ⟨0, 0, false⟩ x
    let t := closingTotals xs
    ⟨h.overTotal + t.overTotal, h.leftTotal + t.leftTotal, h.missing || t.missing⟩ := by
  unfold closingTotals
  simp only [List.foldl_cons]
  have hz : closingBudgetStep ⟨0, 0, false⟩ x =
      ⟨(closingBudgetStep ⟨0, 0, false⟩ x).overTotal + 0,
       (closingBudgetStep ⟨0, 0, false⟩ x).leftTotal + 0,
       (closingBudgetStep ⟨0, 0, false⟩ x).missing || false⟩ := by
    cases closingBudgetStep ⟨0, 0, false⟩ x
    simp
  conv => lhs; rw [hz]
  exact foldl_closingBudgetStep_shift _ xs ⟨0, 0, false⟩

private theorem closingPeriodsStep_conserves (ps : List ClosingPeriod) :
    let c := closingPeriodsStep ⟨0, 0, false⟩ ps
    0 ≤ c.overTotal ∧ 0 ≤ c.leftTotal ∧
    c.leftTotal = ((validPrefix ps).map (fun p => max 0 p.trulyLeft)).sum ∧
    c.leftTotal - c.overTotal = ((validPrefix ps).map ClosingPeriod.trulyLeft).sum := by
  induction ps with
  | nil => simp [closingPeriodsStep, validPrefix]
  | cons p rest ih =>
    dsimp only at ih ⊢
    unfold closingPeriodsStep validPrefix
    cases hp : p.valid
    · simp
    · simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
      split
      · rename_i hneg
        have hshift := closingPeriodsStep_shift ⟨-p.trulyLeft, 0, false⟩ rest ⟨0, 0, false⟩
        simp only [Int.add_zero, Bool.false_or] at hshift
        rw [show (⟨0 + -p.trulyLeft, 0, false⟩ : ClosingOut) = ⟨-p.trulyLeft + 0, 0 + 0, false || false⟩ by simp]
        rw [closingPeriodsStep_shift ⟨-p.trulyLeft, 0, false⟩ rest ⟨0, 0, false⟩]
        dsimp only
        omega
      · rename_i hnn
        rw [show (⟨0, 0 + p.trulyLeft, false⟩ : ClosingOut) = ⟨0 + 0, p.trulyLeft + 0, false || false⟩ by simp]
        rw [closingPeriodsStep_shift ⟨0, p.trulyLeft, false⟩ rest ⟨0, 0, false⟩]
        dsimp only
        omega

/-- **Closing conservation and leftover bound.** Across all evaluated periods of all spending
budgets ending in the month:
1. `0 ≤ OverTotal` and `0 ≤ Left`.
2. `Left` equals the exact sum of positive `trulyLeft` across those periods (never exceeding what
   was really left after transfer-paid bills).
3. `Left - OverTotal = sum(trulyLeft)`. -/
theorem closingTotals_conserves (budgets : List ClosingBudget) :
    let c := closingTotals budgets
    let ps := evaluatedPeriods budgets
    0 ≤ c.overTotal ∧ 0 ≤ c.leftTotal ∧
    c.leftTotal = (ps.map (fun p => max 0 p.trulyLeft)).sum ∧
    c.leftTotal - c.overTotal = (ps.map ClosingPeriod.trulyLeft).sum := by
  induction budgets with
  | nil => simp [closingTotals, evaluatedPeriods]
  | cons x xs ih =>
    dsimp only at ih ⊢
    rw [closingTotals_cons x xs]
    unfold evaluatedPeriods at ih ⊢
    rcases x with ⟨isSav, isTrk, ps⟩
    cases isSav <;> cases isTrk
    · simp only [closingBudgetStep, Bool.or_self, Bool.not_false, Bool.and_true,
        Bool.false_eq_true, ↓reduceIte, List.filter_cons, List.flatMap_cons,
        List.map_append, List.sum_append]
      have hp := closingPeriodsStep_conserves ps
      dsimp only at hp
      omega
    all_goals
      simp only [closingBudgetStep, Bool.or_true, Bool.true_or, Bool.not_true,
        Bool.false_and, Bool.and_false, Bool.false_eq_true, ↓reduceIte, List.filter_cons]
      omega

/-- What `Closing.Left` says: what all budgets have left together. What some are over is taken off, and it is never less
than nothing. -/
def closingLeft (budgets : List ClosingBudget) : Int :=
  max 0 ((closingTotals budgets).leftTotal - (closingTotals budgets).overTotal)

/-- **Left is the exact sum of what every period truly left, the ones that are over included.** -/
theorem closingLeft_eq (budgets : List ClosingBudget) :
    closingLeft budgets = max 0 ((evaluatedPeriods budgets).map ClosingPeriod.trulyLeft).sum := by
  have h := (closingTotals_conserves budgets).2.2.2
  unfold closingLeft
  omega

/-- **Leftover is never more than what was really left (nor plain remaining).** -/
theorem closingTotals_left_le_plain_remaining (budgets : List ClosingBudget) :
    (closingTotals budgets).leftTotal ≤
      ((evaluatedPeriods budgets).map (fun p => max 0 (p.limit - p.spent))).sum := by
  have heq := (closingTotals_conserves budgets).2.2.1
  rw [heq]
  have hle : ∀ ps : List ClosingPeriod,
      (ps.map (fun p => max 0 p.trulyLeft)).sum ≤ (ps.map (fun p => max 0 (p.limit - p.spent))).sum := by
    intro ps
    induction ps with
    | nil => simp
    | cons p rest ih =>
      have hp : p.trulyLeft ≤ p.limit - p.spent := by
        unfold ClosingPeriod.trulyLeft Budgets.periodLeft Budgets.afterTransfer
        omega
      simp only [List.map_cons, List.sum_cons]
      omega
  exact hle (evaluatedPeriods budgets)

/-- **Saving and tracking-only budgets are isolated from Closing Over/Left totals.** -/
theorem closingTotals_saving_and_tracking_isolated (x : ClosingBudget) (xs : List ClosingBudget)
    (h : x.isSaving = true ∨ x.trackingOnly = true) :
    closingTotals (x :: xs) = closingTotals xs := by
  unfold closingTotals
  rcases h with hs | ht
  · simp [closingBudgetStep, hs]
  · simp [closingBudgetStep, ht]

/-- **Any invalid period in a spending budget marks Closing totals incomplete.** -/
theorem closingTotals_invalid_marks_missing (budgets : List ClosingBudget) (x : ClosingBudget)
    (hmem : x ∈ budgets) (hspend : x.isSaving = false) (htrk : x.trackingOnly = false)
    (hinv : ∃ p ∈ x.periods, p.valid = false) :
    (closingTotals budgets).missing = true := by
  have hps : ∀ ps : List ClosingPeriod, (∃ p ∈ ps, p.valid = false) →
      (closingPeriodsStep ⟨0, 0, false⟩ ps).missing = true := by
    intro ps
    induction ps with
    | nil => intro ⟨_, hm, _⟩; simp at hm
    | cons p rest ih =>
      intro ⟨q, hq, hqv⟩
      unfold closingPeriodsStep
      cases hp : p.valid
      · simp
      · rcases List.mem_cons.mp hq with rfl | htail
        · simp [hp] at hqv
        · simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte]
          split
          · rw [show (⟨0 + -p.trulyLeft, 0, false⟩ : ClosingOut) = ⟨-p.trulyLeft + 0, 0 + 0, false || false⟩ by simp]
            rw [closingPeriodsStep_shift ⟨-p.trulyLeft, 0, false⟩ rest ⟨0, 0, false⟩]
            simp [ih ⟨q, htail, hqv⟩]
          · rw [show (⟨0, 0 + p.trulyLeft, false⟩ : ClosingOut) = ⟨0 + 0, p.trulyLeft + 0, false || false⟩ by simp]
            rw [closingPeriodsStep_shift ⟨0, p.trulyLeft, false⟩ rest ⟨0, 0, false⟩]
            simp [ih ⟨q, htail, hqv⟩]
  induction budgets with
  | nil => simp at hmem
  | cons y ys ih =>
    rw [closingTotals_cons y ys]
    rcases List.mem_cons.mp hmem with rfl | htail
    · simp [closingBudgetStep, hspend, htrk, hps x.periods hinv]
    · simp [ih htail]

/-- **Regression theorem (R7-specialist-15-4):** A weekly $100 budget with $300 spent in Week 2
(and $0 in Weeks 1, 3, 4) reports $200 over, which the other weeks' $300 pays for: $100 is left. -/
theorem closingTotals_catches_later_week_overage :
    closingTotals [⟨false, false, [
      ⟨true, 10000, 0, 0⟩,
      ⟨true, 10000, 30000, 0⟩,
      ⟨true, 10000, 0, 0⟩,
      ⟨true, 10000, 0, 0⟩
    ]⟩] = ⟨20000, 30000, false⟩ ∧
    closingLeft [⟨false, false, [
      ⟨true, 10000, 0, 0⟩,
      ⟨true, 10000, 30000, 0⟩,
      ⟨true, 10000, 0, 0⟩,
      ⟨true, 10000, 0, 0⟩
    ]⟩] = 10000 := by
  decide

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
