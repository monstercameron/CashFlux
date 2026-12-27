/-
SPDX-License-Identifier: MIT

Cash runway at a monthly burn rate, months-of-cost coverage in tenths, multi-month average
rounding, and daily balance projection with buffer-breach detection.
Go: runway.DaysAtBurn, runway.MonthsAtBurn (internal/runway/runway.go),
    cashflow.DailyBalancesChecked (internal/cashflow/checked.go),
    cashflow.MonthsCovered and cashflow.AverageMonths (internal/cashflow/typical.go).
-/
import CashFlux.Rounding

namespace CashFlux.Runway

/-! ### Cash runway at a monthly burn rate (`runway.DaysAtBurn`, `runway.MonthsAtBurn`) -/

/-- Maximum reported runway in days (10 years = 3650 days). Mirrors `runway.MaxBurnDays`. -/
def maxBurnDays : Nat := 3650

/-- Exact whole days a non-negative `liquid` balance lasts at positive `burn` per 30-day month,
truncated toward zero and capped at `maxBurnDays`. -/
def daysAtBurn (liquid burn : Nat) : Nat :=
  min maxBurnDays (liquid * 30 / burn)

/-- Whole 30-day months corresponding to `daysAtBurn`. -/
def monthsAtBurn (liquid burn : Nat) : Nat :=
  daysAtBurn liquid burn / 30

/-- **Exact floor characterization when uncapped.** Every reported day is fully covered by cash,
and one more day is not. -/
theorem daysAtBurn_bounds (liquid burn : Nat) (hb : 0 < burn)
    (hcap : liquid * 30 < maxBurnDays * burn) :
    daysAtBurn liquid burn * burn ≤ liquid * 30 ∧
    liquid * 30 < (daysAtBurn liquid burn + 1) * burn := by
  have hlt : liquid * 30 / burn < maxBurnDays := (Nat.div_lt_iff_lt_mul hb).mpr hcap
  have heq : daysAtBurn liquid burn = liquid * 30 / burn := Nat.min_eq_right (Nat.le_of_lt hlt)
  rw [heq]
  exact ⟨Nat.div_mul_le_self (liquid * 30) burn, by
    rw [Nat.add_mul, Nat.one_mul]; exact Nat.lt_div_mul_add hb⟩

/-- **Cap bound.** Reported runway never exceeds `maxBurnDays` (3650 days) or 121 months. -/
theorem daysAtBurn_le_cap (liquid burn : Nat) :
    daysAtBurn liquid burn ≤ maxBurnDays ∧ monthsAtBurn liquid burn ≤ 121 := by
  have h1 : daysAtBurn liquid burn ≤ maxBurnDays := Nat.min_le_left ..
  unfold monthsAtBurn maxBurnDays at *
  omega

/-- **Exact month identity.** Holding exactly one month's burn gives exactly 30 days and 1 month
(pins down the float64 bug where `290000 / (290000 / 30.0)` truncated to 29 days / 0 months). -/
theorem daysAtBurn_one_month (burn : Nat) (hb : 0 < burn) :
    daysAtBurn burn burn = 30 ∧ monthsAtBurn burn burn = 1 := by
  unfold monthsAtBurn
  unfold daysAtBurn maxBurnDays
  rw [Nat.mul_div_cancel_left 30 hb]
  decide

/-- **Exact multiple of monthly burn.** Holding `k` months' burn (for `k ≤ 121`) lasts `30 * k`
days and `k` months. -/
theorem daysAtBurn_exact_months (k burn : Nat) (hb : 0 < burn) (hk : k ≤ 121) :
    daysAtBurn (k * burn) burn = k * 30 ∧ monthsAtBurn (k * burn) burn = k := by
  have hmul : k * burn * 30 = (k * 30) * burn := by ac_rfl
  unfold monthsAtBurn
  unfold daysAtBurn maxBurnDays
  rw [hmul, Nat.mul_div_cancel _ hb]
  have hle : k * 30 ≤ 3650 := by omega
  rw [Nat.min_eq_right hle, Nat.mul_div_cancel k (by decide : 0 < 30)]
  exact ⟨rfl, rfl⟩

/-- **Zero liquid balance gives zero runway.** -/
theorem daysAtBurn_zero (burn : Nat) : daysAtBurn 0 burn = 0 ∧ monthsAtBurn 0 burn = 0 := by
  simp [daysAtBurn, monthsAtBurn]

