/-
SPDX-License-Identifier: MIT

How much of the limit of a credit card is used. Go: internal/carduse.
-/
import CashFlux.Rounding

namespace CashFlux.Credit

/-- The part of a limit that many lenders like to see at most, rounded down. -/
def aim (limit : Nat) : Nat := limit * 30 / 100

/-- The payment that leads there. -/
def pay (owed limit : Nat) : Nat := owed - aim limit

/-- The percentage as it is shown. -/
def percent (owed limit : Nat) : Nat :=
  let near := roundNat (owed * 100) limit
  if near = 0 ∧ 0 < owed ∨ near = 30 ∧ 0 < pay owed limit ∨ near = 100 ∧ limit < owed then near + 1 else near

/-- `Pay` works the limit out in whole hundreds and the rest. -/
theorem aim_parts (limit : Nat) : limit / 100 * 30 + limit % 100 * 30 / 100 = aim limit := by
  unfold aim; omega

/-- After the payment at most 30% are used, and nothing is paid beyond what is owed. -/
theorem pay_enough (owed limit : Nat) : (owed - pay owed limit) * 100 ≤ limit * 30 ∧ pay owed limit ≤ owed := by
  unfold pay aim; omega

/-- **No smaller payment is enough.** -/
theorem pay_least (owed limit less : Nat) (h : less < pay owed limit) : limit * 30 < (owed - less) * 100 := by
  unfold pay aim at h; omega

/-- Something is left to pay exactly when more than 30% are used. -/
theorem pay_pos (owed limit : Nat) : 0 < pay owed limit ↔ limit * 30 < owed * 100 := by
  unfold pay aim; omega

theorem near_ge {owed limit k : Nat} (hl : 0 < limit) (h : limit * k ≤ owed * 100) :
    k ≤ roundNat (owed * 100) limit := by
  unfold roundNat
  rw [Nat.le_div_iff_mul_le (by omega)]
  have : k * (2 * limit) = 2 * (limit * k) := by
    rw [Nat.mul_comm k, Nat.mul_assoc]
  omega

theorem near_le {owed limit k : Nat} (hl : 0 < limit) (h : owed * 100 ≤ limit * k) :
    roundNat (owed * 100) limit ≤ k := by
  unfold roundNat
  apply Nat.le_of_lt_succ
  rw [Nat.div_lt_iff_lt_mul (by omega)]
  have : (k + 1) * (2 * limit) = 2 * (limit * k) + 2 * limit := by
    rw [Nat.add_mul, Nat.one_mul, Nat.mul_comm k, Nat.mul_assoc]
  show 2 * (owed * 100) + limit < (k + 1) * (2 * limit)
  omega

/-- **The percentage is on the right side of 30**: it reads more than 30 exactly when more is used. -/
theorem percent_target (owed limit : Nat) (hl : 0 < limit) :
    30 < percent owed limit ↔ limit * 30 < owed * 100 := by
  have hp := pay_pos owed limit
  unfold percent
  constructor
  · intro h
    apply Nat.lt_of_not_le
    intro hle
    have := near_le hl hle
    have hno : ¬ 0 < pay owed limit := fun hpos => by have := hp.mp hpos; omega
    simp only [hno, and_false, false_or] at h
    split at h <;> omega
  · intro h
    have := near_ge hl (Nat.le_of_lt h)
    have hpos := hp.mpr h
    simp only [hpos, and_true]
    split <;> omega

/-- **The percentage is on the right side of the limit**: it reads more than 100 exactly when more
than the limit is owed. -/
theorem percent_limit (owed limit : Nat) (hl : 0 < limit) : 100 < percent owed limit ↔ limit < owed := by
  unfold percent
  constructor
  · intro h
    apply Nat.lt_of_not_le
    intro hle
    have := near_le (k := 100) hl (by omega : owed * 100 ≤ limit * 100)
    have hno : ¬ limit < owed := by omega
    simp only [hno, and_false, or_false] at h
    split at h <;> omega
  · intro h
    have := near_ge (k := 100) hl (by omega : limit * 100 ≤ owed * 100)
    simp only [h, and_true]
    split <;> omega

/-- **It reads zero only when nothing is owed.** -/
theorem percent_zero (owed limit : Nat) (hl : 0 < limit) : percent owed limit = 0 ↔ owed = 0 := by
  unfold percent
  constructor
  · intro h
    apply Nat.eq_zero_of_not_pos
    intro hpos
    simp only [hpos, and_true] at h
    split at h <;> omega
  · intro h
    subst h
    have := near_le (owed := 0) (k := 0) hl (by omega)
    have hp : ¬ 0 < pay 0 limit := by unfold pay; omega
    simp only [hp, and_false, Nat.lt_irrefl, false_or, Nat.not_lt_zero]
    simpa using this

end CashFlux.Credit
