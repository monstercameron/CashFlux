/-
SPDX-License-Identifier: MIT

Emergency-fund sizing, shortfall conservation, runway bounds and monotonicity,
coverage percentage, and drift detection.
Go: Basis.EssentialMonthlyMinorChecked, SizeChecked, TargetMinorChecked,
ShortfallChecked, RunwayMonthsChecked, RunwayTenthsChecked, CoveragePctChecked,
Evaluate, and DriftExceeds in internal/emergencyfund.
-/
namespace CashFlux.EmergencyFund

/-- Monthly essential cost: fixed commitments plus essential spending, clamping
negative components to zero so malformed inputs never understate the fund. -/
def essentialMonthly (fixed essentialSpend : Int) : Int :=
  max 0 fixed + max 0 essentialSpend

/-- Target emergency fund for `targetMonths` essential months. -/
def target (monthlyEssential : Int) (targetMonths : Nat) : Int :=
  max 0 monthlyEssential * (targetMonths : Int)

/-- Shortfall still needed to reach `targetAmt` from `reserves`: zero once
reserves meet or exceed the target. -/
def shortfall (targetAmt reserves : Int) : Int :=
  max 0 (targetAmt - reserves)

/-- Whole essential months covered by `reserves`, floored. Zero when `reserves ≤ 0`
or `monthlyEssential ≤ 0` (callers check `0 < monthlyEssential` for definedness). -/
def runwayMonths (reserves monthlyEssential : Int) : Nat :=
  if reserves ≤ 0 ∨ monthlyEssential ≤ 0 then 0
  else reserves.toNat / monthlyEssential.toNat

/-- Essential months covered by `reserves`, in tenths of a month, floored. Zero
when `reserves ≤ 0` or `monthlyEssential ≤ 0`. -/
def runwayTenths (reserves monthlyEssential : Int) : Nat :=
  if reserves ≤ 0 ∨ monthlyEssential ≤ 0 then 0
  else (reserves.toNat * 10) / monthlyEssential.toNat

/-- Percentage of `targetAmt` covered by `reserves`, floored so 100% is reached
if and only if `reserves ≥ targetAmt`. Zero when `reserves ≤ 0` or `targetAmt ≤ 0`. -/
def coveragePct (reserves targetAmt : Int) : Nat :=
  if reserves ≤ 0 ∨ targetAmt ≤ 0 then 0
  else (reserves.toNat * 100) / targetAmt.toNat

/-- Reports whether `derived` differs from `prior` by strictly more than `pct`
percent in either direction. False when `prior ≤ 0` or `pct < 0`. -/
def driftExceeds (prior derived pct : Int) : Bool :=
  if prior ≤ 0 ∨ pct < 0 then false
  else decide ((derived - prior).natAbs * 100 > prior.toNat * pct.toNat)

/-! ### Essential monthly baseline and target sizing -/

theorem essentialMonthly_nonneg (fixed essentialSpend : Int) :
    0 ≤ essentialMonthly fixed essentialSpend := by
  unfold essentialMonthly; omega

theorem essentialMonthly_mono {f1 f2 s1 s2 : Int} (hf : f1 ≤ f2) (hs : s1 ≤ s2) :
    essentialMonthly f1 s1 ≤ essentialMonthly f2 s2 := by
  unfold essentialMonthly; omega

/-- **Target equals `monthlyEssential * targetMonths`** for any non-negative baseline. -/
theorem target_eq (monthlyEssential : Int) (targetMonths : Nat) (h : 0 ≤ monthlyEssential) :
    target monthlyEssential targetMonths = monthlyEssential * (targetMonths : Int) := by
  unfold target
  have hm : max 0 monthlyEssential = monthlyEssential := by omega
  rw [hm]

theorem target_nonneg (monthlyEssential : Int) (targetMonths : Nat) :
    0 ≤ target monthlyEssential targetMonths := by
  unfold target
  exact Int.mul_nonneg (by omega) (by omega)

