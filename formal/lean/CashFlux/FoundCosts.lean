/-
SPDX-License-Identifier: MIT

What a payment that was found in the transactions costs, which is the amount that is entered for it with one click:
- it lies between the lowest and the highest payment, whatever the amounts are;
- one odd payment does not change it: when more than half of the payments are the same, it is that amount;
- after a change of the price it is an amount from after the change, and a single dearer payment is no change;
- payments that are too far apart have no usual amount, and are not offered.

Amounts are sizes above zero, in the smallest unit of the main currency, the oldest first. How often the payments come,
and which payments belong together, are not part of this.

Go: internal/recurdiscover/{cost,stats}.go (analyzeCost, detectStep, sameLevel, medianInt64, madInt64).
-/
namespace CashFlux.FoundCosts

def sorted (l : List Nat) : List Nat := l.mergeSort (· ≤ ·)

/-- The payment in the middle, or halfway between the two in the middle, rounded down (`medianInt64`). -/
def median (l : List Nat) : Nat :=
  let s := sorted l
  if s.length % 2 = 1 then s.getD (s.length / 2) 0 else (s.getD (s.length / 2 - 1) 0 + s.getD (s.length / 2) 0) / 2

def apart (a b : Nat) : Nat := (a - b) + (b - a)

/-- How far a payment usually is from the one in the middle (`madInt64`). -/
def spread (l : List Nat) : Nat := median (l.map (apart · (median l)))

/-- The same price: not more than 6 % of the higher one apart (`sameLevel`). -/
def same (a b : Nat) : Bool := decide (100 * apart a b ≤ 6 * max a b)

inductive Kind where
  | fixed | banded | stepped
  deriving DecidableEq, Repr

structure Cost where
  kind : Kind
  typical : Nat
  low : Nat
  high : Nat
  tolerance : Nat := 0
  deriving DecidableEq, Repr

/-- The payments before and since the only change of the price, when both prices were paid at least twice
(`detectStep`). -/
def change : List Nat → Option (List Nat × List Nat)
  | [] => none
  | first :: rest =>
    let before := first :: rest.takeWhile (same · first)
    match rest.dropWhile (same · first) with
    | [] => none
    | new :: more => if 2 ≤ before.length ∧ 1 ≤ more.length ∧ more.all (same · new) then some (before, new :: more) else none

def lowest (l : List Nat) : Nat := (sorted l).headD 0
def highest (l : List Nat) : Nat := (sorted l).getLastD 0

/-- `analyzeCost`. -/
def cost (l : List Nat) : Option Cost :=
  if l = [] then none
  else if l.all (· == l.headD 0) then some ⟨.fixed, l.headD 0, l.headD 0, l.headD 0, 0⟩
  else match change l with
    | some (before, after) => some ⟨.stepped, median after, min (median before) (median after), max (median before) (median after), 0⟩
    | none => if 2 * spread l > median l then none else some ⟨.banded, median l, lowest l, highest l, spread l⟩

theorem mem_sorted {l : List Nat} {x : Nat} : x ∈ sorted l ↔ x ∈ l := (List.mergeSort_perm l _).mem_iff

theorem length_sorted (l : List Nat) : (sorted l).length = l.length := (List.mergeSort_perm l _).length_eq

theorem sorted_le (l : List Nat) : (sorted l).Pairwise (· ≤ ·) := by
  have h := List.pairwise_mergeSort (le := fun a b : Nat => decide (a ≤ b))
    (by intro a b c; simpa using Nat.le_trans) (by intro a b; simpa using Nat.le_total a b) l
  exact h.imp (by simp)

theorem getD_mem {l : List Nat} {i : Nat} (h : i < l.length) : l.getD i 0 ∈ l := by
  rw [List.getD_eq_getElem?_getD, List.getElem?_eq_getElem h]
  exact List.getElem_mem h

