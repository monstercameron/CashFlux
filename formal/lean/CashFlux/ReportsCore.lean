/-
SPDX-License-Identifier: MIT

Live core reporting arithmetic in internal/reports (verified linked into cmd/cashflux-web):
- EstimateRunway (runway.go)
- MonthlyAveragesChecked (runway.go)

Imports CashFlux.ReportView for `truncDiv` without repeating any definitions from it.
-/
import CashFlux.ReportView

namespace CashFlux.ReportsCore

open CashFlux.ReportView

theorem truncDiv_bounds_signed (n : Int) (d : Nat) (hd : 0 < d) :
    truncDiv n d * d - n < (d : Int) ∧ -(d : Int) < truncDiv n d * d - n := by
  have hdm := Nat.div_add_mod n.natAbs d
  have hlt := Nat.mod_lt n.natAbs hd
  unfold truncDiv
  split
  · have hna : (n.natAbs : Int) = -n := by omega
    have hmul : (-((n.natAbs / d : Nat) : Int)) * (d : Int) = -((d * (n.natAbs / d) : Nat) : Int) := by
      rw [Int.neg_mul, Int.natCast_mul, Int.mul_comm]
    rw [hmul]
    constructor <;> omega
  · have hna : (n.natAbs : Int) = n := by omega
    have hmul : ((n.natAbs / d : Nat) : Int) * (d : Int) = ((d * (n.natAbs / d) : Nat) : Int) := by
      rw [Int.natCast_mul, Int.mul_comm]
    rw [hmul]
    constructor <;> omega

/-! ### 1. Runway estimation (`reports.EstimateRunway`) -/

/-- Runway in whole months and extra days (0–29), or `sustainable` when burn ≤ 0. -/
structure RunwayEst where
  months : Int
  days : Int
  sustainable : Bool
  deriving DecidableEq, Repr

/-- Estimates cash runway from balance and monthly burn. Mirrors `reports.EstimateRunway`. -/
def estimateRunway (balance burn : Int) : RunwayEst :=
  if burn ≤ 0 then ⟨0, 0, true⟩
  else if balance ≤ 0 then ⟨0, 0, false⟩
  else
    let months : Int := ((balance.natAbs / burn.natAbs : Nat) : Int)
    let rem : Nat := balance.natAbs % burn.natAbs
    let days : Int := ((rem * 30 / burn.natAbs : Nat) : Int)
    ⟨months, days, false⟩

/-- Sustainable iff burn is non-positive. -/
theorem estimateRunway_sustainable_iff (balance burn : Int) :
    (estimateRunway balance burn).sustainable = true ↔ burn ≤ 0 := by
  unfold estimateRunway
  by_cases hb : burn ≤ 0
  · simp [hb]
  · rw [ite_eq_right hb]
    by_cases hbal : balance ≤ 0 <;> simp [hbal, hb]

/-- **Days lie strictly in `[0, 29]`**. -/
theorem estimateRunway_days_lt_30 (balance burn : Int) :
    0 ≤ (estimateRunway balance burn).days ∧ (estimateRunway balance burn).days < 30 := by
  unfold estimateRunway
  by_cases hb : burn ≤ 0
  · simp [hb]
  · rw [ite_eq_right hb]
    by_cases hbal : balance ≤ 0
    · simp [hbal]
    · rw [ite_eq_right hbal]
      dsimp only
      have hrem : balance.natAbs % burn.natAbs < burn.natAbs := Nat.mod_lt _ (by omega)
      have hmul : balance.natAbs % burn.natAbs * 30 < 30 * burn.natAbs := by
        have := Nat.mul_lt_mul_of_pos_right hrem (by decide : 0 < 30)
        rw [Nat.mul_comm burn.natAbs 30] at this
        exact this
      have hdiv : balance.natAbs % burn.natAbs * 30 / burn.natAbs < 30 :=
        (Nat.div_lt_iff_lt_mul (show 0 < burn.natAbs by omega)).mpr hmul
      exact ⟨Int.natCast_nonneg _, Int.ofNat_lt.mpr hdiv⟩

