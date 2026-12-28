/-
SPDX-License-Identifier: MIT

The day that somebody means who types one, for a to-do ("dec 5", "the 31st", "friday") or for a payment that was made:
- a day without its year or its month is the next one of that name, today included, and for a payment the last one;
- it always has the month, the number or the name that was typed, and is found for each day that a calendar has;
- of two numbers such as 3/4 the first is the month or the day as the person writes days, and when nobody knows how,
  only a day that can be read in one way is taken.

"Next friday" is not part of this: what it should mean is not decided. Neither is finding these words in a sentence.

Go: internal/duedate/duedate.go (monthDay, tryOrdinal, tryWeekday, tryInN, monthAndDay).
-/
import CashFlux.NetWorthChange

namespace CashFlux.TypedDays

open CashFlux.CardPayment CashFlux.NetWorthChange

instance (a b : CalDate) : Decidable (a.lt b) := by unfold CalDate.lt; infer_instance
instance (d : CalDate) : Decidable d.valid := by unfold CalDate.valid; infer_instance

/-- A day that a calendar has: February 30 does not become March 2 (`date`). -/
def real (y m d : Nat) : Option CalDate := if (⟨y, m, d⟩ : CalDate).valid then some ⟨y, m, d⟩ else none

/-- Whether a day lies in the direction that is asked for. Today always does (`fits`). -/
def fits (past : Bool) (now d : CalDate) : Bool := if past then !decide (now.lt d) else !decide (d.lt now)

