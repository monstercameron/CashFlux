/-
SPDX-License-Identifier: MIT

Inflation compounding and discounting between nominal future amounts and today's money.
Go: internal/inflation (InToday, RealMinor).
-/
import CashFlux.Conversion
import CashFlux.SavingGrowth

namespace CashFlux.Inflation

open CashFlux
open CashFlux.SavingGrowth

/-- The decimal scale of the 12th root used for sub-year horizons (`10^30`). -/
def unit : Nat := 10 ^ 30

/-- Basis-point denominator (`100% = 10000` hundredths of a percent). -/
def bpBase : Nat := 10000

/-- Yearly growth numerator for a rate in hundredths of a percent (`-10000 < bps`). -/
def factor (bps : Int) : Nat := (10000 + bps).toNat

/-- What today's `amount` becomes in nominal money after `years` whole years when yearly prices
are multiplied by `num / den`. -/
def inFuture (num den : Nat) (amount : Int) (years : Nat) : Int :=
  convert ((num ^ years : Nat) : Int) (den ^ years) amount

/-- What a future `amount` arriving in `years` whole years is worth in today's money when yearly
prices are multiplied by `num / den`. -/
def inToday (num den : Nat) (amount : Int) (years : Nat) : Int :=
  convert ((den ^ years : Nat) : Int) (num ^ years) amount

/-- The 12th root of `(a / b)^months` scaled by `unit = 10^30`, truncated toward zero. -/
def rootScale (a b months : Nat) : Nat :=
  SavingGrowth.monthly unit (a ^ months) (b ^ months)

/-- What a future `amount` arriving in `months` months is worth in today's money when yearly
prices are multiplied by `num / den`. Whole years are exact; sub-year horizons take the 12th root
on the factor greater than one (`num / den` under inflation, `den / num` under deflation) so that
30 decimal places are always preserved. -/
def inTodayMonths (num den : Nat) (amount : Int) (months : Nat) : Int :=
  if num = den ∨ months = 0 ∨ amount = 0 then
    amount
  else if months % 12 = 0 then
    convert ((den ^ (months / 12) : Nat) : Int) (num ^ (months / 12)) amount
  else if num < den then
    convert (rootScale den num months : Int) unit amount
  else
    convert (unit : Int) (rootScale num den months) amount

theorem unit_pos : 0 < unit := by
  unfold unit
  exact Nat.pow_pos (by decide)

theorem nat_mul_lt_mul_right {x y z : Nat} (h : x < y) (hz : 0 < z) : x * z < y * z := by
  have hle : (x + 1) * z ≤ y * z := Nat.mul_le_mul_right z (by omega)
  rw [Nat.add_mul, Nat.one_mul] at hle
  omega

theorem pow_le_pow_base {a b : Nat} (h : a ≤ b) : ∀ n : Nat, a ^ n ≤ b ^ n
  | 0 => Nat.le_refl 1
  | n + 1 => by
    rw [Nat.pow_succ, Nat.pow_succ]
    exact Nat.le_trans (Nat.mul_le_mul_right a (pow_le_pow_base h n)) (Nat.mul_le_mul_left (b ^ n) h)

theorem pow_ratio_mono {a b : Nat} (h : b ≤ a) (m : Nat) :
    ∀ k : Nat, a ^ m * b ^ (m + k) ≤ a ^ (m + k) * b ^ m
  | 0 => Nat.le_refl _
  | k + 1 => by
    have ih := pow_ratio_mono h m k
    rw [← Nat.add_assoc m k 1, Nat.pow_succ, Nat.pow_succ]
    have h1 : a ^ m * (b ^ (m + k) * b) = (a ^ m * b ^ (m + k)) * b :=
      (Nat.mul_assoc _ _ _).symm
    have h2 : a ^ (m + k) * a * b ^ m = (a ^ (m + k) * b ^ m) * a :=
      Nat.mul_right_comm _ _ _
    rw [h1, h2]
    exact Nat.le_trans (Nat.mul_le_mul_right b ih) (Nat.mul_le_mul_left (a ^ (m + k) * b ^ m) h)

theorem rootScale_bounds (a b months : Nat) (hb : 0 < b) :
    rootScale a b months ^ 12 * b ^ months ≤ a ^ months * unit ^ 12 ∧
      a ^ months * unit ^ 12 < (rootScale a b months + 1) ^ 12 * b ^ months :=
  SavingGrowth.twelve_months unit (a ^ months) (b ^ months) (Nat.pow_pos hb)

