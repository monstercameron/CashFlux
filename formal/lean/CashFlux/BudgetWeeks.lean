/-
SPDX-License-Identifier: MIT

The periods of a budget whose rhythm and whose weeks changed over time:
- each day is in exactly one period, whatever was changed before (`budgeting.RangeOn`);
- another first day of the week, or another payday, moves no period that is over, and nothing of a month that is over;
- going back in the same period leaves the weeks as they were;
- what was added to single periods is all still there, and that of the running period goes with it.

A budget here has begun before the period that runs, has no new amount since its last change of the weeks, and no
rhythm that is planned for later. Go tests cover those: internal/budgeting/grid_test.go.

Go: internal/budgeting/{grid,rhythm}.go (RangeOn, ChangeGrid, gridFrom, gridMove.single).
-/
import CashFlux.BudgetCore
import CashFlux.NetWorthChange

namespace CashFlux.BudgetWeeks

open CashFlux.BudgetCore (weeklyRange biweeklyRange biweekly_tdiv_eq_ediv)

/-! ### Whole periods -/

/-- How often a budget starts again (`domain.Period`). -/
inductive Rhythm where
  | weekly | biweekly | semimonthly | monthly | quarterly | yearly
  deriving DecidableEq, Repr

/-- The first day of the week (0 = Sunday) and a payday, or none (`domain.BudgetGrid`). -/
structure Grid where
  weekStart : Nat
  payday : Option Int
  deriving DecidableEq, Repr

/-- Day 0 is Sunday, January 7, 2024. The Monday after it is a whole number of two weeks after `epochMonday` in Go. -/
def Grid.anchor (g : Grid) : Int := g.payday.getD (1 + (((g.weekStart + 6) % 7 : Nat) : Int))

/-- The date of a day from day 0 on. -/
def dateOf (d : Int) : BudgetCore.CalDate :=
  let c := NetWorthChange.addDays d.toNat ⟨2024, 1, 7⟩
  ⟨c.year, c.month, c.day⟩

def dayOf (c : BudgetCore.CalDate) : Int :=
  NetWorthChange.toOrdinal ⟨c.year, c.month, c.day⟩ - NetWorthChange.toOrdinal ⟨2024, 1, 7⟩

def days (r : BudgetCore.CalDate × BudgetCore.CalDate) : Int × Int := (dayOf r.1, dayOf r.2)

/-- The period with a day when nothing cuts it short (`PeriodRangeAnchored`). -/
def whole (p : Rhythm) (g : Grid) (d : Int) : Int × Int :=
  match p with
  | .weekly => weeklyRange g.weekStart d
  | .biweekly => biweeklyRange g.anchor d
  | .semimonthly => days (BudgetCore.semimonthlyRange (dateOf d))
  | .monthly => days (BudgetCore.monthlyRange (dateOf d))
  | .quarterly => days (BudgetCore.quarterlyRange (dateOf d))
  | .yearly => days (BudgetCore.yearlyRange (dateOf d))

theorem months_agree (y m : Nat) : CardPayment.daysInMonth y m = BudgetCore.daysInMonth y m := rfl

theorem dateOf_spec (d : Int) (hd : 0 ≤ d) : (dateOf d).valid ∧ dayOf (dateOf d) = d := by
  obtain ⟨hv, ho⟩ := NetWorthChange.addDays_valid_and_ordinal d.toNat ⟨2024, 1, 7⟩
    (by unfold CardPayment.CalDate.valid; decide)
  refine ⟨hv, ?_⟩
  have ho : NetWorthChange.toOrdinal ⟨(dateOf d).year, (dateOf d).month, (dateOf d).day⟩ = _ := ho
  unfold dayOf
  rw [ho]
  omega

