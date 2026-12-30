/-
SPDX-License-Identifier: MIT

Reading a stored number again in another currency. An older record has no currency. Its number counts the smallest
units of the currency that the household had then, and the person says in which currency it was meant.
Go: currency.Units.Reread.
-/
import CashFlux.Investments

namespace CashFlux.Reread

open CashFlux CashFlux.Investments

/-- `n` in units with `from_` decimals, in units with `to` decimals. -/
def reread (from_ to n : Nat) : Nat := roundNat (n * 10 ^ to) (10 ^ from_)

/-- The same decimals leave every number as it is. -/
theorem same (d n : Nat) : reread d d n = n := roundNat_whole n _ (Nat.pow_pos (by decide))

/-- **Nothing is lost** towards a currency with more decimals: 1,000 dollars are 1,000.000 dinars. -/
theorem more (d k n : Nat) : reread d (d + k) n = n * 10 ^ k := by
  have h : n * 10 ^ (d + k) = n * 10 ^ k * 10 ^ d := by
    rw [Nat.pow_add, Nat.mul_comm (10 ^ d), Nat.mul_assoc]
  unfold reread
  rw [h]
  exact roundNat_whole _ _ (Nat.pow_pos (by decide))

/-- Whole units come through towards fewer decimals: 1,000.00 dollars are 1,000 yen. -/
theorem fewer (d k n : Nat) : reread (d + k) d (n * 10 ^ k) = n := by
  have h : n * 10 ^ k * 10 ^ d = n * 10 ^ (d + k) := by
    rw [Nat.pow_add, Nat.mul_comm (10 ^ d), Nat.mul_assoc]
  unfold reread
  rw [h]
  exact roundNat_whole _ _ (Nat.pow_pos (by decide))

/-- **Accuracy.** Whatever is rounded off is at most half of the smallest unit. -/
theorem accurate (from_ to n : Nat) :
    2 * 10 ^ from_ * reread from_ to n ≤ 2 * (n * 10 ^ to) + 10 ^ from_ ∧
      2 * (n * 10 ^ to) < 2 * 10 ^ from_ * reread from_ to n + 10 ^ from_ :=
  roundNat_bounds _ _ (Nat.pow_pos (by decide))

/-- A larger amount never becomes the smaller one, so that purchases never cost more than the holding they are in. -/
theorem mono (from_ to : Nat) {a b : Nat} (h : a ≤ b) : reread from_ to a ≤ reread from_ to b :=
  roundNat_mono _ (Nat.mul_le_mul_right _ h)

end CashFlux.Reread