theorem target_zero_months (monthlyEssential : Int) :
    target monthlyEssential 0 = 0 := by
  unfold target; simp

theorem target_zero_essential (targetMonths : Nat) :
    target 0 targetMonths = 0 := by
  unfold target; simp

theorem target_mono_essential {e1 e2 : Int} (he : e1 ≤ e2) (m : Nat) :
    target e1 m ≤ target e2 m := by
  unfold target
  exact Int.mul_le_mul_of_nonneg_right (by omega) (by omega)

theorem target_mono_months (e : Int) {m1 m2 : Nat} (hm : m1 ≤ m2) :
    target e m1 ≤ target e m2 := by
  unfold target
  exact Int.mul_le_mul_of_nonneg_left (Int.ofNat_le.mpr hm) (by omega)

/-- The six-month target is always exactly twice the three-month target. -/
theorem target_three_six (e : Int) : target e 6 = 2 * target e 3 := by
  unfold target
  have h6 : ((6 : Nat) : Int) = 6 := rfl
  have h3 : ((3 : Nat) : Int) = 3 := rfl
  rw [h6, h3]
  omega

/-! ### Shortfall conservation -/

theorem shortfall_nonneg (targetAmt reserves : Int) :
    0 ≤ shortfall targetAmt reserves := by
  unfold shortfall; omega

/-- **Shortfall is zero if and only if reserves meet or exceed the target.** -/
theorem shortfall_zero_iff (targetAmt reserves : Int) :
    shortfall targetAmt reserves = 0 ↔ targetAmt ≤ reserves := by
  unfold shortfall; omega

theorem shortfall_pos_iff (targetAmt reserves : Int) :
    0 < shortfall targetAmt reserves ↔ reserves < targetAmt := by
  unfold shortfall; omega

/-- **Shortfall conservation (lower bound)**: reserves plus shortfall always
cover at least the target. -/
theorem reserves_add_shortfall_ge (targetAmt reserves : Int) :
    targetAmt ≤ reserves + shortfall targetAmt reserves := by
  unfold shortfall; omega

/-- **Shortfall conservation (exact when underfunded)**: whenever `reserves ≤ targetAmt`,
reserves plus shortfall equals the target to the cent. -/
theorem reserves_add_shortfall_eq (targetAmt reserves : Int) (h : reserves ≤ targetAmt) :
    reserves + shortfall targetAmt reserves = targetAmt := by
  unfold shortfall; omega

theorem shortfall_anti_reserves (targetAmt : Int) {r1 r2 : Int} (h : r1 ≤ r2) :
    shortfall targetAmt r2 ≤ shortfall targetAmt r1 := by
  unfold shortfall; omega

theorem shortfall_mono_target {t1 t2 : Int} (h : t1 ≤ t2) (reserves : Int) :
    shortfall t1 reserves ≤ shortfall t2 reserves := by
  unfold shortfall; omega

/-- Contributing up to the shortfall reduces the shortfall by that exact amount. -/
theorem shortfall_after_funding (targetAmt reserves added : Int)
    (h0 : 0 ≤ added) (hcap : added ≤ shortfall targetAmt reserves) :
    shortfall targetAmt (reserves + added) = shortfall targetAmt reserves - added := by
  unfold shortfall at *; omega

/-! ### Runway months and tenths: bounds and monotonicity -/

/-- Runway is zero whenever reserves are zero or negative. -/
theorem runwayMonths_nonpos_reserves (reserves monthlyEssential : Int) (h : reserves ≤ 0) :
    runwayMonths reserves monthlyEssential = 0 := by
  unfold runwayMonths
  rw [ite_eq_left (Or.inl h)]

theorem runwayMonths_nonpos_essential (reserves monthlyEssential : Int) (h : monthlyEssential ≤ 0) :
    runwayMonths reserves monthlyEssential = 0 := by
  unfold runwayMonths
  rw [ite_eq_left (Or.inr h)]