/-- **Monotonicity in liquid balance.** More cash never yields a shorter runway. -/
theorem daysAtBurn_mono_liquid {l1 l2 : Nat} (burn : Nat) (h : l1 ≤ l2) :
    daysAtBurn l1 burn ≤ daysAtBurn l2 burn := by
  unfold daysAtBurn
  have hdiv : l1 * 30 / burn ≤ l2 * 30 / burn := Nat.div_le_div_right (Nat.mul_le_mul_right 30 h)
  omega

/-- **Antitonicity in burn rate.** Higher monthly burn never yields a longer runway. -/
theorem daysAtBurn_anti_burn (liquid : Nat) {b1 b2 : Nat} (hb1 : 0 < b1) (h : b1 ≤ b2) :
    daysAtBurn liquid b2 ≤ daysAtBurn liquid b1 := by
  unfold daysAtBurn
  have hdiv : liquid * 30 / b2 ≤ liquid * 30 / b1 := Nat.div_le_div_left h hb1
  omega

/-! ### Months covered in tenths (`cashflow.MonthsCovered`) -/

/-- Tenths of a month covered by `cash` against positive monthly `cost`, truncated toward zero
(so 2.96 months reads as 29 tenths, never 30). Negative cash covers 0 tenths. -/
def monthsCoveredTenths (cash : Int) (cost : Nat) : Nat :=
  if cash ≤ 0 then 0 else cash.toNat * 10 / cost

/-- **Floor characterization of `monthsCoveredTenths`.** Cash covers at least the reported tenths,
and strictly less than the next tenth. -/
theorem monthsCoveredTenths_bounds (cash : Int) (cost : Nat) (hc : 0 < cost) (hpos : 0 ≤ cash) :
    monthsCoveredTenths cash cost * cost ≤ cash.toNat * 10 ∧
    cash.toNat * 10 < (monthsCoveredTenths cash cost + 1) * cost := by
  by_cases hz : cash = 0
  · subst hz; simp [monthsCoveredTenths]; omega
  · have hgt : ¬(cash ≤ 0) := by omega
    unfold monthsCoveredTenths
    rw [ite_eq_right hgt]
    exact ⟨Nat.div_mul_le_self _ _, by rw [Nat.add_mul, Nat.one_mul]; exact Nat.lt_div_mul_add hc⟩

/-- Non-positive cash covers zero tenths. -/
theorem monthsCoveredTenths_nonpos (cash : Int) (cost : Nat) (h : cash ≤ 0) :
    monthsCoveredTenths cash cost = 0 := by
  unfold monthsCoveredTenths; rw [ite_eq_left h]

/-- **Monotonicity of coverage.** More cash never reduces months covered. -/
theorem monthsCoveredTenths_mono {c1 c2 : Int} (cost : Nat) (h : c1 ≤ c2) :
    monthsCoveredTenths c1 cost ≤ monthsCoveredTenths c2 cost := by
  unfold monthsCoveredTenths
  by_cases h1 : c1 ≤ 0
  · rw [ite_eq_left h1]; exact Nat.zero_le _
  · have h2 : ¬(c2 ≤ 0) := by omega
    rw [ite_eq_right h1, ite_eq_right h2]
    exact Nat.div_le_div_right (Nat.mul_le_mul_right 10 (by omega))

/-! ### Multi-month average (`cashflow.AverageMonths`) -/

/-- Average of monthly totals over `n` whole months (`n > 0`), rounded once half away from zero. -/
def averageMonths (flows : List Int) : Int :=
  if flows.isEmpty then 0 else round flows.sum flows.length

/-- **Average accuracy.** The rounded average times the number of months is within `n / 2` minor
units of the exact total across those months. -/
theorem averageMonths_accurate (flows : List Int) (hne : flows ≠ []) :
    2 * (averageMonths flows * flows.length - flows.sum) ≤ flows.length ∧
    -(flows.length : Int) ≤ 2 * (averageMonths flows * flows.length - flows.sum) := by
  have hlen : 0 < flows.length := by cases flows <;> simp_all
  have hempty : flows.isEmpty = false := by cases flows <;> simp_all
  unfold averageMonths
  rw [hempty]
  exact round_accurate flows.sum flows.length hlen

/-- **Constant-flow identity.** If every month has the same flow `x`, the average is `x`. -/
theorem averageMonths_replicate (n : Nat) (hn : 0 < n) (x : Int) :
    averageMonths (List.replicate n x) = x := by
  have hsum : (List.replicate n x).sum = x * (n : Int) := by
    induction n with
    | zero => omega
    | succ k ih =>
      cases k with
      | zero => simp
      | succ m =>
        have h1 := ih (by omega)
        simp only [List.replicate_succ, List.sum_cons] at h1 ⊢
        rw [h1]
        have hcast : ((m + 1 + 1 : Nat) : Int) = ((m + 1 : Nat) : Int) + 1 := by omega
        rw [hcast, Int.mul_add, Int.mul_one]
        omega
  have hempty : (List.replicate n x).isEmpty = false := by cases n <;> simp_all
  unfold averageMonths
  rw [hempty, List.length_replicate, hsum]
  exact round_exact x n hn

