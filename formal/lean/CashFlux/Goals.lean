/-
SPDX-License-Identifier: MIT

The arithmetic of goals.
Go: goals.ApplySpending, goalplan.Part, goalplan.Give and goalplan.Of.
-/
import CashFlux.Rounding

namespace CashFlux.Goals

/-! ### A purchase takes money out of the funds that were set aside for it -/

/-- What each place gives for a purchase of `want`: all it has, until enough is found. The places
are those of one fund, or of several funds one after the other. -/
def takes (want : Nat) : List Nat → List Nat
  | [] => []
  | p :: rest => min want p :: takes (want - min want p) rest

/-- What is left in each place. -/
def after (want : Nat) (places : List Nat) : List Nat := List.zipWith (· - ·) places (takes want places)

/-- What deleting the purchase brings back: to each place what was taken from it. -/
def givenBack (left took : List Nat) : List Nat := List.zipWith (· + ·) left took

/-- **A purchase is taken once**: together the places give what was spent, or all they have when that
is less. -/
theorem taken_once (want : Nat) (places : List Nat) :
    (takes want places).sum = min want places.sum := by
  induction places generalizing want with
  | nil => simp [takes]
  | cons p rest ih => simp only [takes, List.sum_cons, ih]; omega

/-- **Nothing is taken from a place that does not have it**, so no fund falls below zero. -/
theorem taken_within (want : Nat) (places : List Nat) :
    ∀ x ∈ (takes want places).zip places, x.1 ≤ x.2 := by
  induction places generalizing want with
  | nil => simp [takes]
  | cons p rest ih =>
    intro x hx
    simp only [takes, List.zip_cons_cons, List.mem_cons] at hx
    rcases hx with rfl | hx
    · exact Nat.min_le_right ..
    · exact ih _ x hx

/-- **Deleting a purchase leaves every place as if it had never been made.** -/
theorem all_comes_back (want : Nat) (places : List Nat) :
    givenBack (after want places) (takes want places) = places := by
  induction places generalizing want with
  | nil => rfl
  | cons p rest ih =>
    have h := ih (want - min want p)
    simp only [givenBack, after, takes, List.zipWith_cons_cons] at h ⊢
    rw [h]
    congr 1
    omega

/-- **What is left and what was taken are what there was.** -/
theorem nothing_lost (want : Nat) (places : List Nat) :
    (after want places).sum + (takes want places).sum = places.sum := by
  induction places generalizing want with
  | nil => rfl
  | cons p rest ih =>
    have h := ih (want - min want p)
    simp only [after, takes, List.zipWith_cons_cons, List.sum_cons] at h ⊢
    omega

/-! ### A refund gives back what the purchase took -/

/-- What a refund of `came` gives back to each place that gave `took`: what was taken last comes back first. -/
def refunded (came : Nat) (took : List Nat) : List Nat := (takes came took.reverse).reverse

theorem takes_length (want : Nat) (places : List Nat) : (takes want places).length = places.length := by
  induction places generalizing want with
  | nil => rfl
  | cons p rest ih => simp [takes, ih]

/-- **A refund comes back once and never more than was taken.** -/
theorem refunded_once (came : Nat) (took : List Nat) : (refunded came took).sum = min came took.sum := by
  simp [refunded, taken_once, List.sum_reverse]

/-- **No place gets more back than it gave.** -/
theorem refunded_within (came : Nat) (took : List Nat) :
    ∀ x ∈ (refunded came took).zip took, x.1 ≤ x.2 := by
  intro x hx
  have h : (refunded came took).zip took = ((takes came took.reverse).zip took.reverse).reverse := by
    rw [List.zip_eq_zipWith, List.zip_eq_zipWith, List.reverse_zipWith (by simp [takes_length]), List.reverse_reverse, refunded]
  rw [h, List.mem_reverse] at hx
  exact taken_within came took.reverse x hx

theorem takes_all (want : Nat) (places : List Nat) (h : places.sum ≤ want) : takes want places = places := by
  induction places generalizing want with
  | nil => rfl
  | cons p rest ih =>
    simp only [List.sum_cons] at h
    simp only [takes]
    rw [Nat.min_eq_right (by omega), ih _ (by omega)]

/-- **A refund of the whole purchase leaves every place as if it had never been made.** -/
theorem all_refunded (came : Nat) (took : List Nat) (h : took.sum ≤ came) : refunded came took = took := by
  rw [refunded, takes_all _ _ (by simpa [List.sum_reverse] using h), List.reverse_reverse]

/-! ### Money is given to goals in their order

`takes there wants` also says what each goal gets of what is there: `taken_within` is that none gets
more than it wants. -/

/-- **No more is given than there is.** -/
theorem given_within (there : Nat) (wants : List Nat) : (takes there wants).sum ≤ there := by
  rw [taken_once]; exact Nat.min_le_left ..

/-- **The first goal comes first**: it gets all it wants before anything goes to the others. -/
theorem first_first (there want : Nat) (others : List Nat) (h : want ≤ there) :
    takes there (want :: others) = want :: takes (there - want) others := by
  simp [takes, Nat.min_eq_right h]

/-! ### The month's part -/

/-- What has to be set aside each month so that `missing` is there after `months`, rounded up. -/
def part (missing months : Nat) : Nat := (missing + months - 1) / months

/-- What still is missing when each of the months left sets its own part aside. -/
def leftAfter (missing : Nat) : Nat → Nat
  | 0 => missing
  | months + 1 => leftAfter (missing - part missing (months + 1)) months

/-- **Setting the part aside every month reaches the target in time.** -/
theorem in_time (missing months : Nat) : leftAfter missing (months + 1) = 0 := by
  induction months generalizing missing with
  | zero => simp [leftAfter, part]
  | succ n ih => rw [leftAfter]; exact ih _

/-- **The part is never more than what is missing.** -/
theorem part_within (missing months : Nat) (h : 0 < months) : part missing months ≤ missing := by
  unfold part
  rcases Nat.eq_zero_or_pos missing with rfl | hm
  · rw [Nat.zero_add]; exact Nat.le_of_eq (Nat.div_eq_of_lt (by omega))
  · rw [Nat.div_le_iff_le_mul_add_pred h]
    have : missing ≤ months * missing := Nat.le_mul_of_pos_left _ h
    omega

/-- **The part is the smallest amount that is enough**: so many months of less would not do. -/
theorem part_least (missing months each : Nat) (h : 0 < months) :
    missing ≤ months * each ↔ part missing months ≤ each := by
  unfold part
  rw [Nat.div_le_iff_le_mul_add_pred h]
  omega

/-- What is still asked for this month, from what a goal has now and what was set aside since the
month began. The part counts from what it had then, `have - aside`. -/
def needs (target now aside months : Nat) : Nat := part (target - (now - aside)) months - aside

/-- **A part that is done is not asked for again** (#591): setting some of it aside lowers what is
asked for by exactly that. -/
theorem asked_once (target now aside months more : Nat) (h : aside ≤ now) :
    needs target (now + more) (aside + more) months = needs target now aside months - more := by
  unfold needs
  have : now + more - (aside + more) = now - aside := by omega
  rw [this]; omega

end CashFlux.Goals