theorem runwayMonths_of_pos_essential (reserves monthlyEssential : Int)
    (he : 0 < monthlyEssential) :
    runwayMonths reserves monthlyEssential = reserves.toNat / monthlyEssential.toNat := by
  unfold runwayMonths
  by_cases hz : reserves ≤ 0
  · rw [ite_eq_left (Or.inl hz)]
    have h0 : reserves.toNat = 0 := by omega
    rw [h0]
    exact (Nat.div_eq_of_lt (by omega : 0 < monthlyEssential.toNat)).symm
  · rw [ite_eq_right (by omega)]

/-- **Exact floor division bounds for whole runway months**: reserves cover at
least `runwayMonths` full essential months and strictly fewer than `runwayMonths + 1`. -/
theorem runwayMonths_bounds (reserves monthlyEssential : Int)
    (hr : 0 ≤ reserves) (he : 0 < monthlyEssential) :
    (runwayMonths reserves monthlyEssential : Int) * monthlyEssential ≤ reserves ∧
      reserves < ((runwayMonths reserves monthlyEssential : Int) + 1) * monthlyEssential := by
  rw [runwayMonths_of_pos_essential reserves monthlyEssential he]
  have hpos : 0 < monthlyEssential.toNat := by omega
  have hlo : reserves.toNat / monthlyEssential.toNat * monthlyEssential.toNat ≤ reserves.toNat :=
    Nat.div_mul_le_self reserves.toNat monthlyEssential.toNat
  have hhi : reserves.toNat <
      reserves.toNat / monthlyEssential.toNat * monthlyEssential.toNat + monthlyEssential.toNat :=
    Nat.lt_div_mul_add hpos
  have hcastR : (reserves.toNat : Int) = reserves := by omega
  have hcastE : (monthlyEssential.toNat : Int) = monthlyEssential := by omega
  have hmul : ((reserves.toNat / monthlyEssential.toNat * monthlyEssential.toNat : Nat) : Int) =
      ((reserves.toNat / monthlyEssential.toNat : Nat) : Int) * monthlyEssential := by
    rw [Int.natCast_mul, hcastE]
  have hadd : (((reserves.toNat / monthlyEssential.toNat : Nat) : Int) + 1) * monthlyEssential =
      ((reserves.toNat / monthlyEssential.toNat : Nat) : Int) * monthlyEssential + monthlyEssential := by
    rw [Int.add_mul, Int.one_mul]
  rw [hadd]
  omega

/-- **Runway months is non-decreasing in reserves.** -/
theorem runwayMonths_mono_reserves {r1 r2 : Int} (h : r1 ≤ r2) (monthlyEssential : Int) :
    runwayMonths r1 monthlyEssential ≤ runwayMonths r2 monthlyEssential := by
  unfold runwayMonths
  split
  · exact Nat.zero_le _
  · rw [ite_eq_right (by omega)]
    exact Nat.div_le_div_right (by omega)

/-- **Runway months is non-increasing in monthly essential expenses.** -/
theorem runwayMonths_anti_essential (reserves : Int) {e1 e2 : Int}
    (he1 : 0 < e1) (h : e1 ≤ e2) :
    runwayMonths reserves e2 ≤ runwayMonths reserves e1 := by
  unfold runwayMonths
  by_cases hr : reserves ≤ 0
  · rw [ite_eq_left (Or.inl hr), ite_eq_left (Or.inl hr)]
    exact Nat.le_refl 0
  · rw [ite_eq_right (by omega), ite_eq_right (by omega)]
    have hd1 : 0 < e1.toNat := by omega
    have hle : e1.toNat ≤ e2.toNat := by omega
    exact (Nat.le_div_iff_mul_le hd1).mpr
      (Nat.le_trans (Nat.mul_le_mul_left _ hle) (Nat.div_mul_le_self reserves.toNat e2.toNat))

