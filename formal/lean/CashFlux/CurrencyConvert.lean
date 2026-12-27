/-
SPDX-License-Identifier: MIT

Cross-currency conversion through a base currency with explicit minor-unit decimal scaling
(0, 2, or 3 decimals per currency) and base-currency invariance under rebasing.
Go: Rates.Convert and ConvertBetween in internal/currency/currency.go.
-/
import CashFlux.Conversion
import CashFlux.MainCurrency

namespace CashFlux.CurrencyConvert

open CashFlux CashFlux.MainCurrency

/-- Convert `amount` (in minor units of the source currency, where one major unit is `fromScale`
minor units and worth `fromRate` in base major units) to minor units of the target currency
(where one major unit is `toScale` minor units and worth `toRate` in base major units), rounded
once half away from zero. -/
def convertCross (fromRate toRate : Worth) (fromScale toScale : Nat) (amount : Int) : Int :=
  convert ((fromRate.num * toRate.den * toScale : Nat) : Int)
    (fromRate.den * toRate.num * fromScale) amount

/-- Helper: scaling numerator and denominator of `round` by the same positive factor leaves the
result unchanged. -/
theorem round_mul_cancel (n : Int) (d k : Nat) (hd : 0 < d) (hk : 0 < k) :
    round (n * (k : Int)) (d * k) = round n d := by
  have hnat : ∀ a : Nat, roundNat (a * k) (d * k) = roundNat a d := by
    intro a
    unfold roundNat
    have hnum : 2 * (a * k) + d * k = (2 * a + d) * k := by
      rw [Nat.add_mul, Nat.mul_assoc]
    have hden : 2 * (d * k) = (2 * d) * k := by
      rw [Nat.mul_assoc]
    rw [hnum, hden, Nat.mul_div_mul_right _ _ hk]
  have hzero : roundNat 0 d = 0 := by
    unfold roundNat; exact Nat.div_eq_of_lt (by omega)
  have hzero' : roundNat 0 (d * k) = 0 := by
    unfold roundNat; have : 0 < d * k := Nat.mul_pos hd hk; exact Nat.div_eq_of_lt (by omega)
  unfold round
  rcases Int.lt_trichotomy n 0 with hn | rfl | hp
  · have hnk : n * (k : Int) < 0 := Int.mul_neg_of_neg_of_pos hn (by omega)
    rw [ite_eq_left hnk, ite_eq_left hn, Int.natAbs_mul, Int.natAbs_natCast, hnat]
  · simp [hzero, hzero']
  · have hpk : ¬(n * (k : Int) < 0) := by
      have : 0 < n * (k : Int) := Int.mul_pos hp (by omega)
      omega
    have hnp : ¬(n < 0) := by omega
    rw [ite_eq_right hpk, ite_eq_right hnp, Int.natAbs_mul, Int.natAbs_natCast, hnat]

/-- **Same-currency identity.** Converting a currency to itself changes nothing, whatever its rate
or minor-unit scale. -/
theorem convertCross_same (r : Worth) (scale : Nat) (amount : Int)
    (hrn : 0 < r.num) (hrd : 0 < r.den) (hs : 0 < scale) :
    convertCross r r scale scale amount = amount := by
  unfold convertCross convert
  have hden : 0 < r.den * r.num * scale := Nat.mul_pos (Nat.mul_pos hrd hrn) hs
  have hmul : r.num * r.den * scale = r.den * r.num * scale := by
    rw [Nat.mul_comm r.num r.den]
  rw [hmul]
  exact round_exact amount (r.den * r.num * scale) hden

/-- Zero always converts to zero. -/
theorem convertCross_zero (fromRate toRate : Worth) (fromScale toScale : Nat)
    (hfd : 0 < fromRate.den) (htn : 0 < toRate.num) (hfs : 0 < fromScale) :
    convertCross fromRate toRate fromScale toScale 0 = 0 :=
  convert_zero _ _ (Nat.mul_pos (Nat.mul_pos hfd htn) hfs)

/-- **Sign symmetry.** An expense converts to the exact negation of an income of the same size. -/
theorem convertCross_neg (fromRate toRate : Worth) (fromScale toScale : Nat) (amount : Int) :
    convertCross fromRate toRate fromScale toScale (-amount) =
      -convertCross fromRate toRate fromScale toScale amount := by
  unfold convertCross convert
  rw [Int.neg_mul]
  exact round_neg _ _

/-- **Monotonicity.** A larger amount never converts to a smaller one. -/
theorem convertCross_mono (fromRate toRate : Worth) (fromScale toScale : Nat) {a b : Int}
    (h : a ≤ b) :
    convertCross fromRate toRate fromScale toScale a ≤
      convertCross fromRate toRate fromScale toScale b := by
  unfold convertCross convert
  exact round_mono _ (Int.mul_le_mul_of_nonneg_right h (Int.natCast_nonneg _))

/-- **Accuracy.** The converted amount is within half a target minor unit of the exact rational
conversion `amount * (fromRate / toRate) * (toScale / fromScale)`. -/
theorem convertCross_accurate (fromRate toRate : Worth) (fromScale toScale : Nat) (amount : Int)
    (hfd : 0 < fromRate.den) (htn : 0 < toRate.num) (hfs : 0 < fromScale) :
    let den := fromRate.den * toRate.num * fromScale
    let num : Int := ((fromRate.num * toRate.den * toScale : Nat) : Int)
    2 * (convertCross fromRate toRate fromScale toScale amount * den - amount * num) ≤ den ∧
    -(den : Int) ≤ 2 * (convertCross fromRate toRate fromScale toScale amount * den - amount * num) :=
  round_accurate _ _ (Nat.mul_pos (Nat.mul_pos hfd htn) hfs)

/-- **Exact decimal scaling.** When two currencies have equal value (1:1) and the target has `k`
times as many minor units per major unit, conversion multiplies by `k` with zero rounding error. -/
theorem convertCross_decimal_shift (r : Worth) (fromScale k : Nat) (amount : Int)
    (hrn : 0 < r.num) (hrd : 0 < r.den) (hfs : 0 < fromScale) :
    convertCross r r fromScale (fromScale * k) amount = amount * (k : Int) := by
  unfold convertCross convert
  have hden : 0 < r.den * r.num * fromScale := Nat.mul_pos (Nat.mul_pos hrd hrn) hfs
  have hnum : (r.num * r.den * (fromScale * k) : Nat) = (r.den * r.num * fromScale) * k := by ac_rfl
  rw [hnum, Int.natCast_mul]
  have hre : amount * (((r.den * r.num * fromScale : Nat) : Int) * (k : Int)) =
      (amount * (k : Int)) * ((r.den * r.num * fromScale : Nat) : Int) := by
    rw [← Int.mul_assoc, Int.mul_comm (amount * _) _, ← Int.mul_assoc, Int.mul_comm (k : Int) amount]
  rw [hre]
  exact round_exact (amount * (k : Int)) (r.den * r.num * fromScale) hden

/-- **Base-currency invariance.** Rebasing the exchange-rate table to any new main currency `w`
never changes any cross-currency conversion, to the last minor unit. -/
theorem convertCross_rebase_invariant (fromRate toRate w : Worth) (fromScale toScale : Nat)
    (amount : Int) (hfd : 0 < fromRate.den) (htn : 0 < toRate.num) (hfs : 0 < fromScale)
    (hwn : 0 < w.num) (hwd : 0 < w.den) :
    convertCross (rebase fromRate w) (rebase toRate w) fromScale toScale amount =
      convertCross fromRate toRate fromScale toScale amount := by
  unfold convertCross convert rebase
  simp only
  have hk : 0 < w.den * w.num := Nat.mul_pos hwd hwn
  have hden : 0 < fromRate.den * toRate.num * fromScale := Nat.mul_pos (Nat.mul_pos hfd htn) hfs
  have hnumEq : fromRate.num * w.den * (toRate.den * w.num) * toScale =
      (fromRate.num * toRate.den * toScale) * (w.den * w.num) := by ac_rfl
  have hdenEq : fromRate.den * w.num * (toRate.num * w.den) * fromScale =
      (fromRate.den * toRate.num * fromScale) * (w.den * w.num) := by ac_rfl
  rw [hnumEq, hdenEq, Int.natCast_mul, ← Int.mul_assoc]
  exact round_mul_cancel _ _ _ hden hk

/-- **Bounded drift on sums.** Converting `k` amounts individually and adding them is within
`k / 2` target minor units of converting their sum. -/
theorem convertCross_sum_drift (fromRate toRate : Worth) (fromScale toScale : Nat)
    (amounts : List Int) (hfd : 0 < fromRate.den) (htn : 0 < toRate.num) (hfs : 0 < fromScale) :
    let den := fromRate.den * toRate.num * fromScale
    let num : Int := ((fromRate.num * toRate.den * toScale : Nat) : Int)
    2 * ((amounts.map (convertCross fromRate toRate fromScale toScale)).sum * den - amounts.sum * num) ≤
      amounts.length * den ∧
    -((amounts.length : Int) * den) ≤
      2 * ((amounts.map (convertCross fromRate toRate fromScale toScale)).sum * den - amounts.sum * num) :=
  convert_sum_drift _ _ (Nat.mul_pos (Nat.mul_pos hfd htn) hfs) amounts

/-- **Direct base conversion.** Converting to the base currency (`toRate = 1/1`) simplifies to
multiplying by `fromRate * (toScale / fromScale)`. -/
theorem convertCross_toBase (fromRate : Worth) (fromScale toScale : Nat) (amount : Int) :
    convertCross fromRate one fromScale toScale amount =
      convert ((fromRate.num * toScale : Nat) : Int) (fromRate.den * fromScale) amount := by
  unfold convertCross one
  simp

end CashFlux.CurrencyConvert
