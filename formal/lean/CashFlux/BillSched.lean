/-
SPDX-License-Identifier: MIT

Calendar recurrence stepping, month-end clamping, payday scheduling, and daily balance projection
conservation.
Go: internal/billsched (Paydays, IncomePerPayday, Project, simulate, clampDay) and
domain.CadenceSemimonthly.Next.
-/
import CashFlux.Rounding

namespace CashFlux.BillSched

/-! ### Gregorian calendar and month-end clamping -/

/-- Exact Gregorian leap-year rule: divisible by 400, or divisible by 4 and not by 100. -/
def isLeapYear (year : Nat) : Bool :=
  if year % 400 = 0 then true
  else if year % 100 = 0 then false
  else decide (year % 4 = 0)

/-- Number of calendar days in `(year, month)` for `1 ≤ month ≤ 12`. -/
def daysInMonth (year month : Nat) : Nat :=
  if month = 2 then
    if isLeapYear year then 29 else 28
  else if month = 4 ∨ month = 6 ∨ month = 9 ∨ month = 11 then 30
  else 31

/-- Every month has between 28 and 31 days. -/
theorem daysInMonth_bounds (year month : Nat) :
    28 ≤ daysInMonth year month ∧ daysInMonth year month ≤ 31 := by
  unfold daysInMonth
  by_cases h2 : month = 2
  · rw [ite_eq_left h2]
    by_cases hl : isLeapYear year = true
    · rw [ite_eq_left hl]; omega
    · rw [ite_eq_right hl]; omega
  · rw [ite_eq_right h2]
    by_cases h30 : month = 4 ∨ month = 6 ∨ month = 9 ∨ month = 11
    · rw [ite_eq_left h30]; omega
    · rw [ite_eq_right h30]; omega

/-- February has 29 days in a leap year. -/
theorem daysInMonth_feb_leap (year : Nat) (h : isLeapYear year = true) :
    daysInMonth year 2 = 29 := by
  unfold daysInMonth
  rw [ite_eq_left (rfl : (2 : Nat) = 2), ite_eq_left h]

/-- February has 28 days in a common year. -/
theorem daysInMonth_feb_common (year : Nat) (h : isLeapYear year = false) :
    daysInMonth year 2 = 28 := by
  unfold daysInMonth
  have hne : ¬ (isLeapYear year = true) := by
    intro c
    rw [h] at c
    cases c
  rw [ite_eq_left (rfl : (2 : Nat) = 2), ite_eq_right hne]

/-- A calendar date `(year, month, day)`. -/
structure CalDate where
  year : Nat
  month : Nat
  day : Nat
  deriving Repr, DecidableEq

/-- Validity predicate: `1 ≤ month ≤ 12` and `1 ≤ day ≤ daysInMonth year month`. -/
def CalDate.Valid (d : CalDate) : Prop :=
  1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ daysInMonth d.year d.month

/-- Clamps a requested day of month into `[1, daysInMonth year month]`.
Matches `clampDay` in `internal/billsched/billsched.go`. -/
def clampDayNum (year month day : Nat) : Nat :=
  max 1 (min day (daysInMonth year month))

/-- Builds a clamped calendar date in `(year, month)`. -/
def clampDate (year month day : Nat) : CalDate :=
  ⟨year, month, clampDayNum year month day⟩

/-- **Month-end clamping validity.** For every year, month, and requested day, the clamped day
satisfies `1 ≤ day ≤ daysInMonth year month`. -/
theorem clampDayNum_valid (year month day : Nat) :
    1 ≤ clampDayNum year month day ∧ clampDayNum year month day ≤ daysInMonth year month := by
  have ⟨hlo, _⟩ := daysInMonth_bounds year month
  unfold clampDayNum
  omega

/-- Any valid month with any requested day clamps to a valid calendar date. -/
theorem clampDate_valid (year month day : Nat) (hm1 : 1 ≤ month) (hm2 : month ≤ 12) :
    (clampDate year month day).Valid := by
  have ⟨h1, h2⟩ := clampDayNum_valid year month day
  exact ⟨hm1, hm2, h1, h2⟩

/-- **Leap-year February 29 clamping.** Clamping day 29, 30, or 31 in February yields Feb 29 in a
leap year and Feb 28 in a common year. -/
theorem clampDayNum_feb_end (year day : Nat) (hday : 29 ≤ day) :
    (isLeapYear year = true → clampDayNum year 2 day = 29) ∧
    (isLeapYear year = false → clampDayNum year 2 day = 28) := by
  constructor
  · intro hl
    unfold clampDayNum
    rw [daysInMonth_feb_leap year hl]
    omega
  · intro hc
    unfold clampDayNum
    rw [daysInMonth_feb_common year hc]
    omega

/-- **No anchor drift across short months and century boundaries.** Anchor day 31 produces
Jan 31 → Feb 29 → Mar 31 in leap year 2024, Jan 31 → Feb 28 → Mar 31 in common year 2026,
Feb 28 in century common year 2100, and Feb 29 in 400-year leap year 2000. -/
theorem jan31_feb_mar31_no_drift :
    [clampDate 2024 1 31, clampDate 2024 2 31, clampDate 2024 3 31] =
      [⟨2024, 1, 31⟩, ⟨2024, 2, 29⟩, ⟨2024, 3, 31⟩] ∧
    [clampDate 2026 1 31, clampDate 2026 2 31, clampDate 2026 3 31] =
      [⟨2026, 1, 31⟩, ⟨2026, 2, 28⟩, ⟨2026, 3, 31⟩] ∧
    clampDate 2100 2 31 = ⟨2100, 2, 28⟩ ∧
    clampDate 2000 2 31 = ⟨2000, 2, 29⟩ := by
  decide

/-! ### Strict chronological order -/

/-- Lexicographic strict chronological order on calendar dates: `a` is strictly before `b`. -/
def CalDate.Lt (a b : CalDate) : Prop :=
  a.year < b.year ∨
    (a.year = b.year ∧ (a.month < b.month ∨ (a.month = b.month ∧ a.day < b.day)))

/-- Decidable boolean strict order on calendar dates. -/
def CalDate.lt (a b : CalDate) : Bool :=
  if a.year < b.year then true
  else if a.year > b.year then false
  else if a.month < b.month then true
  else if a.month > b.month then false
  else decide (a.day < b.day)

/-- Inclusive chronological order (`a ≤ b`). -/
def CalDate.le (a b : CalDate) : Bool := !b.lt a

/-- Whether date `d` lies in the inclusive window `[fromD, endD]`. -/
def inWindow (fromD endD d : CalDate) : Bool :=
  fromD.le d && d.le endD