/-- Whenever `b ≤ a`, the scaled 12th root of `(a / b)^months` is at least `unit`. -/
theorem rootScale_ge_unit (a b months : Nat) (hb : 0 < b) (h : b ≤ a) :
    unit ≤ rootScale a b months := by
  obtain ⟨_, hi⟩ := rootScale_bounds a b months hb
  have hpow : b ^ months ≤ a ^ months := pow_le_pow_base h months
  have hle : unit ^ 12 * b ^ months ≤ a ^ months * unit ^ 12 := by
    rw [Nat.mul_comm (unit ^ 12) (b ^ months)]
    exact Nat.mul_le_mul_right (unit ^ 12) hpow
  have hlt : unit ^ 12 * b ^ months < (rootScale a b months + 1) ^ 12 * b ^ months :=
    Nat.lt_of_le_of_lt hle hi
  have hlt' : unit ^ 12 < (rootScale a b months + 1) ^ 12 :=
    Nat.lt_of_mul_lt_mul_right hlt
  have := (Nat.pow_lt_pow_iff_left (by decide)).mp hlt'
  omega

/-- Whenever `b ≤ a`, the scaled 12th root is strictly positive, so division by it never fails. -/
theorem rootScale_pos (a b months : Nat) (hb : 0 < b) (h : b ≤ a) :
    0 < rootScale a b months := by
  have hu := unit_pos
  have hge := rootScale_ge_unit a b months hb h
  omega

/-- Whenever `b ≤ a`, the scaled 12th root is monotonically non-decreasing in `months`. -/
theorem rootScale_mono_months {a b : Nat} (hb : 0 < b) (h : b ≤ a) {m1 m2 : Nat} (hm : m1 ≤ m2) :
    rootScale a b m1 ≤ rootScale a b m2 := by
  obtain ⟨lo1, _⟩ := rootScale_bounds a b m1 hb
  obtain ⟨_, hi2⟩ := rootScale_bounds a b m2 hb
  have hrat : a ^ m1 * b ^ m2 ≤ a ^ m2 * b ^ m1 := by
    have e : m1 + (m2 - m1) = m2 := by omega
    rw [← e]
    exact pow_ratio_mono h m1 (m2 - m1)
  have hstep1 : rootScale a b m1 ^ 12 * b ^ m1 * b ^ m2 ≤ a ^ m1 * unit ^ 12 * b ^ m2 :=
    Nat.mul_le_mul_right (b ^ m2) lo1
  have hstep2 : a ^ m1 * unit ^ 12 * b ^ m2 ≤ a ^ m2 * unit ^ 12 * b ^ m1 := by
    rw [Nat.mul_right_comm (a ^ m1) (unit ^ 12) (b ^ m2),
        Nat.mul_right_comm (a ^ m2) (unit ^ 12) (b ^ m1)]
    exact Nat.mul_le_mul_right (unit ^ 12) hrat
  have hstep3 : a ^ m2 * unit ^ 12 * b ^ m1 < (rootScale a b m2 + 1) ^ 12 * b ^ m2 * b ^ m1 :=
    nat_mul_lt_mul_right hi2 (Nat.pow_pos hb)
  have hlt : rootScale a b m1 ^ 12 * (b ^ m1 * b ^ m2) <
      (rootScale a b m2 + 1) ^ 12 * (b ^ m1 * b ^ m2) := by
    have h1 : rootScale a b m1 ^ 12 * (b ^ m1 * b ^ m2) =
        rootScale a b m1 ^ 12 * b ^ m1 * b ^ m2 := (Nat.mul_assoc _ _ _).symm
    have h2 : (rootScale a b m2 + 1) ^ 12 * (b ^ m1 * b ^ m2) =
        (rootScale a b m2 + 1) ^ 12 * b ^ m2 * b ^ m1 := by
      rw [Nat.mul_comm (b ^ m1) (b ^ m2)]
      exact (Nat.mul_assoc _ _ _).symm
    rw [h1, h2]
    exact Nat.lt_of_le_of_lt (Nat.le_trans hstep1 hstep2) hstep3
  have hlt' : rootScale a b m1 ^ 12 < (rootScale a b m2 + 1) ^ 12 :=
    Nat.lt_of_mul_lt_mul_right hlt
  have := (Nat.pow_lt_pow_iff_left (by decide)).mp hlt'
  omega

theorem convert_neg (num : Int) (den : Nat) (amount : Int) :
    convert num den (-amount) = -convert num den amount := by
  unfold convert
  rw [Int.neg_mul]
  exact round_neg (amount * num) den

