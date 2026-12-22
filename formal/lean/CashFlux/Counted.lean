/-
SPDX-License-Identifier: MIT

The parts of a payment in another currency. Go: internal/counted, shares.

The payment is converted and rounded once. A part is what the running total of the parts gains by
it, so that the parts add up to the payment whatever the rate and whatever their signs.
-/
import CashFlux.Conversion

namespace CashFlux.Counted

/-- The converted parts, given the total of the parts before them. -/
def shares (num : Int) (den : Nat) (before : Int) : List Int → List Int
  | [] => []
  | a :: rest => (convert num den (before + a) - convert num den before) :: shares num den (before + a) rest

theorem shares_from (num : Int) (den : Nat) (parts : List Int) :
    ∀ before, (shares num den before parts).sum = convert num den (before + parts.sum) - convert num den before := by
  induction parts with
  | nil => intro before; simp [shares]
  | cons a rest ih =>
    intro before
    simp only [shares, List.sum_cons, ih (before + a)]
    rw [show before + a + rest.sum = before + (a + rest.sum) by omega]
    omega

/-- **The parts are the whole.** They add up to the converted payment, to the cent. -/
theorem shares_sum (num : Int) (den : Nat) (h : 0 < den) (parts : List Int) :
    (shares num den 0 parts).sum = convert num den parts.sum := by
  rw [shares_from, convert_zero num den h]
  simp

/-- **No part is off by more than a minor unit** from its exact value. -/
theorem share_near (num : Int) (den : Nat) (h : 0 < den) (before a : Int) :
    (convert num den (before + a) - convert num den before) * den - a * num ≤ den ∧
    -(den : Int) ≤ (convert num den (before + a) - convert num den before) * den - a * num := by
  obtain ⟨u1, l1⟩ := round_accurate ((before + a) * num) den h
  obtain ⟨u2, l2⟩ := round_accurate (before * num) den h
  unfold convert
  rw [Int.sub_mul]
  rw [Int.add_mul] at *
  constructor <;> omega

/-- **A part keeps its direction**: money out never turns into money in, nor the other way round. -/
theorem share_direction (num : Int) (den : Nat) (hn : 0 ≤ num) (before a : Int) :
    (0 ≤ a → 0 ≤ convert num den (before + a) - convert num den before) ∧
    (a ≤ 0 → convert num den (before + a) - convert num den before ≤ 0) := by
  unfold convert
  constructor
  · intro ha
    have := round_mono den (Int.mul_le_mul_of_nonneg_right (show before ≤ before + a by omega) hn)
    omega
  · intro ha
    have := round_mono den (Int.mul_le_mul_of_nonneg_right (show before + a ≤ before by omega) hn)
    omega

/-- In the payment's own currency nothing changes. -/
theorem share_same (den : Nat) (h : 0 < den) (before a : Int) :
    convert den den (before + a) - convert den den before = a := by
  rw [convert_one _ _ h, convert_one _ _ h]
  omega

end CashFlux.Counted
