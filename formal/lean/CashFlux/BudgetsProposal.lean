/-
SPDX-License-Identifier: MIT

Zero-based ("Plan everything") monthly proposal arithmetic:
- Fixed vs flexible row classification, Max ceiling shrinking (`applyMax` + `share`),
  RestID remainder assignment (`giveRest`), 50/30/20 split (`StartSplit`),
  conservation (`Total + Unassigned = Income`), and parts adding up to `Total`.

Reuses `CashFlux.Allocation` and `CashFlux.Budgets` (`fit`, `rest`).
Go: internal/kernel/budgets/proposal.go (Proposal, start, split, share, giveRest, applyMax, propose).
-/
import CashFlux.Budgets

namespace CashFlux.BudgetsProposal

open CashFlux.Allocation CashFlux.Budgets

/-- One row entering `propose` (all amounts in base-currency monthly minor units). -/
structure Row where
  included : Bool
  missing : Bool
  free : Bool
  isRest : Bool     -- selected as RestID, CanTakeRest, and !Kept
  exact : Bool      -- monthly and in base currency
  amount : Nat      -- current monthly base amount before propose's Max/Rest steps
  deriving DecidableEq, Repr

/-- Output of `propose` for a monthly plan. -/
structure ProposalOut where
  accounts : Nat
  fixed : Nat
  total : Nat
  noRoom : Bool
  totalMissing : Bool
  takesRest : Bool
  restAmount : Nat
  freeAmounts : List Nat
  unassigned : Option Int
  deriving DecidableEq, Repr

/-- Whether income is usable (not zero with deleted by-source income categories).
Mirrors `totals.go:unassigned` and `planner.incomeKnown` in `proposal.go`. -/
def incomeKnown (incomeCategoriesGone : Bool) (rawIncome : Int) : Bool :=
  !(incomeCategoriesGone && rawIncome == 0)

/-- Shrink flexible monthly base-currency rows to fit `cap = lim - fixed`.
Mirrors `planner.share(..., shrink=true)` when flexible rows are monthly in base currency. -/
def shrinkExact (cap used : Nat) (exactWeights : List Nat) : List Nat :=
  if exactWeights.sum = 0 then exactWeights
  else Budgets.fit cap used exactWeights

/-- Apply an optional `Max` ceiling: returns `(noRoom, freeAmounts, totalAfterMax)`.
Mirrors `planner.applyMax`. -/
def applyMaxStep (maxOpt : Option Nat) (fixed : Nat) (freeWeights : List Nat) :
    Bool × List Nat × Nat :=
  match maxOpt with
  | none => (false, freeWeights, fixed + freeWeights.sum)
  | some lim =>
    if fixed > lim then
      (true, freeWeights, fixed + freeWeights.sum)
    else if fixed + freeWeights.sum > lim then
      let shrunk := shrinkExact (lim - fixed) 0 freeWeights
      (false, shrunk, fixed + shrunk.sum)
    else
      (false, freeWeights, fixed + freeWeights.sum)

/-- Whether a row gets what the others leave: it is the `RestID` row, and income and totals are complete.
Otherwise it is a row like any other. Mirrors `planner.takesRest`. -/
def Row.takesRest (canGive : Bool) (r : Row) : Bool := r.isRest && canGive

/-- Assign the remainder to the row that takes it, if there is one.
Returns `(takesRest, restAmount, totalAfterRest)`. Mirrors `planner.giveRest`. -/
def giveRestStep (restRows : List Row) (income : Int)
    (maxOpt : Option Nat) (total1 : Nat) : Bool × Nat × Nat :=
  match restRows with
  | [] => (false, 0, total1)
  | _ :: _ =>
    let may : Int := match maxOpt with
      | none => income
      | some lim => min income (lim : Int)
    let given : Int := Budgets.rest may (total1 : Int)
    (true, given.toNat, total1 + given.toNat)

