/-
SPDX-License-Identifier: MIT

Net-worth change windows and checked arithmetic, plus Gregorian calendar period partitioning
(ADR 0002 Rule 8: every calendar day belongs to exactly one period).
Go: DeltaMinorChecked, PercentChangeChecked, MonthToDate, PriorMonth, Months
    (internal/nwchange/nwchange.go),
    AddMonthsClamped, WeekStart, FiscalMonthRange, DaysBetween, NextMonthlyDue
    (internal/dateutil/dateutil.go),
    Truncate, Step, Range (internal/period/period.go).
-/
import CashFlux.CardPayment
import CashFlux.LedgerCore

namespace CashFlux.NetWorthChange

open CashFlux.CardPayment
open CashFlux.LedgerCore (percentChange percentChange_bounds percentChange_neg_both)

/-! ### Net-worth change arithmetic (`nwchange.DeltaMinorChecked`, `nwchange.PercentChangeChecked`) -/

/-- A net-worth change measurement over a window. Mirrors `nwchange.Change`. -/
structure Change where
  startMinor : Int
  endMinor : Int
  known : Bool
  deriving DecidableEq, Repr

/-- Signed movement across the window when `known = true`; `none` when unknown.
Mirrors `Change.DeltaMinorChecked` (within int64 range). -/
def deltaMinorChecked (c : Change) : Option Int :=
  if !c.known then none else some (c.endMinor - c.startMinor)

/-- Whole-percent movement `(end - start) * 100 / |start|` truncated toward zero.
Returns `none` when unknown, `some none` when `start = 0` (no meaningful baseline),
and `some (some pct)` otherwise. Mirrors `Change.PercentChangeChecked`. -/
def percentChangeChecked (c : Change) : Option (Option Int) :=
  if !c.known then none
  else some (percentChange c.endMinor c.startMinor)

/-- **Unknown change is never a silent zero (ADR 0002 Rule 6).** -/
theorem unknown_rejected (c : Change) (hu : c.known = false) :
    deltaMinorChecked c = none ∧ percentChangeChecked c = none := by
  simp [deltaMinorChecked, percentChangeChecked, hu]

/-- **Start plus delta equals end.** -/
theorem deltaMinorChecked_reaches (c : Change) (hk : c.known = true) :
    deltaMinorChecked c = some (c.endMinor - c.startMinor) ∧
    c.startMinor + (c.endMinor - c.startMinor) = c.endMinor := by
  simp [deltaMinorChecked, hk]; omega

/-- **Telescoping conservation across adjacent windows.** The signed delta over `[a, b)` plus
the signed delta over `[b, c)` equals the signed delta over `[a, c)`. -/
theorem deltaMinorChecked_telescopes (a b c : Int) :
    (deltaMinorChecked ⟨a, b, true⟩).getD 0 + (deltaMinorChecked ⟨b, c, true⟩).getD 0 =
      (deltaMinorChecked ⟨a, c, true⟩).getD 0 := by
  simp [deltaMinorChecked]; omega

/-- **Agreement with `ledger.PercentChange` (ADR 0002 Rule 5).** For any known change,
`percentChangeChecked` produces the exact same value as `LedgerCore.percentChange`. -/
theorem percentChangeChecked_eq_ledger (startVal endVal : Int) :
    percentChangeChecked ⟨startVal, endVal, true⟩ = some (percentChange endVal startVal) := by
  simp [percentChangeChecked]

/-- **Zero baseline has no percentage, not 0%.** -/
theorem percentChangeChecked_zero_start (endVal : Int) :
    percentChangeChecked ⟨0, endVal, true⟩ = some none := by
  simp [percentChangeChecked, percentChange]

/-- **Signed-baseline direction and truncation bounds.** Negating both endpoints negates the
reported percentage, and the result truncates `(end - start) * 100 / |start|` toward zero. -/
theorem percentChangeChecked_signed_baseline (startVal endVal : Int) (hs : startVal ≠ 0) :
    percentChangeChecked ⟨-startVal, -endVal, true⟩ =
      some ((percentChange endVal startVal).map (- ·)) ∧
    (startVal ≤ endVal → 0 ≤ Int.tdiv ((endVal - startVal) * 100) (startVal.natAbs : Int)) ∧
    (endVal ≤ startVal → Int.tdiv ((endVal - startVal) * 100) (startVal.natAbs : Int) ≤ 0) := by
  refine ⟨?_, ?_, ?_⟩
  · simp [percentChangeChecked, percentChange_neg_both]
  · intro h; exact ((percentChange_bounds endVal startVal hs).1 h).1
  · intro h; exact ((percentChange_bounds endVal startVal hs).2 h).1

/-! ### Exact Gregorian calendar ordinal (`dateutil.DaysBetween`) -/

/-- Number of days in Gregorian year `y` (`366` if leap, else `365`). -/
def daysInYear (y : Nat) : Nat := if isLeap y then 366 else 365

/-- Total days in years `1 .. y - 1` of the proleptic Gregorian calendar (`y ≥ 1`). -/
def daysBeforeYear (y : Nat) : Nat :=
  if y ≤ 1 then 0
  else (y - 1) * 365 + (y - 1) / 4 - (y - 1) / 100 + (y - 1) / 400

/-- Total days elapsed before month `m` (`1..12`) of year `y`. -/
def daysBeforeMonth (y m : Nat) : Nat :=
  match m with
  | 1 => 0
  | 2 => 31
  | 3 => if isLeap y then 60 else 59
  | 4 => if isLeap y then 91 else 90
  | 5 => if isLeap y then 121 else 120
  | 6 => if isLeap y then 152 else 151
  | 7 => if isLeap y then 182 else 181
  | 8 => if isLeap y then 213 else 212
  | 9 => if isLeap y then 244 else 243
  | 10 => if isLeap y then 274 else 273
  | 11 => if isLeap y then 305 else 304
  | 12 => if isLeap y then 335 else 334
  | _ => if isLeap y then 366 else 365

/-- Exact day ordinal from `0001-01-01` (ordinal `0`). -/
def toOrdinal (d : CalDate) : Int :=
  ((daysBeforeYear d.year + daysBeforeMonth d.year d.month + (d.day - 1) : Nat) : Int)

/-- Whole days from `a` to `b` (`b - a`). Mirrors `dateutil.DaysBetween`. -/
def daysBetween (a b : CalDate) : Int :=
  toOrdinal b - toOrdinal a