/-- **Exact 30-day floor identity**: for positive burn and non-negative balance,
`months * 30 + days` is the exact floor of `balance * 30 / burn`. -/
theorem estimateRunway_total_days_bounds (balance burn : Int) (hbal : 0 ≤ balance) (hb : 0 < burn) :
    let r := estimateRunway balance burn
    (r.months * 30 + r.days) * burn ≤ balance * 30 ∧
    balance * 30 < (r.months * 30 + r.days + 1) * burn := by
  by_cases hz : balance = 0
  · subst hz
    unfold estimateRunway
    rw [ite_eq_right (by omega), ite_eq_left (by omega)]
    simp; omega
  · unfold estimateRunway
    rw [ite_eq_right (by omega), ite_eq_right (by omega)]
    dsimp only
    let b := balance.natAbs
    let d := burn.natAbs
    have hbEq : (b : Int) = balance := by omega
    have hdEq : (d : Int) = burn := by omega
    have hdPos : 0 < d := by omega
    have hdm := Nat.div_add_mod b d
    have hremDiv := Nat.div_add_mod (b % d * 30) d
    have hremLt := Nat.mod_lt (b % d * 30) hdPos
    have hnat : (b / d * 30 + b % d * 30 / d) * d ≤ b * 30 ∧
        b * 30 < (b / d * 30 + b % d * 30 / d + 1) * d := by
      have h1 : (b / d * 30 + b % d * 30 / d) * d = d * (b / d) * 30 + d * (b % d * 30 / d) := by
        rw [Nat.add_mul, Nat.mul_comm (b / d * 30) d, ← Nat.mul_assoc,
            Nat.mul_comm d (b / d), Nat.mul_comm (b % d * 30 / d) d]
      have h2 : b * 30 = d * (b / d) * 30 + b % d * 30 := by
        have := congrArg (· * 30) hdm
        rw [Nat.add_mul] at this
        omega
      rw [h1, h2]
      have h3 : (b / d * 30 + b % d * 30 / d + 1) * d =
          d * (b / d) * 30 + d * (b % d * 30 / d) + d := by
        rw [Nat.add_mul, Nat.one_mul, h1]
      rw [h3]
      omega
    have hcast1 : (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int)) * (d : Int) =
        (((b / d * 30 + b % d * 30 / d) * d : Nat) : Int) := by
      simp only [Int.natCast_mul, Int.natCast_add]; rfl
    have hcast2 : (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int) + 1) * (d : Int) =
        (((b / d * 30 + b % d * 30 / d + 1) * d : Nat) : Int) := by
      simp only [Int.natCast_mul, Int.natCast_add]; rfl
    have hcast3 : (b : Int) * 30 = ((b * 30 : Nat) : Int) := by
      simp only [Int.natCast_mul]; rfl
    change (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int)) * burn ≤ balance * 30 ∧
      balance * 30 < (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int) + 1) * burn
    rw [← hbEq, ← hdEq, hcast1, hcast2, hcast3]
    exact ⟨Int.ofNat_le.mpr hnat.1, Int.ofNat_lt.mpr hnat.2⟩

/-! ### 2. Monthly averages (`reports.MonthlyAveragesChecked`) -/

/-- Active-month income and expense averages (`reports.MonthlyAveragesChecked`). -/
def monthlyAverages (flows : List (Int × Int)) : Int × Int × Nat :=
  let active := flows.filter fun f => !(f.1 == 0 && f.2 == 0)
  let n := active.length
  if n = 0 then (0, 0, 0)
  else
    let incSum := (active.map Prod.fst).sum
    let expSum := (active.map Prod.snd).sum
    (truncDiv incSum n, truncDiv expSum n, n)