theorem CalDate.lt_iff (a b : CalDate) : a.lt b = true ↔ a.Lt b := by
  unfold CalDate.lt CalDate.Lt
  by_cases h1 : a.year < b.year
  · rw [ite_eq_left h1]
    exact ⟨fun _ => Or.inl h1, fun _ => rfl⟩
  · rw [ite_eq_right h1]
    by_cases h2 : a.year > b.year
    · rw [ite_eq_left h2]
      constructor
      · intro h; cases h
      · intro h; rcases h with h | ⟨heq, _⟩ <;> omega
    · rw [ite_eq_right h2]
      have hy : a.year = b.year := by omega
      by_cases h3 : a.month < b.month
      · rw [ite_eq_left h3]
        exact ⟨fun _ => Or.inr ⟨hy, Or.inl h3⟩, fun _ => rfl⟩
      · rw [ite_eq_right h3]
        by_cases h4 : a.month > b.month
        · rw [ite_eq_left h4]
          constructor
          · intro h; cases h
          · intro h; rcases h with h | ⟨_, h | ⟨hm, _⟩⟩ <;> omega
        · rw [ite_eq_right h4]
          have hm : a.month = b.month := by omega
          simp only [decide_eq_true_eq]
          constructor
          · intro hd; exact Or.inr ⟨hy, Or.inr ⟨hm, hd⟩⟩
          · intro h; rcases h with h | ⟨_, h | ⟨_, hd⟩⟩ <;> omega

theorem CalDate.Lt_irrefl (a : CalDate) : ¬ a.Lt a := by
  intro h
  unfold CalDate.Lt at h
  rcases h with h | ⟨_, h | ⟨_, h⟩⟩ <;> omega

theorem CalDate.Lt_trans {a b c : CalDate} (hab : a.Lt b) (hbc : b.Lt c) : a.Lt c := by
  unfold CalDate.Lt at *
  by_cases hy : a.year < c.year
  · exact Or.inl hy
  · have hya : a.year = c.year := by
      rcases hab with h1 | ⟨h1, _⟩ <;> rcases hbc with h2 | ⟨h2, _⟩ <;> omega
    have hyb : a.year = b.year ∧ b.year = c.year := by
      rcases hab with h1 | ⟨h1, _⟩ <;> rcases hbc with h2 | ⟨h2, _⟩ <;> omega
    have hmab : a.month < b.month ∨ (a.month = b.month ∧ a.day < b.day) := by
      rcases hab with h1 | ⟨_, h1⟩
      · omega
      · exact h1
    have hmbc : b.month < c.month ∨ (b.month = c.month ∧ b.day < c.day) := by
      rcases hbc with h2 | ⟨_, h2⟩
      · omega
      · exact h2
    refine Or.inr ⟨hya, ?_⟩
    by_cases hm : a.month < c.month
    · exact Or.inl hm
    · have hma : a.month = c.month := by
        rcases hmab with h1 | ⟨h1, _⟩ <;> rcases hmbc with h2 | ⟨h2, _⟩ <;> omega
      have hmb : a.month = b.month ∧ b.month = c.month := by
        rcases hmab with h1 | ⟨h1, _⟩ <;> rcases hmbc with h2 | ⟨h2, _⟩ <;> omega
      have hdab : a.day < b.day := by
        rcases hmab with h1 | ⟨_, h1⟩
        · omega
        · exact h1
      have hdbc : b.day < c.day := by
        rcases hmbc with h2 | ⟨_, h2⟩
        · omega
        · exact h2
      exact Or.inr ⟨hma, by omega⟩

/-- A list of dates is strictly increasing (no duplicates and no backward steps). -/
def StrictlyIncreasing : List CalDate → Prop
  | [] => True
  | [_] => True
  | a :: b :: rest => a.Lt b ∧ StrictlyIncreasing (b :: rest)

theorem strictlyIncreasing_head_lt_mem (rest : List CalDate) :
    ∀ (a : CalDate), StrictlyIncreasing (a :: rest) → ∀ x ∈ rest, a.Lt x := by
  induction rest with
  | nil => intro _ _ _ hx; cases hx
  | cons b tail ih =>
    intro a ⟨hab, htail⟩ x hx
    rcases List.mem_cons.mp hx with rfl | hmem
    · exact hab
    · exact CalDate.Lt_trans hab (ih b htail x hmem)

theorem strictlyIncreasing_cons_of_lt (a : CalDate) (ds : List CalDate)
    (hlt : ∀ x ∈ ds, a.Lt x) (hds : StrictlyIncreasing ds) :
    StrictlyIncreasing (a :: ds) := by
  cases ds with
  | nil => trivial
  | cons b _ => exact ⟨hlt b List.mem_cons_self, hds⟩

/-- **No duplicate occurrence dates.** Any strictly increasing schedule has no duplicate dates. -/
theorem strictlyIncreasing_nodup (ds : List CalDate) (h : StrictlyIncreasing ds) : ds.Nodup := by
  induction ds with
  | nil => simp
  | cons a rest ih =>
    refine List.nodup_cons.mpr ⟨?_, ?_⟩
    · intro hmem
      exact CalDate.Lt_irrefl a (strictlyIncreasing_head_lt_mem rest a h a hmem)
    · cases rest with
      | nil => simp
      | cons _ _ => exact ih h.2

/-- Keeps only dates falling inside the inclusive window `[fromD, endD]`. -/
def keepInWindow (fromD endD : CalDate) : List CalDate → List CalDate
  | [] => []
  | d :: rest =>
    if inWindow fromD endD d then d :: keepInWindow fromD endD rest
    else keepInWindow fromD endD rest

theorem mem_keepInWindow (fromD endD : CalDate) (ds : List CalDate) (x : CalDate) :
    x ∈ keepInWindow fromD endD ds → x ∈ ds ∧ inWindow fromD endD x = true := by
  induction ds with
  | nil => intro h; cases h
  | cons d rest ih =>
    intro h
    unfold keepInWindow at h
    by_cases hw : inWindow fromD endD d = true
    · rw [ite_eq_left hw] at h
      rcases List.mem_cons.mp h with rfl | hrest
      · exact ⟨List.mem_cons_self, hw⟩
      · have ⟨hm, hin⟩ := ih hrest
        exact ⟨List.mem_cons_of_mem d hm, hin⟩
    · rw [ite_eq_right hw] at h
      have ⟨hm, hin⟩ := ih h
      exact ⟨List.mem_cons_of_mem d hm, hin⟩

theorem strictlyIncreasing_keepInWindow (fromD endD : CalDate) (ds : List CalDate)
    (h : StrictlyIncreasing ds) : StrictlyIncreasing (keepInWindow fromD endD ds) := by
  induction ds with
  | nil => trivial
  | cons d rest ih =>
    have hrest : StrictlyIncreasing rest := by
      cases rest with
      | nil => trivial
      | cons _ _ => exact h.2
    have hih := ih hrest
    unfold keepInWindow
    by_cases hw : inWindow fromD endD d = true
    · rw [ite_eq_left hw]
      refine strictlyIncreasing_cons_of_lt d (keepInWindow fromD endD rest) ?_ hih
      intro x hx
      exact strictlyIncreasing_head_lt_mem rest d h x (mem_keepInWindow fromD endD rest x hx).1
    · rw [ite_eq_right hw]
      exact hih

/-! ### Exact day stepping (weekly, biweekly, and horizon bounds) -/