/-- Day of week (`0` = Sunday .. `6` = Saturday, matching Go's `time.Weekday`).
Proleptic Gregorian `0001-01-01` (ordinal `0`) is Monday (`1`). -/
def weekday (d : CalDate) : Nat :=
  ((toOrdinal d + 1) % 7).toNat

/-- Next calendar day after `d`. -/
def nextDay (d : CalDate) : CalDate :=
  if d.day < daysInMonth d.year d.month then ⟨d.year, d.month, d.day + 1⟩
  else if d.month < 12 then ⟨d.year, d.month + 1, 1⟩
  else ⟨d.year + 1, 1, 1⟩

/-- Previous calendar day before `d` (for `d.year ≥ 2` or `d ≠ ⟨1, 1, 1⟩`). -/
def prevDay (d : CalDate) : CalDate :=
  if 1 < d.day then ⟨d.year, d.month, d.day - 1⟩
  else if 1 < d.month then ⟨d.year, d.month - 1, daysInMonth d.year (d.month - 1)⟩
  else ⟨d.year - 1, 12, 31⟩

/-- Step forward `k` calendar days. -/
def addDays : Nat → CalDate → CalDate
  | 0, d => d
  | k + 1, d => addDays k (nextDay d)

/-- Step backward `k` calendar days. -/
def subDays : Nat → CalDate → CalDate
  | 0, d => d
  | k + 1, d => subDays k (prevDay d)

theorem daysBeforeYear_succ (y : Nat) (hy : 1 ≤ y) :
    daysBeforeYear (y + 1) = daysBeforeYear y + daysInYear y := by
  unfold daysBeforeYear daysInYear isLeap
  by_cases hy1 : y = 1
  · subst hy1; decide
  · have h1 : ¬(y + 1 ≤ 1) := by omega
    have h2 : ¬(y ≤ 1) := by omega
    simp only [h1, h2, ↓reduceIte, Nat.add_sub_cancel]
    by_cases m4 : (y % 4 == 0) = true <;> by_cases m100 : (y % 100 != 0) = true <;> by_cases m400 : (y % 400 == 0) = true
    all_goals
      simp [m4, m100, m400]
      simp [beq_iff_eq, bne_iff_ne] at m4 m100 m400
      omega

theorem daysBeforeMonth_succ (y m : Nat) (hm1 : 1 ≤ m) (hm2 : m ≤ 12) :
    daysBeforeMonth y (m + 1) = daysBeforeMonth y m + daysInMonth y m := by
  have hcases : m = 1 ∨ m = 2 ∨ m = 3 ∨ m = 4 ∨ m = 5 ∨ m = 6 ∨
      m = 7 ∨ m = 8 ∨ m = 9 ∨ m = 10 ∨ m = 11 ∨ m = 12 := by omega
  rcases hcases with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
    (unfold daysBeforeMonth daysInMonth; cases isLeap y <;> simp)

theorem daysBeforeMonth_lt_year (y m : Nat) (hm1 : 1 ≤ m) (hm2 : m ≤ 12) :
    daysBeforeMonth y m + daysInMonth y m ≤ daysInYear y := by
  have hcases : m = 1 ∨ m = 2 ∨ m = 3 ∨ m = 4 ∨ m = 5 ∨ m = 6 ∨
      m = 7 ∨ m = 8 ∨ m = 9 ∨ m = 10 ∨ m = 11 ∨ m = 12 := by omega
  rcases hcases with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
    (unfold daysBeforeMonth daysInMonth daysInYear; cases isLeap y <;> simp)

theorem daysBeforeMonth_mono (y m1 m2 : Nat) (h1 : 1 ≤ m1) (hlt : m1 < m2) (h2 : m2 ≤ 12) :
    daysBeforeMonth y m1 + daysInMonth y m1 ≤ daysBeforeMonth y m2 := by
  have hc1 : m1 = 1 ∨ m1 = 2 ∨ m1 = 3 ∨ m1 = 4 ∨ m1 = 5 ∨ m1 = 6 ∨
      m1 = 7 ∨ m1 = 8 ∨ m1 = 9 ∨ m1 = 10 ∨ m1 = 11 := by omega
  have hc2 : m2 = 2 ∨ m2 = 3 ∨ m2 = 4 ∨ m2 = 5 ∨ m2 = 6 ∨ m2 = 7 ∨
      m2 = 8 ∨ m2 = 9 ∨ m2 = 10 ∨ m2 = 11 ∨ m2 = 12 := by omega
  rcases hc1 with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
  rcases hc2 with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
    first | omega | (unfold daysBeforeMonth daysInMonth; cases isLeap y <;> simp)

theorem daysBeforeYear_mono (y1 y2 : Nat) (h1 : 1 ≤ y1) (hlt : y1 < y2) :
    daysBeforeYear y1 + daysInYear y1 ≤ daysBeforeYear y2 := by
  induction y2 with
  | zero => omega
  | succ k ih =>
    by_cases heq : k = y1
    · rw [heq, daysBeforeYear_succ y1 h1]; exact Nat.le_refl _
    · have hstep := ih (by omega)
      rw [daysBeforeYear_succ k (by omega)]
      omega

/-- **Order isomorphism of `toOrdinal`.** For valid calendar dates, `a < b` lexicographically
if and only if `toOrdinal a < toOrdinal b` (equivalently `0 < daysBetween a b`). -/
theorem toOrdinal_lt_iff (a b : CalDate) (ha : a.valid) (hb : b.valid) :
    a.lt b ↔ toOrdinal a < toOrdinal b := by
  have hlt_fwd : ∀ x y : CalDate, x.valid → y.valid → x.lt y → toOrdinal x < toOrdinal y := by
    intro x y ⟨hxy, hxm1, hxm2, hxd1, hxd2⟩ ⟨hyy, hym1, hym2, hyd1, hyd2⟩ hlt
    unfold toOrdinal
    rcases hlt with hylt | ⟨hyeq, hmlt | ⟨hmeq, hdlt⟩⟩
    · have hyb := daysBeforeYear_mono x.year y.year hxy hylt
      have hmb := daysBeforeMonth_lt_year x.year x.month hxm1 hxm2
      omega
    · rw [hyeq] at hxd2 ⊢
      have hmb := daysBeforeMonth_mono y.year x.month y.month hxm1 hmlt hym2
      omega
    · rw [hyeq, hmeq]; omega
  constructor
  · exact hlt_fwd a b ha hb
  · intro hord
    by_cases h1 : a.lt b
    · exact h1
    · by_cases h2 : b.lt a
      · have := hlt_fwd b a hb ha h2
        omega
      · exfalso
        have heq : a = b := by
          cases a; cases b; unfold CalDate.lt at h1 h2; simp only at h1 h2 ⊢
          congr <;> omega
        subst heq; omega

/-- Equal ordinals imply equal valid calendar dates. -/
theorem toOrdinal_inj (a b : CalDate) (ha : a.valid) (hb : b.valid)
    (heq : toOrdinal a = toOrdinal b) : a = b := by
  have h1 : ¬a.lt b := by rw [toOrdinal_lt_iff a b ha hb]; omega
  have h2 : ¬b.lt a := by rw [toOrdinal_lt_iff b a hb ha]; omega
  cases a; cases b
  unfold CalDate.lt at h1 h2; simp only at h1 h2 ⊢
  congr <;> omega

/-- **Basic algebraic laws of `DaysBetween`.** Reflexivity, antisymmetry, additivity (triangle
equality), and exact sign correspondence with calendar order. -/
theorem daysBetween_laws (a b c : CalDate) (ha : a.valid) (hb : b.valid) :
    daysBetween a a = 0 ∧
    daysBetween a b = -daysBetween b a ∧
    daysBetween a b + daysBetween b c = daysBetween a c ∧
    (a.lt b ↔ 0 < daysBetween a b) := by
  refine ⟨?_, ?_, ?_, ?_⟩
  · simp [daysBetween]
  · simp [daysBetween]; omega
  · simp [daysBetween]; omega
  · rw [toOrdinal_lt_iff a b ha hb]; unfold daysBetween; omega

theorem nextDay_valid_and_ordinal (d : CalDate) (hv : d.valid) :
    (nextDay d).valid ∧ toOrdinal (nextDay d) = toOrdinal d + 1 := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  unfold nextDay
  by_cases hdm : d.day < daysInMonth d.year d.month
  · simp only [hdm, ↓reduceIte]
    refine ⟨?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · unfold toOrdinal; simp only; omega
  · simp only [hdm, ↓reduceIte]
    have hdeq : d.day = daysInMonth d.year d.month := by omega
    by_cases hmm : d.month < 12
    · simp only [hmm, ↓reduceIte]
      have hnb := daysInMonth_bounds d.year (d.month + 1)
      refine ⟨?_, ?_⟩
      · unfold CalDate.valid; simp only; omega
      · unfold toOrdinal; simp only
        rw [daysBeforeMonth_succ d.year d.month hm1 hm2]; omega
    · simp only [hmm, ↓reduceIte]
      have hmeq : d.month = 12 := by omega
      have hnb := daysInMonth_bounds (d.year + 1) 1
      refine ⟨?_, ?_⟩
      · unfold CalDate.valid; simp only; omega
      · unfold toOrdinal; simp only
        rw [daysBeforeYear_succ d.year hy]
        have h12 : daysBeforeMonth d.year 12 + daysInMonth d.year 12 = daysInYear d.year := by
          unfold daysBeforeMonth daysInMonth daysInYear; cases isLeap d.year <;> simp
        have h1 : daysBeforeMonth (d.year + 1) 1 = 0 := rfl
        rw [h1]
        rw [hmeq] at hdeq ⊢
        omega

theorem prevDay_valid_and_ordinal (d : CalDate) (hy : 2 ≤ d.year) (hv : d.valid) :
    (prevDay d).valid ∧ toOrdinal (prevDay d) = toOrdinal d - 1 := by
  obtain ⟨_, hm1, hm2, hd1, hd2⟩ := hv
  unfold prevDay
  by_cases hdgt : 1 < d.day
  · simp only [hdgt, ↓reduceIte]
    refine ⟨?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · unfold toOrdinal; simp only; omega
  · simp only [hdgt, ↓reduceIte]
    have hd_eq : d.day = 1 := by omega
    by_cases hmgt : 1 < d.month
    · simp only [hmgt, ↓reduceIte]
      have hpb := daysInMonth_bounds d.year (d.month - 1)
      refine ⟨?_, ?_⟩
      · unfold CalDate.valid; simp only; omega
      · unfold toOrdinal; simp only
        have hstep := daysBeforeMonth_succ d.year (d.month - 1) (by omega) (by omega)
        have hmeq : d.month - 1 + 1 = d.month := by omega
        rw [hmeq] at hstep
        omega
    · simp only [hmgt, ↓reduceIte]
      have hm_eq : d.month = 1 := by omega
      refine ⟨?_, ?_⟩
      · unfold CalDate.valid daysInMonth; simp only; omega
      · unfold toOrdinal; simp only
        have hstep := daysBeforeYear_succ (d.year - 1) (by omega)
        have hyeq : d.year - 1 + 1 = d.year := by omega
        rw [hyeq] at hstep
        have h12 : daysBeforeMonth (d.year - 1) 12 + 31 = daysInYear (d.year - 1) := by
          unfold daysBeforeMonth daysInYear; cases isLeap (d.year - 1) <;> simp
        have h1 : daysBeforeMonth d.year 1 = 0 := rfl
        rw [hm_eq, hd_eq, h1]
        omega

theorem addDays_valid_and_ordinal (k : Nat) (d : CalDate) (hv : d.valid) :
    (addDays k d).valid ∧ toOrdinal (addDays k d) = toOrdinal d + (k : Int) := by
  induction k generalizing d with
  | zero => simp [addDays, hv]
  | succ n ih =>
    obtain ⟨hv1, ho1⟩ := nextDay_valid_and_ordinal d hv
    obtain ⟨hv2, ho2⟩ := ih (nextDay d) hv1
    refine ⟨hv2, ?_⟩
    simp only [addDays]
    omega

theorem subDays_valid_and_ordinal (k : Nat) (d : CalDate) (hy : k + 2 ≤ d.year) (hv : d.valid) :
    (subDays k d).valid ∧ toOrdinal (subDays k d) = toOrdinal d - (k : Int) := by
  induction k generalizing d with
  | zero => simp [subDays, hv]
  | succ n ih =>
    obtain ⟨hv1, ho1⟩ := prevDay_valid_and_ordinal d (by omega) hv
    have hy1 : n + 2 ≤ (prevDay d).year := by
      unfold prevDay; split
      · simp only; omega
      · split <;> simp only <;> omega
    obtain ⟨hv2, ho2⟩ := ih (prevDay d) hy1 hv1
    refine ⟨hv2, ?_⟩
    simp only [subDays]
    omega

/-! ### Clamped month arithmetic (`dateutil.AddMonthsClamped`) -/

/-- Total 0-based month index for `(y, m)` with `y ≥ 1, 1 ≤ m ≤ 12`. -/
def monthIndex (y m : Nat) : Int :=
  ((y - 1 : Nat) : Int) * 12 + ((m - 1 : Nat) : Int)

/-- Decode a non-negative 0-based month index back to `(year, month)`. -/
def fromMonthIndex (idx : Nat) : Nat × Nat :=
  (idx / 12 + 1, idx % 12 + 1)

/-- Shift `d` by `n` calendar months, clamping `d.day` to the target month's last day.
Mirrors `dateutil.AddMonthsClamped` (for target year `≥ 1`). -/
def addMonthsClamped (d : CalDate) (n : Int) : CalDate :=
  let idx := (monthIndex d.year d.month + n).toNat
  let (ty, tm) := fromMonthIndex idx
  ⟨ty, tm, min d.day (daysInMonth ty tm)⟩

/-- **Validity of `AddMonthsClamped`.** Shifting any valid date by `n` months (staying at year
`≥ 1`) always produces a valid calendar date whose day is at most `d.day`. -/
theorem addMonthsClamped_valid (d : CalDate) (n : Int) (hv : d.valid) :
    (addMonthsClamped d n).valid ∧ (addMonthsClamped d n).day ≤ d.day := by
  obtain ⟨_, _, _, hd1, _⟩ := hv
  unfold addMonthsClamped fromMonthIndex
  dsimp only
  have hdb := daysInMonth_bounds ((monthIndex d.year d.month + n).toNat / 12 + 1)
    ((monthIndex d.year d.month + n).toNat % 12 + 1)
  refine ⟨?_, Nat.min_le_left ..⟩
  unfold CalDate.valid
  simp only
  have hmod : (monthIndex d.year d.month + n).toNat % 12 < 12 := Nat.mod_lt _ (by decide)
  omega

/-- **Zero shift is the identity.** -/
theorem addMonthsClamped_zero (d : CalDate) (hv : d.valid) :
    addMonthsClamped d 0 = d := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  unfold addMonthsClamped monthIndex fromMonthIndex
  have hidx : (((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + 0).toNat =
      (d.year - 1) * 12 + (d.month - 1) := by omega
  dsimp only
  rw [hidx]
  have hdiv : ((d.year - 1) * 12 + (d.month - 1)) / 12 = d.year - 1 := by omega
  have hmod : ((d.year - 1) * 12 + (d.month - 1)) % 12 = d.month - 1 := by omega
  rw [hdiv, hmod]
  have hyeq : d.year - 1 + 1 = d.year := by omega
  have hmeq : d.month - 1 + 1 = d.month := by omega
  rw [hyeq, hmeq, Nat.min_eq_left hd2]

/-- **Exact invertibility for days 1..28.** Any anchor on day `1..28` shifted by `+n` and then
`-n` returns to the exact starting date. -/
theorem addMonthsClamped_roundtrip_le28 (d : CalDate) (n : Int) (hv : d.valid)
    (h28 : d.day ≤ 28) (hpos : 0 ≤ monthIndex d.year d.month + n) :
    addMonthsClamped (addMonthsClamped d n) (-n) = d := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  unfold addMonthsClamped fromMonthIndex monthIndex
  dsimp only
  have hidx1_int : ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat : Int) =
      ((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n := by
    unfold monthIndex at hpos; omega
  have hdb1 := daysInMonth_bounds
    ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat / 12 + 1)
    ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat % 12 + 1)
  have hmin1 : min d.day (daysInMonth
      ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat / 12 + 1)
      ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat % 12 + 1)) = d.day := by omega
  have hidx2 : ((((
      ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat / 12 + 1 - 1 : Nat) : Int) * 12 +
      ((((d.year - 1 : Nat) : Int) * 12 + ((d.month - 1 : Nat) : Int) + n).toNat % 12 + 1 - 1 : Nat) : Int)) + -n).toNat =
      (d.year - 1) * 12 + (d.month - 1) := by omega
  rw [hidx2, hmin1]
  have hdiv : ((d.year - 1) * 12 + (d.month - 1)) / 12 = d.year - 1 := by omega
  have hmod : ((d.year - 1) * 12 + (d.month - 1)) % 12 = d.month - 1 := by omega
  rw [hdiv, hmod]
  have hyeq : d.year - 1 + 1 = d.year := by omega
  have hmeq : d.month - 1 + 1 = d.month := by omega
  rw [hyeq, hmeq, Nat.min_eq_left hd2]