theorem convert_nonneg (num : Int) (den : Nat) (hd : 0 < den) (hn : 0 ≤ num) (amount : Int)
    (ha : 0 ≤ amount) : 0 ≤ convert num den amount := by
  have h0 : (0 : Int) ≤ amount * num := Int.mul_nonneg ha hn
  have h := round_mono den h0
  have hz : round 0 den = 0 := by
    have := round_exact 0 den hd
    simpa using this
  unfold convert
  rw [hz] at h
  exact h

theorem convert_nonpos (num : Int) (den : Nat) (hd : 0 < den) (hn : 0 ≤ num) (amount : Int)
    (ha : amount ≤ 0) : convert num den amount ≤ 0 := by
  have h := convert_nonneg num den hd hn (-amount) (by omega)
  rw [convert_neg] at h
  omega

theorem convert_shrinks (num : Int) (den : Nat) (hd : 0 < den) (h : num ≤ (den : Int))
    (amount : Int) (ha : 0 ≤ amount) : convert num den amount ≤ amount := by
  have := round_mono den (Int.mul_le_mul_of_nonneg_left h ha)
  rwa [round_exact amount den hd] at this

theorem convert_mono_amount (num : Int) (den : Nat) (hn : 0 ≤ num) {a b : Int} (hab : a ≤ b) :
    convert num den a ≤ convert num den b :=
  round_mono den (Int.mul_le_mul_of_nonneg_right hab hn)

theorem roundNat_mono_frac {n1 n2 d1 d2 : Nat} (hd1 : 0 < d1) (hd2 : 0 < d2)
    (h : n1 * d2 ≤ n2 * d1) : roundNat n1 d1 ≤ roundNat n2 d2 := by
  obtain ⟨h1, _⟩ := roundNat_bounds n1 d1 hd1
  obtain ⟨_, h2⟩ := roundNat_bounds n2 d2 hd2
  have h1' : (2 * d1 * roundNat n1 d1) * d2 ≤ (2 * n1 + d1) * d2 := Nat.mul_le_mul_right d2 h1
  have h2' : (2 * n2) * d1 < (2 * d2 * roundNat n2 d2 + d2) * d1 := nat_mul_lt_mul_right h2 hd1
  have hmul : (2 * n1) * d2 ≤ (2 * n2) * d1 := by
    rw [Nat.mul_assoc, Nat.mul_assoc]
    exact Nat.mul_le_mul_left 2 h
  have hleft : (2 * d1 * d2) * roundNat n1 d1 = (2 * d1 * roundNat n1 d1) * d2 :=
    Nat.mul_right_comm (2 * d1) d2 (roundNat n1 d1)
  have hterm1 : (2 * d1 * d2) * roundNat n2 d2 = (2 * d2 * roundNat n2 d2) * d1 := by
    rw [Nat.mul_right_comm 2 d1 d2, Nat.mul_right_comm (2 * d2) d1 (roundNat n2 d2)]
  have hterm2 : 2 * d1 * d2 = d2 * d1 + d1 * d2 := by
    rw [Nat.mul_comm d2 d1, Nat.mul_assoc 2 d1 d2]
    omega
  have hright : (2 * d1 * d2) * (roundNat n2 d2 + 1) =
      (2 * d2 * roundNat n2 d2 + d2) * d1 + d1 * d2 := by
    rw [Nat.mul_add, Nat.mul_one, Nat.add_mul, hterm1, hterm2]
    omega
  have hlt : (2 * d1 * d2) * roundNat n1 d1 < (2 * d1 * d2) * (roundNat n2 d2 + 1) := by
    rw [hleft, hright]
    rw [Nat.add_mul] at h1'
    omega
  have hstep : roundNat n1 d1 < roundNat n2 d2 + 1 := Nat.lt_of_mul_lt_mul_left hlt
  omega

theorem convert_mono_frac {n1 n2 d1 d2 : Nat} (hd1 : 0 < d1) (hd2 : 0 < d2)
    (h : n1 * d2 ≤ n2 * d1) (amount : Int) (ha : 0 ≤ amount) :
    convert (n1 : Int) d1 amount ≤ convert (n2 : Int) d2 amount := by
  have hn1 : ¬ amount * (n1 : Int) < 0 := by
    have := Int.mul_nonneg ha (show (0 : Int) ≤ n1 by omega)
    omega
  have hn2 : ¬ amount * (n2 : Int) < 0 := by
    have := Int.mul_nonneg ha (show (0 : Int) ≤ n2 by omega)
    omega
  unfold convert round
  rw [ite_eq_right hn1, ite_eq_right hn2]
  have ha1 : (amount * (n1 : Int)).natAbs = amount.natAbs * n1 := by
    rw [Int.natAbs_mul]; rfl
  have ha2 : (amount * (n2 : Int)).natAbs = amount.natAbs * n2 := by
    rw [Int.natAbs_mul]; rfl
  rw [ha1, ha2]
  apply Int.ofNat_le.mpr
  apply roundNat_mono_frac hd1 hd2
  rw [Nat.mul_assoc, Nat.mul_assoc]
  exact Nat.mul_le_mul_left amount.natAbs h