/-- **Runway meets `targetMonths` if and only if reserves meet the target.** -/
theorem runwayMonths_ge_target_iff (reserves monthlyEssential : Int) (targetMonths : Nat)
    (hr : 0 ≤ reserves) (he : 0 < monthlyEssential) :
    targetMonths ≤ runwayMonths reserves monthlyEssential ↔
      target monthlyEssential targetMonths ≤ reserves := by
  rw [runwayMonths_of_pos_essential reserves monthlyEssential he]
  rw [target_eq monthlyEssential targetMonths (by omega)]
  have hd : 0 < monthlyEssential.toNat := by omega
  rw [Nat.le_div_iff_mul_le hd]
  have hcastR : (reserves.toNat : Int) = reserves := by omega
  have hcastE : (monthlyEssential.toNat : Int) = monthlyEssential := by omega
  have hmul : ((targetMonths * monthlyEssential.toNat : Nat) : Int) =
      monthlyEssential * (targetMonths : Int) := by
    rw [Int.natCast_mul, hcastE, Int.mul_comm]
  omega

theorem runwayTenths_nonpos_reserves (reserves monthlyEssential : Int) (h : reserves ≤ 0) :
    runwayTenths reserves monthlyEssential = 0 := by
  unfold runwayTenths
  rw [ite_eq_left (Or.inl h)]

theorem runwayTenths_nonpos_essential (reserves monthlyEssential : Int) (h : monthlyEssential ≤ 0) :
    runwayTenths reserves monthlyEssential = 0 := by
  unfold runwayTenths
  rw [ite_eq_left (Or.inr h)]

theorem runwayTenths_of_pos_essential (reserves monthlyEssential : Int)
    (he : 0 < monthlyEssential) :
    runwayTenths reserves monthlyEssential = (reserves.toNat * 10) / monthlyEssential.toNat := by
  unfold runwayTenths
  by_cases hz : reserves ≤ 0
  · rw [ite_eq_left (Or.inl hz)]
    have h0 : reserves.toNat * 10 = 0 := by omega
    rw [h0]
    exact (Nat.div_eq_of_lt (by omega : 0 < monthlyEssential.toNat)).symm
  · rw [ite_eq_right (by omega)]

/-- **Exact floor division bounds for runway in tenths**: cash never lasts shorter
than `runwayTenths / 10` months, and strictly less than `(runwayTenths + 1) / 10`. -/
theorem runwayTenths_bounds (reserves monthlyEssential : Int)
    (hr : 0 ≤ reserves) (he : 0 < monthlyEssential) :
    (runwayTenths reserves monthlyEssential : Int) * monthlyEssential ≤ reserves * 10 ∧
      reserves * 10 < ((runwayTenths reserves monthlyEssential : Int) + 1) * monthlyEssential := by
  rw [runwayTenths_of_pos_essential reserves monthlyEssential he]
  have hpos : 0 < monthlyEssential.toNat := by omega
  have hlo : reserves.toNat * 10 / monthlyEssential.toNat * monthlyEssential.toNat ≤ reserves.toNat * 10 :=
    Nat.div_mul_le_self (reserves.toNat * 10) monthlyEssential.toNat
  have hhi : reserves.toNat * 10 <
      reserves.toNat * 10 / monthlyEssential.toNat * monthlyEssential.toNat + monthlyEssential.toNat :=
    Nat.lt_div_mul_add hpos
  have hcastR : (reserves.toNat : Int) = reserves := by omega
  have hcastE : (monthlyEssential.toNat : Int) = monthlyEssential := by omega
  have hcastR10 : ((reserves.toNat * 10 : Nat) : Int) = reserves * 10 :=
    Eq.trans (Int.natCast_mul reserves.toNat 10) (congrArg (· * (10 : Int)) hcastR)
  have hmul : ((reserves.toNat * 10 / monthlyEssential.toNat * monthlyEssential.toNat : Nat) : Int) =
      ((reserves.toNat * 10 / monthlyEssential.toNat : Nat) : Int) * monthlyEssential := by
    rw [Int.natCast_mul, hcastE]
  have hadd : (((reserves.toNat * 10 / monthlyEssential.toNat : Nat) : Int) + 1) * monthlyEssential =
      ((reserves.toNat * 10 / monthlyEssential.toNat : Nat) : Int) * monthlyEssential + monthlyEssential := by
    rw [Int.add_mul, Int.one_mul]
  rw [hadd]
  omega