/-- Advances a valid calendar date by exactly one calendar day. -/
def nextDay (d : CalDate) : CalDate :=
  if d.day < daysInMonth d.year d.month then
    ⟨d.year, d.month, d.day + 1⟩
  else if d.month < 12 then
    ⟨d.year, d.month + 1, 1⟩
  else
    ⟨d.year + 1, 1, 1⟩

/-- Advances a calendar date by `n` calendar days. -/
def addDays : Nat → CalDate → CalDate
  | 0, d => d
  | n + 1, d => addDays n (nextDay d)

theorem nextDay_valid (d : CalDate) (hv : d.Valid) : (nextDay d).Valid := by
  rcases hv with ⟨hm1, hm2, _, _⟩
  unfold nextDay CalDate.Valid
  by_cases hd : d.day < daysInMonth d.year d.month
  · rw [ite_eq_left hd]
    dsimp only
    exact ⟨hm1, hm2, by omega, by omega⟩
  · rw [ite_eq_right hd]
    by_cases hm : d.month < 12
    · rw [ite_eq_left hm]
      dsimp only
      have ⟨hlo, _⟩ := daysInMonth_bounds d.year (d.month + 1)
      exact ⟨by omega, by omega, by omega, by omega⟩
    · rw [ite_eq_right hm]
      dsimp only
      have ⟨hlo, _⟩ := daysInMonth_bounds (d.year + 1) 1
      exact ⟨by omega, by omega, by omega, by omega⟩

theorem nextDay_gt (d : CalDate) : d.Lt (nextDay d) := by
  unfold nextDay CalDate.Lt
  by_cases hd : d.day < daysInMonth d.year d.month
  · rw [ite_eq_left hd]
    exact Or.inr ⟨rfl, Or.inr ⟨rfl, Nat.lt_succ_self d.day⟩⟩
  · rw [ite_eq_right hd]
    by_cases hm : d.month < 12
    · rw [ite_eq_left hm]
      exact Or.inr ⟨rfl, Or.inl (Nat.lt_succ_self d.month)⟩
    · rw [ite_eq_right hm]
      exact Or.inl (Nat.lt_succ_self d.year)

theorem addDays_valid (n : Nat) : ∀ d : CalDate, d.Valid → (addDays n d).Valid := by
  induction n with
  | zero => intro _ hv; exact hv
  | succ _ ih => intro d hv; exact ih (nextDay d) (nextDay_valid d hv)

theorem addDays_gt : ∀ (n : Nat), 0 < n → ∀ d : CalDate, d.Lt (addDays n d)
  | 0, hn, _ => by omega
  | 1, _, d => nextDay_gt d
  | k + 2, _, d => CalDate.Lt_trans (nextDay_gt d) (addDays_gt (k + 1) (by omega) (nextDay d))

/-- Generates `count` consecutive dates spaced by `step` days (weekly = 7, biweekly = 14). -/
def fixedCadence (step : Nat) : Nat → CalDate → List CalDate
  | 0, _ => []
  | n + 1, cur => cur :: fixedCadence step n (addDays step cur)

theorem fixedCadence_length (step n : Nat) : ∀ cur, (fixedCadence step n cur).length = n := by
  induction n with
  | zero => intro _; rfl
  | succ _ ih => intro cur; simp only [fixedCadence, List.length_cons, ih]

theorem fixedCadence_valid (step n : Nat) :
    ∀ cur, cur.Valid → ∀ d ∈ fixedCadence step n cur, d.Valid := by
  induction n with
  | zero => intro _ _ _ hd; cases hd
  | succ _ ih =>
    intro cur hv d hd
    rcases List.mem_cons.mp hd with rfl | hrest
    · exact hv
    · exact ih (addDays step cur) (addDays_valid step cur hv) d hrest

/-- **Fixed-day cadences (weekly, biweekly) are strictly increasing.** -/
theorem fixedCadence_strictlyIncreasing (step : Nat) (hs : 0 < step) (n : Nat) :
    ∀ cur, StrictlyIncreasing (fixedCadence step n cur) := by
  induction n with
  | zero => intro _; trivial
  | succ k ih =>
    intro cur
    cases k with
    | zero => trivial
    | succ _ => exact ⟨addDays_gt step hs cur, ih (addDays step cur)⟩

/-- Exact Gregorian civil day number (days since 0000-03-01, pure `Nat` arithmetic for `year ≥ 1`). -/
def toDayNum (d : CalDate) : Nat :=
  let y := if d.month ≤ 2 then d.year - 1 else d.year
  let m := if d.month ≤ 2 then d.month + 9 else d.month - 3
  let era := y / 400
  let yoe := y - era * 400
  let doy := (153 * m + 2) / 5 + (d.day - 1)
  let doe := yoe * 365 + yoe / 4 - yoe / 100 + doy
  era * 146097 + doe

/-- Non-negative offset in `[0, step - 1]` from `fromD` to the first occurrence on or after `fromD`
on a fixed `step`-day cadence anchored at `anchor`. -/
def fixedOffset (step : Nat) (anchor fromD : CalDate) : Nat :=
  let a := toDayNum anchor
  let f := toDayNum fromD
  if f ≤ a then
    (a - f) % step
  else
    let rem := (f - a) % step
    if rem = 0 then 0 else step - rem

theorem fixedOffset_lt (step : Nat) (hs : 0 < step) (anchor fromD : CalDate) :
    fixedOffset step anchor fromD < step := by
  dsimp only [fixedOffset]
  by_cases hle : toDayNum fromD ≤ toDayNum anchor
  · rw [ite_eq_left hle]
    exact Nat.mod_lt _ hs
  · rw [ite_eq_right hle]
    have hmod := Nat.mod_lt (toDayNum fromD - toDayNum anchor) hs
    by_cases hz : (toDayNum fromD - toDayNum anchor) % step = 0
    · rw [ite_eq_left hz]; exact hs
    · rw [ite_eq_right hz]; omega

/-- Fixed-interval paydays in `[fromD, fromD + horizonDays]`, matching `stepDays` in `billsched`. -/
def fixedPaydays (step : Nat) (anchor fromD : CalDate) (horizonDays : Nat) : List CalDate :=
  if horizonDays = 0 ∨ step = 0 then []
  else
    let offset := fixedOffset step anchor fromD
    if offset > horizonDays then []
    else
      let count := (horizonDays - offset) / step + 1
      fixedCadence step count (addDays offset fromD)

theorem fixedPaydays_strictlyIncreasing (step : Nat) (anchor fromD : CalDate) (horizonDays : Nat) :
    StrictlyIncreasing (fixedPaydays step anchor fromD horizonDays) := by
  dsimp only [fixedPaydays]
  by_cases hzero : horizonDays = 0 ∨ step = 0
  · rw [ite_eq_left hzero]; trivial
  · rw [ite_eq_right hzero]
    by_cases hgt : fixedOffset step anchor fromD > horizonDays
    · rw [ite_eq_left hgt]; trivial
    · rw [ite_eq_right hgt]
      exact fixedCadence_strictlyIncreasing step (by omega) _ _

