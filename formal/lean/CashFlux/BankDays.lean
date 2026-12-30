/-
SPDX-License-Identifier: MIT

The days in the files of banks:
- a day is read with exactly the numbers that are written, or not at all: February 30 never becomes March 2;
- every way to write a day gives that day back, when it is read in the order in which it was written;
- a day has two meanings exactly when both numbers can be a month and differ, and a person is asked unless
  the file shows by other lines how it is meant;
- a day without its year is the last one of that name up to the end of the statement;
- that end is the latest full day in the text, read in the same order of day and month as the lines;
- the number of a day in a spreadsheet goes up by one from day to day.

Days with the name of the month are not part of this.

Go: internal/statement/{day,lines,listing}.go (readDay, numericDay, latest, readEnd, Source.order, Source.Doubts), internal/ofx (ParseDay).
-/
import CashFlux.NetWorthChange

namespace CashFlux.BankDays

open CashFlux.CardPayment

instance (a b : CalDate) : Decidable (a.lt b) := by unfold CalDate.lt; infer_instance
instance (d : CalDate) : Decidable d.valid := by unfold CalDate.valid; infer_instance

/-- A day that exists, in the years that a bank can write about (`valid`). -/
def day (y m d : Nat) : Option CalDate :=
  if (⟨y, m, d⟩ : CalDate).valid ∧ 1950 ≤ y ∧ y ≤ 2150 then some ⟨y, m, d⟩ else none

/-- What stands between the signs of a day such as 12/03/2026, 03.12.26 or 12-03 (`numbers`). A year has four or two
digits; `yearFirst` and `fullYear` say that the first or the last number has four. -/
structure Written where
  first : Nat
  second : Nat
  third : Option Nat
  yearFirst : Bool
  fullYear : Bool
  dots : Bool
  deriving DecidableEq, Repr

/-- The last day with a month and a number up to another day, looked for in `n` years from `y` back. -/
def latestFrom (m d : Nat) (last : CalDate) : Nat → Nat → Option CalDate
  | 0, _ => none
  | n + 1, y =>
    match day y m d with
    | some c => if last.lt c then latestFrom m d last n (y - 1) else some c
    | none => latestFrom m d last n (y - 1)

/-- A day without its year (`latest`). A file that names no year has no such days. -/
def latest (m d : Nat) : Option CalDate → Option CalDate
  | none => none
  | some last => latestFrom m d last 9 last.year

/-- Which number is the month and which the day. With dots the day comes first, whatever the order. -/
def monthAndDay (monthFirst : Bool) (w : Written) : Nat × Nat :=
  if monthFirst && !w.dots then (w.first, w.second) else (w.second, w.first)

/-- `numericDay`. -/
def read (monthFirst : Bool) (last : Option CalDate) (w : Written) : Option CalDate :=
  let (m, d) := monthAndDay monthFirst w
  match w.third with
  | some t => if w.yearFirst then day w.first w.second t else day (if w.fullYear then t else 2000 + t) m d
  | none => if w.dots then none else latest m d last

theorem day_some {y m d : Nat} {c : CalDate} (h : day y m d = some c) :
    c = ⟨y, m, d⟩ ∧ c.valid ∧ 1950 ≤ y ∧ y ≤ 2150 := by
  unfold day at h
  split at h
  · rename_i hv
    have e := (Option.some.inj h).symm
    exact ⟨e, e ▸ hv.1, hv.2⟩
  · simp at h

