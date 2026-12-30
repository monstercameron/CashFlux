/-
SPDX-License-Identifier: MIT

A household over time: how long the costs go back that people still owe each other for, how one person stands,
and what came in and went out day by day. `CashFlux.Settle` and `CashFlux.SharedCosts` have who pays whom.

Go: internal/kernel/household/settling.go (`owedFor`, `standing`), course.go (`course`, `finishCourse`).
-/
namespace CashFlux.HouseholdTime

/-! ### 1. The costs that people still owe each other for -/

/-- A cost somebody paid for others, or a payment between two, in one currency. `change` is what it does to the
balance of each person, in the order of the people. -/
structure Deal where
  day : Int
  cost : Bool
  change : List Int
  deriving Repr, DecidableEq

/-- The balances so far, how many costs there were since all were even, and the day of the first of them. -/
structure Since where
  nets : List Int
  costs : Nat
  first : Int
  deriving Repr, DecidableEq

def even (nets : List Int) : Bool := nets.all (· == 0)

def step (s : Since) (d : Deal) : Since :=
  let nets := List.zipWith (· + ·) s.nets d.change
  let first := if d.cost && s.costs == 0 then d.day else s.first
  let costs := if d.cost then s.costs + 1 else s.costs
  if even nets then ⟨nets, 0, 0⟩ else ⟨nets, costs, first⟩

def scan (s : Since) (oldestFirst : List Deal) : Since := oldestFirst.foldl step s

def none_ (people : Nat) : Since := ⟨List.replicate people 0, 0, 0⟩

theorem even_iff_replicate (nets : List Int) (h : even nets = true) : nets = List.replicate nets.length 0 := by
  induction nets with
  | nil => rfl
  | cons n rest ih =>
    simp only [even, List.all_cons, Bool.and_eq_true, beq_iff_eq] at h
    have := ih h.2
    simp only [List.length_cons, List.replicate_succ]
    rw [← this, h.1]

/-- When everyone is even, no cost counts any more. -/
theorem even_forgets (s : Since) (d : Deal) (h : even (step s d).nets = true) :
    (step s d).costs = 0 ∧ (step s d).first = 0 := by
  unfold step at h ⊢
  dsimp only at h ⊢
  by_cases he : even (List.zipWith (· + ·) s.nets d.change) = true
  · simp [he]
  · rw [ite_eq_right he] at h; exact absurd h he

/-- **Costs from before a day on which all were even are over**: what people owe each other for is what the
later costs and payments alone say. -/
theorem settled_costs_are_over (people : Nat) (old new : List Deal) (last : Deal)
    (hl : (scan (none_ people) (old ++ [last])).nets.length = people)
    (h : even (scan (none_ people) (old ++ [last])).nets = true) :
    scan (none_ people) (old ++ [last] ++ new) = scan (none_ people) new := by
  have hs : scan (none_ people) (old ++ [last]) = none_ people := by
    have e : scan (none_ people) (old ++ [last]) = step (scan (none_ people) old) last := by
      simp [scan, List.foldl_append]
    have h2 := even_forgets (scan (none_ people) old) last (by rw [← e]; exact h)
    have h3 := even_iff_replicate _ h
    rw [hl] at h3
    rw [← e] at h2
    generalize scan (none_ people) (old ++ [last]) = s at h2 h3 ⊢
    obtain ⟨nets, costs, first⟩ := s
    simp only at h2 h3
    rw [h3, h2.1, h2.2]
    rfl
  unfold scan at hs ⊢
  rw [List.foldl_append, hs]

/-- Every currency is settled on its own: the costs of all of them, and the earliest first day. -/
def owedFor : List Since → Nat × Int
  | [] => (0, 0)
  | s :: rest =>
    let later := owedFor rest
    if s.costs = 0 then later else (s.costs + later.1, if later.1 = 0 then s.first else min s.first later.2)

/-- **No currency's first cost is before the day that is shown.** -/
theorem owedFor_is_the_first (all : List Since) (s : Since) (h : s ∈ all) (hc : s.costs ≠ 0) :
    (owedFor all).1 ≠ 0 ∧ (owedFor all).2 ≤ s.first := by
  induction all with
  | nil => simp at h
  | cons a rest ih =>
    rcases List.mem_cons.mp h with rfl | hr
    · simp only [owedFor, ite_eq_right hc]
      refine ⟨by omega, ?_⟩
      split <;> omega
    · have ⟨h1, h2⟩ := ih hr
      simp only [owedFor]
      by_cases ha : a.costs = 0
      · rw [ite_eq_left ha]; exact ⟨h1, h2⟩
      · rw [ite_eq_right ha]
        refine ⟨by simp only; omega, ?_⟩
        simp only [ite_eq_right h1]
        omega

/-! ### 2. How one person stands -/

inductive Standing where
  | even | owes | owed | mixed
  deriving DecidableEq, Repr