theorem fixedPaydays_valid (step : Nat) (anchor fromD : CalDate) (horizonDays : Nat)
    (hv : fromD.Valid) :
    ∀ d ∈ fixedPaydays step anchor fromD horizonDays, d.Valid := by
  dsimp only [fixedPaydays]
  by_cases hzero : horizonDays = 0 ∨ step = 0
  · rw [ite_eq_left hzero]; intro _ hd; cases hd
  · rw [ite_eq_right hzero]
    by_cases hgt : fixedOffset step anchor fromD > horizonDays
    · rw [ite_eq_left hgt]; intro _ hd; cases hd
    · rw [ite_eq_right hgt]
      exact fixedCadence_valid step _ (addDays (fixedOffset step anchor fromD) fromD)
        (addDays_valid (fixedOffset step anchor fromD) fromD hv)

/-! ### Month-based cadences (monthly, quarterly, semiannual, annual) -/

/-- Advances `(year, month)` (with `1 ≤ month ≤ 12`) by `delta` calendar months. -/
def addMonthsYM (year month delta : Nat) : Nat × Nat :=
  let total := (month - 1) + delta
  (year + total / 12, total % 12 + 1)

theorem addMonthsYM_valid (year month delta : Nat) :
    1 ≤ (addMonthsYM year month delta).2 ∧ (addMonthsYM year month delta).2 ≤ 12 := by
  dsimp only [addMonthsYM]
  omega

theorem addMonthsYM_lt (year month delta d1 d2 : Nat)
    (hm1 : 1 ≤ month) (hm2 : month ≤ 12) (hd : 0 < delta) :
    (⟨year, month, d1⟩ : CalDate).Lt
      ⟨(addMonthsYM year month delta).1, (addMonthsYM year month delta).2, d2⟩ := by
  dsimp only [addMonthsYM, CalDate.Lt]
  by_cases hwrap : (month - 1) + delta < 12
  · exact Or.inr ⟨by omega, Or.inl (by omega)⟩
  · exact Or.inl (by omega)

/-- Generates `count` occurrences spaced by `stepMonths` months (1 = monthly, 3 = quarterly,
6 = semiannual, 12 = annual), anchoring each month to `anchorDay` and clamping to month length. -/
def monthCadence (stepMonths anchorDay : Nat) : Nat → Nat → Nat → List CalDate
  | 0, _, _ => []
  | n + 1, y, m =>
    let ym := addMonthsYM y m stepMonths
    clampDate y m anchorDay :: monthCadence stepMonths anchorDay n ym.1 ym.2

theorem monthCadence_length (stepMonths anchorDay n : Nat) :
    ∀ y m, (monthCadence stepMonths anchorDay n y m).length = n := by
  induction n with
  | zero => intro _ _; rfl
  | succ _ ih => intro y m; simp only [monthCadence, List.length_cons, ih]

theorem monthCadence_valid (stepMonths anchorDay n : Nat) :
    ∀ y m, 1 ≤ m → m ≤ 12 → ∀ d ∈ monthCadence stepMonths anchorDay n y m, d.Valid := by
  induction n with
  | zero => intro _ _ _ _ _ hd; cases hd
  | succ _ ih =>
    intro y m hm1 hm2 d hd
    rcases List.mem_cons.mp hd with rfl | hrest
    · exact clampDate_valid y m anchorDay hm1 hm2
    · have ⟨hm1', hm2'⟩ := addMonthsYM_valid y m stepMonths
      exact ih (addMonthsYM y m stepMonths).1 (addMonthsYM y m stepMonths).2 hm1' hm2' d hrest

/-- **Month-based cadences (monthly, quarterly, annual) are strictly increasing.** -/
theorem monthCadence_strictlyIncreasing (stepMonths anchorDay : Nat) (hs : 0 < stepMonths) (n : Nat) :
    ∀ y m, 1 ≤ m → m ≤ 12 → StrictlyIncreasing (monthCadence stepMonths anchorDay n y m) := by
  induction n with
  | zero => intro _ _ _ _; trivial
  | succ k ih =>
    intro y m hm1 hm2
    cases k with
    | zero => trivial
    | succ _ =>
      have ⟨hm1', hm2'⟩ := addMonthsYM_valid y m stepMonths
      have hlt := addMonthsYM_lt y m stepMonths
        (clampDayNum y m anchorDay)
        (clampDayNum (addMonthsYM y m stepMonths).1 (addMonthsYM y m stepMonths).2 anchorDay)
        hm1 hm2 hs
      exact ⟨hlt, ih (addMonthsYM y m stepMonths).1 (addMonthsYM y m stepMonths).2 hm1' hm2'⟩

/-- Number of calendar months spanned inclusively from `fromD` through `endD`. -/
def monthsSpan (fromD endD : CalDate) : Nat :=
  (endD.year - fromD.year) * 12 + endD.month - fromD.month + 1

/-- Monthly paydays in `[fromD, fromD + horizonDays]`, matching `billsched.Paydays(..., "monthly")`. -/
def monthlyPaydays (anchorDay : Nat) (fromD : CalDate) (horizonDays : Nat) : List CalDate :=
  if horizonDays = 0 then []
  else
    let endD := addDays horizonDays fromD
    keepInWindow fromD endD
      (monthCadence 1 anchorDay (monthsSpan fromD endD) fromD.year fromD.month)

theorem monthlyPaydays_strictlyIncreasing (anchorDay : Nat) (fromD : CalDate) (horizonDays : Nat)
    (hm1 : 1 ≤ fromD.month) (hm2 : fromD.month ≤ 12) :
    StrictlyIncreasing (monthlyPaydays anchorDay fromD horizonDays) := by
  dsimp only [monthlyPaydays]
  by_cases hz : horizonDays = 0
  · rw [ite_eq_left hz]; trivial
  · rw [ite_eq_right hz]
    exact strictlyIncreasing_keepInWindow fromD (addDays horizonDays fromD) _
      (monthCadence_strictlyIncreasing 1 anchorDay (by omega) _ fromD.year fromD.month hm1 hm2)

theorem monthlyPaydays_valid (anchorDay : Nat) (fromD : CalDate) (horizonDays : Nat)
    (hm1 : 1 ≤ fromD.month) (hm2 : fromD.month ≤ 12) :
    ∀ d ∈ monthlyPaydays anchorDay fromD horizonDays, d.Valid := by
  dsimp only [monthlyPaydays]
  by_cases hz : horizonDays = 0
  · rw [ite_eq_left hz]; intro _ hd; cases hd
  · rw [ite_eq_right hz]
    intro d hd
    have hmem := (mem_keepInWindow fromD (addDays horizonDays fromD) _ d hd).1
    exact monthCadence_valid 1 anchorDay _ fromD.year fromD.month hm1 hm2 d hmem

/-! ### Twice-a-month cadences: `billsched` semimonthly pairs and 1st/15th alternation -/