/-- Compute the proposal totals and row allocations for exact flexible rows.
Mirrors `planner.propose`, `planner.takesRest`, `planner.applyMax`, and `planner.giveRest`. -/
def propose (income : Int) (incomeComplete incomeOK : Bool)
    (accounts : Nat) (accountsMissing : Bool)
    (maxOpt : Option Nat) (rows : List Row) : ProposalOut :=
  let incRows := rows.filter Row.included
  let anyRowMissing := incRows.any Row.missing
  let totalMissing := accountsMissing || anyRowMissing
  let rated := incRows.filter (fun r => !r.missing)
  let canGive := !totalMissing && incomeComplete && incomeOK && decide (0 < income)
  let fixedRows := rated.filter (fun r => !r.takesRest canGive && !r.free)
  let freeRows := rated.filter (fun r => !r.takesRest canGive && r.free)
  let restRows := rated.filter (Row.takesRest canGive)
  let fixed := accounts + (fixedRows.map Row.amount).sum
  let freeWeights := freeRows.map Row.amount
  let m := applyMaxStep maxOpt fixed freeWeights
  let g := giveRestStep restRows income maxOpt m.2.2
  let unass : Option Int :=
    if incomeOK && decide (0 < income) && incomeComplete && !totalMissing then
      some (income - (g.2.2 : Int))
    else
      none
  ⟨accounts, fixed, g.2.2, m.1, totalMissing, g.1, g.2.1, m.2.1, unass⟩

private theorem shrinkExact_sum_le (cap used : Nat) (ws : List Nat) (hroom : used ≤ cap) :
    used + (shrinkExact cap used ws).sum ≤ cap := by
  unfold shrinkExact
  split
  · rename_i hz; omega
  · rename_i hne; exact Budgets.fit_within cap used ws (by omega) hroom

private theorem applyMaxStep_sum (maxOpt : Option Nat) (fixed : Nat) (ws : List Nat) :
    (applyMaxStep maxOpt fixed ws).2.2 = fixed + (applyMaxStep maxOpt fixed ws).2.1.sum := by
  unfold applyMaxStep
  cases maxOpt with
  | none => rfl
  | some lim =>
    dsimp only
    split
    · rfl
    · split <;> rfl

private theorem applyMaxStep_respects_max (lim fixed : Nat) (ws : List Nat)
    (hroom : (applyMaxStep (some lim) fixed ws).1 = false) :
    (applyMaxStep (some lim) fixed ws).2.2 ≤ lim := by
  unfold applyMaxStep at hroom ⊢
  dsimp only at hroom ⊢
  split at hroom
  · simp at hroom
  · rename_i hle
    rw [ite_eq_right hle]
    split
    · have hs := shrinkExact_sum_le (lim - fixed) 0 ws (Nat.zero_le _)
      dsimp only; omega
    · dsimp only; omega

private theorem giveRestStep_sum (restRows : List Row) (income : Int)
    (maxOpt : Option Nat) (total1 : Nat) :
    (giveRestStep restRows income maxOpt total1).2.2 =
    total1 + (giveRestStep restRows income maxOpt total1).2.1 := by
  unfold giveRestStep
  cases restRows <;> rfl

private theorem giveRestStep_le_max (restRows : List Row) (income : Int)
    (lim total1 : Nat) (ht1 : total1 ≤ lim) :
    (giveRestStep restRows income (some lim) total1).2.2 ≤ lim := by
  unfold giveRestStep
  cases restRows with
  | nil => exact ht1
  | cons _ _ =>
    simp only [Budgets.rest]
    omega

/-- **Parts add up to `Total`.** The proposal's `total` is always the exact sum of savings
accounts, fixed rows, proposed flexible rows, and (when present) the rest row. -/
theorem propose_parts_add_up (income : Int) (incomeComplete incomeOK : Bool)
    (accounts : Nat) (accountsMissing : Bool) (maxOpt : Option Nat) (rows : List Row) :
    let out := propose income incomeComplete incomeOK accounts accountsMissing maxOpt rows
    out.total = out.fixed + out.freeAmounts.sum + out.restAmount := by
  unfold propose
  dsimp only
  rw [giveRestStep_sum, applyMaxStep_sum]

/-- **Zero-based conservation (`Total + Unassigned = Income`).** Whenever `Unassigned` is
known, `Total + Unassigned = Income` to the cent. -/
theorem propose_conserves (income : Int) (incomeComplete incomeOK : Bool)
    (accounts : Nat) (accountsMissing : Bool) (maxOpt : Option Nat) (rows : List Row) (u : Int)
    (h : (propose income incomeComplete incomeOK accounts accountsMissing maxOpt rows).unassigned = some u) :
    ((propose income incomeComplete incomeOK accounts accountsMissing maxOpt rows).total : Int) + u = income := by
  unfold propose at h ⊢
  dsimp only at h ⊢
  split at h
  · cases h; omega
  · contradiction