/-! ### Week start and week partitioning (`dateutil.WeekStart`) -/

/-- Start of the 7-day week containing `d` when weeks begin on `ws` (`0` = Sunday .. `6` = Saturday).
Mirrors `dateutil.WeekStart`. -/
def weekStart (d : CalDate) (ws : Nat) : CalDate :=
  let offset := (weekday d + 7 - ws % 7) % 7
  subDays offset d

/-- **Every day belongs to exactly one week (ADR 0002 Rule 8).**
For any valid date `d` (with `d.year ≥ 10`) and week start `ws < 7`:
1. `weekStart d ws` is a valid date falling on weekday `ws`.
2. `0 ≤ daysBetween (weekStart d ws) d < 7` (containment).
3. Any day `x` in `[weekStart d ws, weekStart d ws + 7)` has the exact same `weekStart` (uniqueness).
4. The next week starts at `addDays 7 (weekStart d ws)` (tiling: no gap, no overlap). -/
theorem weekStart_partition (d : CalDate) (ws : Nat) (hws : ws < 7)
    (hy : 10 ≤ d.year) (hv : d.valid) :
    let s := weekStart d ws
    let e := addDays 7 s
    s.valid ∧ e.valid ∧
    weekday s = ws ∧
    0 ≤ daysBetween s d ∧ daysBetween s d < 7 ∧
    daysBetween s e = 7 ∧
    weekStart e ws = e ∧
    ∀ x : CalDate, 10 ≤ x.year → x.valid →
      0 ≤ daysBetween s x → daysBetween s x < 7 → weekStart x ws = s := by
  have hoff_lt : (weekday d + 7 - ws % 7) % 7 < 7 := Nat.mod_lt _ (by decide)
  obtain ⟨hs_val, hs_ord⟩ := subDays_valid_and_ordinal ((weekday d + 7 - ws % 7) % 7) d (by omega) hv
  change (weekStart d ws).valid at hs_val
  change toOrdinal (weekStart d ws) = toOrdinal d - ↑((weekday d + 7 - ws % 7) % 7) at hs_ord
  obtain ⟨he_val, he_ord⟩ := addDays_valid_and_ordinal 7 (weekStart d ws) hs_val
  have hwd_d : (toOrdinal d + 1) % 7 = (weekday d : Int) := by
    unfold weekday; omega
  have hwd_lt : weekday d < 7 := by
    unfold weekday; omega
  have hws_mod : ws % 7 = ws := Nat.mod_eq_of_lt hws
  have hwd_s : weekday (weekStart d ws) = ws := by
    unfold weekday
    rw [hs_ord, hws_mod]
    omega
  have hwd_e : weekday (addDays 7 (weekStart d ws)) = ws := by
    unfold weekday at hwd_s ⊢
    rw [he_ord]
    omega
  have htile : weekStart (addDays 7 (weekStart d ws)) ws = addDays 7 (weekStart d ws) := by
    show subDays ((weekday (addDays 7 (weekStart d ws)) + 7 - ws % 7) % 7) (addDays 7 (weekStart d ws)) =
      addDays 7 (weekStart d ws)
    rw [hwd_e, hws_mod]
    have h0 : (ws + 7 - ws) % 7 = 0 := by omega
    rw [h0]; rfl
  refine ⟨hs_val, he_val, hwd_s, ?_, ?_, ?_, htile, ?_⟩
  · unfold daysBetween; rw [hs_ord]; omega
  · unfold daysBetween; rw [hs_ord]; omega
  · unfold daysBetween; rw [he_ord]; omega
  · intro x hxy hxv hlo hhi
    have hoff_x : (weekday x + 7 - ws % 7) % 7 < 7 := Nat.mod_lt _ (by decide)
    obtain ⟨hxs_val, hxs_ord⟩ := subDays_valid_and_ordinal ((weekday x + 7 - ws % 7) % 7) x (by omega) hxv
    change (weekStart x ws).valid at hxs_val
    change toOrdinal (weekStart x ws) = toOrdinal x - ↑((weekday x + 7 - ws % 7) % 7) at hxs_ord
    have hmod_s : (toOrdinal (weekStart d ws) + 1) % 7 = (ws : Int) := by
      unfold weekday at hwd_s; omega
    have hmod_x : (toOrdinal x + 1) % 7 = (weekday x : Int) := by
      unfold weekday; omega
    have hord_eq : toOrdinal (weekStart x ws) = toOrdinal (weekStart d ws) := by
      unfold daysBetween at hlo hhi
      rw [hxs_ord, hws_mod]
      omega
    exact toOrdinal_inj (weekStart x ws) (weekStart d ws) hxs_val hs_val hord_eq

