/-
SPDX-License-Identifier: MIT

What to send of this year's tax, and by when. Go: internal/esttax, For.

The tax of the year is the income so far, scaled to all days of the year, at the household's own rate.
Nine tenths of it avoid a penalty, and so does a share of last year's tax. The smaller of the two is the
target, and a quarter of it is due on each of the four dates.
-/
import CashFlux.Rounding

namespace CashFlux.Tax

/-- The tax of the whole year: `net` so far, after `passed` of `days` days, at `num / den`. -/
def year (net : Nat) (days passed num den : Nat) : Nat := roundNat (net * days * num) (passed * den)

/-- The amount that avoids a penalty: `percent` of last year's tax. -/
def safe (last percent : Nat) : Nat := roundNat (last * percent) 100

/-- The part of this year's tax that avoids a penalty. -/
def enough (tax : Nat) : Nat := roundNat (tax * 90) 100

/-- What to send for the year. Last year's tax may be unknown. -/
def target (tax : Nat) : Option Nat → Nat
  | none => enough tax
  | some s => min (enough tax) s

/-- What should have been sent by date `k` of four. -/
def by_date (goal k : Nat) : Nat := roundNat (goal * k) 4

/-- What is left to send by date `k`. Negative when more was sent. -/
def due (goal k sent : Nat) : Int := (by_date goal k : Int) - sent

/-- What avoids a penalty is never more than the tax itself. -/
theorem enough_le (tax : Nat) : enough tax ≤ tax := by unfold enough roundNat; omega

/-- **Nobody is asked for more than the tax of the year, or than what is safe**, and what is asked for
is one of the two amounts that avoid a penalty. -/
theorem target_least (tax s : Nat) :
    target tax (some s) ≤ tax ∧ target tax (some s) ≤ s ∧
    (target tax (some s) = enough tax ∨ target tax (some s) = s) := by
  have := enough_le tax
  simp only [target]; omega

/-- **On the last date the whole target is due**, to the cent. -/
theorem last_is_all (goal : Nat) : by_date goal 4 = goal := by
  unfold by_date roundNat; omega

/-- **Nobody is asked for more than the target**, on any of the dates. -/
theorem by_date_le (goal k : Nat) (h : k ≤ 4) : by_date goal k ≤ goal := by
  have : goal * k ≤ goal * 4 := Nat.mul_le_mul_left goal h
  unfold by_date roundNat; omega

/-- **The dates only add.** What is due by one of them never drops at the next. -/
theorem by_date_mono (goal k : Nat) : by_date goal k ≤ by_date goal (k + 1) := by
  have : goal * k ≤ goal * (k + 1) := Nat.mul_le_mul_left goal (by omega)
  unfold by_date roundNat; omega

/-- **Sending what is due settles the date**, whatever was sent before. -/
theorem due_settles (goal k sent : Nat) : (sent : Int) + due goal k sent = by_date goal k := by
  unfold due; omega

/-- **Once the year is over nothing is projected**: the tax is the rate on what came in. -/
theorem year_over (net days num den : Nat) (hd : 0 < days) :
    year net days days num den = roundNat (net * num) den := by
  unfold year roundNat
  rw [show 2 * (net * days * num) + days * den = days * (2 * (net * num) + den) by
        rw [Nat.mul_add, Nat.mul_right_comm net days num, Nat.mul_comm (net * num) days]
        rw [← Nat.mul_assoc 2 days, Nat.mul_comm 2 days, Nat.mul_assoc]]
  rw [show 2 * (days * den) = days * (2 * den) by rw [Nat.mul_left_comm]]
  exact Nat.mul_div_mul_left _ _ hd

end CashFlux.Tax