/-! ### Identities at 0 years, 0 months, and 0% inflation -/

/-- **Zero years changes nothing** when compounding forward. -/
theorem inFuture_zero_years (num den : Nat) (amount : Int) :
    inFuture num den amount 0 = amount := by
  unfold inFuture
  simp only [Nat.pow_zero]
  exact convert_one amount 1 (by decide)

/-- **Zero years changes nothing** when discounting to today. -/
theorem inToday_zero_years (num den : Nat) (amount : Int) :
    inToday num den amount 0 = amount := by
  unfold inToday
  simp only [Nat.pow_zero]
  exact convert_one amount 1 (by decide)

/-- **Zero inflation changes nothing** when compounding forward. -/
theorem inFuture_zero_rate (den : Nat) (hd : 0 < den) (amount : Int) (years : Nat) :
    inFuture den den amount years = amount :=
  convert_one amount (den ^ years) (Nat.pow_pos hd)

/-- **Zero inflation changes nothing** when discounting to today. -/
theorem inToday_zero_rate (den : Nat) (hd : 0 < den) (amount : Int) (years : Nat) :
    inToday den den amount years = amount :=
  convert_one amount (den ^ years) (Nat.pow_pos hd)

/-- **Zero months changes nothing** in `inTodayMonths`. -/
theorem inTodayMonths_zero_months (num den : Nat) (amount : Int) :
    inTodayMonths num den amount 0 = amount := by
  unfold inTodayMonths
  rw [ite_eq_left (Or.inr (Or.inl rfl))]

/-- **Zero inflation changes nothing** in `inTodayMonths`. -/
theorem inTodayMonths_zero_rate (den : Nat) (amount : Int) (months : Nat) :
    inTodayMonths den den amount months = amount := by
  unfold inTodayMonths
  rw [ite_eq_left (Or.inl rfl)]

/-! ### Zero preservation, sign preservation, and negation symmetry -/

/-- **Zero stays zero** when compounding forward. -/
theorem inFuture_zero_amount (num den : Nat) (hd : 0 < den) (years : Nat) :
    inFuture num den 0 years = 0 :=
  convert_zero ((num ^ years : Nat) : Int) (den ^ years) (Nat.pow_pos hd)

/-- **Zero stays zero** when discounting to today. -/
theorem inToday_zero_amount (num den : Nat) (hn : 0 < num) (years : Nat) :
    inToday num den 0 years = 0 :=
  convert_zero ((den ^ years : Nat) : Int) (num ^ years) (Nat.pow_pos hn)

/-- **Zero stays zero** in `inTodayMonths`. -/
theorem inTodayMonths_zero_amount (num den : Nat) (months : Nat) :
    inTodayMonths num den 0 months = 0 := by
  unfold inTodayMonths
  rw [ite_eq_left (Or.inr (Or.inr rfl))]

/-- **Whole-year agreement.** On whole years (`years * 12` months), `inTodayMonths` agrees
identically with exact rational `inToday`. -/
theorem inTodayMonths_whole_years (num den : Nat) (hn : 0 < num) (amount : Int) (years : Nat) :
    inTodayMonths num den amount (years * 12) = inToday num den amount years := by
  unfold inTodayMonths
  by_cases h1 : num = den ∨ years * 12 = 0 ∨ amount = 0
  · rw [ite_eq_left h1]
    rcases h1 with rfl | hy | rfl
    · exact (inToday_zero_rate num hn amount years).symm
    · have hz : years = 0 := by omega
      subst hz
      exact (inToday_zero_years num den amount).symm
    · exact (inToday_zero_amount num den hn years).symm
  · rw [ite_eq_right h1]
    have hmod : years * 12 % 12 = 0 := by omega
    have hdiv : years * 12 / 12 = years := by omega
    rw [ite_eq_left hmod, hdiv]
    rfl

/-- **Symmetry.** Negating the amount negates the future nominal value. -/
theorem inFuture_neg (num den : Nat) (amount : Int) (years : Nat) :
    inFuture num den (-amount) years = -inFuture num den amount years :=
  convert_neg ((num ^ years : Nat) : Int) (den ^ years) amount

/-- **Symmetry.** Negating the amount negates today's real value. -/
theorem inToday_neg (num den : Nat) (amount : Int) (years : Nat) :
    inToday num den (-amount) years = -inToday num den amount years :=
  convert_neg ((den ^ years : Nat) : Int) (num ^ years) amount

