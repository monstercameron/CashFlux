/-
SPDX-License-Identifier: MIT

Monthly smoothing set-aside arithmetic for irregular bills: ceiling-rounded monthly
set-asides, catch-up conservation when money is already set aside, multi-bill
aggregation, and cumulative period-difference set-asides across billing cycles.
Go: internal/smoothing (Shortfall, MonthlyRequired, CatchUp, CatchUpMoney,
AggregateMonthly, SetAside).
-/
import CashFlux.Rounding

namespace CashFlux.Smoothing

/-! ### Ceiling monthly set-aside and catch-up -/

/-- Natural-number ceiling division `ceil(n / d)` for positive `d`, and `n` when `d = 0`. -/
def ceilDivNat (n d : Nat) : Nat :=
  if n = 0 then 0
  else if d = 0 then n
  else (n + d - 1) / d

/-- Remaining shortfall still needed to reach `target` given `alreadySaved` set aside so far.
Always non-negative; zero when `target ≤ 0` or `target ≤ alreadySaved`. -/
def shortfall (target alreadySaved : Int) : Int :=
  if target ≤ 0 then 0 else max (target - alreadySaved) 0

/-- Ceiling-rounded monthly set-aside for a non-negative shortfall `need` over `months` months.
Returns `0` when `need ≤ 0`, and returns `need` when `months ≤ 0` (due immediately). -/
def ceilMonthly (need months : Int) : Int :=
  if need ≤ 0 then 0
  else if months ≤ 0 then need
  else (ceilDivNat need.toNat months.toNat : Int)

/-- Monthly catch-up set-aside needed to cover `target` over `months` remaining months when
`alreadySaved` is already in the sinking fund. -/
def catchUp (target alreadySaved months : Int) : Int :=
  ceilMonthly (shortfall target alreadySaved) months

/-- Monthly set-aside for a fresh bill of `target` over `months` months (`alreadySaved = 0`). -/
def monthly (target months : Int) : Int :=
  catchUp target 0 months

/-- **Natural ceiling sufficiency.** Saving `ceilDivNat n d` for `d > 0` months covers `n`. -/
theorem ceilDivNat_sufficient (n d : Nat) (hd : 0 < d) :
    n ≤ d * ceilDivNat n d := by
  unfold ceilDivNat
  by_cases hn : n = 0
  · rw [ite_eq_left hn]; omega
  · rw [ite_eq_right hn, ite_eq_right (by omega : ¬ d = 0)]
    have hdm := Nat.div_add_mod (n + d - 1) d
    have hlt := Nat.mod_lt (n + d - 1) hd
    omega

/-- **Natural over-saving bound.** `d * ceilDivNat n d` overshoots `n` by strictly less than `d`. -/
theorem ceilDivNat_oversave_lt (n d : Nat) (hn : 0 < n) (hd : 0 < d) :
    d * ceilDivNat n d < n + d := by
  unfold ceilDivNat
  rw [ite_eq_right (by omega : ¬ n = 0), ite_eq_right (by omega : ¬ d = 0)]
  have hdm := Nat.div_add_mod (n + d - 1) d
  omega

/-- **Natural ceiling minimality.** One minor unit less falls strictly short of `n`. -/
theorem ceilDivNat_minimal (n d : Nat) (hn : 0 < n) (hd : 0 < d) :
    d * (ceilDivNat n d - 1) < n := by
  have hov := ceilDivNat_oversave_lt n d hn hd
  rw [Nat.mul_sub, Nat.mul_one]
  omega

/-- **Universal characterization of ceiling division.** `ceilDivNat n d ≤ k` iff `n ≤ d * k`. -/
theorem ceilDivNat_le_iff (n d k : Nat) (hd : 0 < d) :
    ceilDivNat n d ≤ k ↔ n ≤ d * k := by
  constructor
  · intro hle
    have hs := ceilDivNat_sufficient n d hd
    have hmul : d * ceilDivNat n d ≤ d * k := Nat.mul_le_mul_left d hle
    omega
  · intro hle
    by_cases hn : n = 0
    · unfold ceilDivNat; rw [ite_eq_left hn]; omega
    · unfold ceilDivNat
      rw [ite_eq_right hn, ite_eq_right (by omega : ¬ d = 0)]
      have hlt : (n + d - 1) / d < k + 1 := by
        rw [Nat.div_lt_iff_lt_mul hd, Nat.add_mul, Nat.one_mul, Nat.mul_comm k d]
        omega
      omega

