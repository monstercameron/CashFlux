/-
SPDX-License-Identifier: MIT

What merging copies of a payment does to the balance of an account (internal/kernel/duplicates,
effect.go). Amounts are what an entry does to the account as a person sees it: money out is negative,
also on a card.
-/
namespace CashFlux.Duplicates

/-- What the balance changes by, from the entries that take part before and after. -/
def change (before after : List Int) : Int := after.sum - before.sum

/-- The balance of an account that opened with `start` and has these entries. -/
def balance (start : Int) (entries : List Int) : Int := start + entries.sum

/-- How to say it. -/
inductive Case where
  | holds | owes | turns
  deriving DecidableEq, Repr

def caseOf (before after : Int) : Case :=
  if 0 ≤ before ∧ 0 ≤ after then .holds else if before < 0 ∧ after ≤ 0 then .owes else .turns

/-- The figures that are shown: what is owed is written without a sign. -/
def shown (before after : Int) : Int × Int :=
  if caseOf before after = .owes then (-before, -after) else (before, after)

theorem sum_perm {a b : List Int} (h : a.Perm b) : a.sum = b.sum := by
  induction h with
  | nil => rfl
  | cons _ _ ih => simp only [List.sum_cons, ih]
  | swap => simp only [List.sum_cons]; omega
  | trans _ _ ih₁ ih₂ => exact ih₁.trans ih₂

/-- **The balance after merging is the one before plus the change that was said**, whatever else is on
the account and wherever the entries stand among the others. -/
theorem said_is_done (start : Int) (all others before after : List Int) (h : all.Perm (others ++ before)) :
    balance start (others ++ after) = balance start all + change before after := by
  have hs : all.sum = (others ++ before).sum := sum_perm h
  simp only [balance, change, List.sum_append] at *
  omega

/-- **Of n + 1 entries of one payment, n go away**, with exactly their amounts. -/
theorem copies_go (amount : Int) (n : Nat) : change (List.replicate (n + 1) amount) [amount] = -(n * amount) := by
  have h : ∀ k : Nat, (List.replicate k amount).sum = k * amount := by
    intro k
    induction k with
    | zero => simp
    | succ k ih => rw [List.replicate_succ, List.sum_cons, ih]; push_cast; rw [Int.add_mul]; omega
  rw [change, h]
  push_cast
  rw [Int.add_mul]
  simp
  omega

/-- **Taking a payment out that was there twice never makes an account poorer, and an income never
richer.** -/
theorem direction (amount : Int) (n : Nat) (h : amount ≤ 0) : 0 ≤ change (List.replicate (n + 1) amount) [amount] := by
  rw [copies_go]
  have := Int.mul_nonneg (Int.natCast_nonneg n) (Int.neg_nonneg_of_nonpos h)
  rw [Int.mul_neg] at this
  exact this

/-- **Undoing gives the old balance.** -/
theorem back (before after : List Int) : change before after + change after before = 0 := by
  unfold change
  omega

/-- **A figure without its sign is never below zero.** -/
theorem shown_nonneg (before after : Int) (h : caseOf before after ≠ .turns) :
    0 ≤ (shown before after).1 ∧ 0 ≤ (shown before after).2 := by
  unfold shown
  split
  · rename_i ho
    unfold caseOf at ho
    split at ho <;> try split at ho
    all_goals first | contradiction | (dsimp only; omega)
  · rename_i ho
    unfold caseOf at h ho
    split at h <;> try split at h
    all_goals first | (dsimp only; omega) | simp_all

end CashFlux.Duplicates