theorem dayOf_lt (a b : BudgetCore.CalDate) (ha : a.valid) (hb : b.valid) : a.lt b ↔ dayOf a < dayOf b := by
  have h := NetWorthChange.toOrdinal_lt_iff ⟨a.year, a.month, a.day⟩ ⟨b.year, b.month, b.day⟩ ha hb
  have h' : a.lt b ↔ CardPayment.CalDate.lt ⟨a.year, a.month, a.day⟩ ⟨b.year, b.month, b.day⟩ := Iff.rfl
  rw [h', h]
  unfold dayOf
  omega

theorem dayOf_inj (a b : BudgetCore.CalDate) (ha : a.valid) (hb : b.valid) (h : dayOf a = dayOf b) : a = b := by
  have := NetWorthChange.toOrdinal_inj ⟨a.year, a.month, a.day⟩ ⟨b.year, b.month, b.day⟩ ha hb
    (by unfold dayOf at h; omega)
  cases a; cases b; simp_all

theorem dayOf_le (a b : BudgetCore.CalDate) (ha : a.valid) (hb : b.valid) : a.le b ↔ dayOf a ≤ dayOf b := by
  unfold BudgetCore.CalDate.le
  rw [dayOf_lt a b ha hb]
  constructor
  · rintro (h | h)
    · omega
    · rw [h]; exact Int.le_refl _
  · intro h
    by_cases e : dayOf a = dayOf b
    · exact Or.inr (dayOf_inj a b ha hb e)
    · exact Or.inl (by omega)

/-- What it means that periods follow each other without a gap: each day is in its own, and all days of one agree. -/
def Tiles (f : Int → Int × Int) : Prop :=
  ∀ d, 0 ≤ d → (f d).1 ≤ d ∧ d < (f d).2 ∧ ∀ e, 0 ≤ e → (f d).1 ≤ e → e < (f d).2 → f e = f d

theorem calendar_tiles (f : BudgetCore.CalDate → BudgetCore.CalDate × BudgetCore.CalDate)
    (h : ∀ d d' : BudgetCore.CalDate, d.valid → d'.valid →
      (f d).1.valid ∧ (f d).2.valid ∧ (f d).1.le d ∧ d.lt (f d).2 ∧ (f (f d).2).1 = (f d).2 ∧
      ((f d).1.le d' ∧ d'.lt (f d).2 → f d' = f d)) :
    Tiles fun d => days (f (dateOf d)) := by
  intro d hd
  obtain ⟨vd, od⟩ := dateOf_spec d hd
  obtain ⟨v1, v2, hs, he, _, _⟩ := h _ _ vd vd
  refine ⟨?_, ?_, ?_⟩
  · have := (dayOf_le _ _ v1 vd).1 hs
    simp only [days]; omega
  · have := (dayOf_lt _ _ vd v2).1 he
    simp only [days]; omega
  · intro e he0 h1 h2
    obtain ⟨ve, oe⟩ := dateOf_spec e he0
    obtain ⟨_, _, _, _, _, same⟩ := h _ _ vd ve
    simp only [days] at h1 h2
    have := same ⟨(dayOf_le _ _ v1 ve).2 (by omega), (dayOf_lt _ _ ve v2).2 (by omega)⟩
    show days (f (dateOf e)) = days (f (dateOf d))
    rw [this]

/-- **Whole periods follow each other in every rhythm**, and with every first day of the week and payday. -/
theorem whole_tiles (p : Rhythm) (g : Grid) : Tiles (whole p g) := by
  cases p with
  | weekly =>
    intro d _
    have h := BudgetCore.weeklyRange_contains g.weekStart d
    exact ⟨h.1, h.2.1, fun e _ a b => (BudgetCore.weeklyRange_tiles_and_unique g.weekStart d e).2 ⟨a, b⟩⟩
  | biweekly =>
    intro d _
    have h := BudgetCore.biweeklyRange_contains g.anchor d
    exact ⟨h.1, h.2.1, fun e _ a b => (BudgetCore.biweeklyRange_tiles_and_unique g.anchor d e).2 ⟨a, b⟩⟩
  | semimonthly => exact calendar_tiles _ BudgetCore.semimonthlyRange_partition
  | monthly => exact calendar_tiles _ BudgetCore.monthlyRange_partition
  | quarterly => exact calendar_tiles _ BudgetCore.quarterlyRange_partition
  | yearly => exact calendar_tiles _ BudgetCore.yearlyRange_partition

/-- Whether two grids give a rhythm the same periods (`sameWeeks`), asked for one day like Go does. -/
def sameWeeks (p : Rhythm) (one other : Grid) : Bool :=
  match p with
  | .weekly | .biweekly => (whole p one 1).1 == (whole p other 1).1
  | _ => true

/-- **One day decides for all**: grids with the same period on one day have the same periods on every day. -/
theorem sameWeeks_iff (p : Rhythm) (one other : Grid) : sameWeeks p one other = true ↔ whole p one = whole p other := by
  cases p with
  | weekly =>
    simp only [sameWeeks, beq_iff_eq]
    constructor
    · intro h
      funext d
      simp only [whole, weeklyRange] at h ⊢
      exact Prod.ext (by dsimp only; omega) (by dsimp only; omega)
    · intro h; rw [h]
  | biweekly =>
    simp only [sameWeeks, beq_iff_eq]
    constructor
    · intro h
      funext d
      simp only [whole, biweeklyRange, biweekly_tdiv_eq_ediv] at h ⊢
      exact Prod.ext (by dsimp only; omega) (by dsimp only; omega)
    · intro h; rw [h]
  | semimonthly => exact ⟨fun _ => rfl, fun _ => rfl⟩
  | monthly => exact ⟨fun _ => rfl, fun _ => rfl⟩
  | quarterly => exact ⟨fun _ => rfl, fun _ => rfl⟩
  | yearly => exact ⟨fun _ => rfl, fun _ => rfl⟩

/-! ### The periods of a budget with a history -/

/-- A budget with its rhythms and its grids from each day on, the latest first, and what was added to single periods.
`rhythm` is the one it has for good. -/
structure Budget where
  rhythm : Rhythm
  rhythms : List (Int × Rhythm)
  grids : List (Int × Grid)
  added : List (Int × Int)
  deriving DecidableEq, Repr

/-- What holds on a day: the latest entry up to it, or else the earliest one (`RhythmOn`, `gridOn`). -/
def inForce (d : Int) (none : α) : List (Int × α) → α
  | [] => none
  | (from_, a) :: rest => if from_ ≤ d then a else inForce d a rest

def rhythmOn (b : Budget) (d : Int) : Rhythm := inForce d b.rhythm b.rhythms
def gridOn (b : Budget) (home : Grid) (d : Int) : Grid := inForce d home b.grids

/-- Every entry but the first one parts what was before from what comes (`rhythmChanges`). -/
def rhythmCuts : List (Int × Rhythm) → List Int
  | (k, _) :: next :: rest => k :: rhythmCuts (next :: rest)
  | _ => []

/-- Only an entry that gives other periods parts anything (`gridChanges`). -/
def gridCuts (rhythm : Int → Rhythm) : List (Int × Grid) → List Int
  | (k, g) :: (k', g') :: rest =>
    if sameWeeks (rhythm k) g' g then gridCuts rhythm ((k', g') :: rest) else k :: gridCuts rhythm ((k', g') :: rest)
  | _ => []

def cuts (b : Budget) : List Int := rhythmCuts b.rhythms ++ gridCuts (rhythmOn b) b.grids

def startOf (s d : Int) : List Int → Int
  | [] => s
  | c :: rest => if c ≤ d then max c (startOf s d rest) else startOf s d rest

def endOf (e d : Int) : List Int → Int
  | [] => e
  | c :: rest => if d < c then min c (endOf e d rest) else endOf e d rest

/-- The period of a budget with a day (`RangeOn`). -/
def range (b : Budget) (home : Grid) (d : Int) : Int × Int :=
  let w := whole (rhythmOn b d) (gridOn b home d) d
  (startOf w.1 d (cuts b), endOf w.2 d (cuts b))

theorem inForce_cons (d k : Int) (none a : α) (rest : List (Int × α)) :
    inForce d none ((k, a) :: rest) = if k ≤ d then a else inForce d a rest := rfl

theorem startOf_ge (s d : Int) (cs : List Int) : s ≤ startOf s d cs ∧ ∀ c ∈ cs, c ≤ d → c ≤ startOf s d cs := by
  induction cs with
  | nil => simp [startOf]
  | cons c rest ih =>
    simp only [startOf, List.mem_cons, forall_eq_or_imp]
    split
    · exact ⟨by omega, fun _ => by omega, fun x hx hd => by have := ih.2 x hx hd; omega⟩
    · exact ⟨ih.1, fun h => absurd h (by assumption), ih.2⟩

theorem startOf_le (s d t : Int) (cs : List Int) (hs : s ≤ t) (h : ∀ c ∈ cs, c ≤ d → c ≤ t) : startOf s d cs ≤ t := by
  induction cs with
  | nil => exact hs
  | cons c rest ih =>
    have ih := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    simp only [startOf]
    split
    · have := h c List.mem_cons_self (by assumption); omega
    · exact ih

theorem endOf_le (e d : Int) (cs : List Int) : endOf e d cs ≤ e ∧ ∀ c ∈ cs, d < c → endOf e d cs ≤ c := by
  induction cs with
  | nil => simp [endOf]
  | cons c rest ih =>
    simp only [endOf, List.mem_cons, forall_eq_or_imp]
    split
    · exact ⟨by omega, fun _ => by omega, fun x hx hd => by have := ih.2 x hx hd; omega⟩
    · exact ⟨ih.1, fun h => absurd h (by assumption), ih.2⟩

theorem endOf_ge (e d t : Int) (cs : List Int) (he : t ≤ e) (h : ∀ c ∈ cs, d < c → t ≤ c) : t ≤ endOf e d cs := by
  induction cs with
  | nil => exact he
  | cons c rest ih =>
    have ih := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    simp only [endOf]
    split
    · have := h c List.mem_cons_self (by assumption); omega
    · exact ih

theorem startOf_congr (s d e : Int) (cs : List Int) (h : ∀ c ∈ cs, c ≤ d ↔ c ≤ e) : startOf s d cs = startOf s e cs := by
  induction cs with
  | nil => rfl
  | cons c rest ih =>
    simp only [startOf, h c List.mem_cons_self, ih fun x hx => h x (List.mem_cons_of_mem _ hx)]

theorem endOf_congr (s d e : Int) (cs : List Int) (h : ∀ c ∈ cs, c ≤ d ↔ c ≤ e) : endOf s d cs = endOf s e cs := by
  induction cs with
  | nil => rfl
  | cons c rest ih =>
    have hc : d < c ↔ e < c := by have := h c List.mem_cons_self; omega
    simp only [endOf, hc, ih fun x hx => h x (List.mem_cons_of_mem _ hx)]

theorem rhythm_between (d e : Int) (none : Rhythm) (l : List (Int × Rhythm))
    (h : ∀ c ∈ rhythmCuts l, c ≤ d ↔ c ≤ e) : inForce d none l = inForce e none l := by
  induction l generalizing none with
  | nil => rfl
  | cons x rest ih =>
    obtain ⟨k, a⟩ := x
    cases rest with
    | nil => simp [inForce]
    | cons y rest =>
      simp only [rhythmCuts, List.mem_cons, forall_eq_or_imp] at h
      simp only [inForce_cons d k, inForce_cons e k, ih a h.2, h.1]

/-- The entries of a history are in order, the latest first. -/
def Sorted (l : List (Int × α)) : Prop := l.Pairwise fun a b => b.1 < a.1

theorem grid_between (rhythm : Int → Rhythm) (p : Rhythm) (e d : Int) (hed : e ≤ d) (none : Grid)
    (l : List (Int × Grid)) (sorted : Sorted l) (hp : ∀ k, e < k → k ≤ d → rhythm k = p)
    (h : ∀ c ∈ gridCuts rhythm l, c ≤ d ↔ c ≤ e) :
    whole p (inForce e none l) = whole p (inForce d none l) := by
  induction l generalizing none with
  | nil => rfl
  | cons x rest ih =>
    obtain ⟨k, g⟩ := x
    cases rest with
    | nil => simp [inForce]
    | cons y rest =>
      obtain ⟨k', g'⟩ := y
      have lt : k' < k := (List.pairwise_cons.1 sorted).1 _ List.mem_cons_self
      have ih := ih g (List.pairwise_cons.1 sorted).2 (by
        intro c hc
        apply h
        simp only [gridCuts]
        split
        · exact hc
        · exact List.mem_cons_of_mem _ hc)
      by_cases h1 : k ≤ e
      · simp [inForce, h1, show k ≤ d by omega]
      by_cases h2 : k ≤ d
      · have same : sameWeeks (rhythm k) g' g = true := by
          by_cases s : sameWeeks (rhythm k) g' g = true
          · exact s
          · have := h k (by simp [gridCuts, s])
            omega
        rw [hp k (by omega) h2, sameWeeks_iff] at same
        rw [inForce_cons e k, ite_eq_right h1, ih, inForce_cons d k', inForce_cons d k, ite_eq_left (by omega), ite_eq_left h2, same]
      · rw [inForce_cons e k, inForce_cons d k, ite_eq_right h1, ite_eq_right h2, ih]

theorem rule_between (b : Budget) (home : Grid) (sorted : Sorted b.grids) (d e : Int)
    (h : ∀ c ∈ cuts b, c ≤ d ↔ c ≤ e) :
    whole (rhythmOn b d) (gridOn b home d) = whole (rhythmOn b e) (gridOn b home e) := by
  have key : ∀ d e : Int, e ≤ d → (∀ c ∈ cuts b, c ≤ d ↔ c ≤ e) →
      whole (rhythmOn b d) (gridOn b home d) = whole (rhythmOn b e) (gridOn b home e) := by
    intro d e hed h
    have hr : ∀ k, e < k → k ≤ d → rhythmOn b k = rhythmOn b e := fun k h1 h2 =>
      rhythm_between k e _ _ fun c hc => by
        have := h c (List.mem_append_left _ hc); omega
    have h1 : rhythmOn b d = rhythmOn b e := rhythm_between d e _ _ fun c hc => h c (List.mem_append_left _ hc)
    rw [h1]
    exact (grid_between (rhythmOn b) (rhythmOn b e) e d hed home b.grids sorted hr
      fun c hc => h c (List.mem_append_right _ hc)).symm
  rcases Int.le_total e d with hed | hde
  · exact key d e hed h
  · exact (key e d hde fun c hc => (h c hc).symm).symm

/-- **Each day is in exactly one period.** However often the rhythm, the first day of the week or the payday
changed: a day is in its own period, and every day of that has the same one. So no payment is counted twice, and
none is left out. -/
theorem range_tiles (b : Budget) (home : Grid) (sorted : Sorted b.grids) : Tiles (range b home) := by
  intro d hd
  obtain ⟨w1, w2, w3⟩ := whole_tiles (rhythmOn b d) (gridOn b home d) d hd
  refine ⟨startOf_le _ _ _ _ w1 fun _ _ h => h, ?_, ?_⟩
  · have := endOf_ge (whole (rhythmOn b d) (gridOn b home d) d).2 d (d + 1) (cuts b) (by omega) (by intros; omega)
    simp only [range]; omega
  · intro e he h1 h2
    simp only [range] at h1 h2
    have hc : ∀ c ∈ cuts b, c ≤ e ↔ c ≤ d := by
      intro c hc
      constructor
      · intro h
        by_cases hd : c ≤ d
        · exact hd
        · have := (endOf_le (whole (rhythmOn b d) (gridOn b home d) d).2 d (cuts b)).2 c hc (by omega); omega
      · intro h
        have := (startOf_ge (whole (rhythmOn b d) (gridOn b home d) d).1 d (cuts b)).2 c hc h; omega
    have h3 := (startOf_ge (whole (rhythmOn b d) (gridOn b home d) d).1 d (cuts b)).1
    have h4 := (endOf_le (whole (rhythmOn b d) (gridOn b home d) d).2 d (cuts b)).1
    simp only [range]
    rw [rule_between b home sorted e d hc, w3 e he (by omega) (by omega), startOf_congr _ e d _ hc, endOf_congr _ e d _ hc]

/-! ### Other weeks from a day on -/

/-- Whether two grids give a budget the same periods in every rhythm it had or has (`sameGrid`). -/
def sameGrid (b : Budget) (one other : Grid) : Bool :=
  sameWeeks b.rhythm one other && b.rhythms.all fun r => sameWeeks r.2 one other

def lastGrid (b : Budget) (home : Grid) : Grid :=
  match b.grids with
  | [] => home
  | (_, g) :: _ => g

/-- The period to which something goes that is recorded for the one with a day (`gridMove.single`): what ran goes to
what runs, what is over stays, and what comes goes to the period with its middle. -/
def movedTo (b after : Budget) (home : Grid) (day key : Int) : Int :=
  let own := range b home key
  if own.1 ≤ day then
    if day < own.2 then (range after home day).1 else key
  else (range after home (own.1 + (own.2 - own.1) / 2)).1

def carry (b after : Budget) (home : Grid) (day : Int) : Budget :=
  { after with added := b.added.map fun a => (movedTo b after home day a.1, a.2) }

/-- A budget as it would be without its last change of the weeks (`beforeLastGrid`). -/
def without (b : Budget) : Budget := { b with grids := b.grids.tail }

/-- Whether the period that runs began with other weeks, this month, and would run without them too: then the changes
count as one. -/
def undoes (b : Budget) (home next : Grid) (day month : Int) : Bool :=
  match b.grids with
  | (k, g) :: _ :: _ =>
    !sameGrid b g next && decide ((range b home day).1 = k ∧ month ≤ k ∧ (range (without b) home day).1 ≤ k)
  | _ => false

def unwind (home next : Grid) (day month : Int) : Nat → Budget → Budget
  | 0, b => b
  | n + 1, b => if undoes b home next day month then unwind home next day month n (carry b (without b) home day) else b

/-- The first day of the new weeks: that of their period with today, but not before the one that runs or the month. -/
def cutDay (b : Budget) (home next : Grid) (day month : Int) : Int :=
  max (max (whole (rhythmOn b day) next day).1 (range b home day).1) month

/-- The history with a grid from a day on (`gridFrom`). -/
def gridsFrom (b : Budget) (home next : Grid) (s : Int) : List (Int × Grid) :=
  match b.grids.filter fun x => decide (x.1 < s) with
  | [] => [(s, next), ((range b home (s - 1)).1, lastGrid b home)]
  | (k, g) :: rest => if sameGrid b g next then (k, next) :: rest else (s, next) :: (k, g) :: rest

/-- The last grid of a history, replaced by one that says the same (`withLastGrid`). -/
def withLast (next : Grid) : List (Int × Grid) → List (Int × Grid)
  | [] => []
  | (k, _) :: rest => (k, next) :: rest

/-- `budgeting.ChangeGrid`: a budget counts by the weeks `next` from a day on. `month` is the first of its month. -/
def changeGrid (b : Budget) (home next : Grid) (day month : Int) : Budget :=
  let u := unwind home next day month b.grids.length b
  if sameGrid u (lastGrid u home) next then { u with grids := withLast next u.grids }
  else carry u { u with grids := gridsFrom u home next (cutDay u home next day month) } home day

theorem unwind_added (home next : Grid) (day month : Int) (n : Nat) (b : Budget) :
    (unwind home next day month n b).added.map Prod.snd = b.added.map Prod.snd := by
  induction n generalizing b with
  | zero => rfl
  | succ n ih =>
    rw [unwind]
    split
    · rw [ih]; simp [carry, Function.comp_def]
    · rfl

/-- **Nothing that was added is lost.** Each amount that was added to a single period is still there. -/
theorem changeGrid_added (b : Budget) (home next : Grid) (day month : Int) :
    (changeGrid b home next day month).added.map Prod.snd = b.added.map Prod.snd := by
  unfold changeGrid
  dsimp only
  split
  · exact unwind_added _ _ _ _ _ _
  · rw [← unwind_added home next day month b.grids.length b]
    simp [carry, Function.comp_def]

/-- Two ways to count days agree before a day: the same first days, and the same last days as far as they are before it. -/
def SameBefore (s : Int) (f g : Int → Int × Int) : Prop :=
  ∀ d, 0 ≤ d → d < s → (f d).1 = (g d).1 ∧ min (f d).2 s = min (g d).2 s

theorem SameBefore.mono {s t : Int} {f g : Int → Int × Int} (h : SameBefore s f g) (ht : t ≤ s) : SameBefore t f g :=
  fun d h0 hd => by have := h d h0 (by omega); omega

theorem SameBefore.symm {s : Int} {f g : Int → Int × Int} (h : SameBefore s f g) : SameBefore s g f :=
  fun d h0 hd => by have := h d h0 hd; omega

theorem SameBefore.trans {s : Int} {f g i : Int → Int × Int} (h : SameBefore s f g) (h' : SameBefore s g i) :
    SameBefore s f i :=
  fun d h0 hd => by have := h d h0 hd; have := h' d h0 hd; omega

theorem SameBefore.of_eq {s : Int} {f g : Int → Int × Int} (h : f = g) : SameBefore s f g := by
  subst h; exact fun _ _ _ => ⟨rfl, rfl⟩

theorem startOf_skip (s d k : Int) (hk : d < k) (a c : List Int) : startOf s d (a ++ k :: c) = startOf s d (a ++ c) := by
  induction a with
  | nil => simp [startOf, show ¬k ≤ d by omega]
  | cons x a ih => simp only [List.cons_append, startOf, ih]

theorem endOf_take (e d k : Int) (hk : d < k) (a c : List Int) :
    endOf e d (a ++ k :: c) = min k (endOf e d (a ++ c)) := by
  induction a with
  | nil => simp [endOf, hk]
  | cons x a ih =>
    simp only [List.cons_append, endOf, ih]
    split <;> omega

theorem gridCuts_mem (rhythm : Int → Rhythm) (l : List (Int × Grid)) (c : Int) (h : c ∈ gridCuts rhythm l) :
    ∃ x ∈ l, x.1 = c := by
  induction l with
  | nil => simp [gridCuts] at h
  | cons x rest ih =>
    obtain ⟨k, g⟩ := x
    cases rest with
    | nil => simp [gridCuts] at h
    | cons y rest =>
      simp only [gridCuts] at h
      split at h
      · obtain ⟨z, hz, e⟩ := ih h; exact ⟨z, List.mem_cons_of_mem _ hz, e⟩
      · rcases List.mem_cons.1 h with h | h
        · exact ⟨_, List.mem_cons_self, h.symm⟩
        · obtain ⟨z, hz, e⟩ := ih h; exact ⟨z, List.mem_cons_of_mem _ hz, e⟩

/-- A grid from a day on changes nothing before that day, but for the end of the period that runs into it. -/
theorem push_same (b : Budget) (home g : Grid) (k : Int) (y : Int × Grid) (rest : List (Int × Grid)) :
    SameBefore k (range { b with grids := (k, g) :: y :: rest } home) (range { b with grids := y :: rest } home) := by
  intro d _ hd
  obtain ⟨k', g'⟩ := y
  have hg : gridOn { b with grids := (k, g) :: (k', g') :: rest } home d = gridOn { b with grids := (k', g') :: rest } home d := by
    simp only [gridOn, inForce, show ¬k ≤ d by omega, ↓reduceIte]
  have hr : rhythmOn { b with grids := (k, g) :: (k', g') :: rest } = rhythmOn { b with grids := (k', g') :: rest } := rfl
  simp only [range, hg, hr, cuts, gridCuts]
  split
  · exact ⟨rfl, rfl⟩
  · rw [startOf_skip _ _ _ hd, endOf_take _ _ _ hd]
    exact ⟨rfl, by omega⟩

theorem sameWeeks_symm (p : Rhythm) (a c : Grid) : sameWeeks p a c = sameWeeks p c a := by
  rw [Bool.eq_iff_iff, sameWeeks_iff, sameWeeks_iff]; exact eq_comm

theorem sameWeeks_right (p : Rhythm) (a c x : Grid) (h : sameWeeks p a c = true) : sameWeeks p x a = sameWeeks p x c := by
  rw [sameWeeks_iff] at h
  rw [Bool.eq_iff_iff, sameWeeks_iff, sameWeeks_iff, h]

theorem inForce_mem (d : Int) (none : α) (l : List (Int × α)) : inForce d none l = none ∨ ∃ x ∈ l, x.2 = inForce d none l := by
  induction l generalizing none with
  | nil => exact Or.inl rfl
  | cons x rest ih =>
    obtain ⟨k, a⟩ := x
    rw [inForce_cons]
    split
    · exact Or.inr ⟨_, List.mem_cons_self, rfl⟩
    · rcases ih a with h | ⟨z, hz, e⟩
      · exact Or.inr ⟨(k, a), List.mem_cons_self, h.symm⟩
      · exact Or.inr ⟨z, List.mem_cons_of_mem _ hz, e⟩

theorem sameGrid_on (b : Budget) (a c : Grid) (h : sameGrid b a c = true) (d : Int) :
    sameWeeks (rhythmOn b d) a c = true := by
  simp only [sameGrid, Bool.and_eq_true, List.all_eq_true] at h
  unfold rhythmOn
  rcases inForce_mem d b.rhythm b.rhythms with e | ⟨x, hx, e⟩
  · rw [e]; exact h.1
  · rw [← e]; exact h.2 x hx

/-- Weeks that say the same in every rhythm of a budget change none of its periods. -/
theorem replace_same (b : Budget) (home g g' : Grid) (k : Int) (rest : List (Int × Grid)) (h : sameGrid b g g' = true) :
    range { b with grids := (k, g) :: rest } home = range { b with grids := (k, g') :: rest } home := by
  funext d
  have hw : whole (rhythmOn b d) (inForce d home ((k, g) :: rest)) = whole (rhythmOn b d) (inForce d home ((k, g') :: rest)) := by
    have e := (sameWeeks_iff _ _ _).1 (sameGrid_on b g g' h d)
    cases rest with
    | nil => simp [inForce, e]
    | cons y rest => simp only [inForce]; split <;> simp [e]
  have hc : gridCuts (rhythmOn b) ((k, g) :: rest) = gridCuts (rhythmOn b) ((k, g') :: rest) := by
    cases rest with
    | nil => rfl
    | cons y rest => simp only [gridCuts, sameWeeks_right _ _ _ _ (sameGrid_on b g g' h k)]
  have hr : ∀ l, rhythmOn { b with grids := l } = rhythmOn b := fun _ => rfl
  simp only [range, hr, cuts, gridOn, hw, hc]

theorem withLast_same (b : Budget) (home next : Grid) (h : sameGrid b (lastGrid b home) next = true) :
    range { b with grids := withLast next b.grids } home = range b home := by
  obtain ⟨rhythm, rhythms, grids, added⟩ := b
  cases grids with
  | nil => rfl
  | cons x rest => exact (replace_same ⟨rhythm, rhythms, _, added⟩ home x.2 next x.1 rest h).symm

theorem unwind_step (b : Budget) (home next : Grid) (day month : Int) (h : undoes b home next day month = true) :
    ∃ k g y rest, b.grids = (k, g) :: y :: rest ∧ month ≤ k ∧ (range b home day).1 = k ∧
      (range (without b) home day).1 ≤ k := by
  unfold undoes at h
  split at h
  · rename_i k g y rest e
    simp only [Bool.and_eq_true, decide_eq_true_eq] at h
    exact ⟨k, g, y, rest, e, h.2.2.1, h.2.1, h.2.2.2⟩
  · simp at h

theorem without_same (b : Budget) (home g : Grid) (k : Int) (y : Int × Grid) (rest : List (Int × Grid))
    (e : b.grids = (k, g) :: y :: rest) : SameBefore k (range b home) (range (without b) home) := by
  obtain ⟨rhythm, rhythms, grids, added⟩ := b
  dsimp only at e
  subst e
  exact push_same ⟨rhythm, rhythms, [], added⟩ home g k y rest

/-- What the changes in the running period are worked back to: nothing before the period that ran without them, and
nothing before the month, differs by that. The rhythms and the order stay, and so does each entry but the last ones. -/
theorem unwind_same (home next : Grid) (day month : Int) (n : Nat) (b : Budget) (sorted : Sorted b.grids) :
    let u := unwind home next day month n b
    SameBefore (range u home day).1 (range b home) (range u home) ∧ SameBefore month (range b home) (range u home) ∧
      Sorted u.grids ∧ (∀ x ∈ u.grids, x ∈ b.grids) ∧
      ∀ x ∈ u.grids, x.1 ∈ gridCuts (rhythmOn b) b.grids → x.1 ∈ gridCuts (rhythmOn u) u.grids := by
  induction n generalizing b with
  | zero => exact ⟨.of_eq rfl, .of_eq rfl, sorted, fun _ h => h, fun _ _ h => h⟩
  | succ n ih =>
    dsimp only
    rw [unwind]
    split
    · rename_i h
      obtain ⟨k, g, y, rest, e, hm, hk, hs⟩ := unwind_step b home next day month h
      have tail : (carry b (without b) home day).grids = y :: rest := by simp [carry, without, e]
      have sorted' : Sorted (y :: rest) := by rw [e] at sorted; exact (List.pairwise_cons.1 sorted).2
      obtain ⟨i1, i2, i3, i4, i5⟩ := ih (carry b (without b) home day) (by rw [tail]; exact sorted')
      have same : SameBefore k (range b home) (range (carry b (without b) home day) home) := without_same b home g k y rest e
      have starts : (range (unwind home next day month n (carry b (without b) home day)) home day).1 ≤ k := by
        clear ih
        have : ∀ n (c : Budget), (range c home day).1 ≤ k → (range (unwind home next day month n c) home day).1 ≤ k := by
          intro n
          induction n with
          | zero => intro c h; exact h
          | succ n ih =>
            intro c h
            rw [unwind]
            split
            · rename_i hu
              obtain ⟨k', _, _, _, _, _, h2, h3⟩ := unwind_step c home next day month hu
              exact ih _ (by show (range (without c) home day).1 ≤ k; omega)
            · exact h
        exact this n _ hs
      refine ⟨(same.mono starts).trans i1, (same.mono hm).trans i2, i3, fun x hx => ?_, fun x hx hc => ?_⟩
      · rw [e, ← tail]; exact List.mem_cons_of_mem _ (i4 x hx)
      · refine i5 x hx ?_
        have hx' := i4 x hx
        rw [tail] at hx' ⊢
        have hr : rhythmOn (carry b (without b) home day) = rhythmOn b := rfl
        rw [hr]
        have : x.1 < k := by rw [e] at sorted; exact (List.pairwise_cons.1 sorted).1 x hx'
        rw [e] at hc
        simp only [gridCuts] at hc
        split at hc
        · exact hc
        · rcases List.mem_cons.1 hc with h | h
          · omega
          · exact h
    · exact ⟨.of_eq rfl, .of_eq rfl, sorted, fun _ h => h, fun _ _ h => h⟩

/-- `unwind` stops only when there is nothing more to undo. -/
theorem unwind_stops (home next : Grid) (day month : Int) (n : Nat) (b : Budget) (hn : b.grids.length ≤ n) :
    undoes (unwind home next day month n b) home next day month = false := by
  induction n generalizing b with
  | zero =>
    have : b.grids = [] := List.length_eq_zero_iff.1 (by omega)
    simp [unwind, undoes, this]
  | succ n ih =>
    rw [unwind]
    split
    · apply ih
      show b.grids.tail.length ≤ n
      rw [List.length_tail]; omega
    · rename_i h; simpa using h

theorem range_starts (b : Budget) (home : Grid) (d : Int) :
    (whole (rhythmOn b d) (gridOn b home d) d).1 ≤ (range b home d).1 ∧ ∀ c ∈ cuts b, c ≤ d → c ≤ (range b home d).1 :=
  startOf_ge _ _ _

theorem filter_same (b : Budget) (home : Grid) (s : Int) (sorted : Sorted b.grids)
    (some : ∃ x ∈ b.grids, x.1 < s) :
    SameBefore s (range b home) (range { b with grids := b.grids.filter fun x => decide (x.1 < s) } home) := by
  obtain ⟨rhythm, rhythms, grids, added⟩ := b
  dsimp only at sorted some ⊢
  induction grids with
  | nil => obtain ⟨_, h, _⟩ := some; simp at h
  | cons x rest ih =>
    by_cases hx : x.1 < s
    · have : (x :: rest).filter (fun x => decide (x.1 < s)) = x :: rest := by
        rw [List.filter_eq_self]
        intro z hz
        rcases List.mem_cons.1 hz with rfl | hz
        · simpa using hx
        · have := (List.pairwise_cons.1 sorted).1 z hz; simp; omega
      rw [this]; exact .of_eq rfl
    · rw [List.filter_cons_of_neg (by simpa using hx)]
      have some' : ∃ z ∈ rest, z.1 < s := by
        obtain ⟨z, hz, h⟩ := some
        rcases List.mem_cons.1 hz with rfl | hz
        · exact absurd h hx
        · exact ⟨z, hz, h⟩
      cases rest with
      | nil => obtain ⟨_, h, _⟩ := some'; simp at h
      | cons y rest =>
        have := push_same ⟨rhythm, rhythms, [], added⟩ home x.2 x.1 y rest
        exact (this.mono (by omega)).trans (ih (List.pairwise_cons.1 sorted).2 some')

theorem gridsFrom_same (b : Budget) (home next : Grid) (s : Int) (sorted : Sorted b.grids)
    (some : b.grids = [] ∨ ∃ x ∈ b.grids, x.1 < s) :
    SameBefore s (range b home) (range { b with grids := gridsFrom b home next s } home) := by
  rcases some with e | some
  · have h := push_same b home next s ((range b home (s - 1)).1, home) []
    have h0 : range { b with grids := [((range b home (s - 1)).1, home)] } home = range b home := by
      funext d
      simp [range, cuts, gridCuts, gridOn, inForce, rhythmOn, e]
    rw [h0] at h
    simp only [gridsFrom, e, List.filter_nil, lastGrid]
    exact h.symm
  · have hf := filter_same b home s sorted some
    unfold gridsFrom
    split
    · rename_i e
      obtain ⟨x, hx, hs⟩ := some
      have : x ∈ b.grids.filter fun x => decide (x.1 < s) := by simp [hx, hs]
      rw [e] at this; simp at this
    · rename_i k g rest e
      rw [e] at hf
      split
      · rename_i h
        rw [← replace_same b home g next k rest h]; exact hf
      · exact hf.trans (push_same b home next s (k, g) rest).symm

/-- **Nothing before the month changes.** Every period that ended before the month of the change is as it was. -/
theorem month_stays (b : Budget) (home next : Grid) (day month : Int) (sorted : Sorted b.grids)
    (begun : b.grids = [] ∨ ∃ x ∈ (unwind home next day month b.grids.length b).grids, x.1 < month) :
    ∀ d, 0 ≤ d → (range b home d).2 < month → range (changeGrid b home next day month) home d = range b home d := by
  intro d hd he
  obtain ⟨_, h1, h2, h3, _⟩ := unwind_same home next day month b.grids.length b sorted
  have inside := (range_tiles b home sorted d hd).2.1
  have key : SameBefore month (range b home) (range (changeGrid b home next day month) home) := by
    unfold changeGrid
    dsimp only
    generalize unwind home next day month b.grids.length b = u at *
    split
    · rename_i h
      rw [withLast_same u home next h]; exact h1
    · have hs : month ≤ cutDay u home next day month := by unfold cutDay; omega
      refine h1.trans ((gridsFrom_same u home next _ h2 ?_).mono hs)
      rcases begun with e | ⟨x, hx, hl⟩
      · left
        cases hg : u.grids with
        | nil => rfl
        | cons x l => have := h3 x (by rw [hg]; exact List.mem_cons_self); rw [e] at this; simp at this
      · exact Or.inr ⟨x, hx, by omega⟩
  have := key d hd (by omega)
  exact Prod.ext (by omega) (by omega)

theorem lt_or_le (a b : Int) : a < b ∨ b ≤ a := by omega

/-- The earliest entry of a history parts nothing: it says what always was. -/
theorem first_parts_nothing (rhythm : Int → Rhythm) (l : List (Int × Grid)) (sorted : Sorted l) (some : l ≠ []) :
    ∃ z ∈ l, z.1 ∉ gridCuts rhythm l := by
  induction l with
  | nil => exact absurd rfl some
  | cons x rest ih =>
    cases rest with
    | nil => exact ⟨x, List.mem_cons_self, by simp [gridCuts]⟩
    | cons y rest =>
      obtain ⟨lt, sorted⟩ := List.pairwise_cons.1 sorted
      obtain ⟨z, hz, out⟩ := ih sorted (by simp)
      refine ⟨z, List.mem_cons_of_mem _ hz, ?_⟩
      have := lt z hz
      simp only [gridCuts]
      split
      · exact out
      · intro h
        rcases List.mem_cons.1 h with h | h
        · omega
        · exact out h

theorem startOf_from (s d : Int) (cs : List Int) : startOf s d cs = s ∨ startOf s d cs ∈ cs ∧ startOf s d cs ≤ d := by
  induction cs with
  | nil => exact Or.inl rfl
  | cons c rest ih =>
    simp only [startOf]
    split
    · rcases Int.le_total (startOf s d rest) c with h | h
      · rw [Int.max_eq_left h]; exact Or.inr ⟨List.mem_cons_self, by assumption⟩
      · rw [Int.max_eq_right h]
        rcases ih with e | ⟨e, l⟩
        · exact Or.inl e
        · exact Or.inr ⟨List.mem_cons_of_mem _ e, l⟩
    · rcases ih with e | ⟨e, l⟩
      · exact Or.inl e
      · exact Or.inr ⟨List.mem_cons_of_mem _ e, l⟩

theorem filter_all (s : Int) (k : Int) (g : Grid) (rest : List (Int × Grid)) (sorted : Sorted ((k, g) :: rest)) (h : k < s) :
    ((k, g) :: rest).filter (fun x => decide (x.1 < s)) = (k, g) :: rest := by
  rw [List.filter_eq_self]
  intro z hz
  rcases List.mem_cons.1 hz with rfl | hz
  · simpa using h
  · have := (List.pairwise_cons.1 sorted).1 z hz; simp only [decide_eq_true_eq]; omega

theorem rhythm_since (b : Budget) (home : Grid) (day s : Int) (h : (range b home day).1 ≤ s) (hs : s ≤ day) :
    rhythmOn b s = rhythmOn b day :=
  rhythm_between s day _ _ fun c hc => by
    have := (range_starts b home day).2 c (List.mem_append_left _ hc); omega

theorem cutDay_le (b : Budget) (home next : Grid) (day month : Int) (sorted : Sorted b.grids) (hd : 0 ≤ day) (hm : month ≤ day) :
    cutDay b home next day month ≤ day := by
  have := (whole_tiles (rhythmOn b day) next day hd).1
  have := (range_tiles b home sorted day hd).1
  unfold cutDay; omega

theorem gridsFrom_sorted (b : Budget) (home next : Grid) (s : Int) (sorted : Sorted b.grids) (hs : 1 ≤ s) :
    Sorted (gridsFrom b home next s) := by
  have hf : Sorted (b.grids.filter fun x => decide (x.1 < s)) := List.Pairwise.filter _ sorted
  unfold gridsFrom
  split
  · have := (range_tiles b home sorted (s - 1) (by omega)).1
    simp only [Sorted, List.pairwise_cons, List.mem_singleton, forall_eq]
    exact ⟨by omega, by simp, List.Pairwise.nil⟩
  · rename_i k g rest e
    rw [e] at hf
    split
    · exact List.pairwise_cons.2 ⟨(List.pairwise_cons.1 hf).1, (List.pairwise_cons.1 hf).2⟩
    · refine List.pairwise_cons.2 ⟨fun z hz => ?_, hf⟩
      have : z ∈ b.grids.filter fun x => decide (x.1 < s) := by rw [e]; exact hz
      simpa using (List.mem_filter.1 this).2

theorem gridsFrom_head (b : Budget) (home next : Grid) (s : Int) : gridOn { b with grids := gridsFrom b home next s } home s = next := by
  unfold gridsFrom gridOn
  dsimp only
  split
  · simp [inForce]
  · rename_i k g rest e
    have hk : (k, g) ∈ b.grids.filter fun x => decide (x.1 < s) := by rw [e]; exact List.mem_cons_self
    have hk : k < s := by simpa using (List.mem_filter.1 hk).2
    split
    · simp [inForce, show k ≤ s by omega]
    · simp [inForce]

/-- When the new weeks begin with the period that runs, that still begins on its day: what was before it ends there. -/
theorem cut_holds (u : Budget) (home next : Grid) (day month : Int) (sorted : Sorted u.grids) (hd : 0 ≤ day)
    (h0 : 0 ≤ (range u home day).1) (hm : month ≤ day)
    (stops : undoes u home next day month = false) (differs : sameGrid u (lastGrid u home) next = false)
    (parts : ∀ x ∈ u.grids, x.1 ≤ day ∧ (x.1 < (range u home day).1 ∨ x.1 ∈ gridCuts (rhythmOn u) u.grids))
    (same : cutDay u home next day month = (range u home day).1) :
    (range u home day).1 ≤ (range { u with grids := gridsFrom u home next (range u home day).1 } home (range u home day).1).1 := by
  generalize hR : (range u home day).1 = R at *
  have hRd : R ≤ day := by rw [← same]; exact cutDay_le u home next day month sorted hd hm
  have hp : rhythmOn u R = rhythmOn u day := rhythm_since u home day R (by omega) hRd
  have hw : (whole (rhythmOn u day) next day).1 ≤ R := by unfold cutDay at same; omega
  have hmR : month ≤ R := by unfold cutDay at same; omega
  have starts := range_starts { u with grids := gridsFrom u home next R } home R
  have cut : R ∈ cuts { u with grids := gridsFrom u home next R } →
      R ≤ (range { u with grids := gridsFrom u home next R } home R).1 := fun h => starts.2 R h (Int.le_refl _)
  have upTo : ∀ c ∈ cuts u, c ≤ day → c ≤ R := fun c hc h => by have := (range_starts u home day).2 c hc h; omega
  -- The new weeks part the period from what was before when the last grid that stays gives other ones.
  have parted : ∀ k g rest, u.grids.filter (fun x => decide (x.1 < R)) = (k, g) :: rest →
      sameWeeks (rhythmOn u day) g next = false → R ∈ cuts { u with grids := gridsFrom u home next R } := by
    intro k g rest e hs
    have hn : sameGrid u g next = false := by
      cases h : sameGrid u g next with
      | false => rfl
      | true => rw [sameGrid_on u g next h day] at hs; exact hs
    refine List.mem_append_right _ ?_
    show R ∈ gridCuts (rhythmOn u) (gridsFrom u home next R)
    simp [gridsFrom, e, hn, gridCuts, hp, hs]
  have hr : startOf (whole (rhythmOn u day) (gridOn u home day) day).1 day (cuts u) = R := hR
  by_cases popped : R ∈ gridCuts (rhythmOn u) u.grids
  · -- The period that runs began with other weeks. Nothing is undone, so it would not run without them: the weeks
    -- before them are not the new ones.
    cases hg : u.grids with
    | nil => rw [hg] at popped; simp [gridCuts] at popped
    | cons x rest =>
      obtain ⟨k, own⟩ := x
      cases rest with
      | nil => rw [hg] at popped; simp [gridCuts] at popped
      | cons y rest =>
        obtain ⟨k', g⟩ := y
        have hs := sorted
        rw [hg] at hs
        obtain ⟨z, hz, hzR⟩ := gridCuts_mem _ _ _ popped
        have hkR : k = R := by
          obtain ⟨hkd, hkp⟩ := parts (k, own) (by rw [hg]; exact List.mem_cons_self)
          have h1 : k ≤ R := by
            rcases hkp with h | h
            · exact Int.le_of_lt h
            · exact upTo k (List.mem_append_right _ h) hkd
          rw [hg] at hz
          rcases List.mem_cons.1 hz with rfl | hz
          · exact hzR
          · have := (List.pairwise_cons.1 hs).1 z hz; dsimp only at this; omega
        subst hkR
        have hlt : k' < k := (List.pairwise_cons.1 hs).1 _ List.mem_cons_self
        have hlast : lastGrid u home = own := by simp [lastGrid, hg]
        rw [hlast] at differs
        have later : k < (range (without u) home day).1 := by
          rcases lt_or_le k (range (without u) home day).1 with h | h
          · exact h
          · simp [undoes, hg, differs, hR, hmR, h] at stops
        have hf : u.grids.filter (fun x => decide (x.1 < k)) = (k', g) :: rest := by
          rw [hg, List.filter_cons_of_neg (by simp)]
          exact filter_all k k' g rest (List.pairwise_cons.1 hs).2 hlt
        have hgw : gridOn (without u) home day = g := by simp [gridOn, without, hg, inForce, show k' ≤ day by omega]
        have hrw : rhythmOn (without u) = rhythmOn u := rfl
        have from_ := startOf_from (whole (rhythmOn (without u) day) (gridOn (without u) home day) day).1 day (cuts (without u))
        have hs' : sameWeeks (rhythmOn u day) g next = false := by
          cases e : sameWeeks (rhythmOn u day) g next with
          | false => rfl
          | true =>
            exfalso
            rw [sameWeeks_iff] at e
            simp only [range] at later
            rcases from_ with h | ⟨h, hd'⟩
            · rw [h, hgw, hrw, e] at later; omega
            · rcases List.mem_append.1 h with h | h
              · have := upTo _ (List.mem_append_left _ h) hd'; omega
              · obtain ⟨z, hz, e'⟩ := gridCuts_mem _ _ _ h
                have hz : z ∈ (k', g) :: rest := by simpa [without, hg] using hz
                have : z.1 < k := (List.pairwise_cons.1 hs).1 z hz
                omega
        exact cut (parted k' g rest hf hs')
  · -- What the budget had last stays, up to the new weeks.
    have hown : gridOn u home day = lastGrid u home := by
      cases hg : u.grids with
      | nil => simp [gridOn, lastGrid, hg, inForce]
      | cons x rest =>
        have := (parts x (by rw [hg]; exact List.mem_cons_self)).1
        simp [gridOn, lastGrid, hg, inForce, this]
    by_cases hs : sameWeeks (rhythmOn u day) (lastGrid u home) next = true
    · have e := (sameWeeks_iff _ _ _).1 hs
      rcases startOf_from (whole (rhythmOn u day) (gridOn u home day) day).1 day (cuts u) with h | ⟨h, _⟩
      · rw [hr, hown, e] at h
        have t := (whole_tiles (rhythmOn u day) next day hd).2.2 R h0 (by omega)
          (by have := (whole_tiles (rhythmOn u day) next day hd).2.1; omega)
        have s1 := starts.1
        rw [gridsFrom_head, show rhythmOn { u with grids := gridsFrom u home next R } R = rhythmOn u day from hp, t] at s1
        omega
      · rw [hr] at h
        rcases List.mem_append.1 h with h | h
        · exact cut (List.mem_append_left _ h)
        · exact absurd h popped
    · cases hg : u.grids with
      | nil =>
        refine cut (List.mem_append_right _ ?_)
        show R ∈ gridCuts (rhythmOn u) (gridsFrom u home next R)
        simp [gridsFrom, hg, gridCuts, hp, hs]
      | cons x rest =>
        obtain ⟨k, own⟩ := x
        have hlast : lastGrid u home = own := by simp [lastGrid, hg]
        obtain ⟨hkd, hkp⟩ := parts (k, own) (by rw [hg]; exact List.mem_cons_self)
        have hlt : k < R := by
          rcases hkp with h | h
          · exact h
          · have h1 := upTo k (List.mem_append_right _ h) hkd
            by_cases e : k = R
            · rw [e] at h; exact absurd h popped
            · omega
        refine cut (parted k own rest ?_ (by rw [← hlast]; simpa using hs))
        rw [hg]; exact filter_all R k own rest (by rw [← hg]; exact sorted) hlt

/-- **No period that is over changes when the weeks do.** Take the period that would run today without the changes made
in it. Whatever ended by its first day keeps its days, so its amount, its payments and what it left. -/
theorem finished_stay (b : Budget) (home next : Grid) (day month : Int) (sorted : Sorted b.grids) (hd : 0 ≤ day)
    (hm : month ≤ day) :
    let runs := (range (unwind home next day month b.grids.length b) home day).1
    (∀ x ∈ b.grids, x.1 ≤ day ∧ (x.1 < runs ∨ x.1 ∈ gridCuts (rhythmOn b) b.grids)) →
    ∀ d, 0 ≤ d → d < runs → (range b home d).2 ≤ runs →
      range (changeGrid b home next day month) home d = range b home d := by
  intro runs parts d h0 hdr he
  obtain ⟨h1, _, h2, h3, h4⟩ := unwind_same home next day month b.grids.length b sorted
  have stops := unwind_stops home next day month b.grids.length b (Nat.le_refl _)
  have inU : range (unwind home next day month b.grids.length b) home d = range b home d := by
    have := h1 d h0 hdr
    have := (range_tiles _ home h2 d h0)
    have uEnd : (range (unwind home next day month b.grids.length b) home d).2 ≤ runs := by
      rcases lt_or_le runs (range (unwind home next day month b.grids.length b) home d).2 with h | h
      · have same := this.2.2 runs (by omega) (by omega) h
        have t := range_tiles _ home h2 day hd
        have := t.2.2 runs (by omega) (Int.le_refl _) (by have := t.1; have := t.2.1; omega)
        have : runs = (range (unwind home next day month b.grids.length b) home runs).1 := by rw [this]
        rw [same] at this; omega
      · exact h
    exact Prod.ext (by omega) (by omega)
  have parts' : ∀ x ∈ (unwind home next day month b.grids.length b).grids, x.1 ≤ day ∧
      (x.1 < runs ∨ x.1 ∈ gridCuts (rhythmOn (unwind home next day month b.grids.length b)) (unwind home next day month b.grids.length b).grids) := by
    intro x hx
    obtain ⟨p1, p2⟩ := parts x (h3 x hx)
    exact ⟨p1, p2.imp id (h4 x hx)⟩
  have hruns : runs = (range (unwind home next day month b.grids.length b) home day).1 := rfl
  clear_value runs
  unfold changeGrid
  dsimp only
  generalize unwind home next day month b.grids.length b = u at *
  subst hruns
  split
  · rename_i h
    rw [withLast_same u home next h]; exact inU
  · rename_i differs
    have differs : sameGrid u (lastGrid u home) next = false := by simpa using differs
    have hs : (range u home day).1 ≤ cutDay u home next day month := by unfold cutDay; omega
    have tu := range_tiles u home h2 day hd
    have before : u.grids = [] ∨ ∃ x ∈ u.grids, x.1 < cutDay u home next day month := by
      cases hg : u.grids with
      | nil => exact Or.inl rfl
      | cons x rest =>
        right
        obtain ⟨z, hz, first⟩ := first_parts_nothing (rhythmOn u) u.grids h2 (by rw [hg]; simp)
        rw [← hg]
        refine ⟨z, hz, ?_⟩
        rcases (parts' z hz).2 with h | h
        · omega
        · exact absurd h first
    have near := (gridsFrom_same u home next _ h2 before) d h0 (by omega)
    have tn := range_tiles { u with grids := gridsFrom u home next (cutDay u home next day month) } home
      (gridsFrom_sorted u home next _ h2 (by omega)) d h0
    have holds : (range u home day).1 ≤
        (range { u with grids := gridsFrom u home next (cutDay u home next day month) } home (range u home day).1).1 := by
      by_cases same : cutDay u home next day month = (range u home day).1
      · have := cut_holds u home next day month h2 hd (by omega) hm stops differs parts' same
        rw [same]; exact this
      · have e := (gridsFrom_same u home next _ h2 before) (range u home day).1 (by omega) (by omega)
        have := tu.2.2 (range u home day).1 (by omega) (Int.le_refl _) (by omega)
        rw [← e.1, this]; exact Int.le_refl _
    have hend : (range { u with grids := gridsFrom u home next (cutDay u home next day month) } home d).2 ≤ (range u home day).1 := by
      rcases lt_or_le (range u home day).1 (range { u with grids := gridsFrom u home next (cutDay u home next day month) } home d).2 with h | h
      · have := tn.2.2 (range u home day).1 (by omega) (by omega) h
        rw [this] at holds; omega
      · exact h
    show range { u with grids := gridsFrom u home next (cutDay u home next day month) } home d = range b home d
    rw [← inU] at he ⊢
    exact Prod.ext (by omega) (by omega)

/-- **There and back leaves the weeks as they were**, when somebody changes them and changes them back in one period. -/
theorem there_and_back (b : Budget) (home own next : Grid) (k : Int) (rest : List (Int × Grid)) (day month : Int)
    (sorted : Sorted b.grids) (hd : 0 ≤ day) (hm : month ≤ day) (hg : b.grids = (k, own) :: rest)
    (keeps : undoes b home next day month = false) (differs : sameWeeks (rhythmOn b day) own next = false)
    (hk : k < cutDay b home next day month) :
    (changeGrid (changeGrid b home next day month) home own day month).grids = b.grids := by
  generalize hs : cutDay b home next day month = s at *
  have hsd : s ≤ day := by rw [← hs]; exact cutDay_le b home next day month sorted hd hm
  have hRs : (range b home day).1 ≤ s := by rw [← hs]; unfold cutDay; omega
  have hms : month ≤ s := by rw [← hs]; unfold cutDay; omega
  have hws : (whole (rhythmOn b day) next day).1 ≤ s := by rw [← hs]; unfold cutDay; omega
  have hn : ∀ c : Budget, c.rhythm = b.rhythm → c.rhythms = b.rhythms → sameGrid c own next = false := by
    intro c h1 h2
    cases h : sameGrid c own next with
    | false => rfl
    | true =>
      have e := sameGrid_on c own next h day
      have : rhythmOn c day = rhythmOn b day := by unfold rhythmOn; rw [h1, h2]
      rw [this, differs] at e; exact absurd e (by simp)
  have stay : ∀ n, unwind home next day month n b = b := by
    intro n
    cases n with
    | zero => rfl
    | succ n => rw [unwind, keeps]; rfl
  have hfrom : gridsFrom b home next s = (s, next) :: (k, own) :: rest := by
    unfold gridsFrom
    rw [hg, filter_all s k own rest (by rw [← hg]; exact sorted) hk]
    simp [hn b rfl rfl]
  obtain ⟨t, ht, r1, r2, r3⟩ : ∃ t, changeGrid b home next day month = t ∧ t.rhythm = b.rhythm ∧ t.rhythms = b.rhythms ∧
      t.grids = (s, next) :: (k, own) :: rest := by
    refine ⟨_, rfl, ?_⟩
    unfold changeGrid
    simp only [stay, lastGrid, hg, hn b rfl rfl, Bool.false_eq_true, ↓reduceIte, hs]
    exact ⟨rfl, rfl, hfrom⟩
  rw [ht]
  have hrt : rhythmOn t = rhythmOn b := by funext d; unfold rhythmOn; rw [r1, r2]
  have hp : rhythmOn b s = rhythmOn b day := rhythm_since b home day s hRs hsd
  have hback : range (without t) home = range b home := by
    funext d
    simp only [range, cuts, gridOn, show rhythmOn (without t) = rhythmOn b from hrt, show (without t).rhythms = b.rhythms from r2,
      show (without t).grids = b.grids by simp [without, r3, hg]]
  have hstart : (range t home day).1 = s := by
    have hgt : gridOn t home day = next := by simp [gridOn, r3, inForce, hsd]
    have hcs : s ∈ cuts t := by
      refine List.mem_append_right _ ?_
      rw [r3, hrt]; simp [gridCuts, hp, differs]
    refine Int.le_antisymm (startOf_le _ _ _ _ ?_ ?_) ((range_starts t home day).2 s hcs hsd)
    · rw [hrt, hgt]; exact hws
    · intro c hc hcd
      rcases List.mem_append.1 hc with h | h
      · rw [r2] at h
        have := (range_starts b home day).2 c (List.mem_append_left _ h) hcd; omega
      · obtain ⟨z, hz, e⟩ := gridCuts_mem _ _ _ h
        rw [r3] at hz
        rcases List.mem_cons.1 hz with rfl | hz
        · omega
        · have : z.1 ≤ k := by
            rcases List.mem_cons.1 hz with rfl | hz
            · exact Int.le_refl _
            · have := (List.pairwise_cons.1 (hg ▸ sorted)).1 z hz; dsimp only at this; omega
          omega
  have hu : undoes t home own day month = true := by
    have : sameGrid t next own = false := by
      have h := hn t r1 r2
      unfold sameGrid at h ⊢
      simp only [sameWeeks_symm _ next own]; exact h
    unfold undoes
    rw [r3]
    simp [this, hstart, hms, hback, hRs]
  have hown : ∀ c : Budget, c.grids = b.grids → undoes c home own day month = false := by
    intro c hc
    have : ∀ c : Budget, sameGrid c own own = true := by
      intro c
      have : ∀ p, sameWeeks p own own = true := fun p => (sameWeeks_iff p own own).2 rfl
      simp [sameGrid, this]
    unfold undoes
    rw [hc, hg]
    cases rest <;> simp [this]
  have hdone : ∃ c, unwind home own day month t.grids.length t = c ∧ c.grids = b.grids := by
    refine ⟨_, rfl, ?_⟩
    rw [r3, List.length_cons, unwind, hu]
    have hc : (carry t (without t) home day).grids = b.grids := by simp [carry, without, r3, hg]
    simp only [↓reduceIte, List.length_cons]
    rw [unwind, hown _ hc]
    exact hc
  obtain ⟨c, hc, hcg⟩ := hdone
  have self : sameGrid c own own = true := by
    have : ∀ p, sameWeeks p own own = true := fun p => (sameWeeks_iff p own own).2 rfl
    simp [sameGrid, this]
  unfold changeGrid
  dsimp only
  rw [hc]
  have hl : lastGrid c home = own := by simp [lastGrid, hcg, hg]
  rw [hl, self]
  simp [hcg, hg, withLast]

end CashFlux.BudgetWeeks