/-- Shortfall is never negative. -/
theorem shortfall_nonneg (target alreadySaved : Int) :
    0 ≤ shortfall target alreadySaved := by
  unfold shortfall
  by_cases h : target ≤ 0
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

/-- Zero or negative targets have zero shortfall. -/
theorem shortfall_of_nonpos_target (target alreadySaved : Int) (ht : target ≤ 0) :
    shortfall target alreadySaved = 0 := by
  unfold shortfall
  rw [ite_eq_left ht]

/-- Already-funded bills have zero shortfall. -/
theorem shortfall_of_funded (target alreadySaved : Int) (hf : target ≤ alreadySaved) :
    shortfall target alreadySaved = 0 := by
  unfold shortfall
  by_cases ht : target ≤ 0
  · rw [ite_eq_left ht]
  · rw [ite_eq_right ht]; omega

/-- **Exact catch-up conservation.** When `alreadySaved` has not yet reached a positive `target`,
what is already set aside plus the remaining shortfall equals `target` to the exact minor unit. -/
theorem shortfall_conserves (target alreadySaved : Int) (ht : 0 < target) (hs : alreadySaved ≤ target) :
    alreadySaved + shortfall target alreadySaved = target := by
  unfold shortfall
  rw [ite_eq_right (by omega : ¬ target ≤ 0)]
  omega

/-- Monotonicity of shortfall in the bill target. -/
theorem shortfall_mono_target (t1 t2 alreadySaved : Int) (h : t1 ≤ t2) :
    shortfall t1 alreadySaved ≤ shortfall t2 alreadySaved := by
  unfold shortfall
  by_cases h1 : t1 ≤ 0 <;> by_cases h2 : t2 ≤ 0
  · rw [ite_eq_left h1, ite_eq_left h2]; omega
  · rw [ite_eq_left h1, ite_eq_right h2]; omega
  · omega
  · rw [ite_eq_right h1, ite_eq_right h2]; omega

/-- Anti-monotonicity of shortfall in the amount already set aside. -/
theorem shortfall_antimono_saved (target s1 s2 : Int) (h : s1 ≤ s2) :
    shortfall target s2 ≤ shortfall target s1 := by
  unfold shortfall
  by_cases ht : target ≤ 0
  · rw [ite_eq_left ht]; omega
  · rw [ite_eq_right ht]; omega

/-- Ceiling monthly set-aside is never negative. -/
theorem ceilMonthly_nonneg (need months : Int) : 0 ≤ ceilMonthly need months := by
  unfold ceilMonthly
  by_cases hn : need ≤ 0
  · rw [ite_eq_left hn]; omega
  · rw [ite_eq_right hn]
    by_cases hm : months ≤ 0
    · rw [ite_eq_left hm]; omega
    · rw [ite_eq_right hm]; omega

/-- Relates `ceilMonthly` to `ceilDivNat` when both inputs are positive. -/
theorem ceilMonthly_pos_eq (need months : Int) (hn : 0 < need) (hm : 0 < months) :
    ceilMonthly need months = (ceilDivNat need.toNat months.toNat : Int) := by
  unfold ceilMonthly
  rw [ite_eq_right (by omega : ¬ need ≤ 0), ite_eq_right (by omega : ¬ months ≤ 0)]

/-- **Sufficiency of `ceilMonthly`.** For any positive `months`,
`months * ceilMonthly need months ≥ need`. -/
theorem ceilMonthly_sufficient (need months : Int) (hm : 0 < months) :
    need ≤ months * ceilMonthly need months := by
  by_cases hn : need ≤ 0
  · unfold ceilMonthly
    rw [ite_eq_left hn, Int.mul_zero]
    omega
  · rw [ceilMonthly_pos_eq need months (by omega) hm]
    have hnat := ceilDivNat_sufficient need.toNat months.toNat (by omega)
    have hle : (need.toNat : Int) ≤ ((months.toNat * ceilDivNat need.toNat months.toNat : Nat) : Int) :=
      Int.ofNat_le.mpr hnat
    rw [Int.toNat_of_nonneg (by omega : 0 ≤ need), Int.natCast_mul,
        Int.toNat_of_nonneg (by omega : 0 ≤ months)] at hle
    exact hle

