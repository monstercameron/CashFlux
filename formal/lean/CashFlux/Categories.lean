/-
SPDX-License-Identifier: MIT

What is in a category with everything in it, and what a merge does to it.
Go: internal/kernel/categories, figures.go (total) and page.go (shift).

A line of a transaction is filed in one category. A category shows its own lines and the totals of
the categories in it.
-/
namespace CashFlux.Categories

/-- A category: what is filed in itself, and the categories in it. -/
inductive Tree where
  | node (own : Int) (children : List Tree)

mutual
  /-- What the page shows for a category. -/
  def total : Tree → Int
    | .node own children => own + totals children
  /-- The sum of the rows of a list. -/
  def totals : List Tree → Int
    | [] => 0
    | t :: rest => total t + totals rest
end

mutual
  /-- What is filed in each of the categories, each once. -/
  def owns : Tree → List Int
    | .node own children => own :: ownsAll children
  def ownsAll : List Tree → List Int
    | [] => []
    | t :: rest => owns t ++ ownsAll rest
end

mutual
  /-- **A total counts every category in it once**, however deep it is. -/
  theorem total_eq : ∀ t, total t = (owns t).sum
    | .node own children => by simp [total, owns, totals_eq children]
  /-- **The rows add up to the whole**: to everything that is filed anywhere in the list. -/
  theorem totals_eq : ∀ list, totals list = (ownsAll list).sum
    | [] => rfl
    | t :: rest => by simp [totals, ownsAll, total_eq t, totals_eq rest]
end

/-- A line of a transaction: the number of its category, and its amount. -/
abbrev Line := Nat × Int

/-- What is filed in one category. -/
def filed (c : Nat) (lines : List Line) : Int := ((lines.filter (·.1 = c)).map (·.2)).sum

/-- Puts `into` in the place of `gone` in every line. -/
def merge (gone into : Nat) (lines : List Line) : List Line :=
  lines.map fun l => (if l.1 = gone then into else l.1, l.2)

theorem filed_cons (c : Nat) (l : Line) (rest : List Line) :
    filed c (l :: rest) = (if l.1 = c then l.2 else 0) + filed c rest := by
  unfold filed
  by_cases h : l.1 = c <;> simp [h]

/-- **A merge loses nothing and adds nothing.** -/
theorem merge_sum (gone into : Nat) (lines : List Line) :
    ((merge gone into lines).map (·.2)).sum = (lines.map (·.2)).sum := by
  simp [merge, Function.comp_def]

/-- Nothing is left in the category that goes. -/
theorem merge_gone {gone into : Nat} (h : gone ≠ into) (lines : List Line) :
    filed gone (merge gone into lines) = 0 := by
  induction lines with
  | nil => rfl
  | cons l rest ih =>
    rw [show merge gone into (l :: rest) = (if l.1 = gone then into else l.1, l.2) :: merge gone into rest from rfl, filed_cons, ih]
    by_cases hl : l.1 = gone <;> simp [hl, Ne.symm h]

/-- The other one has both. -/
theorem merge_into {gone into : Nat} (h : gone ≠ into) (lines : List Line) :
    filed into (merge gone into lines) = filed into lines + filed gone lines := by
  induction lines with
  | nil => rfl
  | cons l rest ih =>
    rw [show merge gone into (l :: rest) = (if l.1 = gone then into else l.1, l.2) :: merge gone into rest from rfl]
    rw [filed_cons, filed_cons, filed_cons, ih]
    by_cases hl : l.1 = gone
    · simp [hl, h]; omega
    · simp [hl]; omega

/-- What counts as deductible, given which categories are marked. -/
def deductible (marked : Nat → Bool) (lines : List Line) : Int :=
  ((lines.filter fun l => marked l.1).map (·.2)).sum

/-- By how much a merge changes the deductible spending, as it is said beforehand. -/
def shift (wasMarked isMarked : Bool) (own : Int) : Int :=
  (if isMarked then own else 0) - (if wasMarked then own else 0)

theorem deductible_cons (marked : Nat → Bool) (l : Line) (rest : List Line) :
    deductible marked (l :: rest) = (if marked l.1 then l.2 else 0) + deductible marked rest := by
  unfold deductible
  by_cases h : marked l.1 <;> simp [h]

/-- **What is said beforehand is what happens** to the deductible spending. -/
theorem merge_deductible (marked : Nat → Bool) (gone into : Nat) (lines : List Line) :
    deductible marked (merge gone into lines) =
      deductible marked lines + shift (marked gone) (marked into) (filed gone lines) := by
  induction lines with
  | nil => simp [merge, deductible, filed, shift]
  | cons l rest ih =>
    rw [show merge gone into (l :: rest) = (if l.1 = gone then into else l.1, l.2) :: merge gone into rest from rfl]
    rw [deductible_cons, deductible_cons, filed_cons, ih]
    unfold shift
    by_cases hl : l.1 = gone
    · subst hl
      cases marked l.1 <;> cases h : marked into <;> simp [h] <;> omega
    · simp [hl]; omega

end CashFlux.Categories