/-- **Symmetry.** Negating the amount negates `inTodayMonths` across all horizons. -/
theorem inTodayMonths_neg (num den : Nat) (amount : Int) (months : Nat) :
    inTodayMonths num den (-amount) months = -inTodayMonths num den amount months := by
  unfold inTodayMonths
  by_cases h1 : num = den ∨ months = 0 ∨ amount = 0
  · have h1' : num = den ∨ months = 0 ∨ -amount = 0 := by
      rcases h1 with h | h | h
      · exact Or.inl h
      · exact Or.inr (Or.inl h)
      · exact Or.inr (Or.inr (by omega))
    rw [ite_eq_left h1', ite_eq_left h1]
  · have h1' : ¬ (num = den ∨ months = 0 ∨ -amount = 0) := by
      intro hc
      apply h1
      rcases hc with h | h | h
      · exact Or.inl h
      · exact Or.inr (Or.inl h)
      · exact Or.inr (Or.inr (by omega))
    rw [ite_eq_right h1', ite_eq_right h1]
    by_cases h2 : months % 12 = 0
    · rw [ite_eq_left h2, ite_eq_left h2]
      exact convert_neg _ _ amount
    · rw [ite_eq_right h2, ite_eq_right h2]
      by_cases h3 : num < den
      · rw [ite_eq_left h3, ite_eq_left h3]
        exact convert_neg _ _ amount
      · rw [ite_eq_right h3, ite_eq_right h3]
        exact convert_neg _ _ amount

/-- **Sign preservation.** A non-negative amount stays non-negative under compounding. -/
theorem inFuture_nonneg (num den : Nat) (hd : 0 < den) (amount : Int) (ha : 0 ≤ amount)
    (years : Nat) : 0 ≤ inFuture num den amount years :=
  convert_nonneg ((num ^ years : Nat) : Int) (den ^ years) (Nat.pow_pos hd) (by omega) amount ha

/-- **Sign preservation.** A non-positive amount stays non-positive under compounding. -/
theorem inFuture_nonpos (num den : Nat) (hd : 0 < den) (amount : Int) (ha : amount ≤ 0)
    (years : Nat) : inFuture num den amount years ≤ 0 :=
  convert_nonpos ((num ^ years : Nat) : Int) (den ^ years) (Nat.pow_pos hd) (by omega) amount ha

/-- **Sign preservation.** A non-negative amount stays non-negative under discounting. -/
theorem inToday_nonneg (num den : Nat) (hn : 0 < num) (amount : Int) (ha : 0 ≤ amount)
    (years : Nat) : 0 ≤ inToday num den amount years :=
  convert_nonneg ((den ^ years : Nat) : Int) (num ^ years) (Nat.pow_pos hn) (by omega) amount ha

/-- **Sign preservation.** A non-positive amount stays non-positive under discounting. -/
theorem inToday_nonpos (num den : Nat) (hn : 0 < num) (amount : Int) (ha : amount ≤ 0)
    (years : Nat) : inToday num den amount years ≤ 0 :=
  convert_nonpos ((den ^ years : Nat) : Int) (num ^ years) (Nat.pow_pos hn) (by omega) amount ha

/-- **Sign preservation.** `inTodayMonths` keeps non-negative amounts non-negative for every
horizon (whole year or sub-year, inflation or deflation). -/
theorem inTodayMonths_nonneg (num den : Nat) (hn : 0 < num) (hd : 0 < den) (amount : Int)
    (ha : 0 ≤ amount) (months : Nat) : 0 ≤ inTodayMonths num den amount months := by
  unfold inTodayMonths
  by_cases h1 : num = den ∨ months = 0 ∨ amount = 0
  · rw [ite_eq_left h1]
    exact ha
  · rw [ite_eq_right h1]
    by_cases h2 : months % 12 = 0
    · rw [ite_eq_left h2]
      exact convert_nonneg ((den ^ (months / 12) : Nat) : Int) (num ^ (months / 12))
        (Nat.pow_pos hn) (by omega) amount ha
    · rw [ite_eq_right h2]
      by_cases h3 : num < den
      · rw [ite_eq_left h3]
        exact convert_nonneg (rootScale den num months : Int) unit unit_pos (by omega) amount ha
      · rw [ite_eq_right h3]
        exact convert_nonneg (unit : Int) (rootScale num den months)
          (rootScale_pos num den months hd (by omega)) (by omega) amount ha

/-- **Sign preservation.** `inTodayMonths` keeps non-positive amounts non-positive for every
horizon. -/
theorem inTodayMonths_nonpos (num den : Nat) (hn : 0 < num) (hd : 0 < den) (amount : Int)
    (ha : amount ≤ 0) (months : Nat) : inTodayMonths num den amount months ≤ 0 := by
  have h := inTodayMonths_nonneg num den hn hd (-amount) (by omega) months
  rw [inTodayMonths_neg] at h
  omega

/-! ### Monotonicity -/

/-- **Future nominal ≥ today's real** under non-negative inflation (`den ≤ num`) and a non-negative
amount. -/
theorem inFuture_ge_amount (num den : Nat) (hd : 0 < den) (h : den ≤ num)
    (amount : Int) (ha : 0 ≤ amount) (years : Nat) :
    amount ≤ inFuture num den amount years :=
  SavingGrowth.convert_grows ((num ^ years : Nat) : Int) (den ^ years) (Nat.pow_pos hd)
    (Int.ofNat_le.mpr (pow_le_pow_base h years)) amount ha

/-- **Discounted real ≤ nominal** under non-negative inflation (`den ≤ num`) and a non-negative
amount. -/
theorem inToday_le_amount (num den : Nat) (hd : 0 < den) (h : den ≤ num)
    (amount : Int) (ha : 0 ≤ amount) (years : Nat) :
    inToday num den amount years ≤ amount := by
  have hn : 0 < num := by omega
  exact convert_shrinks ((den ^ years : Nat) : Int) (num ^ years) (Nat.pow_pos hn)
    (Int.ofNat_le.mpr (pow_le_pow_base h years)) amount ha

/-- **Discounted real ≤ nominal across all months** (whole-year and sub-year) under non-negative
inflation (`den ≤ num`) and a non-negative amount. -/
theorem inTodayMonths_le_amount (num den : Nat) (hd : 0 < den) (h : den ≤ num)
    (amount : Int) (ha : 0 ≤ amount) (months : Nat) :
    inTodayMonths num den amount months ≤ amount := by
  unfold inTodayMonths
  by_cases h1 : num = den ∨ months = 0 ∨ amount = 0
  · rw [ite_eq_left h1]
    exact Int.le_refl amount
  · rw [ite_eq_right h1]
    by_cases h2 : months % 12 = 0
    · rw [ite_eq_left h2]
      have hn : 0 < num := by omega
      exact convert_shrinks ((den ^ (months / 12) : Nat) : Int) (num ^ (months / 12))
        (Nat.pow_pos hn) (Int.ofNat_le.mpr (pow_le_pow_base h (months / 12))) amount ha
    · rw [ite_eq_right h2]
      have h3 : ¬ num < den := by omega
      rw [ite_eq_right h3]
      exact convert_shrinks (unit : Int) (rootScale num den months)
        (rootScale_pos num den months hd h)
        (Int.ofNat_le.mpr (rootScale_ge_unit num den months hd h)) amount ha

/-- **Under deflation, today's real value is at least the future nominal** across all months
(whole-year and sub-year) when `0 < num ≤ den` and `0 ≤ amount`. -/
theorem inTodayMonths_ge_amount_deflation (num den : Nat) (hn : 0 < num) (h : num ≤ den)
    (amount : Int) (ha : 0 ≤ amount) (months : Nat) :
    amount ≤ inTodayMonths num den amount months := by
  unfold inTodayMonths
  by_cases h1 : num = den ∨ months = 0 ∨ amount = 0
  · rw [ite_eq_left h1]
    exact Int.le_refl amount
  · rw [ite_eq_right h1]
    by_cases h2 : months % 12 = 0
    · rw [ite_eq_left h2]
      exact SavingGrowth.convert_grows ((den ^ (months / 12) : Nat) : Int) (num ^ (months / 12))
        (Nat.pow_pos hn) (Int.ofNat_le.mpr (pow_le_pow_base h (months / 12))) amount ha
    · rw [ite_eq_right h2]
      have h3 : num < den := by
        have hne : num ≠ den := fun e => h1 (Or.inl e)
        omega
      rw [ite_eq_left h3]
      exact SavingGrowth.convert_grows (rootScale den num months : Int) unit unit_pos
        (Int.ofNat_le.mpr (rootScale_ge_unit den num months hn h)) amount ha

/-- **Longer horizon gives higher future nominal** under non-negative inflation. -/
theorem inFuture_mono_years (num den : Nat) (hd : 0 < den) (h : den ≤ num)
    (amount : Int) (ha : 0 ≤ amount) {y1 y2 : Nat} (hy : y1 ≤ y2) :
    inFuture num den amount y1 ≤ inFuture num den amount y2 := by
  have hrat : num ^ y1 * den ^ y2 ≤ num ^ y2 * den ^ y1 := by
    have e : y1 + (y2 - y1) = y2 := by omega
    rw [← e]
    exact pow_ratio_mono h y1 (y2 - y1)
  exact convert_mono_frac (Nat.pow_pos hd) (Nat.pow_pos hd) hrat amount ha

/-- **Longer horizon gives lower real value today** under non-negative inflation. -/
theorem inToday_mono_years (num den : Nat) (hd : 0 < den) (h : den ≤ num)
    (amount : Int) (ha : 0 ≤ amount) {y1 y2 : Nat} (hy : y1 ≤ y2) :
    inToday num den amount y2 ≤ inToday num den amount y1 := by
  have hn : 0 < num := by omega
  have hrat : den ^ y2 * num ^ y1 ≤ den ^ y1 * num ^ y2 := by
    have e : y1 + (y2 - y1) = y2 := by omega
    rw [← e, Nat.mul_comm (den ^ (y1 + (y2 - y1))) (num ^ y1),
        Nat.mul_comm (den ^ y1) (num ^ (y1 + (y2 - y1)))]
    exact pow_ratio_mono h y1 (y2 - y1)
  exact convert_mono_frac (Nat.pow_pos hn) (Nat.pow_pos hn) hrat amount ha

/-- **Higher inflation rate gives higher future nominal** for a non-negative amount. -/
theorem inFuture_mono_rate {n1 n2 : Nat} (den : Nat) (hd : 0 < den) (h : n1 ≤ n2)
    (amount : Int) (ha : 0 ≤ amount) (years : Nat) :
    inFuture n1 den amount years ≤ inFuture n2 den amount years := by
  have hrat : n1 ^ years * den ^ years ≤ n2 ^ years * den ^ years :=
    Nat.mul_le_mul_right (den ^ years) (pow_le_pow_base h years)
  exact convert_mono_frac (Nat.pow_pos hd) (Nat.pow_pos hd) hrat amount ha

/-- **Higher inflation rate gives lower real value today** for a non-negative amount. -/
theorem inToday_mono_rate {n1 n2 : Nat} (den : Nat) (hn1 : 0 < n1) (h : n1 ≤ n2)
    (amount : Int) (ha : 0 ≤ amount) (years : Nat) :
    inToday n2 den amount years ≤ inToday n1 den amount years := by
  have hn2 : 0 < n2 := by omega
  have hrat : den ^ years * n1 ^ years ≤ den ^ years * n2 ^ years :=
    Nat.mul_le_mul_left (den ^ years) (pow_le_pow_base h years)
  exact convert_mono_frac (Nat.pow_pos hn2) (Nat.pow_pos hn1) hrat amount ha

/-- **Order in amount.** A larger amount never compounds to a smaller nominal amount. -/
theorem inFuture_mono_amount (num den : Nat) {a b : Int} (hab : a ≤ b) (years : Nat) :
    inFuture num den a years ≤ inFuture num den b years :=
  convert_mono_amount ((num ^ years : Nat) : Int) (den ^ years) (by omega) hab

/-- **Order in amount.** A larger amount never discounts to a smaller real amount. -/
theorem inToday_mono_amount (num den : Nat) {a b : Int} (hab : a ≤ b) (years : Nat) :
    inToday num den a years ≤ inToday num den b years :=
  convert_mono_amount ((den ^ years : Nat) : Int) (num ^ years) (by omega) hab

/-! ### Exact rounding error bounds (≤ 0.5 minor unit) and round-trip bound -/

/-- **Accuracy of compounding.** The rounded future nominal is within half a minor unit of the
exact rational `amount * (num / den)^years`. -/
theorem inFuture_accurate (num den : Nat) (hd : 0 < den) (amount : Int) (years : Nat) :
    2 * (inFuture num den amount years * ((den ^ years : Nat) : Int) -
      amount * ((num ^ years : Nat) : Int)) ≤ ((den ^ years : Nat) : Int) ∧
    -(((den ^ years : Nat) : Int)) ≤
      2 * (inFuture num den amount years * ((den ^ years : Nat) : Int) -
        amount * ((num ^ years : Nat) : Int)) :=
  round_accurate (amount * ((num ^ years : Nat) : Int)) (den ^ years) (Nat.pow_pos hd)

/-- **Accuracy of discounting.** The rounded real value is within half a minor unit of the exact
rational `amount * (den / num)^years`. -/
theorem inToday_accurate (num den : Nat) (hn : 0 < num) (amount : Int) (years : Nat) :
    2 * (inToday num den amount years * ((num ^ years : Nat) : Int) -
      amount * ((den ^ years : Nat) : Int)) ≤ ((num ^ years : Nat) : Int) ∧
    -(((num ^ years : Nat) : Int)) ≤
      2 * (inToday num den amount years * ((num ^ years : Nat) : Int) -
        amount * ((den ^ years : Nat) : Int)) :=
  round_accurate (amount * ((den ^ years : Nat) : Int)) (num ^ years) (Nat.pow_pos hn)

/-- **Sub-year accuracy under inflation.** For a sub-year horizon with `den < num`, the discounted
amount is within half a minor unit of `amount * unit / rootScale num den months`. -/
theorem inTodayMonths_accurate_subyear_inflation (num den : Nat) (hd : 0 < den) (h : den < num)
    (amount : Int) (ha : amount ≠ 0) (months : Nat) (hmod : months % 12 ≠ 0) :
    2 * (inTodayMonths num den amount months * (rootScale num den months : Int) -
      amount * (unit : Int)) ≤ (rootScale num den months : Int) ∧
    -((rootScale num den months : Int)) ≤
      2 * (inTodayMonths num den amount months * (rootScale num den months : Int) -
        amount * (unit : Int)) := by
  have h1 : ¬ (num = den ∨ months = 0 ∨ amount = 0) := by
    intro hc
    rcases hc with hnd | hm0 | ha0 <;> omega
  have h3 : ¬ num < den := by omega
  unfold inTodayMonths
  rw [ite_eq_right h1, ite_eq_right hmod, ite_eq_right h3]
  exact round_accurate (amount * (unit : Int)) (rootScale num den months)
    (rootScale_pos num den months hd (by omega))

/-- **Sub-year accuracy under deflation.** For a sub-year horizon with `num < den`, the discounted
amount is within half a minor unit of `amount * rootScale den num months / unit`. -/
theorem inTodayMonths_accurate_subyear_deflation (num den : Nat) (h : num < den)
    (amount : Int) (ha : amount ≠ 0) (months : Nat) (hmod : months % 12 ≠ 0) :
    2 * (inTodayMonths num den amount months * (unit : Int) -
      amount * (rootScale den num months : Int)) ≤ (unit : Int) ∧
    -((unit : Int)) ≤
      2 * (inTodayMonths num den amount months * (unit : Int) -
        amount * (rootScale den num months : Int)) := by
  have h1 : ¬ (num = den ∨ months = 0 ∨ amount = 0) := by
    intro hc
    rcases hc with hnd | hm0 | ha0 <;> omega
  unfold inTodayMonths
  rw [ite_eq_right h1, ite_eq_right hmod, ite_eq_left h]
  exact round_accurate (amount * (rootScale den num months : Int)) unit unit_pos

/-- Converting by `num / den ≥ 1` and back by `den / num` returns the original amount within one
minor unit. -/
theorem convert_round_trip (num den : Nat) (hd : 0 < den) (h : den ≤ num) (amount : Int) :
    convert (den : Int) num (convert (num : Int) den amount) - amount ≤ 1 ∧
    -1 ≤ convert (den : Int) num (convert (num : Int) den amount) - amount := by
  have hn : 0 < num := by omega
  obtain ⟨u1, l1⟩ := round_accurate (amount * (num : Int)) den hd
  obtain ⟨u2, l2⟩ := round_accurate (convert (num : Int) den amount * (den : Int)) num hn
  unfold convert at *
  generalize round (amount * (num : Int)) den = there at *
  generalize round (there * (den : Int)) num = back at *
  have hsplit : 2 * ((back - amount) * (num : Int)) =
      2 * (back * (num : Int) - there * (den : Int)) +
      2 * (there * (den : Int) - amount * (num : Int)) := by
    rw [Int.sub_mul]
    omega
  have hi : (back - amount) * (num : Int) ≤ 1 * (num : Int) := by omega
  have lo : (-1) * (num : Int) ≤ (back - amount) * (num : Int) := by omega
  exact ⟨Int.le_of_mul_le_mul_right hi (by omega), Int.le_of_mul_le_mul_right lo (by omega)⟩

/-- **Round-trip bound.** Compounding forward and discounting back under non-negative inflation
returns the original amount within one minor unit. -/
theorem round_trip_bound (num den : Nat) (hd : 0 < den) (h : den ≤ num)
    (amount : Int) (years : Nat) :
    inToday num den (inFuture num den amount years) years - amount ≤ 1 ∧
    -1 ≤ inToday num den (inFuture num den amount years) years - amount :=
  convert_round_trip (num ^ years) (den ^ years) (Nat.pow_pos hd) (pow_le_pow_base h years) amount

end CashFlux.Inflation