/-- **Unknown or missing income never produces a fake zero `Unassigned`.** -/
theorem propose_unassigned_none (income : Int) (incomeComplete incomeOK : Bool)
    (accounts : Nat) (accountsMissing : Bool) (maxOpt : Option Nat) (rows : List Row)
    (h : incomeOK = false ∨ income ≤ 0 ∨ incomeComplete = false ∨
      accountsMissing = true ∨ (rows.filter Row.included).any Row.missing = true) :
    (propose income incomeComplete incomeOK accounts accountsMissing maxOpt rows).unassigned = none := by
  unfold propose
  dsimp only
  have hcond : (incomeOK && decide (0 < income) && incomeComplete &&
      !(accountsMissing || (rows.filter Row.included).any Row.missing)) = false := by
    rcases h with h1 | h2 | h3 | h4 | h5
    · simp [h1]
    · have : decide (0 < income) = false := decide_eq_false (by omega)
      simp [this]
    · simp [h3]
    · simp [h4]
    · simp [h5]
  rw [hcond]
  rfl

/-- **Never proposes more than `Max` when room exists.**
Whenever `maxOpt = some lim` and `fixed ≤ lim` (`noRoom = false`), `out.total ≤ lim`: also with a row
that is to take the rest, whether the income and all rates are known or not. -/
theorem propose_respects_max (income : Int) (incomeComplete incomeOK : Bool)
    (accounts : Nat) (accountsMissing : Bool) (lim : Nat) (rows : List Row)
    (hroom : (propose income incomeComplete incomeOK accounts accountsMissing (some lim) rows).noRoom = false) :
    (propose income incomeComplete incomeOK accounts accountsMissing (some lim) rows).total ≤ lim := by
  unfold propose at hroom ⊢
  dsimp only at hroom ⊢
  have ht1 := applyMaxStep_respects_max lim _ _ hroom
  exact giveRestStep_le_max _ income lim _ ht1

/-- **Without a known positive income, or with a missing rate, no row takes the rest.** The row for it then
counts among the flexible rows, which shrink to fit `Max`. -/
theorem propose_without_rest (income : Int) (incomeComplete incomeOK : Bool)
    (accounts : Nat) (accountsMissing : Bool) (maxOpt : Option Nat) (rows : List Row)
    (h : incomeOK = false ∨ income ≤ 0 ∨ incomeComplete = false ∨
      accountsMissing = true ∨ (rows.filter Row.included).any Row.missing = true) :
    (propose income incomeComplete incomeOK accounts accountsMissing maxOpt rows).takesRest = false ∧
    (propose income incomeComplete incomeOK accounts accountsMissing maxOpt rows).restAmount = 0 := by
  have hgive : (!(accountsMissing || (rows.filter Row.included).any Row.missing) &&
      incomeComplete && incomeOK && decide (0 < income)) = false := by
    rcases h with h1 | h2 | h3 | h4 | h5
    · simp [h1]
    · have : decide (0 < income) = false := decide_eq_false (by omega)
      simp [this]
    · simp [h3]
    · simp [h4]
    · simp [h5]
  have hnone : ∀ l : List Row, l.filter (Row.takesRest false) = [] := by
    intro l; simp [Row.takesRest]
  unfold propose
  dsimp only
  rw [hgive, hnone]
  exact ⟨rfl, rfl⟩

/-- **With `RestID`, every cent of income gets a job (zero unassigned)** when `Max` is unset,
all rates are known, income is positive and known, and the other rows do not already exceed income. -/
theorem propose_rest_fills_exact (income : Int) (accounts : Nat) (rows : List Row)
    (hpos : 0 < income)
    (hnoMiss : (rows.filter Row.included).any Row.missing = false)
    (hhasRest : (rows.filter Row.included |>.filter (fun r => !r.missing) |>.filter Row.isRest) ≠ [])
    (hfits : (accounts + (((rows.filter Row.included).filter (fun r => !r.missing) |>.filter (fun r => !r.isRest && !r.free)).map Row.amount).sum +
              (((rows.filter Row.included).filter (fun r => !r.missing) |>.filter (fun r => !r.isRest && r.free)).map Row.amount).sum : Int) ≤ income) :
    let out := propose income true true accounts false none rows
    out.takesRest = true ∧ out.total = income.toNat ∧ out.unassigned = some 0 := by
  unfold propose
  dsimp only
  rw [hnoMiss]
  have hall : Row.takesRest true = Row.isRest := by funext r; simp [Row.takesRest]
  simp only [applyMaxStep, Bool.or_self, Bool.not_false, Bool.and_true, decide_eq_true hpos, ↓reduceIte, hall,
    show ∀ r : Row, r.takesRest true = r.isRest from fun r => congrFun hall r]
  unfold giveRestStep
  cases hrr : ((rows.filter Row.included).filter (fun r => !r.missing)).filter Row.isRest with
  | nil => exact absurd hrr hhasRest
  | cons r rs =>
    simp only [Budgets.rest]
    refine ⟨trivial, ?_, ?_⟩
    · omega
    · congr 1; omega