/-- Second day of a semimonthly pair in `billsched.Paydays`: `d1 + 15`, wrapped by `- 28` if
greater than 28 so both paydays stay inside every month. -/
def semimonthlySecondDay (d1 : Nat) : Nat :=
  if d1 + 15 > 28 then d1 + 15 - 28 else d1 + 15

/-- The two chronologically ordered semimonthly paydays in `(year, month)` for anchor day `d1`. -/
def semimonthlyMonthPair (year month d1 : Nat) : CalDate × CalDate :=
  let a := clampDate year month d1
  let b := clampDate year month (semimonthlySecondDay d1)
  if a.day < b.day then (a, b) else (b, a)

theorem semimonthlyMonthPair_ym (year month d1 : Nat) :
    (semimonthlyMonthPair year month d1).1.year = year ∧
    (semimonthlyMonthPair year month d1).1.month = month ∧
    (semimonthlyMonthPair year month d1).2.year = year ∧
    (semimonthlyMonthPair year month d1).2.month = month := by
  dsimp only [semimonthlyMonthPair]
  by_cases hlt : (clampDate year month d1).day < (clampDate year month (semimonthlySecondDay d1)).day
  · rw [ite_eq_left hlt]; exact ⟨rfl, rfl, rfl, rfl⟩
  · rw [ite_eq_right hlt]; exact ⟨rfl, rfl, rfl, rfl⟩

theorem semimonthlyMonthPair_valid (year month d1 : Nat) (hm1 : 1 ≤ month) (hm2 : month ≤ 12) :
    (semimonthlyMonthPair year month d1).1.Valid ∧ (semimonthlyMonthPair year month d1).2.Valid := by
  have ha := clampDate_valid year month d1 hm1 hm2
  have hb := clampDate_valid year month (semimonthlySecondDay d1) hm1 hm2
  dsimp only [semimonthlyMonthPair]
  by_cases hlt : (clampDate year month d1).day < (clampDate year month (semimonthlySecondDay d1)).day
  · rw [ite_eq_left hlt]; exact ⟨ha, hb⟩
  · rw [ite_eq_right hlt]; exact ⟨hb, ha⟩

/-- **Semimonthly pair separation.** For every valid anchor day `1 ≤ d1 ≤ 31` and every valid
month `1 ≤ month ≤ 12`, the two clamped semimonthly paydays in that month are valid and strictly
ordered (`pair.1.Lt pair.2`), so no month collapses to a single payday. -/
theorem semimonthlyMonthPair_strict (year month d1 : Nat)
    (hm1 : 1 ≤ month) (hm2 : month ≤ 12) (hd1 : 1 ≤ d1) (hd2 : d1 ≤ 31) :
    let pair := semimonthlyMonthPair year month d1
    pair.1.Valid ∧ pair.2.Valid ∧ pair.1.Lt pair.2 := by
  have ⟨hdimLo, _⟩ := daysInMonth_bounds year month
  have ⟨hv1, hv2⟩ := semimonthlyMonthPair_valid year month d1 hm1 hm2
  have hne : clampDayNum year month d1 ≠ clampDayNum year month (semimonthlySecondDay d1) := by
    unfold clampDayNum semimonthlySecondDay
    by_cases hgt : d1 + 15 > 28
    · rw [ite_eq_left hgt]; omega
    · rw [ite_eq_right hgt]; omega
  refine ⟨hv1, hv2, ?_⟩
  dsimp only [semimonthlyMonthPair]
  by_cases hlt : (clampDate year month d1).day < (clampDate year month (semimonthlySecondDay d1)).day
  · rw [ite_eq_left hlt]
    exact Or.inr ⟨rfl, Or.inr ⟨rfl, hlt⟩⟩
  · rw [ite_eq_right hlt]
    have hgt' : (clampDate year month (semimonthlySecondDay d1)).day < (clampDate year month d1).day := by
      dsimp only [clampDate] at hlt ⊢
      omega
    exact Or.inr ⟨rfl, Or.inr ⟨rfl, hgt'⟩⟩

/-- Generates `2 * n` semimonthly paydays over `n` consecutive months. -/
def semimonthlyCadence (d1 : Nat) : Nat → Nat → Nat → List CalDate
  | 0, _, _ => []
  | n + 1, y, m =>
    let pair := semimonthlyMonthPair y m d1
    let ym := addMonthsYM y m 1
    pair.1 :: pair.2 :: semimonthlyCadence d1 n ym.1 ym.2

theorem semimonthlyCadence_length (d1 n : Nat) :
    ∀ y m, (semimonthlyCadence d1 n y m).length = 2 * n := by
  induction n with
  | zero => intro _ _; rfl
  | succ _ ih =>
    intro y m
    simp only [semimonthlyCadence, List.length_cons, ih]
    omega

theorem semimonthlyCadence_valid (d1 n : Nat) :
    ∀ y m, 1 ≤ m → m ≤ 12 → ∀ d ∈ semimonthlyCadence d1 n y m, d.Valid := by
  induction n with
  | zero => intro _ _ _ _ _ hd; cases hd
  | succ _ ih =>
    intro y m hm1 hm2 d hd
    have ⟨hv1, hv2⟩ := semimonthlyMonthPair_valid y m d1 hm1 hm2
    rcases List.mem_cons.mp hd with rfl | h1
    · exact hv1
    · rcases List.mem_cons.mp h1 with rfl | hrest
      · exact hv2
      · have ⟨hm1', hm2'⟩ := addMonthsYM_valid y m 1
        exact ih (addMonthsYM y m 1).1 (addMonthsYM y m 1).2 hm1' hm2' d hrest

/-- **Semimonthly cadence is strictly increasing across months and year boundaries.** -/
theorem semimonthlyCadence_strictlyIncreasing (d1 : Nat) (hd1 : 1 ≤ d1) (hd2 : d1 ≤ 31) (n : Nat) :
    ∀ y m, 1 ≤ m → m ≤ 12 → StrictlyIncreasing (semimonthlyCadence d1 n y m) := by
  induction n with
  | zero => intro _ _ _ _; trivial
  | succ k ih =>
    intro y m hm1 hm2
    have ⟨_, _, hpair⟩ := semimonthlyMonthPair_strict y m d1 hm1 hm2 hd1 hd2
    cases k with
    | zero => exact ⟨hpair, trivial⟩
    | succ _ =>
      have ⟨hm1', hm2'⟩ := addMonthsYM_valid y m 1
      have ⟨_, _, hy2, hm2eq⟩ := semimonthlyMonthPair_ym y m d1
      have ⟨hy1', hm1eq', _, _⟩ := semimonthlyMonthPair_ym (addMonthsYM y m 1).1 (addMonthsYM y m 1).2 d1
      have hcross : (semimonthlyMonthPair y m d1).2.Lt
          (semimonthlyMonthPair (addMonthsYM y m 1).1 (addMonthsYM y m 1).2 d1).1 := by
        have hlt := addMonthsYM_lt y m 1
          (semimonthlyMonthPair y m d1).2.day
          (semimonthlyMonthPair (addMonthsYM y m 1).1 (addMonthsYM y m 1).2 d1).1.day
          hm1 hm2 (by omega)
        unfold CalDate.Lt at hlt ⊢
        rw [hy2, hm2eq, hy1', hm1eq']
        exact hlt
      exact ⟨hpair, hcross, ih (addMonthsYM y m 1).1 (addMonthsYM y m 1).2 hm1' hm2'⟩