/-- **Runway tenths is non-decreasing in reserves.** -/
theorem runwayTenths_mono_reserves {r1 r2 : Int} (h : r1 ≤ r2) (monthlyEssential : Int) :
    runwayTenths r1 monthlyEssential ≤ runwayTenths r2 monthlyEssential := by
  unfold runwayTenths
  split
  · exact Nat.zero_le _
  · rw [ite_eq_right (by omega)]
    exact Nat.div_le_div_right (by omega)

/-- **Runway tenths is non-increasing in monthly essential expenses.** -/
theorem runwayTenths_anti_essential (reserves : Int) {e1 e2 : Int}
    (he1 : 0 < e1) (h : e1 ≤ e2) :
    runwayTenths reserves e2 ≤ runwayTenths reserves e1 := by
  unfold runwayTenths
  by_cases hr : reserves ≤ 0
  · rw [ite_eq_left (Or.inl hr), ite_eq_left (Or.inl hr)]
    exact Nat.le_refl 0
  · rw [ite_eq_right (by omega), ite_eq_right (by omega)]
    have hd1 : 0 < e1.toNat := by omega
    have hle : e1.toNat ≤ e2.toNat := by omega
    exact (Nat.le_div_iff_mul_le hd1).mpr
      (Nat.le_trans (Nat.mul_le_mul_left _ hle) (Nat.div_mul_le_self (reserves.toNat * 10) e2.toNat))

/-- **Whole runway months agrees exactly with tenths divided by 10.** -/
theorem runwayMonths_eq_tenths_div_ten (reserves monthlyEssential : Int) :
    runwayMonths reserves monthlyEssential = runwayTenths reserves monthlyEssential / 10 := by
  unfold runwayMonths runwayTenths
  by_cases h : reserves ≤ 0 ∨ monthlyEssential ≤ 0
  · simp [ite_eq_left h]
  · rw [ite_eq_right h, ite_eq_right h]
    have hd : 0 < monthlyEssential.toNat := by omega
    have hle1 : reserves.toNat / monthlyEssential.toNat ≤
        (reserves.toNat * 10 / monthlyEssential.toNat) / 10 := by
      apply (Nat.le_div_iff_mul_le (by omega : 0 < 10)).mpr
      apply (Nat.le_div_iff_mul_le hd).mpr
      have hm := Nat.mul_le_mul_right 10 (Nat.div_mul_le_self reserves.toNat monthlyEssential.toNat)
      rw [Nat.mul_assoc, Nat.mul_comm 10 monthlyEssential.toNat, ← Nat.mul_assoc]
      exact hm
    have hle2 : (reserves.toNat * 10 / monthlyEssential.toNat) / 10 ≤
        reserves.toNat / monthlyEssential.toNat := by
      apply (Nat.le_div_iff_mul_le hd).mpr
      have h1 := Nat.mul_le_mul_right monthlyEssential.toNat
        (Nat.div_mul_le_self (reserves.toNat * 10 / monthlyEssential.toNat) 10)
      have h2 := Nat.div_mul_le_self (reserves.toNat * 10) monthlyEssential.toNat
      have h3 : ((reserves.toNat * 10 / monthlyEssential.toNat) / 10 * monthlyEssential.toNat) * 10 =
          ((reserves.toNat * 10 / monthlyEssential.toNat) / 10 * 10) * monthlyEssential.toNat := by
        rw [Nat.mul_assoc, Nat.mul_comm monthlyEssential.toNat 10, ← Nat.mul_assoc]
      omega
    omega