/-- **The usual amount is never beyond what was paid.** -/
theorem median_between {l : List Nat} {lo hi : Nat} (ne : l ≠ []) (h : ∀ x ∈ l, lo ≤ x ∧ x ≤ hi) :
    lo ≤ median l ∧ median l ≤ hi := by
  have pos : 0 < (sorted l).length := by rw [length_sorted]; exact List.length_pos_iff.2 ne
  have at' : ∀ i, i < (sorted l).length → lo ≤ (sorted l).getD i 0 ∧ (sorted l).getD i 0 ≤ hi :=
    fun i hi' => h _ (mem_sorted.1 (getD_mem hi'))
  unfold median
  dsimp only
  have a := at' ((sorted l).length / 2) (by omega)
  have b := at' ((sorted l).length / 2 - 1) (by omega)
  split <;> omega

/-- **The order of the payments does not matter** for the usual amount. -/
theorem median_perm {a b : List Nat} (h : a.Perm b) : median a = median b := by
  have e : sorted a = sorted b := by
    refine List.Perm.eq_of_pairwise (le := (· ≤ ·)) ?_ (sorted_le a) (sorted_le b) ?_
    · intro x y _ _ h1 h2; exact Nat.le_antisymm h1 h2
    · exact ((List.mergeSort_perm a _).trans h).trans (List.mergeSort_perm b _).symm
  unfold median
  rw [e]

/-- When a sorted list has a number more than half of the time, it stands at each place next to the middle. -/
theorem at_middle {s : List Nat} {v i : Nat} (order : s.Pairwise (· ≤ ·)) (many : s.length < 2 * s.count v)
    (low : s.length ≤ 2 * i + 2) (high : 2 * i ≤ s.length) (hi : i < s.length) : s.getD i 0 = v := by
  have cut : s.count v = (s.take i).count v + (s.drop i).count v := by
    rw [← List.count_append, List.take_append_drop]
  have cut' : s.count v = (s.take (i + 1)).count v + (s.drop (i + 1)).count v := by
    rw [← List.count_append, List.take_append_drop]
  have l1 := List.count_le_length (a := v) (l := s.take i)
  have l2 := List.count_le_length (a := v) (l := s.drop (i + 1))
  rw [List.length_take] at l1
  rw [List.length_drop] at l2
  have e : s.getD i 0 = s[i] := by rw [List.getD_eq_getElem?_getD, List.getElem?_eq_getElem hi]; rfl
  rw [e]
  have rel : ∀ a b (ha : a < s.length) (hb : b < s.length), a ≤ b → s[a] ≤ s[b] := by
    intro a b ha hb hab
    rcases Nat.lt_or_eq_of_le hab with h | h
    · exact List.pairwise_iff_getElem.1 order a b ha hb h
    · subst h; exact Nat.le_refl _
  -- A copy of v stands at i or after it, and one at i or before it.
  have after : v ∈ s.drop i := List.count_pos_iff.1 (by omega)
  have before : v ∈ s.take (i + 1) := List.count_pos_iff.1 (by omega)
  obtain ⟨j, hj, ej⟩ := List.mem_iff_getElem.1 after
  obtain ⟨k, hk, ek⟩ := List.mem_iff_getElem.1 before
  rw [List.getElem_drop] at ej
  rw [List.getElem_take] at ek
  rw [List.length_drop] at hj
  rw [List.length_take] at hk
  have h1 := rel i (i + j) hi (by omega) (by omega)
  have h2 := rel k i (by omega) hi (by omega)
  omega

/-- **One odd payment does not change the usual amount**: it is the one that was paid more than half of the time. -/
theorem median_of_most {l : List Nat} {v : Nat} (h : l.length < 2 * l.count v) : median l = v := by
  have c : (sorted l).count v = l.count v := (List.mergeSort_perm l _).count_eq v
  rw [← length_sorted, ← c] at h
  have le := List.count_le_length (a := v) (l := sorted l)
  unfold median
  dsimp only
  split
  · exact at_middle (sorted_le l) h (by omega) (by omega) (by omega)
  · rw [at_middle (sorted_le l) h (i := (sorted l).length / 2 - 1) (by omega) (by omega) (by omega),
      at_middle (sorted_le l) h (i := (sorted l).length / 2) (by omega) (by omega) (by omega)]
    omega