/-- Semimonthly paydays in `[fromD, fromD + horizonDays]`, matching `billsched.Paydays(..., "semimonthly")`. -/
def semimonthlyPaydays (anchorDay : Nat) (fromD : CalDate) (horizonDays : Nat) : List CalDate :=
  if horizonDays = 0 then []
  else
    let endD := addDays horizonDays fromD
    keepInWindow fromD endD
      (semimonthlyCadence anchorDay (monthsSpan fromD endD) fromD.year fromD.month)

theorem semimonthlyPaydays_strictlyIncreasing (anchorDay : Nat) (fromD : CalDate) (horizonDays : Nat)
    (hm1 : 1 ≤ fromD.month) (hm2 : fromD.month ≤ 12) (hd1 : 1 ≤ anchorDay) (hd2 : anchorDay ≤ 31) :
    StrictlyIncreasing (semimonthlyPaydays anchorDay fromD horizonDays) := by
  dsimp only [semimonthlyPaydays]
  by_cases hz : horizonDays = 0
  · rw [ite_eq_left hz]; trivial
  · rw [ite_eq_right hz]
    exact strictlyIncreasing_keepInWindow fromD (addDays horizonDays fromD) _
      (semimonthlyCadence_strictlyIncreasing anchorDay hd1 hd2 _ fromD.year fromD.month hm1 hm2)

theorem semimonthlyPaydays_valid (anchorDay : Nat) (fromD : CalDate) (horizonDays : Nat)
    (hm1 : 1 ≤ fromD.month) (hm2 : fromD.month ≤ 12) :
    ∀ d ∈ semimonthlyPaydays anchorDay fromD horizonDays, d.Valid := by
  dsimp only [semimonthlyPaydays]
  by_cases hz : horizonDays = 0
  · rw [ite_eq_left hz]; intro _ hd; cases hd
  · rw [ite_eq_right hz]
    intro d hd
    have hmem := (mem_keepInWindow fromD (addDays horizonDays fromD) _ d hd).1
    exact semimonthlyCadence_valid anchorDay _ fromD.year fromD.month hm1 hm2 d hmem

/-- Standard twice-a-month 1st/15th cadence step (matches `domain.CadenceSemimonthly.Next`):
any day before the 15th advances to the 15th of the same month; day 15 or later advances to the
1st of the next month. -/
def nextSemi15 (d : CalDate) : CalDate :=
  if d.day < 15 then
    ⟨d.year, d.month, 15⟩
  else
    let ym := addMonthsYM d.year d.month 1
    ⟨ym.1, ym.2, 1⟩

/-- Generates `count` consecutive dates on the twice-a-month 1st/15th cadence. -/
def semi15Cadence : Nat → CalDate → List CalDate
  | 0, _ => []
  | n + 1, cur => cur :: semi15Cadence n (nextSemi15 cur)

theorem nextSemi15_valid (d : CalDate) (hm1 : 1 ≤ d.month) (hm2 : d.month ≤ 12) :
    (nextSemi15 d).Valid := by
  dsimp only [nextSemi15, CalDate.Valid]
  by_cases hd : d.day < 15
  · rw [ite_eq_left hd]
    dsimp only
    have ⟨hlo, _⟩ := daysInMonth_bounds d.year d.month
    exact ⟨hm1, hm2, by omega, by omega⟩
  · rw [ite_eq_right hd]
    dsimp only
    have ⟨hm1', hm2'⟩ := addMonthsYM_valid d.year d.month 1
    have ⟨hlo, _⟩ := daysInMonth_bounds (addMonthsYM d.year d.month 1).1 (addMonthsYM d.year d.month 1).2
    exact ⟨hm1', hm2', by omega, by omega⟩

theorem nextSemi15_gt (d : CalDate) (hm1 : 1 ≤ d.month) (hm2 : d.month ≤ 12) :
    d.Lt (nextSemi15 d) := by
  dsimp only [nextSemi15]
  by_cases hd : d.day < 15
  · rw [ite_eq_left hd]
    exact Or.inr ⟨rfl, Or.inr ⟨rfl, hd⟩⟩
  · rw [ite_eq_right hd]
    exact addMonthsYM_lt d.year d.month 1 d.day 1 hm1 hm2 (by omega)

/-- **Twice-a-month 1st/15th cadence alternation.** The 1st steps to the 15th of the same month,
the 15th steps to the 1st of the next month, and two steps advance by exactly one calendar month
while returning to the same day (1st → 1st, 15th → 15th). -/
theorem nextSemi15_alternates (y m : Nat) :
    nextSemi15 ⟨y, m, 1⟩ = ⟨y, m, 15⟩ ∧
    nextSemi15 ⟨y, m, 15⟩ = ⟨(addMonthsYM y m 1).1, (addMonthsYM y m 1).2, 1⟩ ∧
    nextSemi15 (nextSemi15 ⟨y, m, 1⟩) = ⟨(addMonthsYM y m 1).1, (addMonthsYM y m 1).2, 1⟩ ∧
    nextSemi15 (nextSemi15 ⟨y, m, 15⟩) = ⟨(addMonthsYM y m 1).1, (addMonthsYM y m 1).2, 15⟩ := by
  exact ⟨rfl, rfl, rfl, rfl⟩

theorem semi15Cadence_length (n : Nat) : ∀ cur, (semi15Cadence n cur).length = n := by
  induction n with
  | zero => intro _; rfl
  | succ _ ih => intro cur; simp only [semi15Cadence, List.length_cons, ih]

theorem semi15Cadence_strictlyIncreasing (n : Nat) :
    ∀ cur, 1 ≤ cur.month → cur.month ≤ 12 → StrictlyIncreasing (semi15Cadence n cur) := by
  induction n with
  | zero => intro _ _ _; trivial
  | succ k ih =>
    intro cur hm1 hm2
    cases k with
    | zero => trivial
    | succ _ =>
      have ⟨hm1', hm2', _, _⟩ := nextSemi15_valid cur hm1 hm2
      exact ⟨nextSemi15_gt cur hm1 hm2, ih (nextSemi15 cur) hm1' hm2'⟩

/-! ### Unified `billsched.Paydays` model -/

/-- Payday frequencies supported by `billsched.Paydays` and `billsched.IncomePerPayday`. -/
inductive PayFreq where
  | weekly
  | biweekly
  | semimonthly
  | monthly
  deriving Repr, DecidableEq

/-- Generates all paydays in `[fromD, fromD + horizonDays]`, matching `billsched.Paydays`. -/
def paydays (anchor : CalDate) (freq : PayFreq) (fromD : CalDate) (horizonDays : Nat) : List CalDate :=
  match freq with
  | .weekly => fixedPaydays 7 anchor fromD horizonDays
  | .biweekly => fixedPaydays 14 anchor fromD horizonDays
  | .semimonthly => semimonthlyPaydays anchor.day fromD horizonDays
  | .monthly => monthlyPaydays anchor.day fromD horizonDays