/-- **Over-saving bound for `ceilMonthly`.** When `0 < need` and `0 < months`, the total set aside
over `months` months exceeds `need` by strictly less than `months` minor units. -/
theorem ceilMonthly_oversave_lt (need months : Int) (hn : 0 < need) (hm : 0 < months) :
    months * ceilMonthly need months < need + months := by
  rw [ceilMonthly_pos_eq need months hn hm]
  have hnat := ceilDivNat_oversave_lt need.toNat months.toNat (by omega) (by omega)
  have hle : ((months.toNat * ceilDivNat need.toNat months.toNat + 1 : Nat) : Int) ≤
      ((need.toNat + months.toNat : Nat) : Int) :=
    Int.ofNat_le.mpr (Nat.succ_le_of_lt hnat)
  rw [Int.natCast_add, Int.natCast_mul, Int.natCast_add,
      Int.toNat_of_nonneg (by omega : 0 ≤ months),
      Int.toNat_of_nonneg (by omega : 0 ≤ need)] at hle
  omega

/-- **Minimality of `ceilMonthly`.** Saving one minor unit less per month falls strictly short of
`need` whenever `0 < need` and `0 < months`. -/
theorem ceilMonthly_minimal (need months : Int) (hn : 0 < need) (hm : 0 < months) :
    months * (ceilMonthly need months - 1) < need := by
  have hov := ceilMonthly_oversave_lt need months hn hm
  have hsub : months * (ceilMonthly need months - 1) =
      months * ceilMonthly need months - months := by
    rw [Int.mul_comm, Int.sub_mul, Int.one_mul, Int.mul_comm]
  omega

/-- **Universal characterization for `ceilMonthly`.** For `0 < months` and `0 ≤ k`,
`ceilMonthly need months ≤ k` iff `need ≤ months * k`. -/
theorem ceilMonthly_le_iff (need months k : Int) (hm : 0 < months) (hk : 0 ≤ k) :
    ceilMonthly need months ≤ k ↔ need ≤ months * k := by
  constructor
  · intro hle
    have hs := ceilMonthly_sufficient need months hm
    have hmul : months * ceilMonthly need months ≤ months * k :=
      Int.mul_le_mul_of_nonneg_left hle (by omega)
    omega
  · intro hle
    by_cases hn : need ≤ 0
    · unfold ceilMonthly
      rw [ite_eq_left hn]
      omega
    · rw [ceilMonthly_pos_eq need months (by omega) hm]
      have hnat : need.toNat ≤ months.toNat * k.toNat := by
        have hcast : ((months.toNat * k.toNat : Nat) : Int) = months * k := by
          rw [Int.natCast_mul, Int.toNat_of_nonneg (by omega : 0 ≤ months), Int.toNat_of_nonneg hk]
        have h1 : (need.toNat : Int) ≤ ((months.toNat * k.toNat : Nat) : Int) := by
          rw [Int.toNat_of_nonneg (by omega : 0 ≤ need), hcast]
          exact hle
        exact Int.ofNat_le.mp h1
      have hcd := (ceilDivNat_le_iff need.toNat months.toNat k.toNat (by omega)).mpr hnat
      have h2 := Int.ofNat_le.mpr hcd
      rw [Int.toNat_of_nonneg hk] at h2
      exact h2

/-- **No drift on exact multiples.** When `need = months * k` for `0 < months` and `0 ≤ k`,
`ceilMonthly` returns `k` exactly. -/
theorem ceilMonthly_exact (months k : Int) (hm : 0 < months) (hk : 0 ≤ k) :
    ceilMonthly (months * k) months = k := by
  have hle : ceilMonthly (months * k) months ≤ k :=
    (ceilMonthly_le_iff (months * k) months k hm hk).mpr (Int.le_refl _)
  have hs : months * k ≤ months * ceilMonthly (months * k) months :=
    ceilMonthly_sufficient (months * k) months hm
  have hge : k ≤ ceilMonthly (months * k) months := by
    by_cases hlt : ceilMonthly (months * k) months < k
    · have h1 : months * (ceilMonthly (months * k) months + 1) ≤ months * k :=
        Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
      have h2 : months * (ceilMonthly (months * k) months + 1) =
          months * ceilMonthly (months * k) months + months := by
        rw [Int.mul_comm, Int.add_mul, Int.one_mul, Int.mul_comm]
      omega
    · omega
  omega

