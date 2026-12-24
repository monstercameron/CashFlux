/-
SPDX-License-Identifier: MIT

Multiplying money by an exact rate. Go: money.Rate.Of and currency.Rates.Convert.
-/
import CashFlux.Rounding

namespace CashFlux

/-- An amount in minor units multiplied by the rate `num / den`. -/
def convert (num : Int) (den : Nat) (amount : Int) : Int := round (amount * num) den

/-- A rate of one changes nothing. -/
theorem convert_one (amount : Int) (den : Nat) (h : 0 < den) : convert den den amount = amount :=
  round_exact amount den h

/-- Zero converts to zero. -/
theorem convert_zero (num : Int) (den : Nat) (h : 0 < den) : convert num den 0 = 0 := by
  have := round_exact 0 den h
  simpa [convert] using this

/-- **Bounded drift.** Adding up `k` converted amounts is at most `k / 2` minor units away from
the exact value of the whole: every amount contributes at most half a unit. -/
theorem convert_sum_drift (num : Int) (den : Nat) (h : 0 < den) (amounts : List Int) :
    2 * ((amounts.map (convert num den)).sum * den - amounts.sum * num) ≤ amounts.length * den ∧
    -((amounts.length : Int) * den) ≤
      2 * ((amounts.map (convert num den)).sum * den - amounts.sum * num) := by
  induction amounts with
  | nil => simp
  | cons a rest ih =>
    obtain ⟨u, l⟩ := ih
    obtain ⟨ua, la⟩ := round_accurate (a * num) den h
    simp only [List.map_cons, List.sum_cons, List.length_cons, convert] at *
    push_cast
    rw [Int.add_mul, Int.add_mul, Int.add_mul]
    constructor <;> omega

end CashFlux