/-! ### Coverage percentage -/

theorem coveragePct_nonpos_reserves (reserves targetAmt : Int) (h : reserves ≤ 0) :
    coveragePct reserves targetAmt = 0 := by
  unfold coveragePct
  rw [ite_eq_left (Or.inl h)]

theorem coveragePct_nonpos_target (reserves targetAmt : Int) (h : targetAmt ≤ 0) :
    coveragePct reserves targetAmt = 0 := by
  unfold coveragePct
  rw [ite_eq_left (Or.inr h)]

theorem coveragePct_of_pos_target (reserves targetAmt : Int) (ht : 0 < targetAmt) :
    coveragePct reserves targetAmt = (reserves.toNat * 100) / targetAmt.toNat := by
  unfold coveragePct
  by_cases hz : reserves ≤ 0
  · rw [ite_eq_left (Or.inl hz)]
    have h0 : reserves.toNat * 100 = 0 := by omega
    rw [h0]
    exact (Nat.div_eq_of_lt (by omega : 0 < targetAmt.toNat)).symm
  · rw [ite_eq_right (by omega)]

/-- **Exact floor division bounds for coverage percentage.** -/
theorem coveragePct_bounds (reserves targetAmt : Int)
    (hr : 0 ≤ reserves) (ht : 0 < targetAmt) :
    (coveragePct reserves targetAmt : Int) * targetAmt ≤ reserves * 100 ∧
      reserves * 100 < ((coveragePct reserves targetAmt : Int) + 1) * targetAmt := by
  rw [coveragePct_of_pos_target reserves targetAmt ht]
  have hpos : 0 < targetAmt.toNat := by omega
  have hlo : reserves.toNat * 100 / targetAmt.toNat * targetAmt.toNat ≤ reserves.toNat * 100 :=
    Nat.div_mul_le_self (reserves.toNat * 100) targetAmt.toNat
  have hhi : reserves.toNat * 100 <
      reserves.toNat * 100 / targetAmt.toNat * targetAmt.toNat + targetAmt.toNat :=
    Nat.lt_div_mul_add hpos
  have hcastR : (reserves.toNat : Int) = reserves := by omega
  have hcastT : (targetAmt.toNat : Int) = targetAmt := by omega
  have hcastR100 : ((reserves.toNat * 100 : Nat) : Int) = reserves * 100 :=
    Eq.trans (Int.natCast_mul reserves.toNat 100) (congrArg (· * (100 : Int)) hcastR)
  have hmul : ((reserves.toNat * 100 / targetAmt.toNat * targetAmt.toNat : Nat) : Int) =
      ((reserves.toNat * 100 / targetAmt.toNat : Nat) : Int) * targetAmt := by
    rw [Int.natCast_mul, hcastT]
  have hadd : (((reserves.toNat * 100 / targetAmt.toNat : Nat) : Int) + 1) * targetAmt =
      ((reserves.toNat * 100 / targetAmt.toNat : Nat) : Int) * targetAmt + targetAmt := by
    rw [Int.add_mul, Int.one_mul]
  rw [hadd]
  omega

theorem coveragePct_mono_reserves {r1 r2 : Int} (h : r1 ≤ r2) (targetAmt : Int) :
    coveragePct r1 targetAmt ≤ coveragePct r2 targetAmt := by
  unfold coveragePct
  split
  · exact Nat.zero_le _
  · rw [ite_eq_right (by omega)]
    exact Nat.div_le_div_right (by omega)

