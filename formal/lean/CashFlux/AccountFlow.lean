/-
SPDX-License-Identifier: MIT

What a stretch of days did to one account, as its drawer says it: what came in, what went out, what transfers brought
and took, and what is in none of these.
Go: accountflow.PeriodFlowChecked.
-/
namespace CashFlux.AccountFlow

/-- One entry of the account. `corrects` is an entry that only makes the balance right, `leftOut` one that is left out of
reports. -/
structure Entry where
  day : Int
  amount : Int
  transfer : Bool
  leftOut : Bool
  corrects : Bool
  deriving Repr

/-- What the drawer says. `rest` is what it does not add up: entries that are left out of reports and corrections.
`count` is how many are left out, for which it has a word. -/
structure Flow where
  in_ : Int
  out : Int
  brought : Int
  took : Int
  count : Nat
  rest : Int
  deriving Repr, DecidableEq

def none : Flow := ⟨0, 0, 0, 0, 0, 0⟩

/-- An entry counts from the first day until before the last one. -/
def within (first last : Int) (e : Entry) : Bool := decide (first ≤ e.day) && decide (e.day < last)

/-- One step of the loop in Go. -/
def step (first last : Int) (f : Flow) (e : Entry) : Flow :=
  if within first last e then
    if e.transfer then
      if 0 < e.amount then { f with brought := f.brought + e.amount } else { f with took := f.took - e.amount }
    else if e.leftOut || e.corrects then
      { f with count := f.count + (if e.corrects then 0 else 1), rest := f.rest + e.amount }
    else if 0 < e.amount then { f with in_ := f.in_ + e.amount }
    else { f with out := f.out - e.amount }
  else f

def flow (first last : Int) (entries : List Entry) : Flow := entries.foldl (step first last) none

/-- What the account holds before a day. -/
def before (opening day : Int) (entries : List Entry) : Int :=
  opening + ((entries.filter fun e => decide (e.day < day)).map Entry.amount).sum

/-- All that a flow says together. -/
def Flow.net (f : Flow) : Int := f.in_ - f.out + f.brought - f.took + f.rest

def moved (first last : Int) (entries : List Entry) : Int :=
  ((entries.filter (within first last)).map Entry.amount).sum

theorem step_net (first last : Int) (f : Flow) (e : Entry) :
    (step first last f e).net = f.net + (if within first last e then e.amount else 0) := by
  unfold step Flow.net
  repeat (first | split | (simp only []; omega) | omega)

theorem foldl_net (first last : Int) (entries : List Entry) :
    ∀ f : Flow, (entries.foldl (step first last) f).net = f.net + moved first last entries := by
  induction entries with
  | nil => intro f; simp [moved]
  | cons e rest ih =>
    intro f
    rw [List.foldl_cons, ih, step_net]
    unfold moved
    by_cases h : within first last e = true
    · simp only [h, ite_true, List.filter_cons_of_pos, List.map_cons, List.sum_cons]; omega
    · simp only [h, ite_false, Bool.false_eq_true, List.filter_cons_of_neg, not_false_eq_true]; omega

theorem before_split (opening first last : Int) (h : first ≤ last) (entries : List Entry) :
    before opening last entries = before opening first entries + moved first last entries := by
  unfold before moved
  induction entries with
  | nil => simp
  | cons e rest ih =>
    simp only [List.filter_cons, within]
    by_cases a : e.day < first
    · have b : e.day < last := by omega
      have c : ¬ first ≤ e.day := by omega
      simp only [a, b, c, decide_true, decide_false, Bool.false_and, ite_true, Bool.false_eq_true, ite_false, List.map_cons, List.sum_cons]
      omega
    · have c : first ≤ e.day := by omega
      by_cases b : e.day < last
      · simp only [a, b, c, decide_true, decide_false, Bool.true_and, ite_true, Bool.false_eq_true, ite_false, List.map_cons, List.sum_cons]
        omega
      · simp only [a, b, c, decide_true, decide_false, Bool.true_and, Bool.false_eq_true, ite_false]
        omega

/-- **The month ties out.** What the account held when it began, with what came in and went out, what transfers brought
and took and what the drawer does not add up, is what the account holds at its end. So no entry is lost and none counts
twice. -/
theorem flow_ties_out (opening first last : Int) (h : first ≤ last) (entries : List Entry) :
    before opening last entries = before opening first entries + (flow first last entries).net := by
  rw [before_split opening first last h, flow, foldl_net]
  simp [Flow.net, none]

/-- The four figures have no sign. -/
def Flow.fair (f : Flow) : Prop := 0 ≤ f.in_ ∧ 0 ≤ f.out ∧ 0 ≤ f.brought ∧ 0 ≤ f.took

theorem step_fair (first last : Int) (f : Flow) (e : Entry) (h : f.fair) : (step first last f e).fair := by
  unfold Flow.fair at *
  unfold step
  repeat (first | split | (simp only []; omega) | omega)

/-- **None of the four figures is below zero**, so "in" never hides something that went out. -/
theorem flow_fair (first last : Int) (entries : List Entry) : (flow first last entries).fair := by
  suffices h : ∀ f : Flow, f.fair → (entries.foldl (step first last) f).fair by
    exact h none (by simp [Flow.fair, none])
  induction entries with
  | nil => intro f h; exact h
  | cons e rest ih => intro f h; exact ih _ (step_fair first last f e h)

/-- **With nothing left out and nothing corrected the drawer explains the whole change.** -/
theorem flow_explains (opening first last : Int) (h : first ≤ last) (entries : List Entry)
    (plain : ∀ e ∈ entries, e.transfer = true ∨ (e.leftOut = false ∧ e.corrects = false)) :
    before opening last entries - before opening first entries
      = (flow first last entries).in_ - (flow first last entries).out
        + (flow first last entries).brought - (flow first last entries).took := by
  have ties := flow_ties_out opening first last h entries
  suffices r : (flow first last entries).rest = 0 by
    unfold Flow.net at ties; omega
  suffices all : ∀ f : Flow, f.rest = 0 → (entries.foldl (step first last) f).rest = 0 by
    exact all none rfl
  clear ties
  induction entries with
  | nil => intro f hf; exact hf
  | cons e rest ih =>
    intro f hf
    refine ih (fun x hx => plain x (List.mem_cons_of_mem _ hx)) _ ?_
    unfold step
    rcases plain e List.mem_cons_self with t | ⟨l, c⟩
    · simp only [t, ite_true]; repeat (first | split | exact hf)
    · simp only [l, c, Bool.or_false, Bool.false_eq_true, ite_false]; repeat (first | split | exact hf)

end CashFlux.AccountFlow