/-! ### Fiscal month partitioning (`dateutil.FiscalMonthRange`) -/

/-- Clamp a day-of-month parameter into `1..28`. -/
def clamp28 (day : Int) : Nat :=
  if day < 1 then 1 else if 28 < day then 28 else day.toNat

private theorem clamp28_bounds (day : Int) : 1 ≤ clamp28 day ∧ clamp28 day ≤ 28 := by
  unfold clamp28
  split
  · omega
  · split <;> omega

/-- Half-open fiscal month `[start, finish)` containing `d`, beginning on `clamp28 startDay`.
Mirrors `dateutil.FiscalMonthRange`. -/
def fiscalMonthRange (d : CalDate) (startDay : Int) : CalDate × CalDate :=
  let sd := clamp28 startDay
  if d.day < sd then
    let (py, pm) := prevMonth d.year d.month
    (⟨py, pm, sd⟩, ⟨d.year, d.month, sd⟩)
  else
    let (ny, nm) := nextMonth d.year d.month
    (⟨d.year, d.month, sd⟩, ⟨ny, nm, sd⟩)

/-- **Every day belongs to exactly one fiscal month (ADR 0002 Rule 8).**
1. Containment: `start ≤ d < finish`, with both endpoints valid.
2. Tiling: the fiscal month of `finish` begins at `finish` (no gap, no overlap).
3. Uniqueness: every valid date `x` with `start ≤ x < finish` maps to `(start, finish)`. -/
theorem fiscalMonthRange_partition (d : CalDate) (startDay : Int)
    (hy : 2 ≤ d.year) (hv : d.valid) :
    let r := fiscalMonthRange d startDay
    r.1.valid ∧ r.2.valid ∧ r.1.le d ∧ d.lt r.2 ∧
    (fiscalMonthRange r.2 startDay).1 = r.2 ∧
    ∀ x : CalDate, x.valid → r.1.le x → x.lt r.2 → fiscalMonthRange x startDay = r := by
  obtain ⟨_, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨hsd_lo, hsd_hi⟩ := clamp28_bounds startDay
  have hnext_prev : ∀ y m, 2 ≤ y → 1 ≤ m → m ≤ 12 →
      nextMonth (prevMonth y m).1 (prevMonth y m).2 = (y, m) := by
    intro y m hy' hm1' hm2'
    unfold prevMonth nextMonth
    by_cases h1 : m ≤ 1
    · simp only [h1, ↓reduceIte]; split <;> simp <;> omega
    · simp only [h1, ↓reduceIte]; split <;> simp <;> omega
  have hprev_next : ∀ y m, 1 ≤ y → 1 ≤ m → m ≤ 12 →
      prevMonth (nextMonth y m).1 (nextMonth y m).2 = (y, m) := by
    intro y m hy' hm1' hm2'
    unfold nextMonth prevMonth
    by_cases h12 : m ≥ 12
    · simp only [h12, ↓reduceIte]; split <;> simp <;> omega
    · simp only [h12, ↓reduceIte]; split <;> simp <;> omega
  unfold fiscalMonthRange
  by_cases hlt : d.day < clamp28 startDay
  · simp only [hlt, ↓reduceIte]
    obtain ⟨⟨hpy, hpm1, hpm2⟩, hplt⟩ := prevMonth_lt d.year d.month hy hm1 hm2
    have hdb1 := daysInMonth_bounds (prevMonth d.year d.month).1 (prevMonth d.year d.month).2
    have hdb2 := daysInMonth_bounds d.year d.month
    refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · unfold CalDate.valid; simp only; omega
    · left; unfold CalDate.lt; simp only
      rcases hplt with hylt | ⟨hyeq, hmlt⟩
      · exact Or.inl hylt
      · exact Or.inr ⟨hyeq, Or.inl hmlt⟩
    · simp [CalDate.lt, hlt]
    · have hnot : ¬(clamp28 startDay < clamp28 startDay) := by omega
      simp [hnot]
    · intro x hxv hx1 hx2
      obtain ⟨hxy, hxm1, hxm2, hxd1, hxd2⟩ := hxv
      have hnp := hnext_prev d.year d.month hy hm1 hm2
      by_cases hxd : x.day < clamp28 startDay
      · simp only [hxd, ↓reduceIte]
        have hxy_eq : x.year = d.year ∧ x.month = d.month := by
          unfold CalDate.le at hx1
          unfold CalDate.lt at hx1 hx2
          unfold prevMonth at hx1
          by_cases hm_eq1 : d.month ≤ 1
          · simp only [hm_eq1, ↓reduceIte] at hx1
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; simp only at hxd; omega
          · simp only [hm_eq1, ↓reduceIte] at hx1
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; simp only at hxd; omega
        rw [hxy_eq.1, hxy_eq.2]
      · simp only [hxd, ↓reduceIte]
        have hxy_eq : x.year = (prevMonth d.year d.month).1 ∧ x.month = (prevMonth d.year d.month).2 := by
          unfold CalDate.le at hx1
          unfold CalDate.lt at hx1 hx2
          unfold prevMonth at hx1 ⊢
          by_cases hm_eq1 : d.month ≤ 1
          · simp only [hm_eq1, ↓reduceIte] at hx1 ⊢
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; exact ⟨rfl, rfl⟩
          · simp only [hm_eq1, ↓reduceIte] at hx1 ⊢
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; exact ⟨rfl, rfl⟩
        rw [hxy_eq.1, hxy_eq.2, hnp]
  · simp only [hlt, ↓reduceIte]
    obtain ⟨⟨hny, hnm1, hnm2⟩, hngt⟩ := nextMonth_gt d.year d.month (by omega) hm1 hm2
    have hdb1 := daysInMonth_bounds d.year d.month
    have hdb2 := daysInMonth_bounds (nextMonth d.year d.month).1 (nextMonth d.year d.month).2
    refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · unfold CalDate.valid; simp only; omega
    · by_cases heq : d.day = clamp28 startDay
      · right; cases d; simp_all
      · left; simp [CalDate.lt]; omega
    · unfold CalDate.lt; simp only
      rcases hngt with hylt | ⟨hyeq, hmlt⟩
      · exact Or.inl hylt
      · exact Or.inr ⟨hyeq, Or.inl hmlt⟩
    · have hnot : ¬(clamp28 startDay < clamp28 startDay) := by omega
      simp [hnot]
    · intro x hxv hx1 hx2
      obtain ⟨hxy, hxm1, hxm2, hxd1, hxd2⟩ := hxv
      have hpn := hprev_next d.year d.month (by omega) hm1 hm2
      by_cases hxd : x.day < clamp28 startDay
      · simp only [hxd, ↓reduceIte]
        have hxy_eq : x.year = (nextMonth d.year d.month).1 ∧ x.month = (nextMonth d.year d.month).2 := by
          unfold CalDate.le at hx1
          unfold CalDate.lt at hx1 hx2
          unfold nextMonth at hx2 ⊢
          by_cases hm_eq12 : d.month ≥ 12
          · simp only [hm_eq12, ↓reduceIte] at hx2 ⊢
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; simp only at hxd; omega
          · simp only [hm_eq12, ↓reduceIte] at hx2 ⊢
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; simp only at hxd; omega
        rw [hxy_eq.1, hxy_eq.2, hpn]
      · simp only [hxd, ↓reduceIte]
        have hxy_eq : x.year = d.year ∧ x.month = d.month := by
          unfold CalDate.le at hx1
          unfold CalDate.lt at hx1 hx2
          unfold nextMonth at hx2
          by_cases hm_eq12 : d.month ≥ 12
          · simp only [hm_eq12, ↓reduceIte] at hx2
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; exact ⟨rfl, rfl⟩
          · simp only [hm_eq12, ↓reduceIte] at hx2
            rcases hx1 with h1 | h1
            · simp only at h1 hx2; omega
            · cases h1; exact ⟨rfl, rfl⟩
        rw [hxy_eq.1, hxy_eq.2]

