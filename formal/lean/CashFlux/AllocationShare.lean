/-
SPDX-License-Identifier: MIT

Splitting an amount over places that can only take so much, on Allocate.
Go: allocate.Each and allocate.InOrder.
-/
import CashFlux.Allocation

namespace CashFlux.AllocationShare

open CashFlux.Allocation

/-- A place: how much it counts beside the others, and the most it can take. -/
abbrev Place := Nat × Nat

/-- What the open places count. If none of them counts, all count the same. -/
def weights (places : List Place) : List Nat :=
  let counted := places.map fun p => if p.2 = 0 then 0 else p.1
  if counted.sum = 0 then places.map fun p => if p.2 = 0 then 0 else 1 else counted

/-- A place, with what it is offered, that can take no more than that. -/
def full (x : Place × Nat) : Bool := decide (0 < x.1.2 ∧ x.1.2 ≤ x.2)

def gets (x : Place × Nat) : Nat := if full x then x.1.2 else 0

def closed (x : Place × Nat) : Place := if full x then (x.1.1, 0) else x.1

/-- Offer everybody a part. Those that it fills get what they can take, and the others share what is
left in another round. -/
def each : Nat → Nat → List Place → List Nat
  | 0, _, places => places.map fun _ => 0
  | rounds + 1, amount, places =>
    if (weights places).sum = 0 then places.map fun _ => 0 else
    let offers := places.zip (allocate amount (weights places))
    if offers.any full then
      List.zipWith (· + ·) (offers.map gets) (each rounds (amount - (offers.map gets).sum) (offers.map closed))
    else allocate amount (weights places)

/-- The parts of `amount`, in the order of `places`. -/
def share (amount : Nat) (places : List Place) : List Nat := each (places.length + 1) amount places

/-- One after the other: each gets all it can take before the next. -/
def inOrder : Nat → List Nat → List Nat
  | _, [] => []
  | amount, most :: others => min amount most :: inOrder (amount - min amount most) others

theorem award_length (l : List Part) : (award l).length = l.length := by
  induction l with
  | nil => rfl
  | cons p rest ih => unfold award; split <;> simp [ih]

theorem awards_length (n : Nat) (l : List Part) : (awards n l).length = l.length := by
  induction n generalizing l with
  | zero => rfl
  | succ n ih => simp [awards, ih, award_length]

theorem allocate_length (amount : Nat) (w : List Nat) : (allocate amount w).length = w.length := by
  simp [allocate, awards_length, floors]

theorem weights_length (places : List Place) : (weights places).length = places.length := by
  unfold weights; simp only; split <;> simp

theorem zeros (places : List Place) : (places.map fun _ => 0).sum = 0 := by
  induction places <;> simp_all

theorem all_zero (l : List Nat) (h : l.sum = 0) : ∀ x ∈ l, x = 0 := by
  induction l with
  | nil => simp
  | cons a rest ih =>
    simp only [List.sum_cons] at h
    intro x hx
    rcases List.mem_cons.mp hx with rfl | hx
    · omega
    · exact ih (by omega) x hx

theorem weights_none (places : List Place) (h : (weights places).sum = 0) : ∀ p ∈ places, p.2 = 0 := by
  unfold weights at h
  simp only at h
  split at h
  · intro p hp
    have := all_zero _ h (if p.2 = 0 then 0 else 1) (List.mem_map.mpr ⟨p, hp, rfl⟩)
    split at this <;> simp_all
  · contradiction

theorem each_length (rounds amount : Nat) (places : List Place) :
    (each rounds amount places).length = places.length := by
  induction rounds generalizing amount places with
  | zero => simp [each]
  | succ n ih =>
    unfold each
    split
    · simp
    · simp only
      split
      · simp [ih, allocate_length, weights_length]
      · simp [allocate_length, weights_length]

theorem sum_zipWith (a b : List Nat) (h : a.length = b.length) :
    (List.zipWith (· + ·) a b).sum = a.sum + b.sum := by
  induction a generalizing b with
  | nil => cases b <;> simp_all
  | cons x a ih =>
    cases b with
    | nil => simp at h
    | cons y b => simp at h; simp [ih b h]; omega

theorem gets_le (offers : List (Place × Nat)) : (offers.map gets).sum ≤ (offers.map Prod.snd).sum := by
  induction offers with
  | nil => simp
  | cons x rest ih =>
    have : gets x ≤ x.2 := by unfold gets full; split <;> simp_all
    simp only [List.map_cons, List.sum_cons]; omega

theorem offers_le (amount : Nat) (places : List Place) (h : (weights places).sum ≠ 0) :
    ((places.zip (allocate amount (weights places))).map gets).sum ≤ amount := by
  have := gets_le (places.zip (allocate amount (weights places)))
  rw [List.map_snd_zip (by simp [allocate_length, weights_length]), allocate_total _ _ (by omega)] at this
  exact this