/-- From the balances of a person, one for each currency: which way, and how much when that is one amount. -/
def standing (nets : List Int) : Standing × Nat :=
  match nets.filter (· != 0) with
  | [] => (.even, 0)
  | [n] => (if n < 0 then .owes else .owed, n.natAbs)
  | _ => (.mixed, 0)

/-- **Nobody is told to be even who owes something**, in whatever currency. -/
theorem even_means_even (nets : List Int) : (standing nets).1 = .even ↔ ∀ n ∈ nets, n = 0 := by
  unfold standing
  have hf : nets.filter (· != 0) = [] ↔ ∀ n ∈ nets, n = 0 := by
    rw [List.filter_eq_nil_iff]; simp
  rw [← hf]
  generalize nets.filter (· != 0) = l
  match l with
  | [] => simp
  | [n] => simp; split <;> simp
  | _ :: _ :: _ => simp

/-! ### 3. Day by day -/

/-- An amount that came in or was spent on a day, counted from the first of the month (day 0); spending is below zero when money came back. -/
structure Entry where
  day : Int
  person : Nat
  income : Bool
  amount : Int
  deriving Repr, DecidableEq

/-- What came in for one person, or what they spent, from the first of the month to a day. -/
def upTo (day : Int) (person : Nat) (income : Bool) (entries : List Entry) : Int :=
  (entries.map fun e => if (0 ≤ e.day ∧ e.day ≤ day) ∧ e.person = person ∧ e.income = income then e.amount else 0).sum

/-- What the picture shows of one person: no side is below zero. -/
def shown (came went : Int) : Int × Int :=
  if 0 ≤ came ∧ 0 ≤ went then (came, went)
  else if came - went < 0 then (0, went - came) else (came - went, 0)

/-- **The two sides leave exactly what the person kept, and none of them is below zero.** -/
theorem shown_keeps_the_rest (came went : Int) :
    (shown came went).1 - (shown came went).2 = came - went ∧ 0 ≤ (shown came went).1 ∧ 0 ≤ (shown came went).2 := by
  unfold shown
  split
  · omega
  · split <;> omega

/-- What came in less what went out, for everybody. -/
def kept (day : Int) (entries : List Entry) : Int :=
  (entries.map fun e => if 0 ≤ e.day ∧ e.day ≤ day then (if e.income then e.amount else -e.amount) else 0).sum

/-- **What the people kept is what the household kept**, every day: nothing that counts for somebody is lost. -/
theorem parts_leave_the_whole (day : Int) (people : Nat) (entries : List Entry) (h : ∀ e ∈ entries, e.person < people) :
    ((List.range people).map fun p => upTo day p true entries - upTo day p false entries).sum = kept day entries := by
  have single : ∀ (n q : Nat) (v : Int), q < n → ((List.range n).map fun p => if q = p then v else 0).sum = v := by
    intro n
    induction n with
    | zero => intro q v hq; omega
    | succ n ih =>
      intro q v hq
      rw [List.range_succ, List.map_append, List.sum_append]
      by_cases hn : q = n
      · subst hn
        have : ((List.range q).map fun p => if q = p then v else 0).sum = 0 := by
          have hz : ((List.range q).map fun p => if q = p then v else 0) = (List.range q).map fun _ => (0 : Int) := by
            apply List.map_congr_left
            intro p hp
            have := List.mem_range.mp hp
            rw [ite_eq_right (by omega)]
          rw [hz]
          generalize List.range q = l
          induction l with
          | nil => rfl
          | cons _ _ ih => simpa using ih
        rw [this]; simp
      · rw [ih q v (by omega)]; simp [hn]
  induction entries with
  | nil =>
    simp only [upTo, kept, List.map_nil, List.sum_nil, Int.sub_self]
    generalize List.range people = l
    induction l with
    | nil => rfl
    | cons _ _ ih => simpa using ih
  | cons e rest ih =>
    have hr := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    have he := h e (List.mem_cons_self ..)
    have hsplit : ((List.range people).map fun p => upTo day p true (e :: rest) - upTo day p false (e :: rest))
        = (List.range people).map fun p =>
          (if e.person = p then (if 0 ≤ e.day ∧ e.day ≤ day then (if e.income then e.amount else -e.amount) else 0) else 0)
            + (upTo day p true rest - upTo day p false rest) := by
      apply List.map_congr_left
      intro p _
      simp only [upTo, List.map_cons, List.sum_cons]
      by_cases h1 : 0 ≤ e.day ∧ e.day ≤ day <;> by_cases h2 : e.person = p <;> cases h3 : e.income <;> simp [h1, h2] <;> omega
    have hadd : ∀ (f g : Nat → Int) (l : List Nat), (l.map fun p => f p + g p).sum = (l.map f).sum + (l.map g).sum := by
      intro f g l
      induction l with
      | nil => rfl
      | cons x xs ih => simp only [List.map_cons, List.sum_cons, ih]; omega
    rw [hsplit, hadd, hr, single people e.person _ he]
    simp [kept]

end CashFlux.HouseholdTime