theorem latestFrom_some {m d : Nat} {last c : CalDate} :
    ∀ {n y : Nat}, latestFrom m d last n y = some c →
      c.valid ∧ c.month = m ∧ c.day = d ∧ ¬last.lt c ∧ c.year ≤ y ∧
      ∀ y' c', c.year < y' → y' ≤ y → day y' m d = some c' → last.lt c' := by
  intro n
  induction n with
  | zero => intro y h; simp [latestFrom] at h
  | succ n ih =>
    intro y h
    rw [latestFrom] at h
    split at h
    · rename_i x hx
      split at h
      · rename_i later
        obtain ⟨h1, h2, h3, h4, h5, h6⟩ := ih h
        refine ⟨h1, h2, h3, h4, by omega, fun y' c' a b e => ?_⟩
        by_cases hy : y' = y
        · subst hy; rw [hx] at e; exact Option.some.inj e ▸ later
        · exact h6 y' c' a (by omega) e
      · rename_i notLater
        have e := Option.some.inj h
        subst e
        obtain ⟨e, v, _⟩ := day_some hx
        subst e
        exact ⟨v, rfl, rfl, notLater, Nat.le_refl _, fun y' c' a b _ => absurd (Nat.lt_of_lt_of_le a b) (Nat.lt_irrefl _)⟩
    · rename_i hx
      obtain ⟨h1, h2, h3, h4, h5, h6⟩ := ih h
      refine ⟨h1, h2, h3, h4, by omega, fun y' c' a b e => ?_⟩
      by_cases hy : y' = y
      · subst hy; rw [hx] at e; simp at e
      · exact h6 y' c' a (by omega) e

/-- **A day without its year is the last one of that name.** It is not after the end of the statement, and every later
day with that month and number is. -/
theorem latest_is_last {m d : Nat} {last c : CalDate} (h : latest m d (some last) = some c) :
    c.valid ∧ c.month = m ∧ c.day = d ∧ ¬last.lt c ∧ ∀ y c', c.year < y → day y m d = some c' → last.lt c' := by
  obtain ⟨h1, h2, h3, h4, _, h6⟩ := latestFrom_some h
  refine ⟨h1, h2, h3, h4, fun y c' a e => ?_⟩
  by_cases hy : y ≤ last.year
  · exact h6 y c' a hy e
  · obtain ⟨e, _⟩ := day_some e
    subst e
    exact Or.inl (by dsimp only; omega)