/-- **Paydays are always strictly increasing and duplicate-free.** -/
theorem paydays_strictlyIncreasing (anchor : CalDate) (freq : PayFreq) (fromD : CalDate)
    (horizonDays : Nat) (hfrom : fromD.Valid) (hanc : anchor.Valid) :
    StrictlyIncreasing (paydays anchor freq fromD horizonDays) ∧
    (paydays anchor freq fromD horizonDays).Nodup := by
  have ⟨hm1, hm2, _, _⟩ := hfrom
  have ⟨_, _, hd1, hd2⟩ := hanc
  have ⟨_, hdimHi⟩ := daysInMonth_bounds anchor.year anchor.month
  have hinc : StrictlyIncreasing (paydays anchor freq fromD horizonDays) := by
    cases freq with
    | weekly => exact fixedPaydays_strictlyIncreasing 7 anchor fromD horizonDays
    | biweekly => exact fixedPaydays_strictlyIncreasing 14 anchor fromD horizonDays
    | semimonthly => exact semimonthlyPaydays_strictlyIncreasing anchor.day fromD horizonDays hm1 hm2 hd1 (by omega)
    | monthly => exact monthlyPaydays_strictlyIncreasing anchor.day fromD horizonDays hm1 hm2
  exact ⟨hinc, strictlyIncreasing_nodup _ hinc⟩

/-- **Every generated payday is a valid Gregorian calendar date.** -/
theorem paydays_valid (anchor : CalDate) (freq : PayFreq) (fromD : CalDate) (horizonDays : Nat)
    (hfrom : fromD.Valid) :
    ∀ d ∈ paydays anchor freq fromD horizonDays, d.Valid := by
  have ⟨hm1, hm2, _, _⟩ := hfrom
  cases freq with
  | weekly => exact fixedPaydays_valid 7 anchor fromD horizonDays hfrom
  | biweekly => exact fixedPaydays_valid 14 anchor fromD horizonDays hfrom
  | semimonthly => exact semimonthlyPaydays_valid anchor.day fromD horizonDays hm1 hm2
  | monthly => exact monthlyPaydays_valid anchor.day fromD horizonDays hm1 hm2

/-! ### Exact window sum conservation and payday income scaling -/

/-- Total amount summed across all scheduled occurrences in a window. -/
def windowTotal (occurrences : List CalDate) (amount : Int) : Int :=
  (occurrences.map fun _ => amount).sum

/-- **Exact monthly/window sum conservation.** Summing `amount` across every scheduled occurrence
equals `occurrences.length * amount` to the cent. -/
theorem windowTotal_eq_length_mul (occurrences : List CalDate) (amount : Int) :
    windowTotal occurrences amount = (occurrences.length : Int) * amount := by
  induction occurrences with
  | nil => simp [windowTotal]
  | cons _ rest ih =>
    unfold windowTotal at ih ⊢
    simp only [List.map_cons, List.sum_cons, List.length_cons]
    rw [ih]
    have hcast : ((rest.length + 1 : Nat) : Int) = (rest.length : Int) + 1 := by omega
    rw [hcast, Int.add_mul, Int.one_mul]
    omega

/-- **Twice-a-month sum conservation.** Over `months` full months, both the 1st/15th cadence and
the `billsched` semimonthly cadence sum to `2 * months * amount`. -/
theorem twice_a_month_sum_conservation (months : Nat) (cur : CalDate) (d1 y m : Nat) (amount : Int) :
    windowTotal (semi15Cadence (2 * months) cur) amount = 2 * (months : Int) * amount ∧
    windowTotal (semimonthlyCadence d1 months y m) amount = 2 * (months : Int) * amount := by
  have hcast : ((2 * months : Nat) : Int) = 2 * (months : Int) := by omega
  constructor
  · rw [windowTotal_eq_length_mul, semi15Cadence_length, hcast]
  · rw [windowTotal_eq_length_mul, semimonthlyCadence_length, hcast]

/-- Number of pay periods per year for each frequency, matching `billsched.IncomePerPayday`. -/
def periodsPerYear : PayFreq → Nat
  | .weekly => 52
  | .biweekly => 26
  | .semimonthly => 24
  | .monthly => 12

/-- Scales non-negative yearly income to one payday: monthly rounds half away from zero, while
weekly, biweekly, and semimonthly truncate toward zero (matching `billsched.IncomePerPayday`). -/
def scaleYearlyToPayday (yearly : Nat) (freq : PayFreq) : Nat :=
  match freq with
  | .monthly => roundNat yearly 12
  | _ => yearly / periodsPerYear freq

/-- **Non-monthly payday scaling never invents money.** -/
theorem scaleYearlyToPayday_trunc_bounds (yearly : Nat) (freq : PayFreq) (hnm : freq ≠ .monthly) :
    periodsPerYear freq * scaleYearlyToPayday yearly freq ≤ yearly ∧
    yearly < periodsPerYear freq * (scaleYearlyToPayday yearly freq + 1) := by
  cases freq with
  | monthly => exact absurd rfl hnm
  | weekly => simp only [scaleYearlyToPayday, periodsPerYear]; omega
  | biweekly => simp only [scaleYearlyToPayday, periodsPerYear]; omega
  | semimonthly => simp only [scaleYearlyToPayday, periodsPerYear]; omega

/-- **Monthly payday scaling stays within half a minor unit per month of the yearly income.** -/
theorem scaleYearlyToPayday_monthly_bounds (yearly : Nat) :
    24 * scaleYearlyToPayday yearly .monthly ≤ 2 * yearly + 12 ∧
    2 * yearly < 24 * scaleYearlyToPayday yearly .monthly + 12 := by
  have h := roundNat_bounds yearly 12 (by omega)
  simp only [scaleYearlyToPayday]
  omega

/-! ### Daily balance projection (`billsched.Project` / `walk`) -/

/-- One day's scheduled cash movement: income credits before bills debit. -/
structure DayEvent where
  inMinor : Int
  outMinor : Int
  deriving Repr, DecidableEq

/-- Walks a starting balance forward across daily events, returning each day's closing balance. -/
def walkClosing : Int → List DayEvent → List Int
  | _, [] => []
  | bal, ev :: rest =>
    (bal + ev.inMinor - ev.outMinor) :: walkClosing (bal + ev.inMinor - ev.outMinor) rest

/-- Minimum balance across a walk, initialized to `start` (matches `Project` and `simulate`). -/
def walkLow : Int → List Int → Int
  | cur, [] => cur
  | cur, b :: rest => walkLow (if b < cur then b else cur) rest

/-- Number of days ending strictly negative (`ClosingMinor < 0`, matches `Projection.DaysShort`). -/
def daysShort : List Int → Nat
  | [] => 0
  | b :: rest => (if b < 0 then 1 else 0) + daysShort rest