/-- **Nothing is lost or made up.** What the places get and what is left add up to the amount. -/
theorem each_total (rounds amount : Nat) (places : List Place) : (each rounds amount places).sum ≤ amount := by
  induction rounds generalizing amount places with
  | zero => simp [each, zeros]
  | succ n ih =>
    unfold each
    split
    · simp [zeros]
    · rename_i h
      simp only
      split
      · rw [sum_zipWith _ _ (by simp [each_length])]
        have a := offers_le amount places h
        have b := ih (amount - ((places.zip (allocate amount (weights places))).map gets).sum)
          ((places.zip (allocate amount (weights places))).map closed)
        omega
      · rw [allocate_total _ _ (by omega)]; exact Nat.le_refl _

theorem share_total (amount : Nat) (places : List Place) :
    (share amount places).sum + (amount - (share amount places).sum) = amount := by
  have := each_total (places.length + 1) amount places
  unfold share; omega

/-- What one place gets in a round with a full one, put together from its two parts. -/
theorem each_split (amount : Nat) (places : List Place) (i : Nat) (p : Place) (hp : places[i]? = some p)
    (rest : List Nat) (hr : rest.length = places.length) :
    ∃ offer s, (places.zip (allocate amount (weights places)))[i]? = some (p, offer) ∧ rest[i]? = some s ∧
      ((places.zip (allocate amount (weights places))).map closed)[i]? = some (closed (p, offer)) ∧
      (List.zipWith (· + ·) ((places.zip (allocate amount (weights places))).map gets) rest)[i]?
        = some (gets (p, offer) + s) := by
  have hi : i < places.length := (List.getElem?_eq_some_iff.mp hp).1
  have ho : i < (allocate amount (weights places)).length := by simpa [allocate_length, weights_length] using hi
  have z : (places.zip (allocate amount (weights places)))[i]? = some (p, (allocate amount (weights places))[i]) := by
    rw [List.getElem?_zip_eq_some]; exact ⟨hp, List.getElem?_eq_getElem ho⟩
  refine ⟨_, rest[i]'(by omega), z, List.getElem?_eq_getElem (by omega), by rw [List.getElem?_map, z]; rfl, ?_⟩
  rw [List.getElem?_zipWith, List.getElem?_map, z, List.getElem?_eq_getElem (by omega)]
  rfl

