/-
SPDX-License-Identifier: MIT

Even signed apportionment of an integer minor-unit amount across household owners:
exact conservation, at-most-one-unit spread, sign preservation, sign symmetry, and
stable front-loaded remainder order.
Go: memberallocation.SplitAmount in internal/memberallocation/split.go.
-/
namespace CashFlux.MemberSplit

/-- One owner's share at 0-based index `i` out of `n` owners (`n > 0`).
Mirrors the loop body of `memberallocation.SplitAmount` using Go's truncation-toward-zero
division (`Int.tdiv`) and remainder (`Int.tmod`). -/
def splitShare (amount : Int) (n i : Nat) : Int :=
  let base := amount.tdiv n
  let rem := (amount.tmod n).natAbs
  if i < rem then
    if amount < 0 then base - 1 else base + 1
  else
    base

/-- Divide `amount` evenly across `n` owners in order.
Mirrors `memberallocation.SplitAmount` in `internal/memberallocation/split.go`. -/
def splitAmount (amount : Int) (n : Nat) : List Int :=
  if n = 0 then [] else (List.range n).map (splitShare amount n)

/-- Length matches owner count. -/
theorem splitAmount_length (amount : Int) (n : Nat) :
    (splitAmount amount n).length = n := by
  unfold splitAmount
  split
  · subst_vars; rfl
  · simp

/-- Splitting across one owner returns the whole amount unchanged. -/
theorem splitAmount_single (amount : Int) :
    splitAmount amount 1 = [amount] := by
  unfold splitAmount splitShare
  have h1 : ((1 : Nat) : Int) = 1 := rfl
  simp only [Nat.one_ne_zero, ↓reduceIte, List.range_succ, List.range_zero, List.nil_append,
    List.map_cons, List.map_nil, h1, Int.tdiv_one, Int.tmod_one, Int.natAbs_zero,
    Nat.not_lt_zero]

private theorem tdiv_tmod_identity (a : Int) (n : Nat) (hn : 0 < n) :
    a.tdiv n * (n : Int) + a.tmod n = a ∧
    (a.tmod n).natAbs < n ∧
    (0 ≤ a → 0 ≤ a.tdiv n ∧ 0 ≤ a.tmod n) ∧
    (a ≤ 0 → a.tdiv n ≤ 0 ∧ a.tmod n ≤ 0) := by
  have h1 : (n : Int) * a.tdiv n + a.tmod n = a := Int.mul_tdiv_add_tmod a n
  have hlt : (a.tmod n).natAbs < n := by
    rw [Int.natAbs_tmod]
    exact Nat.mod_lt a.natAbs hn
  have hcomm : a.tdiv n * (n : Int) = (n : Int) * a.tdiv n := Int.mul_comm ..
  refine ⟨by omega, hlt, ?_, ?_⟩
  · intro ha
    cases a with
    | ofNat m =>
      change 0 ≤ ((m / n : Nat) : Int) ∧ 0 ≤ ((m % n : Nat) : Int)
      exact ⟨Int.natCast_nonneg _, Int.natCast_nonneg _⟩
    | negSucc m => exact absurd ha (by omega)
  · intro ha
    cases a with
    | ofNat m =>
      have hm : m = 0 := Nat.eq_zero_of_le_zero (Int.ofNat_le.mp ha)
      subst hm
      simp [Int.zero_tdiv, Int.zero_tmod]
    | negSucc m =>
      change -(((m + 1) / n : Nat) : Int) ≤ 0 ∧ -(((m + 1) % n : Nat) : Int) ≤ 0
      exact ⟨Int.neg_nonpos_of_nonneg (Int.natCast_nonneg _),
        Int.neg_nonpos_of_nonneg (Int.natCast_nonneg _)⟩

private theorem sum_range_step (k rem : Nat) (base delta : Int) :
    ((List.range k).map (fun i => if i < rem then base + delta else base)).sum =
    base * (k : Int) + delta * (min k rem : Nat) := by
  induction k with
  | zero => simp
  | succ m ih =>
    rw [List.range_succ, List.map_append, List.sum_append, ih, List.map_cons, List.map_nil,
      List.sum_cons, List.sum_nil, Int.add_zero]
    have hcast : ((m + 1 : Nat) : Int) = (m : Int) + 1 := by omega
    rw [hcast, Int.mul_add, Int.mul_one]
    by_cases hlt : m < rem
    · rw [ite_eq_left hlt]
      have hmin1 : min (m + 1) rem = m + 1 := Nat.min_eq_left (by omega)
      have hmin2 : min m rem = m := Nat.min_eq_left (by omega)
      rw [hmin1, hmin2, hcast, Int.mul_add, Int.mul_one]
      omega
    · rw [ite_eq_right hlt]
      have hmin1 : min (m + 1) rem = rem := Nat.min_eq_right (by omega)
      have hmin2 : min m rem = rem := Nat.min_eq_right (by omega)
      rw [hmin1, hmin2]
      omega