/-! ### Next monthly due date (`dateutil.NextMonthlyDue`) -/

/-- Next occurrence of monthly due day `clamp28 day` on or after `now`.
Mirrors `dateutil.NextMonthlyDue`. -/
def nextMonthlyDue (now : CalDate) (day : Int) : CalDate :=
  let sd := clamp28 day
  if sd < now.day then
    let (ny, nm) := nextMonth now.year now.month
    ⟨ny, nm, sd⟩
  else
    ⟨now.year, now.month, sd⟩

/-- **Validity, on-or-after, and minimality of `NextMonthlyDue`.**
1. The returned due date is valid and lands on `clamp28 day`.
2. `now ≤ nextMonthlyDue now day`.
3. No valid date `x` on day `clamp28 day` lies strictly between `now` and `nextMonthlyDue now day`. -/
theorem nextMonthlyDue_spec (now : CalDate) (day : Int) (hv : now.valid) :
    let due := nextMonthlyDue now day
    due.valid ∧ due.day = clamp28 day ∧ now.le due ∧
    ∀ x : CalDate, x.valid → x.day = clamp28 day → now.le x → due.le x := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨hsd_lo, hsd_hi⟩ := clamp28_bounds day
  unfold nextMonthlyDue
  by_cases hlt : clamp28 day < now.day
  · simp only [hlt, ↓reduceIte]
    obtain ⟨⟨hny, hnm1, hnm2⟩, hngt⟩ := nextMonth_gt now.year now.month hy hm1 hm2
    have hdb := daysInMonth_bounds (nextMonth now.year now.month).1 (nextMonth now.year now.month).2
    refine ⟨?_, trivial, ?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · left; unfold CalDate.lt; simp only
      rcases hngt with hylt | ⟨hyeq, hmlt⟩
      · exact Or.inl hylt
      · exact Or.inr ⟨hyeq, Or.inl hmlt⟩
    · intro x hxv hxd hle
      obtain ⟨hxy, hxm1, hxm2, _, _⟩ := hxv
      unfold CalDate.le CalDate.lt at hle ⊢
      unfold nextMonth
      by_cases hm12 : now.month ≥ 12
      · simp only [hm12, ↓reduceIte]
        by_cases heq : x.year = now.year + 1 ∧ x.month = 1
        · right; cases x; simp only at heq hxd ⊢; rw [heq.1, heq.2, hxd]
        · left
          rcases hle with h1 | h1
          · omega
          · cases h1; omega
      · simp only [hm12, ↓reduceIte]
        by_cases heq : x.year = now.year ∧ x.month = now.month + 1
        · right; cases x; simp only at heq hxd ⊢; rw [heq.1, heq.2, hxd]
        · left
          rcases hle with h1 | h1
          · omega
          · cases h1; omega
  · simp only [hlt, ↓reduceIte]
    have hdb := daysInMonth_bounds now.year now.month
    refine ⟨?_, trivial, ?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · by_cases heq : now.day = clamp28 day
      · right; cases now; simp_all
      · left; simp [CalDate.lt]; omega
    · intro x hxv hxd hle
      unfold CalDate.le CalDate.lt at hle ⊢
      by_cases heq : x.year = now.year ∧ x.month = now.month
      · right; cases x; simp only at heq hxd ⊢; rw [heq.1, heq.2, hxd]
      · left; simp only
        rcases hle with h1 | h1
        · omega
        · cases h1; exact absurd ⟨rfl, rfl⟩ heq