/-- **Nobody gets more than they can take.** -/
theorem each_most (rounds amount : Nat) (places : List Place) (i : Nat) (p : Place) (hp : places[i]? = some p) :
    ∃ s, (each rounds amount places)[i]? = some s ∧ s ≤ p.2 := by
  induction rounds generalizing amount places p with
  | zero => exact ⟨0, by simp [each, hp], Nat.zero_le _⟩
  | succ n ih =>
    unfold each
    split
    · exact ⟨0, by simp [hp], Nat.zero_le _⟩
    · simp only
      split
      · obtain ⟨offer, s, _, hs, hc, hsum⟩ := each_split amount places i p hp
          (each n (amount - ((places.zip (allocate amount (weights places))).map gets).sum)
            ((places.zip (allocate amount (weights places))).map closed))
          (by simp [each_length, allocate_length, weights_length])
        refine ⟨_, hsum, ?_⟩
        obtain ⟨s', hs', le⟩ := ih _ _ _ hc
        rw [hs] at hs'
        cases hs'
        unfold gets
        unfold closed at le
        split <;> simp_all
      · rename_i h none
        have hi : i < places.length := (List.getElem?_eq_some_iff.mp hp).1
        have ho : i < (allocate amount (weights places)).length := by simpa [allocate_length, weights_length] using hi
        refine ⟨_, List.getElem?_eq_getElem ho, ?_⟩
        have hw : (weights places)[i]? = some ((weights places)[i]'(by simpa [weights_length] using hi)) :=
          List.getElem?_eq_getElem _
        obtain ⟨part, hpart, _, zero⟩ := allocate_fair amount (weights places) i _ hw
        rw [List.getElem?_eq_getElem ho] at hpart
        cases hpart
        have member : (p, (allocate amount (weights places))[i]) ∈ places.zip (allocate amount (weights places)) :=
          List.mem_of_getElem? (i := i) (by rw [List.getElem?_zip_eq_some]; exact ⟨hp, List.getElem?_eq_getElem ho⟩)
        have notFull : full (p, (allocate amount (weights places))[i]) = false := by
          simp only [List.any_eq_true, not_exists, not_and, Bool.not_eq_true] at none
          exact none _ member
        by_cases room : p.2 = 0
        · have : (weights places)[i]? = some 0 := by
            unfold weights; simp only; split <;> simp [hp, room]
          rw [hw] at this
          have := zero (by simpa using this)
          omega
        · simp [full] at notFull
          have := notFull (by omega)
          omega

def openPlaces (places : List Place) : Nat := places.countP fun p => decide (0 < p.2)

theorem closed_le (offers : List (Place × Nat)) :
    openPlaces (offers.map closed) ≤ openPlaces (offers.map Prod.fst) := by
  induction offers with
  | nil => simp
  | cons x rest ih =>
    simp only [openPlaces, List.map_cons, List.countP_cons] at *
    have : (if decide (0 < (closed x).2) = true then 1 else 0) ≤ (if decide (0 < x.1.2) = true then 1 else 0 : Nat) := by
      unfold closed; split <;> simp
    omega

theorem closed_lt (offers : List (Place × Nat)) (h : offers.any full = true) :
    openPlaces (offers.map closed) < openPlaces (offers.map Prod.fst) := by
  induction offers with
  | nil => simp at h
  | cons x rest ih =>
    have le := closed_le rest
    simp only [openPlaces, List.map_cons, List.countP_cons] at *
    by_cases hx : full x = true
    · have a : (closed x).2 = 0 := by simp [closed, hx]
      have b : 0 < x.1.2 := by simp [full] at hx; exact hx.1
      have a : decide (0 < (closed x).2) = false := by simp [a]
      have b : decide (0 < x.1.2) = true := by simp [b]
      simp only [a, b, reduceIte, Bool.false_eq_true]; omega
    · have hr : rest.any full = true := by simpa [hx] using h
      have := ih hr
      have c : closed x = x.1 := by simp [closed, hx]
      rw [c]; omega

/-- With a round for every open place and one more, something is left only when all are full. -/
theorem each_full (rounds amount : Nat) (places : List Place) (enough : openPlaces places < rounds)
    (left : (each rounds amount places).sum < amount) (i : Nat) (p : Place) (hp : places[i]? = some p) :
    (each rounds amount places)[i]? = some p.2 := by
  induction rounds generalizing amount places p with
  | zero => omega
  | succ n ih =>
    unfold each at left ⊢
    split at left
    · rename_i h
      rw [ite_eq_left h]
      simp [hp, weights_none places h p (List.mem_of_getElem? hp)]
    · rename_i h
      rw [ite_eq_right h]
      simp only at left ⊢
      split at left
      · rename_i any
        rw [ite_eq_left any]
        have fst : (places.zip (allocate amount (weights places))).map Prod.fst = places :=
          List.map_fst_zip (by simp [allocate_length, weights_length])
        have fewer := closed_lt _ any
        rw [fst] at fewer
        rw [sum_zipWith _ _ (by simp [each_length])] at left
        obtain ⟨offer, s, _, hs, hc, hsum⟩ := each_split amount places i p hp
          (each n (amount - ((places.zip (allocate amount (weights places))).map gets).sum)
            ((places.zip (allocate amount (weights places))).map closed))
          (by simp [each_length, allocate_length, weights_length])
        rw [hsum]
        have := ih (amount - ((places.zip (allocate amount (weights places))).map gets).sum) _
          (by omega) (by omega) _ hc
        rw [hs] at this
        cases this
        congr 1
        unfold gets closed
        split <;> simp
      · rw [allocate_total _ _ (by omega)] at left; omega

/-- **What one place cannot take goes to the others.** Something is left only when every place has
all it can take. -/
theorem share_full (amount : Nat) (places : List Place) (left : (share amount places).sum < amount)
    (i : Nat) (p : Place) (hp : places[i]? = some p) : (share amount places)[i]? = some p.2 :=
  each_full _ _ _ (Nat.lt_succ_of_le List.countP_le_length) left i p hp

theorem share_most (amount : Nat) (places : List Place) (i : Nat) (p : Place) (hp : places[i]? = some p) :
    ∃ s, (share amount places)[i]? = some s ∧ s ≤ p.2 := each_most _ _ _ i p hp

theorem inOrder_total (amount : Nat) (most : List Nat) : (inOrder amount most).sum = min amount most.sum := by
  induction most generalizing amount with
  | nil => simp [inOrder]
  | cons m rest ih => simp only [inOrder, List.sum_cons, ih]; omega

/-- The next place gets something only when this one has all it can take. -/
theorem inOrder_first (amount m : Nat) (rest : List Nat) :
    inOrder amount (m :: rest) = min amount m :: inOrder (amount - min amount m) rest ∧
      (amount - min amount m ≠ 0 → min amount m = m) := ⟨rfl, by omega⟩

end CashFlux.AllocationShare