/-! ### 50/30/20 split (`StartSplit`) -/

/-- Exact 50/30/20 targets for positive `income`, summing to `income`. -/
def splitTargets (income : Nat) : List Nat :=
  Allocation.allocate income [50, 30, 20]

/-- **50/30/20 targets always sum to exact `income`.** -/
theorem splitTargets_sum (income : Nat) : (splitTargets income).sum = income := by
  unfold splitTargets
  exact Allocation.allocate_total income [50, 30, 20] (by decide)

/-- Proposed total for one 50/30/20 bucket with `fixed` commitments, `target` allocation,
and `freeWeights` (exact monthly base-currency flexible rows).
Mirrors one loop iteration of `planner.split`. -/
def splitBucket (target fixed : Nat) (freeWeights : List Nat) : Nat :=
  if freeWeights.isEmpty then fixed
  else
    let avail := target - fixed -- Nat saturating subtraction = max(0, target - fixed)
    let ws := if freeWeights.sum = 0 then freeWeights.map (fun _ => 1) else freeWeights
    fixed + (Allocation.allocate avail ws).sum

/-- Total proposed across Needs, Wants, and Saving under `StartSplit`. -/
def splitTotal (income fixedN fixedW fixedS : Nat) (freeN freeW freeS : List Nat) : Nat :=
  let ts := splitTargets income
  splitBucket (ts.getD 0 0) fixedN freeN +
  splitBucket (ts.getD 1 0) fixedW freeW +
  splitBucket (ts.getD 2 0) fixedS freeS

private theorem list_sum_map_one_pos (l : List Nat) (hne : l.isEmpty = false) :
    0 < (l.map (fun _ => 1)).sum := by
  cases l with
  | nil => simp at hne
  | cons _ _ => simp; omega

private theorem splitBucket_le (target fixed : Nat) (ws : List Nat) (hfit : fixed ≤ target) :
    splitBucket target fixed ws ≤ target := by
  unfold splitBucket
  cases he : ws.isEmpty
  · simp only [Bool.false_eq_true, ↓reduceIte]
    split
    · rw [Allocation.allocate_total _ _ (list_sum_map_one_pos ws he)]; omega
    · rename_i hne
      rw [Allocation.allocate_total _ _ (by omega)]; omega
  · simp only [↓reduceIte]; omega

private theorem splitBucket_eq (target fixed : Nat) (ws : List Nat)
    (hfit : fixed ≤ target) (hne : ws.isEmpty = false) :
    splitBucket target fixed ws = target := by
  unfold splitBucket
  simp only [hne, Bool.false_eq_true, ↓reduceIte]
  split
  · rw [Allocation.allocate_total _ _ (list_sum_map_one_pos ws hne)]; omega
  · rename_i hpos
    rw [Allocation.allocate_total _ _ (by omega)]; omega

private theorem award_len (l : List Allocation.Part) : (Allocation.award l).length = l.length := by
  induction l with
  | nil => rfl
  | cons p rest ih =>
    unfold Allocation.award
    split
    · rfl
    · simp only [List.length_cons, ih]

private theorem awards_len (n : Nat) : ∀ l : List Allocation.Part, (Allocation.awards n l).length = l.length := by
  induction n with
  | zero => intro l; rfl
  | succ n ih => intro l; simp only [Allocation.awards, ih, award_len]

private theorem splitTargets_parts (income : Nat) :
    (splitTargets income).getD 0 0 + (splitTargets income).getD 1 0 + (splitTargets income).getD 2 0 = income := by
  have hsum := splitTargets_sum income
  have hlen : (splitTargets income).length = 3 := by
    unfold splitTargets Allocation.allocate
    rw [List.length_map, awards_len]
    rfl
  cases hts : splitTargets income with
  | nil => rw [hts] at hlen; simp at hlen
  | cons a r1 =>
    cases r1 with
    | nil => rw [hts] at hlen; simp at hlen
    | cons b r2 =>
      cases r2 with
      | nil => rw [hts] at hlen; simp at hlen
      | cons c r3 =>
        cases r3 with
        | nil =>
          rw [hts] at hsum
          simp only [List.sum_cons, List.sum_nil, List.getD_cons_zero, List.getD_cons_succ] at hsum ⊢
          omega
        | cons _ _ => rw [hts] at hlen; simp at hlen