/-! ### Net-worth comparison windows (`nwchange.MonthToDate`, `PriorMonth`, `Months`) -/

/-- Half-open comparison window `[since, until)`. Mirrors `nwchange.Window`. -/
structure Window where
  since : CalDate
  until_ : CalDate
  deriving DecidableEq, Repr

/-- First day of `d`'s month. Mirrors `dateutil.MonthStart`. -/
def monthStart (d : CalDate) : CalDate := ⟨d.year, d.month, 1⟩

/-- Month-to-date window: `[monthStart now, nextDay now)`. Mirrors `nwchange.MonthToDate`. -/
def monthToDate (now : CalDate) : Window :=
  ⟨monthStart now, nextDay now⟩

/-- Prior whole calendar month: `[addMonthsClamped (monthStart now) (-1), monthStart now)`.
Mirrors `nwchange.PriorMonth`. -/
def priorMonth (now : CalDate) : Window :=
  ⟨addMonthsClamped (monthStart now) (-1), monthStart now⟩

/-- Last `n` whole calendar months up to end of `now` (`n < 1` clamped to `1`).
Mirrors `nwchange.Months`. -/
def monthsWindow (now : CalDate) (n : Int) : Window :=
  let eff := if n < 1 then 1 else n
  ⟨addMonthsClamped (monthStart now) (-(eff - 1)), nextDay now⟩

/-- **Containment and non-emptiness of `MonthToDate`.** Today always lies strictly inside
`MonthToDate now`, and its end is tomorrow (no future transactions included). -/
theorem monthToDate_contains (now : CalDate) (hv : now.valid) :
    let w := monthToDate now
    w.since.valid ∧ w.until_.valid ∧ w.since.le now ∧ now.lt w.until_ ∧
    daysBetween now w.until_ = 1 := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨huv, huo⟩ := nextDay_valid_and_ordinal now ⟨hy, hm1, hm2, hd1, hd2⟩
  have hdb := daysInMonth_bounds now.year now.month
  refine ⟨?_, huv, ?_, ?_, ?_⟩
  · unfold monthToDate monthStart CalDate.valid; simp only; omega
  · unfold monthToDate monthStart
    by_cases h1 : now.day = 1
    · right; cases now; simp_all
    · left; simp [CalDate.lt]; omega
  · unfold monthToDate; simp only
    rw [toOrdinal_lt_iff now (nextDay now) ⟨hy, hm1, hm2, hd1, hd2⟩ huv]; omega
  · unfold monthToDate daysBetween; simp only; omega