theorem latestFrom_finds {m d : Nat} {last c : CalDate} :
    ∀ {n y y' : Nat}, day y' m d = some c → ¬last.lt c → y' ≤ y → y < y' + n → (latestFrom m d last n y).isSome := by
  intro n
  induction n with
  | zero => intro y y' _ _ a b; omega
  | succ n ih =>
    intro y y' hc hl a b
    rw [latestFrom]
    by_cases hy : y' = y
    · subst hy; simp [hc, hl]
    · have := ih (y := y - 1) hc hl (by omega) (by omega)
      split
      · split
        · exact this
        · rfl
      · exact this

set_option maxRecDepth 4000 in
/-- **Every day of the year is found**, February 29 too, when the statement ends in a year from 1959 to 2150. -/
theorem latest_exists (m d : Nat) (last : CalDate) (hy : 1959 ≤ last.year) (hy' : last.year ≤ 2150)
    (real : (⟨2000, m, d⟩ : CalDate).valid) : (latest m d (some last)).isSome := by
  have leap : ∀ k : Fin 192, ∃ j : Fin 8, isLeap (1959 + k.val - (j.val + 1)) = true := by decide
  obtain ⟨j, hj⟩ := leap ⟨last.year - 1959, by omega⟩
  dsimp only at hj
  rw [show 1959 + (last.year - 1959) = last.year by omega] at hj
  have same : daysInMonth (last.year - (j.val + 1)) m = daysInMonth 2000 m := by
    have : isLeap 2000 = true := by decide
    unfold daysInMonth
    rw [hj, this]
  have hv : (⟨last.year - (j.val + 1), m, d⟩ : CalDate).valid := by
    unfold CalDate.valid at real ⊢
    dsimp only at real ⊢
    rw [same]
    have := j.isLt
    omega
  have hd : day (last.year - (j.val + 1)) m d = some ⟨last.year - (j.val + 1), m, d⟩ := by
    have := j.isLt
    unfold day
    rw [ite_eq_left ⟨hv, by omega, by omega⟩]
  refine latestFrom_finds hd ?_ (by omega) (by have := j.isLt; omega)
  unfold CalDate.lt
  dsimp only
  omega

/-- **A day is read as it is written, or not at all.** What comes out exists, and has the month and the number of the
file in the order that was asked for. The year is the one that is written, or that with 2000 added. -/
theorem read_is_written {monthFirst : Bool} {last : Option CalDate} {w : Written} {c : CalDate}
    (h : read monthFirst last w = some c) :
    c.valid ∧
    (w.yearFirst = true ∧ w.third = some c.day ∧ c.year = w.first ∧ c.month = w.second ∨
      (c.month, c.day) = monthAndDay monthFirst w ∧
        (w.third = none ∨ w.third = some c.year ∨ ∃ t, w.third = some t ∧ c.year = 2000 + t)) := by
  unfold read at h
  dsimp only at h
  split at h
  · rename_i t ht
    split at h
    · rename_i hy
      obtain ⟨e, v, _⟩ := day_some h
      subst e
      exact ⟨v, Or.inl ⟨hy, ht, rfl, rfl⟩⟩
    · obtain ⟨e, v, _⟩ := day_some h
      subst e
      refine ⟨v, Or.inr ⟨rfl, Or.inr ?_⟩⟩
      split
      · exact Or.inl ht
      · exact Or.inr ⟨t, ht, rfl⟩
  · rename_i ht
    split at h
    · simp at h
    · cases last with
      | none => simp [latest] at h
      | some last =>
        obtain ⟨v, h1, h2, _⟩ := latest_is_last h
        exact ⟨v, Or.inr ⟨Prod.ext h1 h2, Or.inl ht⟩⟩

/-- How a bank writes a day. -/
def write (monthFirst dots fullYear : Bool) (c : CalDate) : Written :=
  let (a, b) := if monthFirst && !dots then (c.month, c.day) else (c.day, c.month)
  ⟨a, b, some (if fullYear then c.year else c.year - 2000), false, fullYear, dots⟩

/-- **What a bank wrote is read back as that day**: with the year in front, in the order of the file, with dots, and
with a year of two digits in this century. -/
theorem read_write (monthFirst dots fullYear : Bool) (last : Option CalDate) (c : CalDate) (v : c.valid)
    (h1 : 1950 ≤ c.year) (h2 : c.year ≤ 2150) (short : fullYear = false → 2000 ≤ c.year ∧ c.year < 2100) :
    read monthFirst last (write monthFirst dots fullYear c) = some c ∧
    read monthFirst last ⟨c.year, c.month, some c.day, true, false, dots⟩ = some c := by
  have hd : day c.year c.month c.day = some c := by unfold day; rw [ite_eq_left ⟨v, h1, h2⟩]
  refine ⟨?_, by simp [read, hd]⟩
  have hy : (if fullYear then (if fullYear then c.year else c.year - 2000) else 2000 + (if fullYear then c.year else c.year - 2000)) = c.year := by
    cases fullYear with
    | true => rfl
    | false => have := short rfl; simp; omega
  cases monthFirst <;> cases dots <;> simp [read, write, monthAndDay, hy, hd]

/-! ### The end of a printed statement -/

/-- A day that a text shows with all of its year (`fullDay`). -/
def full (w : Written) : Bool := w.yearFirst || (w.third.isSome && w.fullYear && !w.dots)

/-- The latest of some days in an order (`readEnd`). -/
def endOf (monthFirst : Bool) : List Written → Option CalDate
  | [] => none
  | w :: rest =>
    match read monthFirst none w, endOf monthFirst rest with
    | some c, some e => if e.lt c then some c else some e
    | some c, none => some c
    | none, e => e

/-- The end of a statement for each order (`dayOptions.end`). `days` are those of its headings and its lines. -/
def ends (days : List Written) (monthFirst : Bool) : Option CalDate :=
  if monthFirst then endOf true (days.filter full)
  else (endOf false (days.filter full)).or (endOf true (days.filter full))

/-- **The end is the latest day of the text in the order in which it is read**: one of its days, and none is later. -/
theorem endOf_is_last {monthFirst : Bool} : ∀ {days : List Written} {e : CalDate}, endOf monthFirst days = some e →
    (∃ w ∈ days, read monthFirst none w = some e) ∧ ∀ w ∈ days, ∀ c, read monthFirst none w = some c → ¬e.lt c
  | [], _, h => by simp [endOf] at h
  | w :: rest, e, h => by
    have irrefl : ∀ c : CalDate, ¬c.lt c := by intro c; unfold CalDate.lt; omega
    have after : ∀ a b c : CalDate, a.lt b → ¬a.lt c → ¬b.lt c := by intro a b c; unfold CalDate.lt; omega
    have none_rest : endOf monthFirst rest = none → ∀ x ∈ rest, read monthFirst none x = none := by
      clear h
      induction rest with
      | nil => simp
      | cons y ys ih =>
        intro h x hx
        rw [endOf] at h
        split at h
        · split at h <;> simp at h
        · simp at h
        · rename_i hy
          rcases List.mem_cons.1 hx with hx | hx
          · exact hx ▸ hy
          · exact ih h x hx
    rw [endOf] at h
    split at h
    · rename_i c x hc hx
      obtain ⟨⟨w', m', r'⟩, l⟩ := endOf_is_last hx
      split at h
      · rename_i lt
        have := Option.some.inj h; subst this
        refine ⟨⟨w, by simp, hc⟩, fun y hy d hd => ?_⟩
        rcases List.mem_cons.1 hy with hy | hy
        · subst hy; rw [hc] at hd; exact Option.some.inj hd ▸ irrefl _
        · exact after _ _ _ lt (l y hy d hd)
      · rename_i lt
        have := Option.some.inj h; subst this
        refine ⟨⟨w', List.mem_cons_of_mem _ m', r'⟩, fun y hy d hd => ?_⟩
        rcases List.mem_cons.1 hy with hy | hy
        · subst hy; rw [hc] at hd; exact Option.some.inj hd ▸ lt
        · exact l y hy d hd
    · rename_i c hc hx
      have := Option.some.inj h; subst this
      refine ⟨⟨w, by simp, hc⟩, fun y hy d hd => ?_⟩
      rcases List.mem_cons.1 hy with hy | hy
      · subst hy; rw [hc] at hd; exact Option.some.inj hd ▸ irrefl _
      · rw [none_rest hx y hy] at hd; simp at hd
    · rename_i hc
      obtain ⟨⟨w', m', r'⟩, l⟩ := endOf_is_last h
      refine ⟨⟨w', List.mem_cons_of_mem _ m', r'⟩, fun y hy d hd => ?_⟩
      rcases List.mem_cons.1 hy with hy | hy
      · subst hy; rw [hc] at hd; simp at hd
      · exact l y hy d hd

/-! ### Which order a file is in -/

/-- A day that is another one when day and month change places (`readsBothWays`). `last` is the end for each order. -/
def ambiguous (last : Bool → Option CalDate) (w : Written) : Bool :=
  match read true (last true) w, read false (last false) w with
  | some a, some b => a != b
  | _, _ => false

/-- A day that can be read in one order only. -/
def onlyIn (monthFirst : Bool) (last : Bool → Option CalDate) (w : Written) : Bool :=
  (read monthFirst (last monthFirst) w).isSome && (read (!monthFirst) (last (!monthFirst)) w).isNone

/-- The order that the full days of the headings show, if they show one (`Source.Shown`). -/
def shownBy (heads : List Written) : Option Bool :=
  let month := (heads.filter full).any (onlyIn true fun _ => none)
  let other := (heads.filter full).any (onlyIn false fun _ => none)
  if month && !other then some true else if other && !month then some false else none

/-- How much the file shows for an order: its lines, and its headings as one more. -/
def shows (monthFirst : Bool) (last : Bool → Option CalDate) (shown : Option Bool) (lines : List Written) : Nat :=
  lines.countP (onlyIn monthFirst last) + if shown = some monthFirst then 1 else 0

structure Order where
  /-- The lines are read with the month first. -/
  monthFirst : Bool
  /-- Other lines or the headings show the order. -/
  settled : Bool
  /-- A person has to say how a day is meant. -/
  asks : Bool
  deriving DecidableEq, Repr

/-- What a file shows about the order of its days (`Source.order`, `Source.Doubts`). -/
def order (last : Bool → Option CalDate) (shown : Option Bool) (lines : List Written) : Order :=
  let month := shows true last shown lines
  let other := shows false last shown lines
  let settled := decide (month ≠ other ∧ min month other = 0)
  ⟨!decide (month < other), settled, lines.any (ambiguous last) && !settled⟩

/-- **When a person is asked.** A day with its year has two meanings exactly when both numbers can be a month and they
are not the same one. So 13/02/2026 never raises a question, and 02/03/2026 does when nothing else shows the order. -/
theorem ambiguous_iff (w : Written) (t : Nat) (last : Bool → Option CalDate) (ht : w.third = some t) (hy : w.yearFirst = false)
    (hd : w.dots = false) (year : 1950 ≤ (if w.fullYear then t else 2000 + t) ∧ (if w.fullYear then t else 2000 + t) ≤ 2150) :
    ambiguous last w = true ↔ 1 ≤ w.first ∧ w.first ≤ 12 ∧ 1 ≤ w.second ∧ w.second ≤ 12 ∧ w.first ≠ w.second := by
  have r : ∀ mf, read mf (last mf) w = if mf then day (if w.fullYear then t else 2000 + t) w.first w.second
      else day (if w.fullYear then t else 2000 + t) w.second w.first := by
    intro mf; cases mf <;> simp [read, ht, hy, hd, monthAndDay]
  generalize (if w.fullYear then t else 2000 + t) = y at *
  have b1 := daysInMonth_bounds y w.first
  have b2 := daysInMonth_bounds y w.second
  unfold ambiguous
  rw [r true, r false]
  simp only [↓reduceIte, Bool.false_eq_true]
  by_cases h1 : (⟨y, w.first, w.second⟩ : CalDate).valid
  · by_cases h2 : (⟨y, w.second, w.first⟩ : CalDate).valid
    · simp only [day, h1, h2, year, and_self, ↓reduceIte, bne_iff_ne, ne_eq, CalDate.mk.injEq, true_and]
      unfold CalDate.valid at h1 h2
      dsimp only at h1 h2
      omega
    · simp only [day, h1, h2, year, and_self, false_and, ↓reduceIte, Bool.false_eq_true, false_iff]
      unfold CalDate.valid at h1 h2
      dsimp only at h1 h2
      omega
  · simp only [day, h1, false_and, ↓reduceIte, Bool.false_eq_true, false_iff]
    unfold CalDate.valid at h1
    dsimp only at h1
    omega

theorem shows_none {mf : Bool} {last : Bool → Option CalDate} {shown : Option Bool} {lines : List Written}
    (h : shows mf last shown lines = 0) : shown ≠ some mf ∧ ∀ x ∈ lines, onlyIn mf last x = false := by
  unfold shows at h
  refine ⟨fun e => ?_, fun x hx => ?_⟩
  · rw [ite_eq_left e] at h; omega
  · have := List.countP_eq_zero.1 (show lines.countP (onlyIn mf last) = 0 by omega) x hx
    simpa using this

theorem shows_some {mf : Bool} {last : Bool → Option CalDate} {shown : Option Bool} {lines : List Written}
    (h : 0 < shows mf last shown lines) : shown = some mf ∨ ∃ x ∈ lines, onlyIn mf last x = true := by
  unfold shows at h
  by_cases e : shown = some mf
  · exact Or.inl e
  · rw [ite_eq_right e] at h
    exact Or.inr (List.countP_pos_iff.1 (by omega))

/-- What settles the order speaks for the chosen one only. -/
theorem settled_shows {last : Bool → Option CalDate} {shown : Option Bool} {lines : List Written}
    (h : (order last shown lines).settled = true) :
    0 < shows (order last shown lines).monthFirst last shown lines ∧
    shows (!(order last shown lines).monthFirst) last shown lines = 0 := by
  have h : shows true last shown lines ≠ shows false last shown lines ∧
      min (shows true last shown lines) (shows false last shown lines) = 0 := of_decide_eq_true h
  by_cases lt : shows true last shown lines < shows false last shown lines
  · have e : (order last shown lines).monthFirst = false := by simp [order, lt]
    rw [e, Bool.not_false]
    omega
  · have e : (order last shown lines).monthFirst = true := by simp [order, lt]
    rw [e, Bool.not_true]
    omega

/-- **Nothing is guessed.** When a file has a day with two meanings and nobody is asked, its headings or another line
can be read in the chosen order only, and none of them in the other order only. -/
theorem quiet_is_shown (last : Bool → Option CalDate) (shown : Option Bool) (lines : List Written) (w : Written) (hw : w ∈ lines)
    (two : ambiguous last w = true) (quiet : (order last shown lines).asks = false) :
    (shown = some (order last shown lines).monthFirst ∨ ∃ x ∈ lines, onlyIn (order last shown lines).monthFirst last x = true) ∧
    shown ≠ some (!(order last shown lines).monthFirst) ∧
    ∀ x ∈ lines, onlyIn (!(order last shown lines).monthFirst) last x = false := by
  have any : lines.any (ambiguous last) = true := List.any_eq_true.2 ⟨w, hw, two⟩
  have settled : (order last shown lines).settled = true := by
    have quiet : (lines.any (ambiguous last) && !(order last shown lines).settled) = false := quiet
    rw [any, Bool.true_and] at quiet
    simpa using quiet
  obtain ⟨a, b⟩ := settled_shows settled
  exact ⟨shows_some a, shows_none b⟩

/-- The headings show an order only when one of their days has no other one, and none speaks against it. -/
theorem shownBy_shows {heads : List Written} {mf : Bool} (h : shownBy heads = some mf) :
    (∃ w ∈ heads, onlyIn mf (fun _ => none) w = true) ∧ ∀ w ∈ heads, full w = true → onlyIn (!mf) (fun _ => none) w = false := by
  have key : ∀ m, (heads.filter full).any (onlyIn m fun _ => none) = true → ∃ w ∈ heads, onlyIn m (fun _ => none) w = true := by
    intro m hm
    obtain ⟨w, hw, r⟩ := List.any_eq_true.1 hm
    exact ⟨w, (List.mem_filter.1 hw).1, r⟩
  have no : ∀ m, (heads.filter full).any (onlyIn m fun _ => none) = false → ∀ w ∈ heads, full w = true → onlyIn m (fun _ => none) w = false := by
    intro m hm w hw f
    have := List.any_eq_false.1 hm w (List.mem_filter.2 ⟨hw, f⟩)
    simpa using this
  unfold shownBy at h
  dsimp only at h
  split at h
  · rename_i c
    rw [Bool.and_eq_true, Bool.not_eq_true'] at c
    have := Option.some.inj h; subst this
    exact ⟨key _ c.1, no _ c.2⟩
  · split at h
    · rename_i c
      rw [Bool.and_eq_true, Bool.not_eq_true'] at c
      have := Option.some.inj h; subst this
      exact ⟨key _ c.1, no _ c.2⟩
    · simp at h

/-- **The order that a file shows reads each day of it** that can be read at all. -/
theorem shown_reads_all (last : Bool → Option CalDate) (shown : Option Bool) (lines : List Written)
    (settled : (order last shown lines).settled = true) (w : Written) (hw : w ∈ lines) (some : ∃ mf, (read mf (last mf) w).isSome) :
    (read (order last shown lines).monthFirst (last (order last shown lines).monthFirst) w).isSome := by
  have none := (shows_none (settled_shows settled).2).2 w hw
  generalize (order last shown lines).monthFirst = chosen at none ⊢
  obtain ⟨mf, hm⟩ := some
  by_cases e : mf = chosen
  · exact e ▸ hm
  · have e : mf = !chosen := by cases mf <;> cases chosen <;> first | rfl | exact absurd rfl e
    subst e
    unfold onlyIn at none
    rw [hm, Bool.true_and, Bool.not_not] at none
    simpa using none

/-! ### Days as one number -/

/-- A day as eight digits, 20260803, in tables and in the files of banks (`ofx.ParseDay`). -/
def compact (n : Nat) : Option CalDate := day (n / 10000) (n / 100 % 100) (n % 100)

theorem compact_write (c : CalDate) (v : c.valid) (h1 : 1950 ≤ c.year) (h2 : c.year ≤ 2150) :
    compact (c.year * 10000 + c.month * 100 + c.day) = some c := by
  have := daysInMonth_bounds c.year c.month
  have hv := v
  unfold CalDate.valid at hv
  unfold compact
  rw [show (c.year * 10000 + c.month * 100 + c.day) / 10000 = c.year by omega,
    show (c.year * 10000 + c.month * 100 + c.day) / 100 % 100 = c.month by omega,
    show (c.year * 10000 + c.month * 100 + c.day) % 100 = c.day by omega]
  unfold day
  rw [ite_eq_left ⟨v, h1, h2⟩]

/-- The number of a day in a spreadsheet, which counts from December 30, 1899, or from January 1, 1904. -/
def serial (from1904 : Bool) (n : Nat) : Option CalDate :=
  let n := if from1904 then n + 1462 else n
  if 20000 < n ∧ n < 80000 then some (NetWorthChange.addDays n ⟨1899, 12, 30⟩) else none

theorem serial_some {from1904 : Bool} {n : Nat} {x : CalDate} (h : serial from1904 n = some x) :
    x = NetWorthChange.addDays (if from1904 then n + 1462 else n) ⟨1899, 12, 30⟩ := by
  unfold serial at h
  dsimp only at h
  generalize (if from1904 = true then n + 1462 else n) = k at h ⊢
  split at h
  · exact (Option.some.inj h).symm
  · simp at h

/-- **The numbers of a spreadsheet are days in a row**: as many days lie between two as their numbers say. -/
theorem serial_counts (from1904 : Bool) (a b : Nat) (x y : CalDate) (ha : serial from1904 a = some x) (hb : serial from1904 b = some y) :
    x.valid ∧ NetWorthChange.daysBetween x y = (b : Int) - a := by
  have start : (⟨1899, 12, 30⟩ : CalDate).valid := by decide
  have ha := serial_some ha
  have hb := serial_some hb
  subst ha hb
  obtain ⟨v, h1⟩ := NetWorthChange.addDays_valid_and_ordinal (if from1904 = true then a + 1462 else a) _ start
  obtain ⟨_, h2⟩ := NetWorthChange.addDays_valid_and_ordinal (if from1904 = true then b + 1462 else b) _ start
  refine ⟨v, ?_⟩
  unfold NetWorthChange.daysBetween
  rw [h1, h2]
  cases from1904 <;> simp only [Bool.false_eq_true, ite_true, ite_false] <;> omega

end CashFlux.BankDays
