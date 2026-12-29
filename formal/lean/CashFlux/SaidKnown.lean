/-
SPDX-License-Identifier: MIT

Which entries of a day a balance already had when somebody said it on that day. They look at the bank, say what there is,
and the entries of the day that are in the books by then are in it. What is typed for the day later comes on top.
Go: provisional.Said, onTop and Hold in internal/provisional/said.go.

`CashFlux.AccountPages` has what follows from the balances of several days.
-/
import CashFlux.Accounts

namespace CashFlux.SaidKnown

open CashFlux.Accounts

/-- One entry of the account, which is no correction. `arrived` is one that a file of the bank brought. -/
structure Entry where
  id : Nat
  day : Int
  amount : Int
  arrived : Bool
  deriving Repr

def sumOf (p : Entry → Bool) (rows : List Entry) : Int := ((rows.filter p).map Entry.amount).sum

/-- The entries of a day that somebody typed: `typedOn`. -/
def typed (day : Int) (e : Entry) : Bool := !e.arrived && decide (e.day = day)

/-- A balance that was said on the day itself. `entered` is what the entries came to that were typed by then, and `known`
are their ids. A balance from before those were kept, or that a device with an earlier version saved again, has none. -/
structure Said where
  day : Int
  stated : Int
  entered : Int
  known : List Nat
  deriving Repr

/-- What is kept when somebody says a balance: `provisional.Said`. -/
def say (day stated : Int) (rows : List Entry) : Said :=
  ⟨day, stated, sumOf (typed day) rows, (rows.filter (typed day)).map Entry.id⟩

/-- The same without the ids. -/
def Said.forgotten (s : Said) : Said := { s with known := [] }

/-- An entry of an earlier day that is given this day was in the balance too: `SaidBalance.Knowing`. Without the ids
nobody can note it, unless nothing was typed for the day by then. -/
def Said.knowing (s : Said) (id : Nat) : Said :=
  if s.known.isEmpty && s.entered != 0 || s.known.contains id then s else { s with known := id :: s.known }

/-- What was typed for the day after the balance was said: `onTop`. -/
def onTop (rows : List Entry) (s : Said) : Int :=
  if s.known.isEmpty then sumOf (typed s.day) rows - s.entered
  else sumOf (fun e => typed s.day e && !s.known.contains e.id) rows

/-- The correction of the day (`missing`). `booked` is what the corrections of earlier days come to. -/
def correction (owed : Bool) (opening booked : Int) (rows : List Entry) (s : Said) : Int :=
  Accounts.correction owed (opening + sumOf (fun e => decide (e.day ≤ s.day)) rows) s.stated - booked + onTop rows s

theorem sumOf_append (p : Entry → Bool) (a b : List Entry) : sumOf p (a ++ b) = sumOf p a + sumOf p b := by
  simp [sumOf, List.filter_append, List.map_append, List.sum_append]

theorem sumOf_none (p : Entry → Bool) (rows : List Entry) (h : ∀ e ∈ rows, p e = false) : sumOf p rows = 0 := by
  have : rows.filter p = [] := by
    rw [List.filter_eq_nil_iff]; intro e he; simp [h e he]
  simp [sumOf, this]

theorem sumOf_same (p q : Entry → Bool) (rows : List Entry) (h : ∀ e ∈ rows, p e = q e) : sumOf p rows = sumOf q rows := by
  simp only [sumOf]; rw [List.filter_congr h]

/-- **The day has the balance that was said for it, and what was typed for it since**, whatever the entries are. -/
theorem day_has_what_was_said (owed : Bool) (opening booked : Int) (rows : List Entry) (s : Said) :
    opening + sumOf (fun e => decide (e.day ≤ s.day)) rows + booked + correction owed opening booked rows s
      = flip owed s.stated + onTop rows s := by
  unfold correction Accounts.correction; omega

/-- What becomes of the entries after the balance was said: each stays, changes or goes, and keeps its id. None that was
not typed for the day is one of the day now; `moved_in` has those. -/
structure Changed (day : Int) (rows : List Entry) (becomes : Entry → Option Entry) : Prop where
  id : ∀ e ∈ rows, ∀ e', becomes e = some e' → e'.id = e.id
  day : ∀ e ∈ rows, ∀ e', becomes e = some e' → typed day e' = true → typed day e = true