/-- **What a change of the price is.** The payments fall into two parts, each paid at least twice at one price, and the
first payment of the second part is not at the price of the first. -/
theorem change_spec {l before after : List Nat} (h : change l = some (before, after)) :
    before ++ after = l ∧ 2 ≤ before.length ∧ 2 ≤ after.length ∧
      (∀ x ∈ before, same x (before.headD 0) = true ∨ x = before.headD 0) ∧
      (∀ x ∈ after, same x (after.headD 0) = true ∨ x = after.headD 0) ∧
      same (after.headD 0) (before.headD 0) = false := by
  cases l with
  | nil => simp [change] at h
  | cons first rest =>
    unfold change at h
    dsimp only at h
    split at h
    · simp at h
    · rename_i new more e
      split at h
      · rename_i c
        obtain ⟨c1, c2, c3⟩ := c
        simp only [Option.some.injEq, Prod.mk.injEq] at h
        obtain ⟨h1, h2⟩ := h
        subst h1 h2
        refine ⟨?_, c1, by simp only [List.length_cons]; omega, ?_, ?_, ?_⟩
        · rw [← e, List.cons_append, List.takeWhile_append_dropWhile]
        · intro x hx
          rcases List.mem_cons.1 hx with hx | hx
          · exact Or.inr hx
          · exact Or.inl (List.all_eq_true.1 (List.all_takeWhile (p := (same · first)) (l := rest)) x hx)
        · intro x hx
          rcases List.mem_cons.1 hx with hx | hx
          · exact Or.inr hx
          · exact Or.inl (List.all_eq_true.1 c3 x hx)
        · have := List.head?_dropWhile_not (same · first) rest
          rw [e] at this
          simpa using this
      · simp at h

/-- **What is offered was really paid, or lies between two payments.** -/
theorem typical_between {l : List Nat} {c : Cost} (h : cost l = some c) {lo hi : Nat} (all : ∀ x ∈ l, lo ≤ x ∧ x ≤ hi) :
    lo ≤ c.typical ∧ c.typical ≤ hi := by
  unfold cost at h
  split at h
  · simp at h
  · rename_i ne
    split at h
    · have e := Option.some.inj h
      subst e
      cases l with
      | nil => exact absurd rfl ne
      | cons x r => exact all x (List.mem_cons_self ..)
    · split at h
      · rename_i before after e
        have e' := Option.some.inj h
        subst e'
        obtain ⟨h1, _, h3, _⟩ := change_spec e
        refine median_between (by intro z; subst z; simp at h3) fun x hx => all x ?_
        rw [← h1]
        exact List.mem_append_right _ hx
      · split at h
        · simp at h
        · have e' := Option.some.inj h
          subst e'
          exact median_between ne all

/-- **After a change of the price the amount is one from after it**: it does not mix the old price in. -/
theorem typical_since_change {l before after : List Nat} {c : Cost} (h : change l = some (before, after))
    (hc : cost l = some c) (kind : c.kind ≠ .fixed) {lo hi : Nat} (all : ∀ x ∈ after, lo ≤ x ∧ x ≤ hi) :
    lo ≤ c.typical ∧ c.typical ≤ hi := by
  obtain ⟨_, _, h3, _⟩ := change_spec h
  unfold cost at hc
  rw [h] at hc
  split at hc
  · simp at hc
  · split at hc
    · exact absurd (congrArg Cost.kind (Option.some.inj hc)).symm (by simpa using kind)
    · have e := Option.some.inj hc
      subst e
      exact median_between (by intro z; subst z; simp at h3) all

/-- **A payment that was dearer once is no new price**, also when it is the last one. -/
theorem last_alone {l : List Nat} {x : Nat} {before after : List Nat} (h : change (l ++ [x]) = some (before, after)) :
    ∃ y rest, after = y :: rest ∧ rest ≠ [] ∧ (same x y = true) := by
  obtain ⟨h1, _, h3, _, h5, _⟩ := change_spec h
  cases after with
  | nil => simp at h3
  | cons y rest =>
    cases rest with
    | nil => simp at h3
    | cons z r =>
      refine ⟨y, z :: r, rfl, by simp, ?_⟩
      have hl : (y :: z :: r).getLast? = some x := by
        have := congrArg List.getLast? h1
        simpa [List.getLast?_append] using this
      have mem : x ∈ y :: z :: r := List.mem_of_getLast? hl
      rcases h5 x mem with e | e
      · exact e
      · simp only [List.headD_cons] at e
        subst e
        unfold same apart
        simp

end CashFlux.FoundCosts