/-- **Exact conservation.** For EVERY signed integer `amount` and every positive number of owners
`n`, the shares add up to `amount`, to the cent. -/
theorem splitAmount_sum (amount : Int) (n : Nat) (hn : 0 < n) :
    (splitAmount amount n).sum = amount := by
  obtain ⟨hid, hlt, hpos, hneg⟩ := tdiv_tmod_identity amount n hn
  have hne : n ≠ 0 := by omega
  unfold splitAmount
  rw [ite_eq_right hne]
  by_cases ha : amount < 0
  · have hfn : splitShare amount n =
        fun i => if i < (amount.tmod n).natAbs then amount.tdiv n + (-1) else amount.tdiv n := by
      funext i
      unfold splitShare
      dsimp only
      rw [ite_eq_left ha]
      split <;> omega
    rw [hfn, sum_range_step, Nat.min_eq_right (Nat.le_of_lt hlt)]
    have hrem : -((amount.tmod n).natAbs : Int) = amount.tmod n := by
      have := (hneg (by omega)).2; omega
    omega
  · have hfn : splitShare amount n =
        fun i => if i < (amount.tmod n).natAbs then amount.tdiv n + 1 else amount.tdiv n := by
      funext i
      unfold splitShare
      dsimp only
      rw [ite_eq_right ha]
    rw [hfn, sum_range_step, Nat.min_eq_right (Nat.le_of_lt hlt)]
    have hrem : ((amount.tmod n).natAbs : Int) = amount.tmod n := by
      have := (hpos (by omega)).2; omega
    omega

/-- **Fairness (spread at most one minor unit).** Any two shares in the split differ by at most
one minor unit (`|s1 - s2| ≤ 1`). -/
theorem splitAmount_diff_le_one (amount : Int) (n : Nat) {s1 s2 : Int}
    (h1 : s1 ∈ splitAmount amount n) (h2 : s2 ∈ splitAmount amount n) :
    -1 ≤ s1 - s2 ∧ s1 - s2 ≤ 1 := by
  unfold splitAmount at h1 h2
  by_cases hz : n = 0
  · rw [ite_eq_left hz] at h1; simp at h1
  · rw [ite_eq_right hz] at h1 h2
    obtain ⟨i1, _, rfl⟩ := List.mem_map.mp h1
    obtain ⟨i2, _, rfl⟩ := List.mem_map.mp h2
    unfold splitShare
    dsimp only
    split <;> split <;> (try split) <;> omega

/-- **Sign preservation.** Non-negative amounts produce only non-negative shares, non-positive
amounts produce only non-positive shares, and zero produces only zeros. -/
theorem splitAmount_keeps_sign (amount : Int) (n : Nat) (hn : 0 < n) {s : Int}
    (hs : s ∈ splitAmount amount n) :
    (0 ≤ amount → 0 ≤ s) ∧ (amount ≤ 0 → s ≤ 0) ∧ (amount = 0 → s = 0) := by
  obtain ⟨_, _, hpos, hneg⟩ := tdiv_tmod_identity amount n hn
  have hne : n ≠ 0 := by omega
  unfold splitAmount at hs
  rw [ite_eq_right hne] at hs
  obtain ⟨i, _, rfl⟩ := List.mem_map.mp hs
  unfold splitShare
  dsimp only
  refine ⟨fun ha => ?_, fun ha => ?_, fun ha => ?_⟩
  · have hb := (hpos ha).1
    split
    · rw [ite_eq_right (by omega)]; omega
    · exact hb
  · have hb := (hneg ha).1
    by_cases hlt : amount < 0
    · split
      · omega
      · exact hb
    · have hz : amount = 0 := by omega
      subst hz
      simp [Int.zero_tdiv, Int.zero_tmod]
  · subst ha
    simp [Int.zero_tdiv, Int.zero_tmod]

/-- **Sign symmetry.** Splitting `-amount` produces the exact elementwise negation of splitting
`amount`. -/
theorem splitAmount_neg (amount : Int) (n : Nat) :
    splitAmount (-amount) n = (splitAmount amount n).map (fun x => -x) := by
  unfold splitAmount
  by_cases hz : n = 0
  · simp [hz]
  · rw [ite_eq_right hz, ite_eq_right hz, List.map_map]
    congr 1
    funext i
    simp only [Function.comp_apply, splitShare, Int.neg_tdiv, Int.neg_tmod, Int.natAbs_neg]
    by_cases hlt : i < (amount.tmod n).natAbs
    · rw [ite_eq_left hlt, ite_eq_left hlt]
      rcases Int.lt_trichotomy amount 0 with ha | ha | ha
      · rw [ite_eq_right (by omega), ite_eq_left ha]; omega
      · subst ha; simp [Int.zero_tmod] at hlt
      · rw [ite_eq_left (by omega), ite_eq_right (by omega)]; omega
    · rw [ite_eq_right hlt, ite_eq_right hlt]

/-- **Stable front-loaded order.** Earlier owners receive at least as large a magnitude as later
owners (`i ≤ j → |share(i)| ≥ |share(j)|`). -/
theorem splitAmount_front_loaded (amount : Int) (n i j : Nat) (hn : 0 < n) (hij : i ≤ j) :
    (splitShare amount n j).natAbs ≤ (splitShare amount n i).natAbs := by
  obtain ⟨_, _, hpos, hneg⟩ := tdiv_tmod_identity amount n hn
  unfold splitShare
  dsimp only
  by_cases hj : j < (amount.tmod n).natAbs
  · have hi : i < (amount.tmod n).natAbs := by omega
    rw [ite_eq_left hj, ite_eq_left hi]
    exact Nat.le_refl _
  · rw [ite_eq_right hj]
    by_cases hi : i < (amount.tmod n).natAbs
    · rw [ite_eq_left hi]
      by_cases ha : amount < 0
      · rw [ite_eq_left ha]
        have hb := (hneg (by omega)).1
        omega
      · rw [ite_eq_right ha]
        have hb := (hpos (by omega)).1
        omega
    · rw [ite_eq_right hi]
      exact Nat.le_refl _

end CashFlux.MemberSplit