/-! ### Daily balance projection and breach detection (`cashflow.DailyBalancesChecked`) -/

/-- Daily projection summary built by walking day-by-day net deltas from `start`. -/
structure DailySummary where
  endBal : Int
  minBal : Int
  minDay : Nat
  breachDay : Int       -- -1 if no day falls strictly below buffer, else 0-based day index
  breachShortfall : Int -- buffer - daily[breachDay] when breachDay ≥ 0, else 0
  deriving DecidableEq, Repr

/-- Walk daily net deltas starting at day `day` with running state. -/
def walkDays (buffer : Int) : Nat → Int → Int → Nat → Int → Int → List Int → DailySummary
  | _, bal, minB, minD, bDay, bShort, [] => ⟨bal, minB, minD, bDay, bShort⟩
  | day, bal, minB, minD, bDay, bShort, delta :: rest =>
    let next := bal + delta
    let (minB', minD') := if next < minB then (next, day) else (minB, minD)
    let (bDay', bShort') :=
      if bDay < 0 ∧ next < buffer then ((day : Int), buffer - next) else (bDay, bShort)
    walkDays buffer (day + 1) next minB' minD' bDay' bShort' rest

/-- Run daily balance projection from `startBal` over `dailyDeltas` against `buffer`. -/
def projectDaily (startBal buffer : Int) (dailyDeltas : List Int) : DailySummary :=
  walkDays buffer 0 startBal startBal 0 (-1) 0 dailyDeltas

/-- Helper: ending balance conservation along any suffix of daily deltas. -/
private theorem walkDays_endBal (buffer : Int) (day : Nat) (bal minB : Int) (minD : Nat)
    (bDay bShort : Int) (deltas : List Int) :
    (walkDays buffer day bal minB minD bDay bShort deltas).endBal = bal + deltas.sum := by
  induction deltas generalizing day bal minB minD bDay bShort with
  | nil => simp [walkDays]
  | cons d rest ih =>
    unfold walkDays
    rw [ih]
    simp only [List.sum_cons]
    omega

/-- **Closing balance conservation.** The final day's balance equals `startBal + sum(dailyDeltas)`. -/
theorem projectDaily_endBal (startBal buffer : Int) (dailyDeltas : List Int) :
    (projectDaily startBal buffer dailyDeltas).endBal = startBal + dailyDeltas.sum :=
  walkDays_endBal buffer 0 startBal startBal 0 (-1) 0 dailyDeltas

/-- Helper: `minBal` is always `≤` the running `minB` and `≤` the final balance. -/
private theorem walkDays_min_le (buffer : Int) (day : Nat) (bal minB : Int) (minD : Nat)
    (bDay bShort : Int) (deltas : List Int) (hle : minB ≤ bal) :
    (walkDays buffer day bal minB minD bDay bShort deltas).minBal ≤ minB ∧
    (walkDays buffer day bal minB minD bDay bShort deltas).minBal ≤
      (walkDays buffer day bal minB minD bDay bShort deltas).endBal := by
  induction deltas generalizing day bal minB minD bDay bShort with
  | nil => simp [walkDays]; omega
  | cons d rest ih =>
    unfold walkDays
    by_cases hlt : bal + d < minB <;> by_cases hb : bDay < 0 ∧ bal + d < buffer
    · simp only [hlt, hb, and_self, ↓reduceIte]
      have h := ih (day + 1) (bal + d) (bal + d) day (day : Int) (buffer - (bal + d)) (Int.le_refl _)
      omega
    · simp only [hlt, hb, ↓reduceIte]
      have h := ih (day + 1) (bal + d) (bal + d) day bDay bShort (Int.le_refl _)
      omega
    · simp only [hlt, hb, and_self, ↓reduceIte]
      have h := ih (day + 1) (bal + d) minB minD (day : Int) (buffer - (bal + d)) (by omega)
      omega
    · simp only [hlt, hb, ↓reduceIte]
      have h := ih (day + 1) (bal + d) minB minD bDay bShort (by omega)
      omega

