/-
SPDX-License-Identifier: MIT

Dividing an amount in proportion to weights by largest remainders, lowest index first on a tie.
Go: money.Allocate.
-/
namespace CashFlux.Allocation

/-- A share under construction: what it has so far and the remainder that ranks it. -/
abbrev Part := Nat × Nat

def total (l : List Part) : Nat := (l.map Prod.fst).sum
def remainders (l : List Part) : Nat := (l.map Prod.snd).sum

def largest : List Part → Nat
  | [] => 0
  | p :: rest => max p.2 (largest rest)

/-- Give one unit to the first part with the largest remainder, and take it out of the running. -/
def award : List Part → List Part
  | [] => []
  | p :: rest => if 0 < p.2 ∧ largest rest ≤ p.2 then (p.1 + 1, 0) :: rest else p :: award rest

def awards : Nat → List Part → List Part
  | 0, l => l
  | n + 1, l => awards n (award l)

/-- Everyone's whole share, rounded down, with the remainder left over. -/
def floors (amount weightSum : Nat) (weights : List Nat) : List Part :=
  weights.map fun w => (amount * w / weightSum, amount * w % weightSum)

/-- The parts of `amount`, in the order of `weights`. -/
def allocate (amount : Nat) (weights : List Nat) : List Nat :=
  let start := floors amount weights.sum weights
  (awards (amount - total start) start).map Prod.fst

theorem largest_le_remainders (l : List Part) : largest l ≤ remainders l := by
  induction l with
  | nil => simp [largest, remainders]
  | cons p rest ih => simp [largest, remainders] at *; omega

theorem largest_pos (l : List Part) (h : 0 < remainders l) : 0 < largest l := by
  induction l with
  | nil => simp [remainders] at h
  | cons p rest ih =>
    simp only [remainders, List.map_cons, List.sum_cons, largest] at *
    by_cases hr : 0 < (rest.map Prod.snd).sum
    · have := ih hr; omega
    · omega

theorem award_step (l : List Part) (h : 0 < largest l) :
    total (award l) = total l + 1 ∧ remainders (award l) + largest l = remainders l := by
  induction l with
  | nil => simp [largest] at h
  | cons p rest ih =>
    unfold award
    split
    · rename_i c
      simp only [total, remainders, largest, List.map_cons, List.sum_cons]
      constructor <;> omega
    · rename_i c
      simp only [largest] at h
      have hr : 0 < largest rest := by omega
      obtain ⟨a, b⟩ := ih hr
      simp only [total, remainders, largest, List.map_cons, List.sum_cons] at *
      constructor <;> omega

theorem award_bound (l : List Part) (w : Nat) (hw : 0 < w) (h : ∀ p ∈ l, p.2 < w) :
    ∀ p ∈ award l, p.2 < w := by
  induction l with
  | nil => simp [award]
  | cons q rest ih =>
    unfold award
    split
    · intro p hp
      rcases List.mem_cons.mp hp with rfl | hp
      · exact hw
      · exact h p (List.mem_cons_of_mem _ hp)
    · intro p hp
      rcases List.mem_cons.mp hp with rfl | hp
      · exact h _ List.mem_cons_self
      · exact ih (fun p hp => h p (List.mem_cons_of_mem _ hp)) p hp

theorem largest_lt (l : List Part) (w : Nat) (hw : 0 < w) (h : ∀ p ∈ l, p.2 < w) :
    largest l < w := by
  induction l with
  | nil => simpa [largest]
  | cons p rest ih =>
    have a := h p List.mem_cons_self
    have b := ih fun q hq => h q (List.mem_cons_of_mem _ hq)
    simp only [largest]; omega

/-- Awarding `n` units raises the total by exactly `n` while the remainders can pay for them. -/
theorem awards_total (n w : Nat) (hw : 0 < w) :
    ∀ l : List Part, (∀ p ∈ l, p.2 < w) → n * w ≤ remainders l → total (awards n l) = total l + n := by
  induction n with
  | zero => intro l _ _; rfl
  | succ n ih =>
    intro l hl hr
    rw [Nat.succ_mul] at hr
    obtain ⟨a, b⟩ := award_step l (largest_pos l (by omega))
    have c := largest_lt l w hw hl
    have := ih (award l) (award_bound l w hw hl) (by omega)
    simp only [awards]
    omega