/-- The first of `n` days that exists and fits, from the one with the number `k` on. -/
def first (at' : Nat → Option CalDate) (fit : CalDate → Bool) : Nat → Nat → Option CalDate
  | 0, _ => none
  | n + 1, k =>
    match (at' k).filter fit with
    | some d => some d
    | none => first at' fit n (k + 1)

/-- The day with a month and a number `k` years ahead, or back. -/
def inYear (past : Bool) (now : CalDate) (m d k : Nat) : Option CalDate :=
  real (if past then now.year - k else now.year + k) m d

/-- "dec 5" (`monthDay`). -/
def monthDay (past : Bool) (now : CalDate) (m d : Nat) : Option CalDate :=
  first (inYear past now m d) (fits past now) 9 0

/-- The day with a number `k` months ahead, or back. -/
def inMonth (past : Bool) (now : CalDate) (d k : Nat) : Option CalDate :=
  let at' := (now.year - 1) * 12 + (now.month - 1)
  let (y, m) := fromMonthIndex (if past then at' - k else at' + k)
  real y m d

/-- "the 31st" (`tryOrdinal`). Go looks until it finds one, which is after at most three months. -/
def ordinal (past : Bool) (now : CalDate) (d : Nat) : Option CalDate :=
  first (inMonth past now d) (fits past now) 3 0

/-- "friday", with 0 for Sunday (`tryWeekday`). -/
def onWeekday (past : Bool) (now : CalDate) (wd : Nat) : CalDate :=
  if past then subDays ((weekday now + 7 - wd) % 7) now else addDays ((wd + 7 - weekday now) % 7) now

/-- "next friday" for a household whose week starts on `start`, with 0 for Sunday (`tryWeekday`): the first day of
the week of today, seven days, and the days from the first one to that weekday. -/
def nextWeekday (start : Nat) (now : CalDate) (wd : Nat) : CalDate :=
  addDays (7 - (weekday now + 7 - start) % 7 + (wd + 7 - start) % 7) now

inductive Order where
  | monthFirst | dayFirst | eitherWay
  deriving DecidableEq, Repr

/-- The month and the day of 8/20 (`monthAndDay`). -/
def monthAndDay (o : Order) (a b : Nat) : Option (Nat × Nat) :=
  let check := fun (m d : Nat) => if 1 ≤ m ∧ m ≤ 12 ∧ 1 ≤ d ∧ d ≤ 31 then some (m, d) else none
  match o with
  | .monthFirst => check a b
  | .dayFirst => check b a
  | .eitherWay => if 12 < a then check b a else if a ≠ b ∧ b ≤ 12 then none else check a b

/-! ### What a search finds -/

theorem real_some {y m d : Nat} {c : CalDate} (h : real y m d = some c) : c = ⟨y, m, d⟩ ∧ c.valid := by
  unfold real at h
  split at h
  · rename_i v; have e := (Option.some.inj h).symm; exact ⟨e, e ▸ v⟩
  · simp at h

theorem first_some {at' : Nat → Option CalDate} {fit : CalDate → Bool} {c : CalDate} :
    ∀ {n k : Nat}, first at' fit n k = some c →
      ∃ j, k ≤ j ∧ j < k + n ∧ at' j = some c ∧ fit c = true ∧ ∀ i x, k ≤ i → i < j → at' i = some x → fit x = false := by
  intro n
  induction n with
  | zero => intro k h; simp [first] at h
  | succ n ih =>
    intro k h
    rw [first] at h
    split at h
    · rename_i d hd
      have e := Option.some.inj h
      subst e
      obtain ⟨h1, h2⟩ := Option.filter_eq_some_iff.1 hd
      exact ⟨k, Nat.le_refl _, by omega, h1, h2, fun i x a b _ => by omega⟩
    · rename_i hn
      obtain ⟨j, h1, h2, h3, h4, h5⟩ := ih h
      refine ⟨j, by omega, by omega, h3, h4, fun i x a b hx => ?_⟩
      by_cases hi : i = k
      · subst hi
        rw [hx] at hn
        simpa using hn
      · exact h5 i x (by omega) b hx

theorem first_finds {at' : Nat → Option CalDate} {fit : CalDate → Bool} {c : CalDate} :
    ∀ {n k j : Nat}, k ≤ j → j < k + n → at' j = some c → fit c = true → (first at' fit n k).isSome := by
  intro n
  induction n with
  | zero => intro k j a b; omega
  | succ n ih =>
    intro k j a b h1 h2
    rw [first]
    split
    · rfl
    · rename_i hn
      by_cases hj : j = k
      · subst hj; rw [h1] at hn; simp [h2] at hn
      · exact ih (by omega) (by omega) h1 h2

/-! ### Days without a year -/

/-- **"dec 5" is the next December 5, today included.** Every other one that is not over comes later. -/
theorem monthDay_next {now c : CalDate} {m d : Nat} (h : monthDay false now m d = some c) :
    c.valid ∧ c.month = m ∧ c.day = d ∧ ¬c.lt now ∧
      ∀ x : CalDate, x.valid → x.month = m → x.day = d → ¬x.lt now → ¬x.lt c := by
  obtain ⟨j, _, _, h3, h4, h5⟩ := first_some h
  obtain ⟨e, v⟩ := real_some h3
  simp only [Bool.false_eq_true, ↓reduceIte] at e
  subst e
  refine ⟨v, rfl, rfl, by simpa [fits] using h4, fun x xv xm xd xn xc => ?_⟩
  have hy : now.year ≤ x.year := by unfold CalDate.lt at xn; omega
  have hj : x.year < now.year + j := by unfold CalDate.lt at xc; dsimp only at xc; omega
  have := h5 (x.year - now.year) x (Nat.zero_le _) (by omega) (by
    unfold inYear real
    simp only [Bool.false_eq_true, ↓reduceIte]
    rw [show now.year + (x.year - now.year) = x.year by omega, ← xm, ← xd]
    exact ite_eq_left xv)
  simp [fits, xn] at this

/-- **For a payment "dec 5" is the last December 5, today included.** Every other one until today is earlier. -/
theorem monthDay_last {now c : CalDate} {m d : Nat} (h : monthDay true now m d = some c) :
    c.valid ∧ c.month = m ∧ c.day = d ∧ ¬now.lt c ∧
      ∀ x : CalDate, x.valid → x.month = m → x.day = d → ¬now.lt x → ¬c.lt x := by
  obtain ⟨j, _, _, h3, h4, h5⟩ := first_some h
  obtain ⟨e, v⟩ := real_some h3
  simp only [↓reduceIte] at e
  subst e
  refine ⟨v, rfl, rfl, by simpa [fits] using h4, fun x xv xm xd xn xc => ?_⟩
  have hy : x.year ≤ now.year := by unfold CalDate.lt at xn; omega
  have hj : now.year - j < x.year := by unfold CalDate.lt at xc; dsimp only at xc; omega
  have := h5 (now.year - x.year) x (Nat.zero_le _) (by omega) (by
    unfold inYear real
    simp only [↓reduceIte]
    rw [show now.year - (now.year - x.year) = x.year by omega, ← xm, ← xd]
    exact ite_eq_left xv)
  simp [fits, xn] at this

theorem leap_near (y : Nat) (h : 8 ≤ y) : (∃ k, 1 ≤ k ∧ k ≤ 8 ∧ isLeap (y + k) = true) ∧ (∃ k, 1 ≤ k ∧ k ≤ 8 ∧ isLeap (y - k) = true) := by
  have leap : ∀ z, z % 4 = 0 → z % 100 ≠ 0 → isLeap z = true := by
    intro z h1 h2; unfold isLeap; simp [h1, h2]
  constructor
  · by_cases h' : (y + (4 - y % 4)) % 100 = 0
    · exact ⟨4 - y % 4 + 4, by omega, by omega, leap _ (by omega) (by omega)⟩
    · exact ⟨4 - y % 4, by omega, by omega, leap _ (by omega) h'⟩
  · by_cases h' : (y - (y % 4 + 4 * (1 - min 1 (y % 4)))) % 100 = 0
    · exact ⟨y % 4 + 4 * (1 - min 1 (y % 4)) + 4, by omega, by omega, leap _ (by omega) (by omega)⟩
    · exact ⟨y % 4 + 4 * (1 - min 1 (y % 4)), by omega, by omega, leap _ (by omega) h'⟩

/-- **Each day of the year is found**, February 29 too, in both directions. -/
theorem monthDay_exists (past : Bool) (now : CalDate) (m d : Nat) (hy : 10 ≤ now.year) (h : (⟨2000, m, d⟩ : CalDate).valid) :
    (monthDay past now m d).isSome := by
  have ok : ∀ y, 1 ≤ y → isLeap y = true → real y m d = some ⟨y, m, d⟩ := by
    intro y h1 h2
    have same : daysInMonth y m = daysInMonth 2000 m := by
      have : isLeap 2000 = true := by decide
      unfold daysInMonth
      rw [h2, this]
    unfold real
    refine ite_eq_left ?_
    unfold CalDate.valid at h ⊢
    dsimp only at h ⊢
    rw [same]
    omega
  obtain ⟨⟨a, a1, a2, a3⟩, ⟨b, b1, b2, b3⟩⟩ := leap_near now.year (by omega)
  cases past with
  | false =>
    refine first_finds (j := a) (Nat.zero_le _) (by omega) (by simpa [inYear] using ok _ (by omega) a3) ?_
    have : ¬(⟨now.year + a, m, d⟩ : CalDate).lt now := by unfold CalDate.lt; dsimp only; omega
    simp [fits, this]
  | true =>
    refine first_finds (j := b) (Nat.zero_le _) (by omega) (by simpa [inYear] using ok _ (by omega) b3) ?_
    have : ¬now.lt (⟨now.year - b, m, d⟩ : CalDate) := by unfold CalDate.lt; dsimp only; omega
    simp [fits, this]

/-! ### Days without a month -/

/-- The months counted through all years. -/
def index (c : CalDate) : Nat := (c.year - 1) * 12 + (c.month - 1)

theorem index_real {x : CalDate} (v : x.valid) : real (fromMonthIndex (index x)).1 (fromMonthIndex (index x)).2 x.day = some x := by
  have hv := v
  unfold CalDate.valid at hv
  unfold index fromMonthIndex
  dsimp only
  rw [show ((x.year - 1) * 12 + (x.month - 1)) / 12 + 1 = x.year by omega,
    show ((x.year - 1) * 12 + (x.month - 1)) % 12 + 1 = x.month by omega]
  exact ite_eq_left v

theorem index_of {i d : Nat} {c : CalDate} (h : real (fromMonthIndex i).1 (fromMonthIndex i).2 d = some c) :
    index c = i ∧ c.day = d ∧ c.valid := by
  obtain ⟨e, v⟩ := real_some h
  subst e
  refine ⟨?_, rfl, v⟩
  unfold index fromMonthIndex
  dsimp only
  omega

/-- **"The 31st" is the next day with that number, today included**: said in April it is May 31. -/
theorem ordinal_next {now c : CalDate} {d : Nat} (nv : now.valid) (h : ordinal false now d = some c) :
    c.valid ∧ c.day = d ∧ ¬c.lt now ∧ ∀ x : CalDate, x.valid → x.day = d → ¬x.lt now → ¬x.lt c := by
  obtain ⟨j, _, _, h3, h4, h5⟩ := first_some h
  have h3' : real (fromMonthIndex (index now + j)).1 (fromMonthIndex (index now + j)).2 d = some c := h3
  obtain ⟨ci, cd, cv⟩ := index_of h3'
  refine ⟨cv, cd, by simpa [fits] using h4, fun x xv xd xn xc => ?_⟩
  have nv' := nv; have xv' := xv; have cv' := cv
  unfold CalDate.valid at nv' xv' cv'
  have hx : index now ≤ index x := by unfold CalDate.lt at xn; unfold index; omega
  have hj : index x < index now + j := by rw [← ci]; unfold CalDate.lt at xc; unfold index; omega
  have := h5 (index x - index now) x (Nat.zero_le _) (by omega) (by
    show real (fromMonthIndex (index now + (index x - index now))).1 (fromMonthIndex (index now + (index x - index now))).2 d = some x
    rw [show index now + (index x - index now) = index x by omega, ← xd]
    exact index_real xv)
  simp [fits, xn] at this

/-- **For a payment "the 31st" is the last day with that number, today included.** -/
theorem ordinal_last {now c : CalDate} {d : Nat} (nv : now.valid) (h : ordinal true now d = some c) :
    c.valid ∧ c.day = d ∧ ¬now.lt c ∧ ∀ x : CalDate, x.valid → x.day = d → ¬now.lt x → ¬c.lt x := by
  obtain ⟨j, _, _, h3, h4, h5⟩ := first_some h
  have h3' : real (fromMonthIndex (index now - j)).1 (fromMonthIndex (index now - j)).2 d = some c := h3
  obtain ⟨ci, cd, cv⟩ := index_of h3'
  refine ⟨cv, cd, by simpa [fits] using h4, fun x xv xd xn xc => ?_⟩
  have nv' := nv; have xv' := xv; have cv' := cv
  unfold CalDate.valid at nv' xv' cv'
  have hx : index x ≤ index now := by unfold CalDate.lt at xn; unfold index; omega
  have hj : index now - j < index x := by rw [← ci]; unfold CalDate.lt at xc; unfold index; omega
  have := h5 (index now - index x) x (Nat.zero_le _) (by omega) (by
    show real (fromMonthIndex (index now - (index now - index x))).1 (fromMonthIndex (index now - (index now - index x))).2 d = some x
    rw [show index now - (index now - index x) = index x by omega, ← xd]
    exact index_real xv)
  simp [fits, xn] at this

/-- Of two months in a row one has 31 days. -/
theorem long_month (i : Nat) :
    daysInMonth (fromMonthIndex i).1 (fromMonthIndex i).2 = 31 ∨ daysInMonth (fromMonthIndex (i + 1)).1 (fromMonthIndex (i + 1)).2 = 31 := by
  have h : ∀ (m : Fin 12) (y z : Nat), daysInMonth y (m.val + 1) = 31 ∨ daysInMonth z ((m.val + 1) % 12 + 1) = 31 := by
    intro m y z
    match m with
    | 0 | 2 | 4 | 6 | 7 | 9 | 11 => left; rfl
    | 1 | 3 | 5 | 8 | 10 => right; rfl
  have := h ⟨i % 12, Nat.mod_lt _ (by decide)⟩ (i / 12 + 1) ((i + 1) / 12 + 1)
  unfold fromMonthIndex
  dsimp only at this ⊢
  rwa [show (i % 12 + 1) % 12 = (i + 1) % 12 by omega] at this

/-- **Each number up to 31 is found**, in both directions, so the search in Go always ends. -/
theorem ordinal_exists (past : Bool) (now : CalDate) (d : Nat) (nv : now.valid) (hy : 2 ≤ now.year) (h1 : 1 ≤ d) (h2 : d ≤ 31) :
    (ordinal past now d).isSome := by
  have nv' := nv
  unfold CalDate.valid at nv'
  have big : 12 ≤ index now := by unfold index; omega
  have ok : ∀ i, daysInMonth (fromMonthIndex i).1 (fromMonthIndex i).2 = 31 →
      ∃ c, real (fromMonthIndex i).1 (fromMonthIndex i).2 d = some c ∧ index c = i ∧ c.valid := by
    intro i hi
    have v : (⟨(fromMonthIndex i).1, (fromMonthIndex i).2, d⟩ : CalDate).valid := by
      unfold CalDate.valid
      dsimp only
      rw [hi]
      unfold fromMonthIndex
      dsimp only
      omega
    have e : real (fromMonthIndex i).1 (fromMonthIndex i).2 d = some ⟨(fromMonthIndex i).1, (fromMonthIndex i).2, d⟩ := ite_eq_left v
    exact ⟨_, e, (index_of e).1, v⟩
  cases past with
  | false =>
    have fit : ∀ c : CalDate, c.valid → index now < index c → fits false now c = true := by
      intro c cv hc
      unfold CalDate.valid at cv
      have : ¬c.lt now := by unfold CalDate.lt; unfold index at hc; omega
      simp [fits, this]
    rcases long_month (index now + 1) with h | h
    · obtain ⟨c, e, ec, cv⟩ := ok _ h
      exact first_finds (j := 1) (Nat.zero_le _) (by omega) e (fit c cv (by omega))
    · obtain ⟨c, e, ec, cv⟩ := ok _ h
      exact first_finds (j := 2) (Nat.zero_le _) (by omega) e (fit c cv (by omega))
  | true =>
    have fit : ∀ c : CalDate, c.valid → index c < index now → fits true now c = true := by
      intro c cv hc
      unfold CalDate.valid at cv
      have : ¬now.lt c := by unfold CalDate.lt; unfold index at hc; omega
      simp [fits, this]
    rcases long_month (index now - 2) with h | h
    · obtain ⟨c, e, ec, cv⟩ := ok _ h
      exact first_finds (j := 2) (Nat.zero_le _) (by omega) e (fit c cv (by omega))
    · rw [show index now - 2 + 1 = index now - 1 by omega] at h
      obtain ⟨c, e, ec, cv⟩ := ok _ h
      exact first_finds (j := 1) (Nat.zero_le _) (by omega) e (fit c cv (by omega))

/-! ### Days of the week -/

/-- **"Friday" is the next Friday, today included, and for a payment the last one**: it is a Friday, less than a week
away in the right direction. -/
theorem onWeekday_near (past : Bool) (now : CalDate) (wd : Nat) (nv : now.valid) (hy : 10 ≤ now.year) (hw : wd < 7) :
    (onWeekday past now wd).valid ∧ weekday (onWeekday past now wd) = wd ∧
      (if past then 0 ≤ daysBetween (onWeekday past now wd) now ∧ daysBetween (onWeekday past now wd) now < 7
        else 0 ≤ daysBetween now (onWeekday past now wd) ∧ daysBetween now (onWeekday past now wd) < 7) := by
  have hn : weekday now < 7 ∧ (toOrdinal now + 1) % 7 = (weekday now : Int) := by unfold weekday; omega
  cases past with
  | false =>
    obtain ⟨v, o⟩ := addDays_valid_and_ordinal ((wd + 7 - weekday now) % 7) now nv
    refine ⟨v, ?_, ?_⟩
    · show weekday (addDays _ now) = wd
      unfold weekday at *
      rw [o]
      omega
    · show 0 ≤ daysBetween now (addDays _ now) ∧ daysBetween now (addDays _ now) < 7
      unfold daysBetween
      rw [o]
      omega
  | true =>
    obtain ⟨v, o⟩ := subDays_valid_and_ordinal ((weekday now + 7 - wd) % 7) now (by omega) nv
    refine ⟨v, ?_, ?_⟩
    · show weekday (subDays _ now) = wd
      unfold weekday at *
      rw [o]
      omega
    · show 0 ≤ daysBetween (subDays _ now) now ∧ daysBetween (subDays _ now) now < 7
      unfold daysBetween
      rw [o]
      omega

/-- **"Next friday" is the Friday of the week after this one**: it is a Friday, and it comes after the days that are
left of this week and before the week after the next one starts. That holds for a payment, too. -/
theorem nextWeekday_in_next_week (start : Nat) (now : CalDate) (wd : Nat) (nv : now.valid) (hs : start < 7) (hw : wd < 7) :
    (nextWeekday start now wd).valid ∧ weekday (nextWeekday start now wd) = wd ∧
      (7 : Int) - ((weekday now + 7 - start) % 7 : Nat) ≤ daysBetween now (nextWeekday start now wd) ∧
      daysBetween now (nextWeekday start now wd) < (14 : Int) - ((weekday now + 7 - start) % 7 : Nat) := by
  have hn : weekday now < 7 ∧ (toOrdinal now + 1) % 7 = (weekday now : Int) := by unfold weekday; omega
  obtain ⟨v, o⟩ := addDays_valid_and_ordinal (7 - (weekday now + 7 - start) % 7 + (wd + 7 - start) % 7) now nv
  refine ⟨v, ?_, ?_⟩
  · show weekday (addDays _ now) = wd
    unfold weekday at *
    rw [o]
    omega
  · show _ ≤ daysBetween now (addDays _ now) ∧ daysBetween now (addDays _ now) < _
    unfold daysBetween
    rw [o]
    omega

/-- On the last day of a week "next" is tomorrow for the first day of the week, and on any day "next friday" is later
than "friday" or that same day. -/
theorem nextWeekday_not_before (start : Nat) (now : CalDate) (wd : Nat) (nv : now.valid) (hy : 10 ≤ now.year)
    (hs : start < 7) (hw : wd < 7) :
    daysBetween now (onWeekday false now wd) ≤ daysBetween now (nextWeekday start now wd) := by
  obtain ⟨_, w1, _, near⟩ := onWeekday_near false now wd nv hy hw
  obtain ⟨_, w2, from', _⟩ := nextWeekday_in_next_week start now wd nv hs hw
  unfold daysBetween weekday at *
  omega

/-! ### 3/4 -/

/-- **Nothing is guessed about 3/4.** When nobody knows how a person writes days, a day is taken exactly when one order
reads it, or both read the same one. -/
theorem either_way (a b : Nat) (r : Nat × Nat) :
    monthAndDay .eitherWay a b = some r ↔
      (monthAndDay .monthFirst a b = some r ∧ (monthAndDay .dayFirst a b = none ∨ a = b)) ∨
      (monthAndDay .dayFirst a b = some r ∧ monthAndDay .monthFirst a b = none) := by
  unfold monthAndDay
  dsimp only
  repeat' split
  all_goals simp
  all_goals first | omega | (intro h; omega)

/-- **A person who writes the day first gets what one who writes the month first gets for the numbers turned around.** -/
theorem day_first (a b : Nat) : monthAndDay .dayFirst a b = monthAndDay .monthFirst b a := rfl

end CashFlux.TypedDays