/-- More shortfall never lowers the monthly set-aside. -/
theorem ceilMonthly_mono_need (n1 n2 months : Int) (h : n1 ≤ n2) :
    ceilMonthly n1 months ≤ ceilMonthly n2 months := by
  by_cases hm : months ≤ 0
  · unfold ceilMonthly
    by_cases h1 : n1 ≤ 0 <;> by_cases h2 : n2 ≤ 0
    · rw [ite_eq_left h1, ite_eq_left h2]; omega
    · rw [ite_eq_left h1, ite_eq_right h2, ite_eq_left hm]; omega
    · omega
    · rw [ite_eq_right h1, ite_eq_left hm, ite_eq_right h2, ite_eq_left hm]; omega
  · have hmpos : 0 < months := by omega
    have hnn := ceilMonthly_nonneg n2 months
    have hs := ceilMonthly_sufficient n2 months hmpos
    exact (ceilMonthly_le_iff n1 months (ceilMonthly n2 months) hmpos hnn).mpr (by omega)

/-- More remaining months never raise the monthly set-aside. -/
theorem ceilMonthly_antimono_months (need m1 m2 : Int) (hm1 : 0 < m1) (hm : m1 ≤ m2) :
    ceilMonthly need m2 ≤ ceilMonthly need m1 := by
  have hm2 : 0 < m2 := by omega
  have hnn := ceilMonthly_nonneg need m1
  have hs := ceilMonthly_sufficient need m1 hm1
  have hmul : m1 * ceilMonthly need m1 ≤ m2 * ceilMonthly need m1 :=
    Int.mul_le_mul_of_nonneg_right hm hnn
  exact (ceilMonthly_le_iff need m2 (ceilMonthly need m1) hm2 hnn).mpr (by omega)

/-- For any positive number of months, the monthly set-aside never exceeds `need`. -/
theorem ceilMonthly_le_need (need months : Int) (hn : 0 ≤ need) (hm : 0 < months) :
    ceilMonthly need months ≤ need := by
  have h1 : 1 * need ≤ months * need := Int.mul_le_mul_of_nonneg_right (by omega : 1 ≤ months) hn
  rw [Int.one_mul] at h1
  exact (ceilMonthly_le_iff need months need hm hn).mpr h1

/-- Catch-up monthly set-aside is never negative. -/
theorem catchUp_nonneg (target alreadySaved months : Int) :
    0 ≤ catchUp target alreadySaved months :=
  ceilMonthly_nonneg _ _

/-- Monthly set-aside is never negative. -/
theorem monthly_nonneg (target months : Int) : 0 ≤ monthly target months :=
  catchUp_nonneg target 0 months

/-- **Catch-up sufficiency.** Saving `catchUp target alreadySaved months` for `months > 0`
months on top of `alreadySaved` covers the full bill. -/
theorem catchUp_sufficient (target alreadySaved months : Int) (hm : 0 < months)
    (hvalid : 0 < target ∨ 0 ≤ alreadySaved) :
    target ≤ alreadySaved + months * catchUp target alreadySaved months := by
  unfold catchUp
  have hs := ceilMonthly_sufficient (shortfall target alreadySaved) months hm
  by_cases ht : target ≤ 0
  · have hsf : shortfall target alreadySaved = 0 := shortfall_of_nonpos_target target alreadySaved ht
    rw [hsf] at hs ⊢
    rcases hvalid with hpos | hsnn <;> omega
  · have hsf : target - alreadySaved ≤ shortfall target alreadySaved := by
      unfold shortfall; rw [ite_eq_right ht]; omega
    omega

/-- **Sufficiency.** Saving the smoothed monthly amount for `months > 0` months covers the
full bill (`months * monthly target months ≥ target`). -/
theorem monthly_sufficient (target months : Int) (hm : 0 < months) :
    target ≤ months * monthly target months := by
  have h := catchUp_sufficient target 0 months hm (Or.inr (Int.le_refl 0))
  unfold monthly
  omega

/-- **Catch-up minimality.** When `0 < target`, `alreadySaved < target`, and `0 < months`,
saving one minor unit less per month falls strictly short of `target`. -/
theorem catchUp_minimal (target alreadySaved months : Int)
    (ht : 0 < target) (hs : alreadySaved < target) (hm : 0 < months) :
    alreadySaved + months * (catchUp target alreadySaved months - 1) < target := by
  unfold catchUp
  have hcons := shortfall_conserves target alreadySaved ht (by omega)
  have hmin := ceilMonthly_minimal (shortfall target alreadySaved) months (by omega) hm
  omega

