/-
SPDX-License-Identifier: MIT

Saying every exchange rate in another main currency. Go: currency.Rebase.
-/
namespace CashFlux.MainCurrency

/-- What one unit of a currency is worth in the main one: the fraction `num / den`. -/
structure Worth where
  num : Nat
  den : Nat
  deriving DecidableEq, Repr

/-- Two fractions of the same value. -/
def Same (a b : Worth) : Prop := a.num * b.den = b.num * a.den

/-- What the main currency itself is worth. -/
def one : Worth := ⟨1, 1⟩

/-- A rate when the main currency becomes one of which a unit was worth `w`. The old main currency
gets `rebase one w`. -/
def rebase (r w : Worth) : Worth := ⟨r.num * w.den, r.den * w.num⟩

/-- A rate that said something still does. -/
theorem rebase_positive (r w : Worth) (hr : 0 < r.num ∧ 0 < r.den) (hw : 0 < w.num ∧ 0 < w.den) :
    0 < (rebase r w).num ∧ 0 < (rebase r w).den :=
  ⟨Nat.mul_pos hr.1 hw.2, Nat.mul_pos hr.2 hw.1⟩

/-- **There and back.** Whoever changes the main currency back, with the rate that the old one got,
has every rate as it was. -/
theorem back (r w : Worth) : Same (rebase (rebase r w) (rebase one w)) r := by
  simp only [Same, rebase, one, Nat.one_mul]
  ac_rfl

/-- The currency that was the main one in between has its old rate again. -/
theorem back_between (w : Worth) : Same (rebase one (rebase one w)) w := by
  simp [Same, rebase, one]

/-- **Nothing is worth more or less.** What one foreign currency is worth in another does not depend
on the main currency. -/
theorem between_others (a b w : Worth) : Same (rebase (rebase a w) (rebase b w)) (rebase a b) := by
  simp only [Same, rebase]
  ac_rfl

/-- The new main currency would be worth one of itself, so it needs no rate. -/
theorem itself (w : Worth) : Same (rebase w w) one := by
  simp only [Same, rebase, one, Nat.one_mul, Nat.mul_one]
  ac_rfl

/-- The fraction in lowest terms, which is how Go compares and writes it. -/
def lowest (r : Worth) : Worth := ⟨r.num / Nat.gcd r.num r.den, r.den / Nat.gcd r.num r.den⟩

end CashFlux.MainCurrency