theorem known_counts_nothing (day stated : Int) (rows : List Entry) (becomes : Entry → Option Entry)
    (h : Changed day rows becomes) :
    sumOf (fun e => typed day e && !(say day stated rows).known.contains e.id) (rows.filterMap becomes) = 0 := by
  apply sumOf_none
  intro e' he'
  obtain ⟨e, he, hb⟩ := List.mem_filterMap.mp he'
  by_cases ht : typed day e' = true
  · have : e'.id ∈ (say day stated rows).known := by
      rw [h.id e he e' hb]
      exact List.mem_map_of_mem (List.mem_filter.mpr ⟨he, h.day e he e' hb ht⟩)
    simpa [ht] using this
  · simp [ht]

theorem new_counts (day stated : Int) (rows new : List Entry) (fresh : ∀ n ∈ new, ∀ e ∈ rows, n.id ≠ e.id) :
    sumOf (fun e => typed day e && !(say day stated rows).known.contains e.id) new = sumOf (typed day) new := by
  apply sumOf_same
  intro n hn
  have : ¬ n.id ∈ (say day stated rows).known := by
    intro hin
    obtain ⟨e, he, hid⟩ := List.mem_map.mp hin
    exact fresh n hn e (List.mem_filter.mp he).1 hid.symm
  have hc : (say day stated rows).known.contains n.id = false := by
    simpa [List.contains_iff_mem] using this
  rw [hc]; simp

theorem nothing_typed (day stated : Int) (rows : List Entry) (h : (say day stated rows).known.isEmpty = true) :
    ∀ e ∈ rows, typed day e = false := by
  intro e he
  by_cases ht : typed day e = true
  · have hm : e.id ∈ (say day stated rows).known := List.mem_map_of_mem (List.mem_filter.mpr ⟨he, ht⟩)
    rw [List.isEmpty_iff.mp h] at hm
    simp at hm
  · simpa using ht

/-- **What was in the balance stays in it.** Whatever becomes of the entries that were there, only what is typed for the
day later comes on top: an entry of the morning that is corrected, deleted or given another day moves nothing. -/
theorem only_new_comes_on_top (day stated : Int) (rows new : List Entry) (becomes : Entry → Option Entry)
    (h : Changed day rows becomes) (fresh : ∀ n ∈ new, ∀ e ∈ rows, n.id ≠ e.id) :
    onTop (rows.filterMap becomes ++ new) (say day stated rows) = sumOf (typed day) new := by
  unfold onTop
  split
  · rename_i he
    have none := nothing_typed day stated rows he
    have was : sumOf (typed day) rows = 0 := sumOf_none _ _ none
    have now : sumOf (typed day) (rows.filterMap becomes) = 0 := by
      apply sumOf_none
      intro e' he'
      obtain ⟨e, hm, hb⟩ := List.mem_filterMap.mp he'
      by_cases ht : typed day e' = true
      · have := h.day e hm e' hb ht; rw [none e hm] at this; exact absurd this (by simp)
      · simpa using ht
    have d : (say day stated rows).day = day := rfl
    have e : (say day stated rows).entered = sumOf (typed day) rows := rfl
    rw [d, e, sumOf_append, was, now]; omega
  · have d : (say day stated rows).day = day := rfl
    rw [d, sumOf_append, known_counts_nothing day stated rows becomes h, new_counts day stated rows new fresh]; omega

/-- **An entry of an earlier day that is given this day was in the balance too**, once its id is kept
(`Said.knowing`): it counts nothing on top, whatever its amount is. -/
theorem moved_in (s : Said) (rows : List Entry) (e : Entry) (h : e.id ∈ s.known) :
    onTop (rows ++ [e]) s = onTop rows s := by
  have ne : s.known.isEmpty = false := by
    cases hk : s.known with
    | nil => rw [hk] at h; simp at h
    | cons a b => rfl
  unfold onTop
  rw [ne]
  simp only [Bool.false_eq_true, ite_false]
  rw [sumOf_append, sumOf_none _ [e]]
  · omega
  · intro x hx
    simp only [List.mem_singleton] at hx
    subst hx
    simp [h]

theorem knowing_keeps (s : Said) (id : Nat) (h : (s.known.isEmpty && s.entered != 0) = false) : id ∈ (s.knowing id).known := by
  unfold Said.knowing
  rw [h]
  simp only [Bool.false_or]
  split
  · rename_i hc; exact List.contains_iff_mem.mp hc
  · simp

/-! ### Without the ids -/

/-- **Without the ids a balance is wrong by exactly what the entries that were in it have changed by**, which is the rule
that the app had before it kept them. So data of an earlier version, and data that a device with one has saved again, never
has another balance than that version shows. -/
theorem forgotten_is_the_rule_of_before (day stated : Int) (rows new : List Entry) (becomes : Entry → Option Entry) :
    onTop (rows.filterMap becomes ++ new) (say day stated rows).forgotten
      = sumOf (typed day) new + (sumOf (typed day) (rows.filterMap becomes) - sumOf (typed day) rows) := by
  have k : (say day stated rows).forgotten.known.isEmpty = true := rfl
  have d : (say day stated rows).forgotten.day = day := rfl
  have e : (say day stated rows).forgotten.entered = sumOf (typed day) rows := rfl
  unfold onTop
  rw [k, d, e]
  simp only [ite_true]
  rw [sumOf_append]; omega

/-- **While nobody touched the entries that were there, nothing is lost with the ids.** -/
theorem forgotten_is_right_while_untouched (day stated : Int) (rows new : List Entry)
    (fresh : ∀ n ∈ new, ∀ e ∈ rows, n.id ≠ e.id) :
    onTop (rows ++ new) (say day stated rows).forgotten = onTop (rows ++ new) (say day stated rows) := by
  have keep := only_new_comes_on_top day stated rows new some
    ⟨fun _ _ _ h => by cases h; rfl, fun _ _ _ h ht => by cases h; exact ht⟩ fresh
  have old := forgotten_is_the_rule_of_before day stated rows new some
  rw [List.filterMap_some] at keep old
  rw [keep, old]; omega

end CashFlux.SaidKnown