/-- **Minimality.** When `0 < target` and `0 < months`, saving one minor unit less per month
falls strictly short (`months * (monthly target months - 1) < target`). -/
theorem monthly_minimal (target months : Int) (ht : 0 < target) (hm : 0 < months) :
    months * (monthly target months - 1) < target := by
  have h := catchUp_minimal target 0 months ht ht hm
  unfold monthly
  omega

/-- **Catch-up over-saving bound.** When `0 < target`, `alreadySaved < target`, and `0 < months`,
total saved after `months` months exceeds `target` by strictly less than `months` minor units. -/
theorem catchUp_oversave_lt (target alreadySaved months : Int)
    (ht : 0 < target) (hs : alreadySaved < target) (hm : 0 < months) :
    alreadySaved + months * catchUp target alreadySaved months < target + months := by
  unfold catchUp
  have hcons := shortfall_conserves target alreadySaved ht (by omega)
  have hov := ceilMonthly_oversave_lt (shortfall target alreadySaved) months (by omega) hm
  omega

/-- **Monthly over-saving bound.** Saving `monthly target months` for `months > 0` months
overshoots a positive `target` by strictly less than `months` minor units. -/
theorem monthly_oversave_lt (target months : Int) (ht : 0 < target) (hm : 0 < months) :
    months * monthly target months < target + months := by
  have h := catchUp_oversave_lt target 0 months ht ht hm
  unfold monthly
  omega

/-- **No drift on exact multiples.** A bill of `months * k` over `months > 0` months requires
exactly `k` per month. -/
theorem monthly_exact (months k : Int) (hm : 0 < months) (hk : 0 ≤ k) :
    monthly (months * k) months = k := by
  unfold monthly catchUp
  by_cases hk0 : k = 0
  · subst hk0
    rw [Int.mul_zero, shortfall_of_nonpos_target 0 0 (Int.le_refl (0 : Int))]
    unfold ceilMonthly
    rw [ite_eq_left (Int.le_refl (0 : Int))]
  · have hpos : 0 < months * k := Int.mul_pos hm (by omega)
    have hsf : shortfall (months * k) 0 = months * k := by
      have := shortfall_conserves (months * k) 0 hpos (by omega)
      omega
    rw [hsf]
    exact ceilMonthly_exact months k hm hk

/-- **Monotonicity in bill amount.** A larger bill never requires a smaller monthly set-aside. -/
theorem catchUp_mono_target (t1 t2 alreadySaved months : Int) (h : t1 ≤ t2) :
    catchUp t1 alreadySaved months ≤ catchUp t2 alreadySaved months :=
  ceilMonthly_mono_need _ _ months (shortfall_mono_target t1 t2 alreadySaved h)

/-- **Monotonicity in bill amount (fresh bill).** -/
theorem monthly_mono_target (t1 t2 months : Int) (h : t1 ≤ t2) :
    monthly t1 months ≤ monthly t2 months :=
  catchUp_mono_target t1 t2 0 months h

/-- **Anti-monotonicity in remaining months.** More remaining months never raise the monthly
set-aside. -/
theorem catchUp_antimono_months (target alreadySaved m1 m2 : Int) (hm1 : 0 < m1) (hm : m1 ≤ m2) :
    catchUp target alreadySaved m2 ≤ catchUp target alreadySaved m1 :=
  ceilMonthly_antimono_months (shortfall target alreadySaved) m1 m2 hm1 hm

/-- **Anti-monotonicity in remaining months (fresh bill).** -/
theorem monthly_antimono_months (target m1 m2 : Int) (hm1 : 0 < m1) (hm : m1 ≤ m2) :
    monthly target m2 ≤ monthly target m1 :=
  catchUp_antimono_months target 0 m1 m2 hm1 hm

/-- **Anti-monotonicity in already-saved funds.** Having more already set aside never raises
the monthly catch-up amount. -/
theorem catchUp_antimono_saved (target s1 s2 months : Int) (h : s1 ≤ s2) :
    catchUp target s2 months ≤ catchUp target s1 months :=
  ceilMonthly_mono_need _ _ months (shortfall_antimono_saved target s1 s2 h)

