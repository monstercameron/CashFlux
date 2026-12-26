/-
SPDX-License-Identifier: MIT

Bounds on user-entered amounts so that sums, negations, and prefix sums stay within signed
64-bit integer range. Go: MaxMinor, Money.ExceedsMax, SumMinor in internal/money.
-/
namespace CashFlux.Bounds

/-- Largest absolute minor-unit amount accepted for user-entered records ($1 trillion for
two-decimal currencies). -/
def maxMinor : Int := 100000000000000

/-- Minimum and maximum signed 64-bit integers. -/
def minInt64 : Int := -9223372036854775808
def maxInt64 : Int := 9223372036854775807

/-- Maximum number of bounded entries whose sum is guaranteed to stay within signed 64-bit range:
`92233 * 10^14 = 9223300000000000000 <= 2^63 - 1`. -/
def maxSumEntries : Nat := 92233

/-- Reports whether `a` exceeds `maxMinor` in magnitude, matching `Money.ExceedsMax`. -/
def exceedsMax (a : Int) : Bool := decide (a > maxMinor) || decide (a < -maxMinor)

/-- Reports whether `a` fits in a signed 64-bit integer. -/
def fitsInt64 (a : Int) : Bool := decide (minInt64 ≤ a) && decide (a ≤ maxInt64)

/-- Prefix sums of `xs` starting from `acc`, from left to right. -/
def prefixSumsFrom (acc : Int) : List Int → List Int
  | [] => [acc]
  | x :: rest => acc :: prefixSumsFrom (acc + x) rest

/-- Prefix sums of `xs` from left to right, starting at 0. -/
def prefixSums (xs : List Int) : List Int := prefixSumsFrom 0 xs

/-- The decimal constants match `-(2^63)` and `2^63 - 1`. -/
theorem int64_bounds_eq : minInt64 = -(2 ^ 63) ∧ maxInt64 = 2 ^ 63 - 1 := by decide

/-- An amount does not exceed `maxMinor` iff it lies in `[-maxMinor, maxMinor]`. -/
theorem not_exceedsMax_iff (a : Int) :
    exceedsMax a = false ↔ -maxMinor ≤ a ∧ a ≤ maxMinor := by
  unfold exceedsMax
  by_cases h1 : a > maxMinor <;> by_cases h2 : a < -maxMinor <;> simp [h1, h2] <;> omega

/-- `exceedsMax` is symmetric under negation. -/
theorem exceedsMax_neg (a : Int) : exceedsMax (-a) = exceedsMax a := by
  unfold exceedsMax
  by_cases h1 : a > maxMinor <;> by_cases h2 : a < -maxMinor <;>
    by_cases h3 : -a > maxMinor <;> by_cases h4 : -a < -maxMinor <;>
    simp [h1, h2, h3, h4] <;> omega

/-- Any bounded amount fits strictly inside `int64`, and so does its negation. -/
theorem bounded_fits_int64 (a : Int) (h : exceedsMax a = false) :
    fitsInt64 a = true ∧ fitsInt64 (-a) = true := by
  have hb := (not_exceedsMax_iff a).mp h
  unfold fitsInt64 minInt64 maxInt64 maxMinor at *
  constructor <;> simp only [Bool.and_eq_true, decide_eq_true_eq] <;> constructor <;> omega

/-- The sum of `xs` is bounded by `xs.length * maxMinor`. -/
theorem sum_bounded (xs : List Int) (h : ∀ x ∈ xs, exceedsMax x = false) :
    -((xs.length : Int) * maxMinor) ≤ xs.sum ∧ xs.sum ≤ (xs.length : Int) * maxMinor := by
  induction xs with
  | nil => simp [maxMinor]
  | cons x rest ih =>
    have hx := (not_exceedsMax_iff x).mp (h x (by simp))
    have hrest := ih (fun y hy => h y (by simp [hy]))
    simp only [List.sum_cons, List.length_cons]
    push_cast
    rw [Int.add_mul, Int.one_mul]
    constructor <;> omega

/-- Every prefix sum produced by `prefixSumsFrom` stays within `bound + xs.length * maxMinor`. -/
theorem prefixSumsFrom_bounded (acc bound : Int) (xs : List Int)
    (hacc : -bound ≤ acc ∧ acc ≤ bound)
    (h : ∀ x ∈ xs, exceedsMax x = false) :
    ∀ s ∈ prefixSumsFrom acc xs,
      -(bound + (xs.length : Int) * maxMinor) ≤ s ∧ s ≤ bound + (xs.length : Int) * maxMinor := by
  induction xs generalizing acc bound with
  | nil =>
    intro s hs
    simp [prefixSumsFrom] at hs
    subst hs
    simp
    omega
  | cons x rest ih =>
    intro s hs
    simp only [prefixSumsFrom, List.mem_cons] at hs
    have hx := (not_exceedsMax_iff x).mp (h x (by simp))
    rcases hs with rfl | htail
    · simp only [List.length_cons]
      have hlen : (0 : Int) ≤ ((rest.length + 1 : Nat) : Int) * maxMinor := by
        unfold maxMinor
        omega
      omega
    · have hnext : -(bound + maxMinor) ≤ acc + x ∧ acc + x ≤ bound + maxMinor := by omega
      have hs' := ih (acc + x) (bound + maxMinor) hnext
        (fun y hy => h y (by simp [hy])) s htail
      simp only [List.length_cons]
      push_cast
      rw [Int.add_mul, Int.one_mul]
      omega

/-- **Safe sum without int64 overflow.** Summing up to `maxSumEntries` (92,233) bounded entries
never overflows `int64` at the final sum or at any intermediate prefix sum. -/
theorem sum_within_int64 (xs : List Int)
    (hlen : xs.length ≤ maxSumEntries)
    (h : ∀ x ∈ xs, exceedsMax x = false) :
    fitsInt64 xs.sum = true ∧ ∀ s ∈ prefixSums xs, fitsInt64 s = true := by
  have hsum := sum_bounded xs h
  have hpart := prefixSumsFrom_bounded 0 0 xs (by omega) h
  have hcap : (xs.length : Int) * maxMinor ≤ (maxSumEntries : Int) * maxMinor := by
    unfold maxMinor maxSumEntries at *
    omega
  have hfit : (maxSumEntries : Int) * maxMinor ≤ maxInt64 ∧
      minInt64 ≤ -((maxSumEntries : Int) * maxMinor) := by
    unfold maxSumEntries maxMinor maxInt64 minInt64
    omega
  constructor
  · unfold fitsInt64
    simp only [Bool.and_eq_true, decide_eq_true_eq]
    constructor <;> omega
  · intro s hs
    have hb := hpart s hs
    unfold fitsInt64
    simp only [Bool.and_eq_true, decide_eq_true_eq]
    constructor <;> omega

end CashFlux.Bounds