theorem floors_balance (amount w : Nat) (weights : List Nat) :
    total (floors amount w weights) * w + remainders (floors amount w weights) = amount * weights.sum := by
  induction weights with
  | nil => simp [floors, total, remainders]
  | cons x rest ih =>
    simp only [floors, total, remainders, List.map_cons, List.sum_cons, List.map_map] at *
    have h := Nat.div_add_mod (amount * x) w
    rw [Nat.mul_comm] at h
    rw [Nat.add_mul, Nat.mul_add]
    omega

/-- **Nothing is lost.** The parts add up to the amount, to the last unit. -/
theorem allocate_total (amount : Nat) (weights : List Nat) (hw : 0 < weights.sum) :
    (allocate amount weights).sum = amount := by
  have balance := floors_balance amount weights.sum weights
  have small : ∀ p ∈ floors amount weights.sum weights, p.2 < weights.sum := by
    intro p hp
    obtain ⟨x, _, rfl⟩ := List.mem_map.mp hp
    exact Nat.mod_lt _ hw
  have le : total (floors amount weights.sum weights) ≤ amount := by
    apply Nat.le_of_mul_le_mul_right _ hw
    omega
  have pays : (amount - total (floors amount weights.sum weights)) * weights.sum
      ≤ remainders (floors amount weights.sum weights) := by
    rw [Nat.sub_mul]; omega
  have := awards_total _ weights.sum hw _ small pays
  unfold allocate
  simp only [total] at *
  omega

/-- How a part may differ from the one it started as: untouched, or one unit more. -/
def Fair (before after : Part) : Prop :=
  after = before ∨ (0 < before.2 ∧ after = (before.1 + 1, 0))

theorem award_fair (l : List Part) (i : Nat) (before : Part) (h : l[i]? = some before) :
    ∃ after, (award l)[i]? = some after ∧ Fair before after := by
  induction l generalizing i with
  | nil => simp at h
  | cons p rest ih =>
    unfold award
    split
    · rename_i c
      cases i with
      | zero => simp at h; subst h; exact ⟨_, rfl, Or.inr ⟨c.1, rfl⟩⟩
      | succ i => simp at h; exact ⟨before, by simpa using h, Or.inl rfl⟩
    · cases i with
      | zero => simp at h; subst h; exact ⟨_, rfl, Or.inl rfl⟩
      | succ i => simp at h; simpa using ih i h

theorem awards_fair (n : Nat) : ∀ (l : List Part) (i : Nat) (before : Part), l[i]? = some before →
    ∃ after, (awards n l)[i]? = some after ∧ Fair before after := by
  induction n with
  | zero => intro l i before h; exact ⟨before, h, Or.inl rfl⟩
  | succ n ih =>
    intro l i before h
    obtain ⟨mid, hm, fm⟩ := award_fair l i before h
    obtain ⟨after, ha, fa⟩ := ih (award l) i mid hm
    refine ⟨after, ha, ?_⟩
    rcases fm with rfl | ⟨pos, rfl⟩
    · exact fa
    · rcases fa with rfl | ⟨bad, _⟩
      · exact Or.inr ⟨pos, rfl⟩
      · simp at bad

/-- **Fairness.** Every part is its exact proportion rounded down, or one unit more; and a weight
of zero receives nothing. -/
theorem allocate_fair (amount : Nat) (weights : List Nat) (i w : Nat) (h : weights[i]? = some w) :
    ∃ part, (allocate amount weights)[i]? = some part ∧
      (part = amount * w / weights.sum ∨ part = amount * w / weights.sum + 1) ∧
      (w = 0 → part = 0) := by
  have start : (floors amount weights.sum weights)[i]? =
      some (amount * w / weights.sum, amount * w % weights.sum) := by
    simp [floors, h]
  obtain ⟨after, ha, fair⟩ := awards_fair (amount - total (floors amount weights.sum weights)) _ i _ start
  refine ⟨after.1, by simp [allocate, ha], ?_, ?_⟩
  · rcases fair with rfl | ⟨_, rfl⟩ <;> simp
  · intro hz
    subst hz
    rcases fair with rfl | ⟨pos, rfl⟩
    · simp
    · simp at pos

end CashFlux.Allocation