/-- **Exact catch-up conservation across a deposit.** Adding a deposit `deposit ≥ 0` to
`alreadySaved` reduces the remaining shortfall by exactly `deposit` whenever
`alreadySaved + deposit ≤ target`, conserving the exact target total. -/
theorem catchUp_deposit_conserves (target alreadySaved deposit : Int)
    (ht : 0 < target) (h1 : alreadySaved + deposit ≤ target) (hd : 0 ≤ deposit) :
    (alreadySaved + deposit) + shortfall target (alreadySaved + deposit) = target ∧
    shortfall target alreadySaved = deposit + shortfall target (alreadySaved + deposit) := by
  have ha := shortfall_conserves target alreadySaved ht (by omega)
  have hb := shortfall_conserves target (alreadySaved + deposit) ht h1
  constructor <;> omega

/-- **No upward drift when re-amortizing on pace.** After setting aside the recommended
`m = catchUp target alreadySaved (k + 1)` in the current month (with `k > 0` months still
remaining), the next month's catch-up never exceeds `m`. -/
theorem catchUp_next_month_le (target alreadySaved k : Int) (hk : 0 < k) :
    let m := catchUp target alreadySaved (k + 1)
    catchUp target (alreadySaved + m) k ≤ m := by
  dsimp only
  by_cases ht : target ≤ 0
  · unfold catchUp
    rw [shortfall_of_nonpos_target target alreadySaved ht,
        shortfall_of_nonpos_target target (alreadySaved + ceilMonthly 0 (k + 1)) ht]
    simp only [ceilMonthly, ite_eq_left (Int.le_refl (0 : Int))]
    omega
  · have hm_nn : 0 ≤ catchUp target alreadySaved (k + 1) :=
      catchUp_nonneg target alreadySaved (k + 1)
    have hs := catchUp_sufficient target alreadySaved (k + 1) (by omega) (Or.inl (by omega))
    have hmul : (k + 1) * catchUp target alreadySaved (k + 1) =
        k * catchUp target alreadySaved (k + 1) + catchUp target alreadySaved (k + 1) := by
      rw [Int.add_mul, Int.one_mul]
    have hneed : shortfall target (alreadySaved + catchUp target alreadySaved (k + 1)) ≤
        k * catchUp target alreadySaved (k + 1) := by
      unfold shortfall
      rw [ite_eq_right ht]
      have hkm : 0 ≤ k * catchUp target alreadySaved (k + 1) :=
        Int.mul_nonneg (by omega) hm_nn
      omega
    exact (ceilMonthly_le_iff _ k _ hk hm_nn).mpr hneed

/-! ### Multi-bill aggregation -/

/-- One irregular bill to smooth into equal monthly set-asides. -/
structure Bill where
  target : Int
  alreadySaved : Int
  months : Int
  deriving DecidableEq, Repr

/-- Combined monthly set-aside across a list of irregular bills in one currency. -/
def totalMonthly (bills : List Bill) : Int :=
  (bills.map fun b => catchUp b.target b.alreadySaved b.months).sum

/-- Multi-bill monthly set-aside is never negative. -/
theorem totalMonthly_nonneg (bills : List Bill) : 0 ≤ totalMonthly bills := by
  induction bills with
  | nil => simp [totalMonthly]
  | cons b rest ih =>
    have hb := catchUp_nonneg b.target b.alreadySaved b.months
    simp only [totalMonthly, List.map_cons, List.sum_cons] at ih ⊢
    omega

/-- **Exact additivity of multi-bill aggregation.** Grouping bills into two lists and summing
their monthly set-asides equals smoothing all bills together. -/
theorem totalMonthly_append (a b : List Bill) :
    totalMonthly (a ++ b) = totalMonthly a + totalMonthly b := by
  induction a with
  | nil => simp [totalMonthly]
  | cons x rest ih =>
    simp only [List.cons_append, totalMonthly, List.map_cons, List.sum_cons] at ih ⊢
    omega

/-- Every bill's individual monthly set-aside is bounded by the combined total. -/
theorem totalMonthly_ge_member (bills : List Bill) (b : Bill) (h : b ∈ bills) :
    catchUp b.target b.alreadySaved b.months ≤ totalMonthly bills := by
  induction bills with
  | nil => cases h
  | cons x rest ih =>
    rcases List.mem_cons.mp h with rfl | hrest
    · have hr := totalMonthly_nonneg rest
      simp only [totalMonthly, List.map_cons, List.sum_cons] at hr ⊢
      omega
    · have hx := catchUp_nonneg x.target x.alreadySaved x.months
      have hr := ih hrest
      simp only [totalMonthly, List.map_cons, List.sum_cons] at hr ⊢
      omega