/-- **Zero-activity months do not dilute averages**: prepending `(0, 0)` leaves the result
unchanged. -/
theorem monthlyAverages_ignores_zero (flows : List (Int × Int)) :
    monthlyAverages ((0, 0) :: flows) = monthlyAverages flows := by
  unfold monthlyAverages
  simp only [List.filter_cons, beq_self_eq_true, Bool.and_self, Bool.not_true,
    Bool.false_eq_true, ↓reduceIte]

/-- **Truncation accuracy of monthly averages**: when `active > 0`, `avg * active` is strictly
within `active` minor units of the exact active sum, for both income and expense. -/
theorem monthlyAverages_accurate (flows : List (Int × Int)) :
    let active := flows.filter fun f => !(f.1 == 0 && f.2 == 0)
    let (avgInc, avgExp, n) := monthlyAverages flows
    n = active.length ∧
    (0 < n →
      avgInc * n - (active.map Prod.fst).sum < n ∧ -(n : Int) < avgInc * n - (active.map Prod.fst).sum ∧
      avgExp * n - (active.map Prod.snd).sum < n ∧ -(n : Int) < avgExp * n - (active.map Prod.snd).sum) := by
  unfold monthlyAverages
  dsimp only
  let active := flows.filter fun f => !(f.1 == 0 && f.2 == 0)
  by_cases hn : active.length = 0
  · rw [ite_eq_left hn]
    dsimp only
    exact ⟨hn.symm, fun h => by omega⟩
  · rw [ite_eq_right hn]
    dsimp only
    refine ⟨rfl, fun hpos => ?_⟩
    obtain ⟨u1, l1⟩ := truncDiv_bounds_signed (active.map Prod.fst).sum active.length hpos
    obtain ⟨u2, l2⟩ := truncDiv_bounds_signed (active.map Prod.snd).sum active.length hpos
    exact ⟨u1, l1, u2, l2⟩

/-- **Constant active months identity**: `k > 0` identical non-zero months `(inc, exp)` average to
`(inc, exp, k)`. -/
theorem monthlyAverages_replicate (k : Nat) (hk : 0 < k) (inc exp : Int)
    (hact : inc ≠ 0 ∨ exp ≠ 0) :
    monthlyAverages (List.replicate k (inc, exp)) = (inc, exp, k) := by
  have hkeep : (!(inc == 0 && exp == 0)) = true := by
    rcases hact with h | h
    · simp [beq_false_of_ne h]
    · simp [beq_false_of_ne h]
  have hfilt : ∀ m, (List.replicate m (inc, exp)).filter (fun f => !(f.1 == 0 && f.2 == 0)) =
      List.replicate m (inc, exp) := by
    intro m
    induction m with
    | zero => rfl
    | succ m ih =>
      simp only [List.replicate_succ, List.filter_cons]
      rw [hkeep]
      simp only [↓reduceIte, ih]
  have hsumFst : ∀ m, ((List.replicate m (inc, exp)).map Prod.fst).sum = inc * (m : Int) := by
    intro m
    induction m with
    | zero => simp
    | succ m ih =>
      simp only [List.replicate_succ, List.map_cons, List.sum_cons, ih]
      have hcast : ((m + 1 : Nat) : Int) = (m : Int) + 1 := by omega
      rw [hcast, Int.mul_add, Int.mul_one]; omega
  have hsumSnd : ∀ m, ((List.replicate m (inc, exp)).map Prod.snd).sum = exp * (m : Int) := by
    intro m
    induction m with
    | zero => simp
    | succ m ih =>
      simp only [List.replicate_succ, List.map_cons, List.sum_cons, ih]
      have hcast : ((m + 1 : Nat) : Int) = (m : Int) + 1 := by omega
      rw [hcast, Int.mul_add, Int.mul_one]; omega
  unfold monthlyAverages
  dsimp only
  rw [hfilt k, List.length_replicate, ite_eq_right (by omega), hsumFst k, hsumSnd k,
      truncDiv_exact inc k hk, truncDiv_exact exp k hk]

end CashFlux.ReportsCore