/-- **`PriorMonth` and `MonthToDate` partition cleanly with no gap and no overlap.** -/
theorem priorMonth_adjacent_to_monthToDate (now : CalDate) (hy : 2 ≤ now.year) (hv : now.valid) :
    (priorMonth now).until_ = (monthToDate now).since ∧
    (priorMonth now).since.valid ∧
    (priorMonth now).since.lt (priorMonth now).until_ := by
  obtain ⟨_, hm1, hm2, _, _⟩ := hv
  have hms : (monthStart now).valid := by
    have hdb := daysInMonth_bounds now.year now.month
    unfold monthStart CalDate.valid; simp only; omega
  obtain ⟨hpv, _⟩ := addMonthsClamped_valid (monthStart now) (-1) hms
  refine ⟨rfl, hpv, ?_⟩
  unfold priorMonth addMonthsClamped monthStart monthIndex fromMonthIndex CalDate.lt
  simp only
  by_cases h1 : now.month = 1
  · left; omega
  · right; constructor <;> omega

/-- **`Months` boundary identities.** `Months now n` for `n ≤ 1` equals `MonthToDate now`, and
`Months now 2` spans exactly from `PriorMonth.since` to `MonthToDate.until`. -/
theorem monthsWindow_identities (now : CalDate) (hv : now.valid) :
    (∀ n : Int, n ≤ 1 → monthsWindow now n = monthToDate now) ∧
    (monthsWindow now 2).since = (priorMonth now).since ∧
    (monthsWindow now 2).until_ = (monthToDate now).until_ := by
  have hms : (monthStart now).valid := by
    obtain ⟨hy, hm1, hm2, _, _⟩ := hv
    have hdb := daysInMonth_bounds now.year now.month
    unfold monthStart CalDate.valid; simp only; omega
  refine ⟨?_, ?_, rfl⟩
  · intro n hn
    unfold monthsWindow monthToDate
    by_cases hlt : n < 1
    · simp only [hlt, ↓reduceIte]
      have h0 : -((1 : Int) - 1) = 0 := by omega
      rw [h0, addMonthsClamped_zero _ hms]
    · have heq : n = 1 := by omega
      subst heq
      simp only [hlt, ↓reduceIte]
      have h0 : -((1 : Int) - 1) = 0 := by omega
      rw [h0, addMonthsClamped_zero _ hms]
  · unfold monthsWindow priorMonth
    have hnot : ¬((2 : Int) < 1) := by omega
    simp only [hnot, ↓reduceIte]
    have h1 : -((2 : Int) - 1) = -1 := by omega
    rw [h1]

/-! ### Dashboard period resolutions (`period.Truncate`, `period.Step`, `period.Range`) -/

/-- Time-resolution control. Mirrors `period.Resolution`. -/
inductive Resolution where
  | week
  | month
  | quarter
  | year
  deriving DecidableEq, Repr

/-- Snap `d` to the start of its unit for resolution `r`. Mirrors `period.Truncate`. -/
def periodTruncate (r : Resolution) (d : CalDate) (ws : Nat) : CalDate :=
  match r with
  | .week => weekStart d ws
  | .month => ⟨d.year, d.month, 1⟩
  | .quarter => ⟨d.year, ((d.month - 1) / 3) * 3 + 1, 1⟩
  | .year => ⟨d.year, 1, 1⟩

/-- Move a unit-boundary anchor `d` by `delta` whole units of `r`. Mirrors `period.Step`. -/
def periodStep (r : Resolution) (d : CalDate) (delta : Int) : CalDate :=
  match r with
  | .week =>
    if 0 ≤ delta then addDays (7 * delta.toNat) d
    else subDays (7 * (-delta).toNat) d
  | .month => addMonthsClamped d delta
  | .quarter => addMonthsClamped d (3 * delta)
  | .year => addMonthsClamped d (12 * delta)

/-- Half-open reporting range `[start, finish)` covering from `fromDate`'s unit through
`toDate`'s unit (clamping `toDate < fromDate` to a single unit). Mirrors `period.Range`. -/
def periodRange (r : Resolution) (fromDate toDate : CalDate) (ws : Nat) : CalDate × CalDate :=
  let s := periodTruncate r fromDate ws
  let t0 := periodTruncate r toDate ws
  let t := if t0.ltBool s then s else t0
  (s, periodStep r t 1)

