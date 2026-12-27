/-
SPDX-License-Identifier: MIT

What the goals for one debt still have to find, this month and later, when bills, transfers that somebody
decided on, and the goals before them pay it too. `CashFlux.DebtGoal` has the rule of one goal in one month.

Go: internal/safespend/debts.go (`Saving`, `paidAnyway`, `also`), internal/goalplan/goalplan.go (`Goal.Rest`,
`Next`), read by internal/kernel/planning/pace.go.
-/
import CashFlux.DebtGoal

namespace CashFlux.DebtRest

open CashFlux.DebtGoal (asks)

/-- What goes to the debt until the end of the month without its goals: the bills, or the transfers when they
come to more, because those pay the bills too. -/
def anyway (bills decided : Int) : Int := max bills decided

/-- **A payment is counted once**: never less than either, and never more than both. -/
theorem anyway_counts_once (bills decided : Int) (hb : 0 ≤ bills) (hd : 0 ≤ decided) :
    bills ≤ anyway bills decided ∧ decided ≤ anyway bills decided ∧ anyway bills decided ≤ bills + decided := by
  unfold anyway; omega

/-- What one goal is told: what it needs this month, what it asks for in the months after it, and what it has
to find in all of those. -/
structure Told where
  needs : Int
  next : Int
  rest : Int
  deriving Repr, DecidableEq

/-- What a goal has to find after this month. `due` and `now` are what bills and the goals before it bring this
month, `bills` and `later` the same in a month after it. -/
def restOf (togo needs next due now bills later : Int) : Int :=
  let left := asks (asks (togo - needs) due) now
  if bills ≤ 0 ∧ later ≤ 0 then left
  else if next ≤ 0 then 0
  else min (next * ((left + (next + bills + later) - 1) / (next + bills + later))) left

/-- The goals for a debt in their order, each with its part of a month. -/
def tell (owed due bills : Int) : Int → Int → List Int → List Told
  | _, _, [] => []
  | now, later, part :: rest =>
    let needs := asks (asks part due) now
    let next := asks (asks part bills) later
    ⟨needs, next, restOf owed needs next due now bills later⟩ :: tell owed due bills (now + needs) (later + next) rest

theorem asks_bounds (needs others : Int) (h : 0 ≤ needs) : 0 ≤ asks needs others ∧ asks needs others ≤ needs := by
  unfold asks; omega

/-- **Nobody has to find money for a part of the debt that is paid this month**, whoever pays it: a bill, a
transfer, the goal itself or one before it. -/
theorem rest_is_still_owed (owed needs next due now bills later : Int) (hd : 0 ≤ due) (hn : 0 ≤ now) :
    restOf owed needs next due now bills later ≤ max (owed - needs - due - now) 0 := by
  unfold restOf
  dsimp only
  have h : asks (asks (owed - needs) due) now = max (owed - needs - due - now) 0 := by unfold asks; omega
  rw [h]
  split
  · omega
  · split <;> omega

/-- **What a goal finds is never below zero.** -/
theorem rest_not_negative (owed needs next due now bills later : Int) (hb : 0 ≤ bills) (hl : 0 ≤ later) :
    0 ≤ restOf owed needs next due now bills later := by
  unfold restOf
  dsimp only
  have h : 0 ≤ asks (asks (owed - needs) due) now := by unfold asks; omega
  split
  · exact h
  · split
    · omega
    · rename_i hn
      have : 0 ≤ (asks (asks (owed - needs) due) now + (next + bills + later) - 1) / (next + bills + later) :=
        Int.ediv_nonneg (by omega) (by omega)
      have := Int.mul_nonneg (show 0 ≤ next by omega) this
      omega

/-- **Once this month pays the debt off, nothing is left to find.** -/
theorem paid_off_leaves_nothing (owed needs next due now bills later : Int) (hd : 0 ≤ due) (hn : 0 ≤ now)
    (hb : 0 ≤ bills) (hl : 0 ≤ later) (h : owed ≤ needs + due + now) :
    restOf owed needs next due now bills later = 0 := by
  have h1 := rest_is_still_owed owed needs next due now bills later hd hn
  have h2 := rest_not_negative owed needs next due now bills later hb hl
  omega

end CashFlux.DebtRest
