/-
SPDX-License-Identifier: MIT

Rounding a fraction to a whole number of minor units, half away from zero.
Go: roundQuotient in internal/money/arithmetic.go, mode RoundHalfAwayFromZero.
-/
namespace CashFlux

/-- Round `n / d` for a non-negative numerator: add half the divisor and truncate. -/
def roundNat (n d : Nat) : Nat := (2 * n + d) / (2 * d)

/-- Round `n / d` half away from zero. The divisor is positive, as `money.Rate` keeps it. -/
def round (n : Int) (d : Nat) : Int :=
  if n < 0 then -(roundNat n.natAbs d : Int) else (roundNat n.natAbs d : Int)

/-- Bounds that pin down `roundNat`: the result is within half a unit of the exact quotient, and
an exact half goes up. -/
theorem roundNat_bounds (n d : Nat) (hd : 0 < d) :
    2 * d * roundNat n d ≤ 2 * n + d ∧ 2 * n < 2 * d * roundNat n d + d := by
  have h := Nat.div_add_mod (2 * n + d) (2 * d)
  have hlt := Nat.mod_lt (2 * n + d) (show 2 * d > 0 by omega)
  unfold roundNat
  constructor <;> omega

/-- **Accuracy.** The rounded amount is never more than half a minor unit from the exact one. -/
theorem round_accurate (n : Int) (d : Nat) (hd : 0 < d) :
    2 * (round n d * d - n) ≤ d ∧ -(d : Int) ≤ 2 * (round n d * d - n) := by
  obtain ⟨h1, h2⟩ := roundNat_bounds n.natAbs d hd
  have e : 2 * d * roundNat n.natAbs d = 2 * (roundNat n.natAbs d * d) := by
    rw [Nat.mul_assoc, Nat.mul_comm d]
  rw [e] at h1 h2
  unfold round
  split
  · have hn : (n.natAbs : Int) = -n := by omega
    have c : (-(roundNat n.natAbs d : Int)) * (d : Int) = -((roundNat n.natAbs d * d : Nat) : Int) := by
      rw [Int.neg_mul]; norm_cast
    rw [c]
    constructor <;> omega
  · have hn : (n.natAbs : Int) = n := by omega
    have c : (roundNat n.natAbs d : Int) * (d : Int) = ((roundNat n.natAbs d * d : Nat) : Int) := by
      norm_cast
    rw [c]
    constructor <;> omega

/-- **No drift on exact amounts.** A quotient that is already whole is returned unchanged. -/
theorem round_exact (q : Int) (d : Nat) (hd : 0 < d) : round (q * d) d = q := by
  obtain ⟨h1, h2⟩ := round_accurate (q * d) d hd
  have hz : (0 : Int) < d := by omega
  have key : (round (q * d) d - q) * (d : Int) = round (q * d) d * d - q * d := Int.sub_mul ..
  have hi : (round (q * d) d - q) * (d : Int) < 1 * d := by omega
  have lo : (-1) * (d : Int) < (round (q * d) d - q) * d := by omega
  have a := Int.lt_of_mul_lt_mul_right hi (by omega)
  have b := Int.lt_of_mul_lt_mul_right lo (by omega)
  omega

/-- **Symmetry.** An expense rounds exactly like the income of the same size. -/
theorem round_neg (n : Int) (d : Nat) : round (-n) d = -round n d := by
  have zero : roundNat 0 d = 0 := by
    unfold roundNat
    by_cases hd : d = 0
    · simp [hd]
    · exact Nat.div_eq_of_lt (by omega)
  unfold round
  rw [Int.natAbs_neg]
  rcases Int.lt_trichotomy n 0 with h | h | h
  · rw [ite_eq_right (by omega), ite_eq_left h]; omega
  · subst h; simp [zero]
  · rw [ite_eq_left (by omega), ite_eq_right (by omega)]

/-- **Order.** A larger amount never rounds to a smaller one. -/
theorem round_mono {m n : Int} (d : Nat) (h : m ≤ n) : round m d ≤ round n d := by
  have mono : ∀ a b : Nat, a ≤ b → roundNat a d ≤ roundNat b d := by
    intro a b hab
    exact Nat.div_le_div_right (by omega)
  unfold round
  split <;> split
  · have := mono n.natAbs m.natAbs (by omega); omega
  · omega
  · omega
  · have := mono m.natAbs n.natAbs (by omega); omega

end CashFlux