/-- **Multi-bill sufficiency.** If every bill has positive remaining months and valid
target/saved, then saving each bill's `catchUp` over its remaining months covers the sum of
all bill targets. -/
theorem totalMonthly_covers_targets (bills : List Bill)
    (hvalid : ∀ b ∈ bills, 0 < b.months ∧ (0 < b.target ∨ 0 ≤ b.alreadySaved)) :
    (bills.map Bill.target).sum ≤
      (bills.map Bill.alreadySaved).sum +
        (bills.map fun b => b.months * catchUp b.target b.alreadySaved b.months).sum := by
  induction bills with
  | nil => simp
  | cons b rest ih =>
    obtain ⟨hm, hv⟩ := hvalid b List.mem_cons_self
    have hb := catchUp_sufficient b.target b.alreadySaved b.months hm hv
    have hr := ih (fun x hx => hvalid x (List.mem_cons_of_mem _ hx))
    simp only [List.map_cons, List.sum_cons]
    omega

/-! ### Cumulative cycle-based set-aside spans (`smoothing.SetAside`) -/

/-- Cumulative amount set aside at `(cycle, step)` out of `steps` equal steps within a cycle,
using half-away-from-zero rounding (`CashFlux.round`). Mirrors `saved` in `internal/smoothing`. -/
def savedAt (amount cycle step : Int) (steps : Nat) : Int :=
  amount * cycle + round (amount * step) steps

/-- Amount set aside across a half-open span from `(fromCycle, fromStep, fromSteps)` to
`(toCycle, toStep, toSteps)`. Mirrors `smoothing.SetAside`. -/
def spanSetAside (amount : Int) (fromCycle fromStep : Int) (fromSteps : Nat)
    (toCycle toStep : Int) (toSteps : Nat) : Int :=
  savedAt amount toCycle toStep toSteps - savedAt amount fromCycle fromStep fromSteps

/-- Overflow-safe cycle-boundary combination used in `smoothing.SetAside`: when `cycles > 0`
and `after - before` opposes the sign of `amount`, borrowing one whole cycle into
`(amount - before) + after` prevents `cycles * amount` from overflowing `int64` when the
combined result fits. -/
def combineCycles (amount cycles before after : Int) : Int :=
  if 0 < cycles ∧ ((0 < amount ∧ after < before) ∨ (amount < 0 ∧ before < after)) then
    (cycles - 1) * amount + ((amount - before) + after)
  else
    cycles * amount + (after - before)

/-- **Exact algebraic equivalence of `combineCycles`.** The overflow-safe cycle-boundary
reduction always equals `cycles * amount + (after - before)`. -/
theorem combineCycles_eq (amount cycles before after : Int) :
    combineCycles amount cycles before after = cycles * amount + (after - before) := by
  unfold combineCycles
  split
  · rw [Int.sub_mul, Int.one_mul]; omega
  · rfl

/-- `combineCycles` on `saved` endpoints computes `spanSetAside` exactly. -/
theorem combineCycles_eq_spanSetAside (amount : Int)
    (fromCycle fromStep : Int) (fromSteps : Nat)
    (toCycle toStep : Int) (toSteps : Nat) :
    combineCycles amount (toCycle - fromCycle)
        (round (amount * fromStep) fromSteps)
        (round (amount * toStep) toSteps) =
      spanSetAside amount fromCycle fromStep fromSteps toCycle toStep toSteps := by
  rw [combineCycles_eq]
  unfold spanSetAside savedAt
  rw [Int.sub_mul, Int.mul_comm toCycle amount, Int.mul_comm fromCycle amount]
  omega

/-- **Exact period additivity (telescoping).** Splitting a span at any intermediate point loses
and creates zero minor units. -/
theorem spanSetAside_telescopes (amount : Int)
    (c1 s1 : Int) (d1 : Nat) (c2 s2 : Int) (d2 : Nat) (c3 s3 : Int) (d3 : Nat) :
    spanSetAside amount c1 s1 d1 c2 s2 d2 + spanSetAside amount c2 s2 d2 c3 s3 d3 =
      spanSetAside amount c1 s1 d1 c3 s3 d3 := by
  unfold spanSetAside
  omega