theorem coveragePct_anti_target (reserves : Int) {t1 t2 : Int}
    (ht1 : 0 < t1) (h : t1 ≤ t2) :
    coveragePct reserves t2 ≤ coveragePct reserves t1 := by
  unfold coveragePct
  by_cases hr : reserves ≤ 0
  · rw [ite_eq_left (Or.inl hr), ite_eq_left (Or.inl hr)]
    exact Nat.le_refl 0
  · rw [ite_eq_right (by omega), ite_eq_right (by omega)]
    have hd1 : 0 < t1.toNat := by omega
    have hle : t1.toNat ≤ t2.toNat := by omega
    exact (Nat.le_div_iff_mul_le hd1).mpr
      (Nat.le_trans (Nat.mul_le_mul_left _ hle) (Nat.div_mul_le_self (reserves.toNat * 100) t2.toNat))

/-- **Coverage reaches 100% if and only if reserves meet or exceed the target.** -/
theorem coveragePct_full_iff (reserves targetAmt : Int) (ht : 0 < targetAmt) :
    100 ≤ coveragePct reserves targetAmt ↔ targetAmt ≤ reserves := by
  rw [coveragePct_of_pos_target reserves targetAmt ht]
  have hd : 0 < targetAmt.toNat := by omega
  rw [Nat.le_div_iff_mul_le hd]
  omega

/-- **Coverage reaches 100% if and only if the shortfall is zero.** -/
theorem coveragePct_full_iff_shortfall_zero (reserves targetAmt : Int) (ht : 0 < targetAmt) :
    100 ≤ coveragePct reserves targetAmt ↔ shortfall targetAmt reserves = 0 := by
  rw [coveragePct_full_iff reserves targetAmt ht, shortfall_zero_iff]

/-! ### Drift check -/

theorem driftExceeds_nonpos_prior (prior derived pct : Int) (h : prior ≤ 0) :
    driftExceeds prior derived pct = false := by
  unfold driftExceeds
  rw [ite_eq_left (Or.inl h)]

theorem driftExceeds_neg_pct (prior derived pct : Int) (h : pct < 0) :
    driftExceeds prior derived pct = false := by
  unfold driftExceeds
  rw [ite_eq_left (Or.inr h)]

theorem driftExceeds_same (prior pct : Int) :
    driftExceeds prior prior pct = false := by
  unfold driftExceeds
  split
  · rfl
  · have h0 : (prior - prior).natAbs * 100 = 0 := by omega
    rw [h0]
    simp only [decide_eq_false_iff_not]
    omega

/-- Drift detection is symmetric for upward and downward changes around `prior`. -/
theorem driftExceeds_symm (prior delta pct : Int) :
    driftExceeds prior (prior + delta) pct = driftExceeds prior (prior - delta) pct := by
  unfold driftExceeds
  by_cases h : prior ≤ 0 ∨ pct < 0
  · rw [ite_eq_left h, ite_eq_left h]
  · rw [ite_eq_right h, ite_eq_right h]
    have habs : (prior + delta - prior).natAbs = (prior - delta - prior).natAbs := by omega
    rw [habs]

/-- A stricter (smaller) percentage threshold triggers whenever a looser threshold does. -/
theorem driftExceeds_anti_pct (prior derived : Int) {p1 p2 : Int}
    (hp1 : 0 ≤ p1) (h : p1 ≤ p2) (h2 : driftExceeds prior derived p2 = true) :
    driftExceeds prior derived p1 = true := by
  unfold driftExceeds at h2 ⊢
  by_cases hp : prior ≤ 0
  · rw [ite_eq_left (Or.inl hp)] at h2
    cases h2
  · rw [ite_eq_right (by omega)] at h2
    rw [ite_eq_right (by omega)]
    simp only [decide_eq_true_eq] at h2 ⊢
    have hm : prior.toNat * p1.toNat ≤ prior.toNat * p2.toNat :=
      Nat.mul_le_mul_left prior.toNat (by omega)
    omega

end CashFlux.EmergencyFund