/-- **Every day belongs to exactly one period across all four resolutions (ADR 0002 Rule 8).**
For any resolution `r ∈ {week, month, quarter, year}`, valid date `d` (`d.year ≥ 10`), and
`ws < 7`:
1. Containment: `start ≤ d < finish`, with both endpoints valid.
2. Tiling: `periodTruncate r finish ws = finish` (next period opens at `finish`, no gap/overlap).
3. Uniqueness: every valid day `x` in `[start, finish)` truncates to the exact same `start`. -/
theorem period_partition (r : Resolution) (d : CalDate) (ws : Nat) (hws : ws < 7)
    (hy : 10 ≤ d.year) (hv : d.valid) :
    let s := periodTruncate r d ws
    let e := periodStep r s 1
    s.valid ∧ e.valid ∧ s.le d ∧ d.lt e ∧
    periodTruncate r e ws = e ∧
    ∀ x : CalDate, 10 ≤ x.year → x.valid → s.le x → x.lt e → periodTruncate r x ws = s := by
  cases r with
  | week =>
    have hw := weekStart_partition d ws hws hy hv
    obtain ⟨hsv, hev, _, hlo, hhi, hde, htile, huniq⟩ := hw
    have hstep : periodStep .week (weekStart d ws) 1 = addDays 7 (weekStart d ws) := by
      simp [periodStep]
    simp only [periodTruncate, hstep]
    refine ⟨hsv, hev, ?_, ?_, htile, ?_⟩
    · by_cases heq : toOrdinal (weekStart d ws) = toOrdinal d
      · right; exact toOrdinal_inj _ _ hsv hv heq
      · left; rw [toOrdinal_lt_iff _ _ hsv hv]
        unfold daysBetween at hlo; omega
    · rw [toOrdinal_lt_iff _ _ hv hev]
      unfold daysBetween at hhi hde; omega
    · intro x hxy hxv hx1 hx2
      apply huniq x hxy hxv
      · unfold daysBetween
        rcases hx1 with hlt | rfl
        · have := (toOrdinal_lt_iff _ _ hsv hxv).mp hlt; omega
        · omega
      · unfold daysBetween
        have hlt := (toOrdinal_lt_iff _ _ hxv hev).mp hx2
        unfold daysBetween at hde; omega
  | month =>
    obtain ⟨_, hm1, hm2, hd1, hd2⟩ := hv
    have hdb := daysInMonth_bounds d.year d.month
    have hsv : (⟨d.year, d.month, 1⟩ : CalDate).valid := by unfold CalDate.valid; simp only; omega
    obtain ⟨hev, _⟩ := addMonthsClamped_valid ⟨d.year, d.month, 1⟩ 1 hsv
    have he_eq : addMonthsClamped ⟨d.year, d.month, 1⟩ 1 =
        ⟨(nextMonth d.year d.month).1, (nextMonth d.year d.month).2, 1⟩ := by
      unfold addMonthsClamped monthIndex fromMonthIndex nextMonth
      dsimp only
      have h1 : ∀ y m, min 1 (daysInMonth y m) = 1 := fun y m => by have := daysInMonth_bounds y m; omega
      by_cases hm12 : d.month ≥ 12
      · simp only [hm12, ↓reduceIte, h1, CalDate.mk.injEq, and_true]
        exact ⟨by omega, by omega⟩
      · simp only [hm12, ↓reduceIte, h1, CalDate.mk.injEq, and_true]
        exact ⟨by omega, by omega⟩
    simp only [periodTruncate, periodStep, he_eq]
    obtain ⟨⟨hny, hnm1, hnm2⟩, hngt⟩ := nextMonth_gt d.year d.month (by omega) hm1 hm2
    refine ⟨hsv, by rw [← he_eq]; exact hev, ?_, ?_, trivial, ?_⟩
    · by_cases h1 : d.day = 1
      · right; cases d; simp_all
      · left; simp [CalDate.lt]; omega
    · unfold CalDate.lt; simp only
      rcases hngt with hylt | ⟨hyeq, hmlt⟩
      · exact Or.inl hylt
      · exact Or.inr ⟨hyeq, Or.inl hmlt⟩
    · intro x _ hxv hx1 hx2
      obtain ⟨_, hxm1, hxm2, _, _⟩ := hxv
      unfold CalDate.le at hx1
      unfold CalDate.lt at hx1 hx2
      unfold nextMonth at hx2
      simp only [CalDate.mk.injEq, and_true]
      by_cases hm12 : d.month ≥ 12
      · simp only [hm12, ↓reduceIte] at hx2
        rcases hx1 with h1 | h1
        · simp only at h1 hx2; exact ⟨by omega, by omega⟩
        · cases h1; exact ⟨rfl, rfl⟩
      · simp only [hm12, ↓reduceIte] at hx2
        rcases hx1 with h1 | h1
        · simp only at h1 hx2; exact ⟨by omega, by omega⟩
        · cases h1; exact ⟨rfl, rfl⟩
  | quarter =>
    obtain ⟨_, hm1, hm2, hd1, hd2⟩ := hv
    have hqcases : (d.month - 1) / 3 = 0 ∨ (d.month - 1) / 3 = 1 ∨
        (d.month - 1) / 3 = 2 ∨ (d.month - 1) / 3 = 3 := by omega
    have hdb := daysInMonth_bounds d.year (((d.month - 1) / 3) * 3 + 1)
    have hsv : (⟨d.year, ((d.month - 1) / 3) * 3 + 1, 1⟩ : CalDate).valid := by
      unfold CalDate.valid; simp only; omega
    obtain ⟨hev, _⟩ := addMonthsClamped_valid ⟨d.year, ((d.month - 1) / 3) * 3 + 1, 1⟩ 3 hsv
    have hstep_val : addMonthsClamped ⟨d.year, ((d.month - 1) / 3) * 3 + 1, 1⟩ (3 * 1) =
        if (d.month - 1) / 3 = 3 then ⟨d.year + 1, 1, 1⟩
        else ⟨d.year, ((d.month - 1) / 3) * 3 + 4, 1⟩ := by
      unfold addMonthsClamped monthIndex fromMonthIndex
      dsimp only
      have h1 : ∀ y m, min 1 (daysInMonth y m) = 1 := fun y m => by have := daysInMonth_bounds y m; omega
      rw [h1]
      rcases hqcases with hq | hq | hq | hq <;>
        (simp [hq]; exact ⟨by omega, by omega⟩)
    simp only [periodTruncate, periodStep, hstep_val]
    refine ⟨hsv, ?_, ?_, ?_, ?_, ?_⟩
    · rw [← hstep_val]; simpa using hev
    · by_cases heq : d.month = ((d.month - 1) / 3) * 3 + 1 ∧ d.day = 1
      · right; cases d; simp only [CalDate.mk.injEq, true_and] at heq ⊢; exact ⟨by omega, heq.2.symm⟩
      · left; simp [CalDate.lt]; omega
    · split
      · simp [CalDate.lt]
      · simp [CalDate.lt]; omega
    · split
      · simp
      · simp only [CalDate.mk.injEq, true_and, and_true]; omega
    · intro x _ hxv hx1 hx2
      obtain ⟨_, hxm1, hxm2, _, _⟩ := hxv
      unfold CalDate.le at hx1
      unfold CalDate.lt at hx1 hx2
      simp only [CalDate.mk.injEq, and_true]
      split at hx2
      · rcases hx1 with h1 | h1
        · simp only at h1 hx2; exact ⟨by omega, by omega⟩
        · cases h1; simp only; exact ⟨trivial, by omega⟩
      · rcases hx1 with h1 | h1
        · simp only at h1 hx2; exact ⟨by omega, by omega⟩
        · cases h1; simp only; exact ⟨trivial, by omega⟩
  | year =>
    obtain ⟨_, hm1, hm2, hd1, hd2⟩ := hv
    have hsv : (⟨d.year, 1, 1⟩ : CalDate).valid := by unfold CalDate.valid daysInMonth; simp only; omega
    have hstep_val : addMonthsClamped ⟨d.year, 1, 1⟩ (12 * 1) = ⟨d.year + 1, 1, 1⟩ := by
      unfold addMonthsClamped monthIndex fromMonthIndex
      dsimp only
      have h1 : ∀ y m, min 1 (daysInMonth y m) = 1 := fun y m => by have := daysInMonth_bounds y m; omega
      rw [h1]
      simp only [CalDate.mk.injEq, and_true]
      exact ⟨by omega, by omega⟩
    simp only [periodTruncate, periodStep, hstep_val]
    refine ⟨hsv, ?_, ?_, ?_, trivial, ?_⟩
    · unfold CalDate.valid daysInMonth; simp only; omega
    · by_cases heq : d.month = 1 ∧ d.day = 1
      · right; cases d; simp only at heq ⊢; rw [heq.1, heq.2]
      · left; simp [CalDate.lt]; omega
    · simp [CalDate.lt]
    · intro x _ hxv hx1 hx2
      obtain ⟨_, hxm1, hxm2, _, _⟩ := hxv
      unfold CalDate.le at hx1
      unfold CalDate.lt at hx1 hx2
      simp only [CalDate.mk.injEq, and_true]
      rcases hx1 with h1 | h1
      · simp only at h1 hx2; omega
      · cases h1; rfl

end CashFlux.NetWorthChange