/-- **50/30/20 never proposes more than `income`** when each bucket's fixed commitments stay
within its target share; and when every bucket has at least one free budget, it assigns
every cent (`splitTotal = income`). -/
theorem splitTotal_bounds (income fixedN fixedW fixedS : Nat) (freeN freeW freeS : List Nat)
    (hN : fixedN ≤ (splitTargets income).getD 0 0)
    (hW : fixedW ≤ (splitTargets income).getD 1 0)
    (hS : fixedS ≤ (splitTargets income).getD 2 0) :
    splitTotal income fixedN fixedW fixedS freeN freeW freeS ≤ income ∧
    (freeN.isEmpty = false → freeW.isEmpty = false → freeS.isEmpty = false →
      splitTotal income fixedN fixedW fixedS freeN freeW freeS = income) := by
  have hsum := splitTargets_parts income
  unfold splitTotal
  dsimp only
  constructor
  · have a := splitBucket_le _ _ freeN hN
    have b := splitBucket_le _ _ freeW hW
    have c := splitBucket_le _ _ freeS hS
    omega
  · intro hn hw hs
    rw [splitBucket_eq _ _ freeN hN hn, splitBucket_eq _ _ freeW hW hw, splitBucket_eq _ _ freeS hS hs]
    exact hsum

/-- **Finding (StartSplit over-proposes when one bucket's fixed commitments exceed its share).**
With $1,000 income (targets $500/$300/$200) and $300 in monthly savings accounts (> $200),
`StartSplit` proposes $500 Needs + $300 Wants + $300 Savings = $1,100 > $1,000 ($100 over). -/
theorem splitTotal_over_when_fixed_exceeds_share :
    splitTotal 100000 0 0 30000 [10000] [10000] [10000] = 110000 := by
  decide

/-! ### Category Need / Want classification (R7-S8-2) -/

/-- Explicit Need/Want mark on a spending category, independent of Flex CategoryClass.
Go: domain.CategoryNeed (`NeedUnset`, `NeedNeed`, `NeedWant`) and budgeting.CategoryIsNeed. -/
inductive CategoryNeed where
  | unset
  | need
  | want
  deriving DecidableEq, Repr

/-- Whether a spending category belongs to the 50% Needs bucket in `StartSplit`.
An explicit mark overrides bills and Fixed/NonMonthly class; when unset, bills or
Fixed/NonMonthly classify it as a need. -/
def isNeed (mark : CategoryNeed) (hasBill isFixedOrNonMonthly : Bool) : Bool :=
  match mark with
  | .need => true
  | .want => false
  | .unset => hasBill || isFixedOrNonMonthly

theorem isNeed_mark_overrides (hasBill isFixed : Bool) :
    isNeed .need hasBill isFixed = true ∧ isNeed .want hasBill isFixed = false := by
  exact ⟨rfl, rfl⟩

theorem isNeed_unset_fallback (hasBill isFixed : Bool) :
    isNeed .unset hasBill isFixed = (hasBill || isFixed) := rfl

/-- Marking a flex category (`isFixedOrNonMonthly = false`, `hasBill = false`) as `.need`
classifies it into Needs without changing its Flex class. -/
theorem isNeed_independent_of_flex :
    isNeed .need false false = true ∧ isNeed .unset false false = false := by
  exact ⟨rfl, rfl⟩

/-- Report R7-S8-2: with $2,400 income, starter needs Housing ($900), Groceries ($400),
Transport ($200), Utilities ($150) share the 50% Needs target ($1,200) rather than being
crammed into the 30% Wants target ($720) where Housing fell to $360. -/
theorem split_report_starter_needs :
    let ts := splitTargets 240000
    Allocation.allocate (ts.getD 0 0) [90000, 40000, 20000, 15000] = [65455, 29091, 14545, 10909] ∧
    Allocation.allocate (ts.getD 1 0) [15000] = [72000] := by
  decide

end CashFlux.BudgetsProposal