/-- **Minimum-balance bound.** `minBal ≤ startBal` and `minBal ≤ endBal`. -/
theorem projectDaily_min_le (startBal buffer : Int) (dailyDeltas : List Int) :
    (projectDaily startBal buffer dailyDeltas).minBal ≤ startBal ∧
    (projectDaily startBal buffer dailyDeltas).minBal ≤ (projectDaily startBal buffer dailyDeltas).endBal :=
  walkDays_min_le buffer 0 startBal startBal 0 (-1) 0 dailyDeltas (Int.le_refl _)

/-- Helper: once a breach is recorded, `breachDay` and `breachShortfall` are preserved and
`breachShortfall > 0`; if no breach has occurred yet, every subsequent breach sets `shortfall > 0`. -/
private theorem walkDays_breach_invariants (buffer : Int) (day : Nat) (bal minB : Int) (minD : Nat)
    (bDay bShort : Int) (deltas : List Int)
    (hcur : (bDay < 0 ∧ bShort = 0) ∨ (0 ≤ bDay ∧ 0 < bShort)) :
    let s := walkDays buffer day bal minB minD bDay bShort deltas
    (s.breachDay < 0 ∧ s.breachShortfall = 0) ∨ (0 ≤ s.breachDay ∧ 0 < s.breachShortfall) := by
  induction deltas generalizing day bal minB minD bDay bShort with
  | nil => simpa [walkDays] using hcur
  | cons d rest ih =>
    unfold walkDays
    by_cases hlt : bal + d < minB <;> by_cases hb : bDay < 0 ∧ bal + d < buffer
    · simp only [hlt, hb, and_self, ↓reduceIte]
      exact ih (day + 1) (bal + d) (bal + d) day (day : Int) (buffer - (bal + d)) (Or.inr ⟨by omega, by omega⟩)
    · simp only [hlt, hb, ↓reduceIte]
      exact ih (day + 1) (bal + d) (bal + d) day bDay bShort hcur
    · simp only [hlt, hb, and_self, ↓reduceIte]
      exact ih (day + 1) (bal + d) minB minD (day : Int) (buffer - (bal + d)) (Or.inr ⟨by omega, by omega⟩)
    · simp only [hlt, hb, ↓reduceIte]
      exact ih (day + 1) (bal + d) minB minD bDay bShort hcur

/-- **Breach shortfall honesty.** Either no breach occurred (`breachDay = -1 ∧ shortfall = 0`)
or a breach occurred on a non-negative day with strictly positive shortfall. -/
theorem projectDaily_breach_honest (startBal buffer : Int) (dailyDeltas : List Int) :
    let s := projectDaily startBal buffer dailyDeltas
    (s.breachDay < 0 ∧ s.breachShortfall = 0) ∨ (0 ≤ s.breachDay ∧ 0 < s.breachShortfall) :=
  walkDays_breach_invariants buffer 0 startBal startBal 0 (-1) 0 dailyDeltas (Or.inl ⟨by omega, rfl⟩)

/-- Helper: if `minB ≥ buffer` and every prefix balance stays `≥ buffer`, no breach occurs. -/
private theorem walkDays_no_breach_if_safe (buffer : Int) (day : Nat) (bal minB : Int) (minD : Nat)
    (deltas : List Int) (hsafe : ∀ k, k < deltas.length → buffer ≤ bal + (deltas.take (k + 1)).sum) :
    (walkDays buffer day bal minB minD (-1) 0 deltas).breachDay = -1 := by
  induction deltas generalizing day bal minB minD with
  | nil => simp [walkDays]
  | cons d rest ih =>
    have h0 := hsafe 0 (by simp)
    simp only [List.take_succ_cons, List.take_zero, List.sum_cons, List.sum_nil, Int.add_zero] at h0
    have hnb : ¬((-1 : Int) < 0 ∧ bal + d < buffer) := by omega
    unfold walkDays
    simp only [hnb, ↓reduceIte]
    apply ih
    intro k hk
    have hk' := hsafe (k + 1) (by simp; omega)
    simp only [List.take_succ_cons, List.sum_cons] at hk'
    omega

/-- **No false breach.** If every closing day balance stays at or above `buffer`, `breachDay = -1`. -/
theorem projectDaily_no_breach (startBal buffer : Int) (dailyDeltas : List Int)
    (hsafe : ∀ k, k < dailyDeltas.length → buffer ≤ startBal + (dailyDeltas.take (k + 1)).sum) :
    (projectDaily startBal buffer dailyDeltas).breachDay = -1 :=
  walkDays_no_breach_if_safe buffer 0 startBal startBal 0 dailyDeltas hsafe

end CashFlux.Runway