theorem walkClosing_length (events : List DayEvent) :
    ∀ start, (walkClosing start events).length = events.length := by
  induction events with
  | nil => intro _; rfl
  | cons _ rest ih => intro start; simp only [walkClosing, List.length_cons, ih]

/-- **Daily projection balance conservation.** The closing balance at the end of the horizon equals
the starting balance plus all daily inflows minus all daily outflows. -/
theorem walkClosing_end (events : List DayEvent) :
    ∀ start, (walkClosing start events).getLastD start =
      start + (events.map DayEvent.inMinor).sum - (events.map DayEvent.outMinor).sum := by
  induction events with
  | nil => intro start; simp [walkClosing]
  | cons _ rest ih =>
    intro start
    simp only [walkClosing, List.getLastD_cons, List.map_cons, List.sum_cons, ih]
    omega

theorem walkLow_le_start (l : List Int) : ∀ m, walkLow m l ≤ m := by
  induction l with
  | nil => intro m; exact Int.le_refl m
  | cons b rest ih =>
    intro m
    have h := ih (if b < m then b else m)
    unfold walkLow
    by_cases hbm : b < m
    · rw [ite_eq_left hbm] at h ⊢; omega
    · rw [ite_eq_right hbm] at h ⊢; omega

/-- **No day in the projection closes below the reported low point.** -/
theorem walkLow_le (l : List Int) : ∀ m, ∀ b ∈ l, walkLow m l ≤ b := by
  induction l with
  | nil => intro _ _ h; cases h
  | cons x rest ih =>
    intro m b h
    unfold walkLow
    rcases List.mem_cons.mp h with rfl | hrest
    · have hst := walkLow_le_start rest (if b < m then b else m)
      by_cases hbm : b < m
      · rw [ite_eq_left hbm] at hst ⊢; omega
      · rw [ite_eq_right hbm] at hst ⊢; omega
    · exact ih (if x < m then x else m) b hrest

theorem daysShort_zero_of_nonneg (closing : List Int) (h : ∀ b ∈ closing, 0 ≤ b) :
    daysShort closing = 0 := by
  induction closing with
  | nil => rfl
  | cons b rest ih =>
    have hb : 0 ≤ b := h b List.mem_cons_self
    have hrest : daysShort rest = 0 := ih fun x hx => h x (List.mem_cons_of_mem b hx)
    unfold daysShort
    rw [ite_eq_right (by omega : ¬ b < 0), hrest]

/-- **Healthy horizon invariant.** If the minimum projected balance is non-negative, zero days end
in shortfall. -/
theorem daysShort_zero_of_low_nonneg (start : Int) (events : List DayEvent)
    (h : 0 ≤ walkLow start (walkClosing start events)) :
    daysShort (walkClosing start events) = 0 := by
  apply daysShort_zero_of_nonneg
  intro b hb
  have hle := walkLow_le (walkClosing start events) start b hb
  omega

/-- Decidable membership test on a list of calendar dates. -/
def hasDate (ds : List CalDate) (target : CalDate) : Bool :=
  match ds with
  | [] => false
  | d :: rest => if d = target then true else hasDate rest target

/-- Builds `remaining` daily cash events starting from `cur` at day index `dayIdx`. -/
def buildEvents (paydayList : List CalDate) (perPayday : Int) (billOffset : Nat) (billAmount : Int) :
    Nat → Nat → CalDate → List DayEvent
  | 0, _, _ => []
  | remaining + 1, dayIdx, cur =>
    ⟨if hasDate paydayList cur then perPayday else 0,
     if dayIdx = billOffset then billAmount else 0⟩ ::
      buildEvents paydayList perPayday billOffset billAmount remaining (dayIdx + 1) (nextDay cur)

theorem buildEvents_length (paydayList : List CalDate) (perPayday : Int)
    (billOffset : Nat) (billAmount : Int) (n : Nat) :
    ∀ dayIdx cur, (buildEvents paydayList perPayday billOffset billAmount n dayIdx cur).length = n := by
  induction n with
  | zero => intro _ _; rfl
  | succ _ ih => intro dayIdx cur; simp only [buildEvents, List.length_cons, ih]

private theorem buildEvents_outSum_miss (paydayList : List CalDate) (perPayday : Int)
    (billOffset : Nat) (billAmount : Int) (n : Nat) :
    ∀ dayIdx cur, billOffset < dayIdx →
      ((buildEvents paydayList perPayday billOffset billAmount n dayIdx cur).map DayEvent.outMinor).sum = 0 := by
  induction n with
  | zero => intro _ _ _; rfl
  | succ _ ih =>
    intro dayIdx cur hlt
    have hne : dayIdx ≠ billOffset := by omega
    simp only [buildEvents, List.map_cons, List.sum_cons]
    rw [ite_eq_right hne, ih (dayIdx + 1) (nextDay cur) (by omega)]
    omega

/-- A single bill scheduled inside the horizon is debited once for its exact amount. -/
theorem buildEvents_outSum (paydayList : List CalDate) (perPayday : Int)
    (billOffset : Nat) (billAmount : Int) (n : Nat) :
    ∀ dayIdx cur, dayIdx ≤ billOffset → billOffset < dayIdx + n →
      ((buildEvents paydayList perPayday billOffset billAmount n dayIdx cur).map DayEvent.outMinor).sum = billAmount := by
  induction n with
  | zero => intro _ _ _ hlt; omega
  | succ k ih =>
    intro dayIdx cur hle hlt
    by_cases heq : dayIdx = billOffset
    · simp only [buildEvents, List.map_cons, List.sum_cons]
      rw [ite_eq_left heq, buildEvents_outSum_miss paydayList perPayday billOffset billAmount k (dayIdx + 1) (nextDay cur) (by omega)]
      omega
    · simp only [buildEvents, List.map_cons, List.sum_cons]
      rw [ite_eq_right heq, ih (dayIdx + 1) (nextDay cur) (by omega) (by omega)]
      omega

/-- Projects the daily closing balances over `[fromD, fromD + horizonDays]` (inclusive). -/
def projectSchedule (startMinor : Int) (paydayList : List CalDate) (perPayday : Int)
    (billOffset : Nat) (billAmount : Int) (fromD : CalDate) (horizonDays : Nat) : List Int :=
  let clampedBill := min billOffset horizonDays
  walkClosing startMinor (buildEvents paydayList perPayday clampedBill billAmount (horizonDays + 1) 0 fromD)

/-- **Inclusive horizon length.** Projecting `horizonDays` days yields `horizonDays + 1` daily
closing balances (including both the first and last day). -/
theorem projectSchedule_length (startMinor : Int) (paydayList : List CalDate) (perPayday : Int)
    (billOffset : Nat) (billAmount : Int) (fromD : CalDate) (horizonDays : Nat) :
    (projectSchedule startMinor paydayList perPayday billOffset billAmount fromD horizonDays).length =
      horizonDays + 1 := by
  dsimp only [projectSchedule]
  rw [walkClosing_length, buildEvents_length]

end CashFlux.BillSched