/-- **Exact multi-cycle conservation.** Spanning `k` whole cycles from any starting day sets
aside `amount * k` to the exact minor unit (holds for quarterly 3-month, twice-a-year 6-month,
and yearly 12-month cadences alike). -/
theorem spanSetAside_whole_cycles (amount c s : Int) (d : Nat) (k : Int) :
    spanSetAside amount c s d (c + k) s d = amount * k := by
  unfold spanSetAside savedAt
  have hdist : amount * (c + k) = amount * c + amount * k := by
    rw [Int.mul_comm, Int.add_mul, Int.mul_comm c amount, Int.mul_comm k amount]
  omega

/-- **Sign symmetry.** Negating the bill negates the span set-aside identically. -/
theorem spanSetAside_neg (amount : Int)
    (c1 s1 : Int) (d1 : Nat) (c2 s2 : Int) (d2 : Nat) :
    spanSetAside (-amount) c1 s1 d1 c2 s2 d2 = -spanSetAside amount c1 s1 d1 c2 s2 d2 := by
  unfold spanSetAside savedAt
  rw [Int.neg_mul, Int.neg_mul, Int.neg_mul, Int.neg_mul, round_neg, round_neg]
  omega

/-- Any position `0 ≤ step ≤ steps` within a cycle rounds to between `0` and `amount`
(for `0 ≤ amount`). -/
theorem round_step_bounds (amount step : Int) (steps : Nat)
    (ha : 0 ≤ amount) (hd : 0 < steps) (hs0 : 0 ≤ step) (hs1 : step ≤ (steps : Int)) :
    0 ≤ round (amount * step) steps ∧ round (amount * step) steps ≤ amount := by
  have hlo : round (0 * (steps : Int)) steps ≤ round (amount * step) steps :=
    round_mono steps (by rw [Int.zero_mul]; exact Int.mul_nonneg ha hs0)
  rw [round_exact 0 steps hd] at hlo
  have hhi : round (amount * step) steps ≤ round (amount * (steps : Int)) steps :=
    round_mono steps (Int.mul_le_mul_of_nonneg_left hs1 ha)
  rw [round_exact amount steps hd] at hhi
  exact ⟨hlo, hhi⟩

/-- **Non-negativity of `spanSetAside` across cycles.** For a non-negative bill, advancing at
least one cycle never yields a negative set-aside. -/
theorem spanSetAside_nonneg_cross_cycle (amount c1 s1 c2 s2 : Int) (d1 d2 : Nat)
    (ha : 0 ≤ amount) (hd1 : 0 < d1) (hd2 : 0 < d2)
    (h10 : 0 ≤ s1) (h11 : s1 ≤ (d1 : Int))
    (h20 : 0 ≤ s2) (h21 : s2 ≤ (d2 : Int))
    (hc : c1 < c2) :
    0 ≤ spanSetAside amount c1 s1 d1 c2 s2 d2 := by
  obtain ⟨_, hb1⟩ := round_step_bounds amount s1 d1 ha hd1 h10 h11
  obtain ⟨hb2, _⟩ := round_step_bounds amount s2 d2 ha hd2 h20 h21
  unfold spanSetAside savedAt
  have hgap : amount * (c1 + 1) ≤ amount * c2 :=
    Int.mul_le_mul_of_nonneg_left (by omega : c1 + 1 ≤ c2) ha
  have hstep : amount * (c1 + 1) = amount * c1 + amount := by
    rw [Int.mul_comm, Int.add_mul, Int.one_mul, Int.mul_comm]
  omega

/-- **Non-negativity of `spanSetAside` within a cycle.** For a non-negative bill and same step
grid (`d1 = d2`), advancing from `s1 ≤ s2` never yields a negative set-aside. -/
theorem spanSetAside_nonneg_same_cycle (amount c s1 s2 : Int) (d : Nat)
    (ha : 0 ≤ amount) (hs : s1 ≤ s2) :
    0 ≤ spanSetAside amount c s1 d c s2 d := by
  unfold spanSetAside savedAt
  have hmono : round (amount * s1) d ≤ round (amount * s2) d :=
    round_mono d (Int.mul_le_mul_of_nonneg_left hs ha)
  omega

end CashFlux.Smoothing
