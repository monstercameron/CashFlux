/-
SPDX-License-Identifier: MIT

The arithmetic of recurring items: what one comes to by month and by year, how the cash moves from
day to day while they are paid, and when that is tight.
Go: recurringview.Yearly, Monthly and Balances, and tightness in internal/kernel/recurring.
-/
import CashFlux.Rounding

namespace CashFlux.Recurring

/-! ### By year and by month -/

/-- An amount that comes `times` a year. Nothing is rounded. -/
def yearly (amount : Int) (times : Nat) : Int := amount * times

/-- A twelfth of a year, to the nearest unit and an exact half away from zero. -/
def monthly (year : Int) : Int := round year 12

/-- **Twelve months are a year**, but for half a unit for each month. -/
theorem monthly_accurate (year : Int) : 12 * monthly year - year ≤ 6 ∧ -6 ≤ 12 * monthly year - year := by
  have h := round_accurate year 12 (by omega)
  unfold monthly
  omega

/-- What comes monthly is shown as it is. -/
theorem monthly_of_monthly (amount : Int) : monthly (yearly amount 12) = amount :=
  round_exact amount 12 (by omega)

/-- What comes twice a month is shown as twice the amount. -/
theorem monthly_of_semimonthly (amount : Int) : monthly (yearly amount 24) = 2 * amount := by
  have h := round_exact (2 * amount) 12 (by omega)
  unfold monthly yearly
  rw [show amount * ((24 : Nat) : Int) = 2 * amount * ((12 : Nat) : Int) by omega]
  exact h

/-- A bill rounds like an income of the same size. -/
theorem monthly_neg (year : Int) : monthly (-year) = -monthly year := round_neg year 12

/-! ### From day to day -/

/-- The balance at the end of each day. Each day is the list of what moves on it. -/
def play : Int → List (List Int) → List Int
  | _, [] => []
  | b, day :: rest => (b + day.sum) :: play (b + day.sum) rest

/-- There is one balance for each day. -/
theorem play_length (days : List (List Int)) : ∀ b, (play b days).length = days.length := by
  induction days with
  | nil => intro b; rfl
  | cons d rest ih => intro b; simp [play, ih]

/-- **Nothing is lost.** The last balance is the first one and everything that moved. -/
theorem play_end (days : List (List Int)) :
    ∀ b, (play b days).getLastD b = b + (days.map List.sum).sum := by
  induction days with
  | nil => intro b; simp [play]
  | cons d rest ih =>
    intro b
    simp only [play, List.getLastD_cons, List.map_cons, List.sum_cons, ih]
    omega

/-- The lowest balance, starting with the first. -/
def low : Int → List Int → Int
  | m, [] => m
  | m, b :: rest => low (if b < m then b else m) rest

theorem low_le_start (l : List Int) : ∀ m, low m l ≤ m := by
  induction l with
  | nil => intro m; exact Int.le_refl m
  | cons b rest ih =>
    intro m
    have := ih (if b < m then b else m)
    simp only [low]
    split at this <;> split <;> omega

/-- **No day is below the lowest.** -/
theorem low_le (l : List Int) : ∀ m, ∀ b ∈ l, low m l ≤ b := by
  induction l with
  | nil => intro m b h; cases h
  | cons x rest ih =>
    intro m b h
    simp only [low]
    rcases List.mem_cons.mp h with rfl | h
    · have := low_le_start rest (if b < m then b else m)
      split at this <;> split <;> omega
    · exact ih _ b h

/-- The lowest is the balance of one of the days. -/
theorem low_mem (l : List Int) : ∀ m, low m l = m ∨ low m l ∈ l := by
  induction l with
  | nil => intro m; exact Or.inl rfl
  | cons x rest ih =>
    intro m
    simp only [low]
    split
    · rcases ih x with h | h
      · rw [h]; exact Or.inr List.mem_cons_self
      · exact Or.inr (List.mem_cons_of_mem _ h)
    · rcases ih m with h | h
      · exact Or.inl h
      · exact Or.inr (List.mem_cons_of_mem _ h)

/-! ### When it is tight -/

/-- The smallest drop that is a quarter of `start`, without leaving the numbers a computer has. -/
def quarter (start : Nat) : Nat := start / 4 + min (start % 4) 1

/-- **It is the exact quarter.** A drop reaches it when four times the drop is all there was. -/
theorem quarter_exact (start drop : Nat) : quarter start ≤ drop ↔ start ≤ 4 * drop := by
  unfold quarter; omega

end CashFlux.Recurring
