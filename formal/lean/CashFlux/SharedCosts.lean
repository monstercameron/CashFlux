/-
SPDX-License-Identifier: MIT

Calculations of shared costs, splits, reports, tax estimates, and health/credit-health
primitives in slice 8:
1. Transaction splits by share (`internal/kernel/transactions/split.go`: divide, checkSplit, unevenBy)
2. Household shared cost splits & net-worth ownership (`internal/kernel/household/costs.go`, `worth.go`)
3. Receipt split proposals (`internal/receiptsplit/receiptsplit.go`: Propose, buildNote)
4. Household settling end-to-end (`internal/settle/even.go`: Balances, Even; `kernel/household/settling.go`)
5. Report lists, largest-N collapse & missing FX rates (`internal/kernel/reports/lists.go`)
6. Estimated tax (`internal/esttax/esttax.go`: For; `internal/kernel/reports/tax.go`: estimate)
7. Health & credit-health slice-8 primitives (`healthscore.Level`, `credithealth.checkedTarget`,
   `credithealth.monthsBetween`, `kernel/health/history.go`: compare)
-/
import CashFlux.Rounding
import CashFlux.Allocation
import CashFlux.Settle
import CashFlux.Lookback

namespace CashFlux.SharedCosts

open CashFlux CashFlux.Allocation CashFlux.Settle CashFlux.Lookback

/-! ### Shared list & arithmetic helpers -/

private theorem award_length_sc (l : List Allocation.Part) : (award l).length = l.length := by
  induction l with
  | nil => rfl
  | cons p rest ih => unfold award; split <;> simp [ih]

private theorem awards_length_sc (n : Nat) (l : List Allocation.Part) :
    (awards n l).length = l.length := by
  induction n generalizing l with
  | zero => rfl
  | succ n ih => simp [awards, ih, award_length_sc]

theorem allocate_length_sc (amount : Nat) (weights : List Nat) :
    (allocate amount weights).length = weights.length := by
  simp [allocate, awards_length_sc, floors]

theorem roundNat_mono_num {a b : Nat} (d : Nat) (h : a ≤ b) :
    roundNat a d ≤ roundNat b d := by
  unfold roundNat
  exact Nat.div_le_div_right (by omega)

theorem roundNat_zero (d : Nat) (hd : 0 < d) : roundNat 0 d = 0 := by
  unfold roundNat
  exact Nat.div_eq_of_lt (by omega)

theorem roundNat_exact (q d : Nat) (hd : 0 < d) : roundNat (q * d) d = q := by
  unfold roundNat
  have h : 2 * (q * d) + d = d + q * (2 * d) := by
    rw [Nat.add_comm, ← Nat.mul_assoc, Nat.mul_comm 2 q, Nat.mul_assoc]
  rw [h, Nat.add_mul_div_right d q (by omega : 0 < 2 * d), Nat.div_eq_of_lt (by omega : d < 2 * d),
    Nat.zero_add]

/-- `allocate` returns either the floor or (only when the remainder is positive) floor + 1,
and a weight of zero receives nothing. -/
private theorem allocate_fair_strict (amount : Nat) (weights : List Nat) (i w : Nat)
    (h : weights[i]? = some w) :
    ∃ p, (allocate amount weights)[i]? = some p ∧
      (p = amount * w / weights.sum ∨ (0 < amount * w % weights.sum ∧ p = amount * w / weights.sum + 1)) ∧
      (w = 0 → p = 0) := by
  have start : (floors amount weights.sum weights)[i]? =
      some (amount * w / weights.sum, amount * w % weights.sum) := by
    simp [floors, h]
  obtain ⟨after, ha, fair⟩ := awards_fair (amount - Allocation.total (floors amount weights.sum weights)) _ i _ start
  refine ⟨after.1, by simp [allocate, ha], ?_, ?_⟩
  · rcases fair with rfl | ⟨hpos, rfl⟩
    · exact Or.inl rfl
    · exact Or.inr ⟨hpos, rfl⟩
  · intro hz; subst hz
    rcases fair with rfl | ⟨hpos, rfl⟩
    · simp
    · simp at hpos

/-- Any part `p = floor(amount * w / W)` or (`0 < amount * w % W` and `p = floor + 1`) lies
strictly within `1` minor unit of the exact rational share `amount * w / W`. -/
private theorem fair_int_bounds (amount w W p : Nat) (hW : 0 < W)
    (hfair : p = amount * w / W ∨ (0 < amount * w % W ∧ p = amount * w / W + 1)) :
    -(W : Int) < (p : Int) * (W : Int) - (amount : Int) * (w : Int) ∧
    (p : Int) * (W : Int) - (amount : Int) * (w : Int) < (W : Int) := by
  have hdm : amount * w / W * W + amount * w % W = amount * w := by
    have h := Nat.div_add_mod (amount * w) W
    rw [Nat.mul_comm] at h; exact h
  have hmod : amount * w % W < W := Nat.mod_lt _ hW
  have hcast : ((amount * w / W : Nat) : Int) * (W : Int) + ((amount * w % W : Nat) : Int) =
      (amount : Int) * (w : Int) := by
    have h := congrArg (fun n : Nat => (n : Int)) hdm
    rw [Int.natCast_add, Int.natCast_mul, Int.natCast_mul] at h
    exact h
  rcases hfair with rfl | ⟨hpos, rfl⟩
  · omega
  · rw [Int.natCast_add, Int.natCast_one, Int.add_mul, Int.one_mul]
    omega

/-! ### 1. Transaction splits by share (`kernel/transactions/split.go`) -/

/-- Whole transaction in hundredths of a percent (`wholeShare = 100_00`). -/
def wholeShare : Nat := 10000

/-- Non-negative weight extracted from a share line (`none` or `≤ 0` becomes `0`). -/
def shareWeight : Option Int → Nat
  | none => 0
  | some s => if 0 < s then s.natAbs else 0

/-- Last index of an empty (`none`) share line, or `none` if every line has an explicit share. -/
def lastEmptyAux (idx : Nat) (cur : Option Nat) : List (Option Int) → Option Nat
  | [] => cur
  | none :: rest => lastEmptyAux (idx + 1) (some idx) rest
  | some _ :: rest => lastEmptyAux (idx + 1) cur rest

def lastEmpty (shares : List (Option Int)) : Option Nat :=
  lastEmptyAux 0 none shares

/-- Exact model of `divide` in `internal/kernel/transactions/split.go:162`.
When shares total at most 100.00% (`10000`), the missing share is appended as a trailing slack
weight so under-specified shares never absorb unallocated cents. When shares exceed 100.00%,
the total is scaled by `round(whole * given / 10000)` and allocated across the given weights. -/
def txDivide (whole : Nat) (shares : List (Option Int)) : List Nat :=
  let weights := shares.map shareWeight
  let given := weights.sum
  if wholeShare < given then
    let total := roundNat (whole * given) wholeShare
    allocate total weights
  else
    let parts := allocate whole (weights ++ [wholeShare - given])
    parts.take weights.length

/-- Output of `checkSplit` for a `ByShare` split (`internal/kernel/transactions/split.go:112`). -/
structure TxSplitCheck where
  amounts : List Nat
  rest : Nat
  over : Nat
  deriving DecidableEq, Repr

/-- Exact model of `checkSplit` (share mode) in `internal/kernel/transactions/split.go`. -/
def txCheckSplit (whole : Nat) (shares : List (Option Int)) : TxSplitCheck :=
  let raw := txDivide whole shares
  let givenAmt := raw.sum
  if whole < givenAmt then
    ⟨raw, 0, givenAmt - whole⟩
  else
    let rest := whole - givenAmt
    match lastEmpty shares with
    | none => ⟨raw, rest, 0⟩
    | some idx => ⟨raw.set idx rest, rest, 0⟩

theorem txDivide_length (whole : Nat) (shares : List (Option Int)) :
    (txDivide whole shares).length = shares.length := by
  unfold txDivide
  dsimp only
  split
  · rw [allocate_length_sc, List.length_map]
  · rw [List.length_take, allocate_length_sc]
    simp

private theorem sum_take_le {xs : List Nat} (k : Nat) : (xs.take k).sum ≤ xs.sum := by
  induction xs generalizing k with
  | nil => simp
  | cons x rest ih =>
    cases k with
    | zero => simp
    | succ m =>
      simp only [List.take_succ_cons, List.sum_cons]
      have := ih m
      omega

/-- **Under-or-full share sum bound**: when shares total at most 100.00%, the allocated parts
never exceed `whole`; when shares total exactly 100.00%, the parts sum to exact `whole`. -/
theorem txDivide_under_sum (whole : Nat) (shares : List (Option Int))
    (hle : (shares.map shareWeight).sum ≤ wholeShare) :
    (txDivide whole shares).sum ≤ whole ∧
    ((shares.map shareWeight).sum = wholeShare → (txDivide whole shares).sum = whole) := by
  unfold txDivide
  dsimp only
  rw [ite_eq_right (by omega : ¬(wholeShare < (shares.map shareWeight).sum))]
  have hwsum : (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum]).sum = wholeShare := by
    simp only [List.sum_append, List.sum_cons, List.sum_nil, Nat.add_zero]
    omega
  have hwpos : 0 < (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum]).sum := by
    rw [hwsum]; decide
  have htot := allocate_total whole (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum]) hwpos
  constructor
  · have htk := sum_take_le (xs := allocate whole (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum]))
      (shares.map shareWeight).length
    omega
  · intro heq
    have hzeroIdx : (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum])[(shares.map shareWeight).length]? = some 0 := by
      rw [List.getElem?_append_right (Nat.le_refl _)]
      simp [heq]
    obtain ⟨lastPart, hlast, _, hlastZero⟩ :=
      allocate_fair whole (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum])
        (shares.map shareWeight).length 0 hzeroIdx
    have hp0 : lastPart = 0 := hlastZero rfl
    have hplen : (allocate whole (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum])).length =
        (shares.map shareWeight).length + 1 := by
      rw [allocate_length_sc]; simp
    have hsplit : ∀ (l : List Nat) (k : Nat), l.length = k + 1 → l[k]? = some 0 →
        (l.take k).sum = l.sum := by
      intro l k hl hk
      induction l generalizing k with
      | nil => simp at hl
      | cons a rest ih =>
        cases k with
        | zero =>
          cases rest with
          | nil => simp at hk; subst hk; simp
          | cons _ _ => simp at hl
        | succ m =>
          simp only [List.length_cons] at hl
          simp only [List.getElem?_cons_succ] at hk
          simp only [List.take_succ_cons, List.sum_cons]
          rw [ih m (by omega) hk]
    rw [hsplit _ (shares.map shareWeight).length hplen (by simpa [hp0] using hlast), htot]

/-- **Over-100% shares conservation**: when shares total more than 100.00%, the allocated parts
sum to `round(whole * given / 10000)` which is at least `whole`, so `over = sum - whole`. -/
theorem txDivide_over_sum (whole : Nat) (shares : List (Option Int))
    (hgt : wholeShare < (shares.map shareWeight).sum) :
    let parts := txDivide whole shares
    parts.sum = roundNat (whole * (shares.map shareWeight).sum) wholeShare ∧
    whole ≤ parts.sum := by
  unfold txDivide
  dsimp only
  rw [ite_eq_left hgt]
  have hwpos : 0 < (shares.map shareWeight).sum := by unfold wholeShare at hgt; omega
  have htot := allocate_total (roundNat (whole * (shares.map shareWeight).sum) wholeShare)
    (shares.map shareWeight) hwpos
  have hmul : whole * wholeShare ≤ whole * (shares.map shareWeight).sum :=
    Nat.mul_le_mul_left whole (by omega)
  have hge : whole ≤ roundNat (whole * (shares.map shareWeight).sum) wholeShare := by
    have h1 := roundNat_mono_num wholeShare hmul
    rw [roundNat_exact whole wholeShare (by decide)] at h1
    exact h1
  exact ⟨htot, by omega⟩

private theorem lastEmptyAux_spec (idx : Nat) (cur : Option Nat) (shares : List (Option Int))
    (hcur : ∀ c, cur = some c → c < idx) :
    ∀ k, lastEmptyAux idx cur shares = some k →
      (cur = some k ∧ k < idx) ∨ (idx ≤ k ∧ k < idx + shares.length ∧ shares[k - idx]? = some none) := by
  induction shares generalizing idx cur with
  | nil =>
    intro k hk
    unfold lastEmptyAux at hk
    exact Or.inl ⟨hk, hcur k hk⟩
  | cons s rest ih =>
    intro k hk
    cases s with
    | none =>
      unfold lastEmptyAux at hk
      have hres := ih (idx + 1) (some idx) (fun c hc => by cases hc; omega) k hk
      rcases hres with ⟨heq, _⟩ | ⟨hlo, hhi, hget⟩
      · cases heq
        refine Or.inr ⟨Nat.le_refl _, by simp, ?_⟩
        simp
      · refine Or.inr ⟨by omega, by simp; omega, ?_⟩
        have hsub : k - idx = (k - (idx + 1)) + 1 := by omega
        rw [hsub]
        simpa using hget
    | some v =>
      unfold lastEmptyAux at hk
      have hres := ih (idx + 1) cur (fun c hc => by have := hcur c hc; omega) k hk
      rcases hres with ⟨heq, _⟩ | ⟨hlo, hhi, hget⟩
      · exact Or.inl ⟨heq, hcur k heq⟩
      · refine Or.inr ⟨by omega, by simp; omega, ?_⟩
        have hsub : k - idx = (k - (idx + 1)) + 1 := by omega
        rw [hsub]
        simpa using hget

private theorem lastEmpty_spec (shares : List (Option Int)) (idx : Nat)
    (h : lastEmpty shares = some idx) :
    idx < shares.length ∧ shares[idx]? = some none := by
  have hres := lastEmptyAux_spec 0 none shares (fun _ hc => by cases hc) idx h
  rcases hres with ⟨hc, _⟩ | ⟨_, hhi, hget⟩
  · cases hc
  · exact ⟨by omega, by simpa using hget⟩

private theorem sum_set_zero (l : List Nat) (idx val : Nat)
    (hget : l[idx]? = some 0) :
    (l.set idx val).sum = l.sum + val := by
  induction l generalizing idx with
  | nil => simp at hget
  | cons x rest ih =>
    cases idx with
    | zero =>
      simp at hget
      subst hget
      simp [List.set]
      omega
    | succ m =>
      simp only [List.getElem?_cons_succ] at hget
      simp only [List.set_cons_succ, List.sum_cons, ih m hget]
      omega

/-- **Per-part rounding bound (≤ 100%)**: when shares total at most 100.00%, every line `i` with
effective weight `w` gets a part strictly within 1 minor unit of `whole * w / 10000`, and a zero
or empty share gets `0`. -/
theorem txDivide_under_part_bound (whole : Nat) (shares : List (Option Int)) (i : Nat)
    (s : Option Int) (hle : (shares.map shareWeight).sum ≤ wholeShare) (hi : shares[i]? = some s) :
    ∃ p, (txDivide whole shares)[i]? = some p ∧
      -(wholeShare : Int) < (p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int) ∧
      (p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int) < (wholeShare : Int) ∧
      (shareWeight s = 0 → p = 0) := by
  unfold txDivide
  dsimp only
  rw [ite_eq_right (by omega : ¬(wholeShare < (shares.map shareWeight).sum))]
  have hiLt : i < shares.length := (List.getElem?_eq_some_iff.mp hi).1
  have hws : (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum])[i]? =
      some (shareWeight s) := by
    rw [List.getElem?_append_left (by simp [hiLt])]
    simp [hi]
  have hwsum : (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum]).sum = wholeShare := by
    simp only [List.sum_append, List.sum_cons, List.sum_nil, Nat.add_zero]
    omega
  obtain ⟨p, hp, hfair, hzero⟩ :=
    allocate_fair_strict whole (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum])
      i (shareWeight s) hws
  rw [hwsum] at hfair
  have htake : ((allocate whole (shares.map shareWeight ++ [wholeShare - (shares.map shareWeight).sum])).take
      (shares.map shareWeight).length)[i]? = some p := by
    rw [List.getElem?_take_of_lt (by simp [hiLt])]
    exact hp
  obtain ⟨hlo, hhi⟩ := fair_int_bounds whole (shareWeight s) wholeShare p (by decide) hfair
  exact ⟨p, htake, hlo, hhi, hzero⟩

/-- **Empty-line auto-balance**: when shares total at most 100.00% and an empty line exists,
`txCheckSplit` places `rest` onto that empty line so the resulting parts sum to exact `whole`. -/
theorem txCheckSplit_fills_empty (whole : Nat) (shares : List (Option Int)) (idx : Nat)
    (hle : (shares.map shareWeight).sum ≤ wholeShare) (hemp : lastEmpty shares = some idx) :
    (txCheckSplit whole shares).amounts.sum = whole ∧
    (txCheckSplit whole shares).over = 0 := by
  have hsumLe := (txDivide_under_sum whole shares hle).1
  obtain ⟨_, hnone⟩ := lastEmpty_spec shares idx hemp
  obtain ⟨p, hp, _, _, hpZero⟩ := txDivide_under_part_bound whole shares idx none hle hnone
  have hp0 : p = 0 := hpZero rfl
  subst hp0
  unfold txCheckSplit
  dsimp only
  rw [ite_eq_right (by omega : ¬(whole < (txDivide whole shares).sum)), hemp]
  dsimp only
  rw [sum_set_zero _ idx _ hp]
  omega

/-- **Per-part rounding bound (> 100%)**: when shares exceed 100.00%, every line `i` with weight `w`
is strictly within 1 minor unit of `scaled * w / given` and strictly within 2 minor units of
`whole * w / 10000`. -/
theorem txDivide_over_part_bound (whole : Nat) (shares : List (Option Int)) (i : Nat)
    (s : Option Int) (hgt : wholeShare < (shares.map shareWeight).sum) (hi : shares[i]? = some s) :
    let given := (shares.map shareWeight).sum
    let scaled := roundNat (whole * given) wholeShare
    ∃ p, (txDivide whole shares)[i]? = some p ∧
      -(given : Int) < (p : Int) * (given : Int) - (scaled : Int) * (shareWeight s : Int) ∧
      (p : Int) * (given : Int) - (scaled : Int) * (shareWeight s : Int) < (given : Int) ∧
      -(2 * wholeShare : Int) < (p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int) ∧
      (p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int) < (2 * wholeShare : Int) := by
  dsimp only
  unfold txDivide
  dsimp only
  rw [ite_eq_left hgt]
  have hws : (shares.map shareWeight)[i]? = some (shareWeight s) := by simp [hi]
  have hgivenPos : 0 < (shares.map shareWeight).sum := by unfold wholeShare at hgt; omega
  have hwLeGiven : shareWeight s ≤ (shares.map shareWeight).sum := by
    have hmem : shareWeight s ∈ shares.map shareWeight := List.mem_of_getElem? hws
    have haux : ∀ (x : Nat) (l : List Nat), x ∈ l → x ≤ l.sum := by
      intro x l hx
      induction l with
      | nil => simp at hx
      | cons a r ih =>
        rcases List.mem_cons.mp hx with rfl | hr
        · simp
        · have := ih hr; simp; omega
    exact haux _ _ hmem
  obtain ⟨p, hp, hfair, _⟩ :=
    allocate_fair_strict (roundNat (whole * (shares.map shareWeight).sum) wholeShare)
      (shares.map shareWeight) i (shareWeight s) hws
  obtain ⟨hlo1, hhi1⟩ :=
    fair_int_bounds (roundNat (whole * (shares.map shareWeight).sum) wholeShare)
      (shareWeight s) (shares.map shareWeight).sum p hgivenPos hfair
  have hrb := roundNat_bounds (whole * (shares.map shareWeight).sum) wholeShare (by decide)
  have hrb1 : 2 * (wholeShare : Int) * (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) -
      2 * (whole : Int) * ((shares.map shareWeight).sum : Int) ≤ (wholeShare : Int) := by
    have hle : ((2 * wholeShare * roundNat (whole * (shares.map shareWeight).sum) wholeShare : Nat) : Int) ≤
        ((2 * (whole * (shares.map shareWeight).sum) + wholeShare : Nat) : Int) :=
      Int.ofNat_le.mpr hrb.1
    simp only [Int.natCast_add, Int.natCast_mul] at hle
    have h2 : ((2 : Nat) : Int) = 2 := rfl
    rw [h2] at hle
    have : (2 : Int) * (whole : Int) * ((shares.map shareWeight).sum : Int) =
        (2 : Int) * ((whole : Int) * ((shares.map shareWeight).sum : Int)) := by ac_rfl
    omega
  have hrb2 : -(wholeShare : Int) ≤
      2 * (wholeShare : Int) * (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) -
      2 * (whole : Int) * ((shares.map shareWeight).sum : Int) := by
    have hlt : ((2 * (whole * (shares.map shareWeight).sum) : Nat) : Int) <
        ((2 * wholeShare * roundNat (whole * (shares.map shareWeight).sum) wholeShare + wholeShare : Nat) : Int) :=
      Int.ofNat_lt.mpr hrb.2
    simp only [Int.natCast_add, Int.natCast_mul] at hlt
    have h2 : ((2 : Nat) : Int) = 2 := rfl
    rw [h2] at hlt
    have : (2 : Int) * (whole : Int) * ((shares.map shareWeight).sum : Int) =
        (2 : Int) * ((whole : Int) * ((shares.map shareWeight).sum : Int)) := by ac_rfl
    omega
  have hcomb :
      -(2 * (wholeShare : Int) * ((shares.map shareWeight).sum : Int)) <
        ((p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int)) * ((shares.map shareWeight).sum : Int) ∧
      ((p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int)) * ((shares.map shareWeight).sum : Int) <
        2 * (wholeShare : Int) * ((shares.map shareWeight).sum : Int) := by
    have hmulP : 2 * ((p : Int) * ((shares.map shareWeight).sum : Int) -
        (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) * (shareWeight s : Int)) * (wholeShare : Int) <
        2 * ((shares.map shareWeight).sum : Int) * (wholeShare : Int) :=
      Int.mul_lt_mul_of_pos_right (by omega) (by decide : (0 : Int) < wholeShare)
    have hmulP2 : -(2 * ((shares.map shareWeight).sum : Int) * (wholeShare : Int)) <
        2 * ((p : Int) * ((shares.map shareWeight).sum : Int) -
        (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) * (shareWeight s : Int)) * (wholeShare : Int) := by
      have h := Int.mul_lt_mul_of_pos_right
        (show -(2 * ((shares.map shareWeight).sum : Int)) <
          2 * ((p : Int) * ((shares.map shareWeight).sum : Int) -
            (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) * (shareWeight s : Int)) by omega)
        (by decide : (0 : Int) < wholeShare)
      rwa [Int.neg_mul] at h
    have hmulS : (2 * (wholeShare : Int) * (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) -
        2 * (whole : Int) * ((shares.map shareWeight).sum : Int)) * (shareWeight s : Int) ≤
        (wholeShare : Int) * (shareWeight s : Int) :=
      Int.mul_le_mul_of_nonneg_right hrb1 (Int.natCast_nonneg _)
    have hmulS2 : -((wholeShare : Int) * (shareWeight s : Int)) ≤
        (2 * (wholeShare : Int) * (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) -
        2 * (whole : Int) * ((shares.map shareWeight).sum : Int)) * (shareWeight s : Int) := by
      have h := Int.mul_le_mul_of_nonneg_right hrb2 (Int.natCast_nonneg (shareWeight s))
      rwa [Int.neg_mul] at h
    have hwsLe : (wholeShare : Int) * (shareWeight s : Int) ≤ (wholeShare : Int) * ((shares.map shareWeight).sum : Int) :=
      Int.mul_le_mul_of_nonneg_left (Int.ofNat_le.mpr hwLeGiven) (by decide)
    have hident : 2 * (((p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int)) * ((shares.map shareWeight).sum : Int)) =
        2 * ((p : Int) * ((shares.map shareWeight).sum : Int) -
          (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) * (shareWeight s : Int)) * (wholeShare : Int) +
        (2 * (wholeShare : Int) * (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) -
          2 * (whole : Int) * ((shares.map shareWeight).sum : Int)) * (shareWeight s : Int) := by
      simp only [Int.sub_mul, Int.mul_sub]
      have h1 : 2 * ((p : Int) * (wholeShare : Int) * ((shares.map shareWeight).sum : Int)) =
          2 * ((p : Int) * ((shares.map shareWeight).sum : Int)) * (wholeShare : Int) := by ac_rfl
      have h2 : 2 * ((whole : Int) * (shareWeight s : Int) * ((shares.map shareWeight).sum : Int)) =
          2 * (whole : Int) * ((shares.map shareWeight).sum : Int) * (shareWeight s : Int) := by ac_rfl
      have h3 : 2 * ((roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) * (shareWeight s : Int)) * (wholeShare : Int) =
          2 * (wholeShare : Int) * (roundNat (whole * (shares.map shareWeight).sum) wholeShare : Int) * (shareWeight s : Int) := by ac_rfl
      rw [h1, h2, h3]; omega
    have hcomm : 2 * ((shares.map shareWeight).sum : Int) * (wholeShare : Int) =
        2 * (wholeShare : Int) * ((shares.map shareWeight).sum : Int) := by ac_rfl
    rw [hcomm] at hmulP hmulP2
    have hmul2 : 2 * (wholeShare : Int) * ((shares.map shareWeight).sum : Int) =
        2 * ((wholeShare : Int) * ((shares.map shareWeight).sum : Int)) := by ac_rfl
    rw [hmul2] at hmulP hmulP2 ⊢
    constructor <;> omega
  have hlo2 : -(2 * wholeShare : Int) < (p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int) := by
    have h := hcomb.1
    have hneg : (-(2 * (wholeShare : Int))) * ((shares.map shareWeight).sum : Int) =
        -(2 * (wholeShare : Int) * ((shares.map shareWeight).sum : Int)) := Int.neg_mul ..
    rw [← hneg] at h
    exact Int.lt_of_mul_lt_mul_right h (by omega)
  have hhi2 : (p : Int) * (wholeShare : Int) - (whole : Int) * (shareWeight s : Int) < (2 * wholeShare : Int) :=
    Int.lt_of_mul_lt_mul_right hcomb.2 (by omega)
  exact ⟨p, hp, hlo1, hhi1, hlo2, hhi2⟩

/-! ### 2. Household shared cost splits & net-worth ownership (`kernel/household/costs.go`, `worth.go`) -/

/-- Maximum parts per person (`mostParts = 1000`). -/
def mostParts : Nat := 1000

/-- Exact model of `checked.divide` (`internal/kernel/household/costs.go:250`) using `money.Allocate`. -/
def householdDivide (amount : Nat) (weights : List Nat) : List Nat :=
  allocate amount weights

/-- Exact model of `explains` (`internal/kernel/household/costs.go:105`): every saved part lies in
`[floor(amount * n / whole), floor(amount * n / whole) + 1]`, and `n = 0 → part = 0`. -/
def explains (amount : Nat) (weights parts : List Nat) : Bool :=
  let whole := weights.sum
  if whole = 0 || weights.length != parts.length || !weights.all (fun n => decide (n ≤ mostParts)) then
    false
  else
    (weights.zip parts).all fun (n, part) =>
      let low := amount * n / whole
      decide (low ≤ part ∧ part ≤ low + 1 ∧ (n = 0 → part = 0))

/-- **Exact cent conservation for household shared costs.** -/
theorem householdDivide_sum (amount : Nat) (weights : List Nat) (hw : 0 < weights.sum) :
    (householdDivide amount weights).sum = amount :=
  allocate_total amount weights hw

/-- **Per-part rounding bound for household shared costs**: every person's part is strictly within
1 minor unit of `amount * w / W`, and zero parts bear nothing. -/
theorem householdDivide_part_bound (amount : Nat) (weights : List Nat) (i w : Nat)
    (hw : 0 < weights.sum) (hi : weights[i]? = some w) :
    ∃ p, (householdDivide amount weights)[i]? = some p ∧
      -(weights.sum : Int) < (p : Int) * (weights.sum : Int) - (amount : Int) * (w : Int) ∧
      (p : Int) * (weights.sum : Int) - (amount : Int) * (w : Int) < (weights.sum : Int) ∧
      (w = 0 → p = 0) := by
  obtain ⟨p, hp, hfair, hzero⟩ := allocate_fair_strict amount weights i w hi
  obtain ⟨hlo, hhi⟩ := fair_int_bounds amount w weights.sum p hw hfair
  exact ⟨p, hp, hlo, hhi, hzero⟩

/-- **Self-consistency of `checked.divide` and `explains`**: every valid `ByParts` division
computed by `checked.divide` is always recognized by `explains`. -/
theorem householdDivide_explained (amount : Nat) (weights : List Nat)
    (hw : 0 < weights.sum) (hcap : ∀ n ∈ weights, n ≤ mostParts) :
    explains amount weights (householdDivide amount weights) = true := by
  unfold explains
  have hlen : weights.length = (householdDivide amount weights).length :=
    (allocate_length_sc amount weights).symm
  have hallCap : weights.all (fun n => decide (n ≤ mostParts)) = true := by
    rw [List.all_eq_true]
    intro n hn
    exact decide_eq_true (hcap n hn)
  have hne : (weights.sum = 0 || weights.length != (householdDivide amount weights).length ||
      !weights.all (fun n => decide (n ≤ mostParts))) = false := by
    simp [Nat.ne_of_gt hw, hlen, hallCap]
  simp only [hne, Bool.false_eq_true, ↓reduceIte, List.all_eq_true]
  intro pair hmem
  obtain ⟨i, hi, heq⟩ := List.mem_iff_getElem.mp hmem
  have hiW : i < weights.length := by rw [List.length_zip, Nat.min_eq_left (by omega)] at hi; exact hi
  have hiP : i < (householdDivide amount weights).length := by omega
  have hpair : pair = (weights[i], (householdDivide amount weights)[i]) := by
    rw [← heq, List.getElem_zip]
  have hwi : weights[i]? = some weights[i] := List.getElem?_eq_getElem hiW
  obtain ⟨p, hp, hfair, hzero⟩ := allocate_fair amount weights i weights[i] hwi
  have hpEq : (householdDivide amount weights)[i] = p := by
    have h1 : (allocate amount weights)[i]? = some (householdDivide amount weights)[i] :=
      List.getElem?_eq_getElem hiP
    rw [h1] at hp
    cases hp; rfl
  rw [hpair, hpEq]
  dsimp only
  refine decide_eq_true ⟨?_, ?_, hzero⟩
  · rcases hfair with rfl | rfl <;> omega
  · rcases hfair with rfl | rfl <;> omega

/-- Exact model of `owned` (`internal/kernel/household/worth.go:120`): turns an account's ownership
shares into positive weights (active members by ID, plus shared `0` for any remainder up to 100 or
departed members). -/
def ownedShares (ownerActive : Bool) (ownerId : Nat) (shares : List (Nat × Bool × Int)) :
    List (Nat × Nat) :=
  match shares with
  | [] => if ownerActive then [(ownerId, 100)] else [(0, 100)]
  | _ =>
    let kept := shares.filterMap fun p =>
      if decide (0 < p.2.2) && p.2.1 then some (p.1, p.2.2.natAbs) else none
    let given : Nat := (shares.map fun p => if 0 < p.2.2 then p.2.2.natAbs else 0).sum
    let gone : Nat := (shares.map fun p => if decide (0 < p.2.2) && !p.2.1 then p.2.2.natAbs else 0).sum
    let rest : Nat := gone + (100 - given)
    if 0 < rest then kept ++ [(0, rest)] else kept

/-- **Owned weights always have positive sum (`≥ 100`).** Discharges the positive-sum precondition
of `money.Allocate` in `household/worth.go:80`. -/
theorem ownedShares_sum_ge_100 (ownerActive : Bool) (ownerId : Nat)
    (shares : List (Nat × Bool × Int)) :
    100 ≤ ((ownedShares ownerActive ownerId shares).map Prod.snd).sum := by
  unfold ownedShares
  cases shares with
  | nil => cases ownerActive <;> simp
  | cons s rest =>
    have hpart : ∀ (l : List (Nat × Bool × Int)),
        ((l.filterMap fun p =>
            if decide (0 < p.2.2) && p.2.1 then some (p.1, p.2.2.natAbs) else none).map Prod.snd).sum +
        (l.map fun p => if decide (0 < p.2.2) && !p.2.1 then p.2.2.natAbs else 0).sum =
        (l.map fun p => if 0 < p.2.2 then p.2.2.natAbs else 0).sum := by
      intro l
      induction l with
      | nil => simp
      | cons x xs ih =>
        obtain ⟨id, act, pct⟩ := x
        by_cases hp : 0 < pct <;> cases act <;> simp [hp] at ih ⊢ <;> omega
    have h := hpart (s :: rest)
    dsimp only
    split
    · rw [List.map_append, List.sum_append, List.map_singleton, List.sum_singleton]
      omega
    · omega

/-- One account entering `household.worths`. -/
structure WorthAccount where
  worth : Int
  noRate : Bool
  currency : String
  ownerActive : Bool
  ownerId : Nat
  shares : List (Nat × Bool × Int)
  deriving DecidableEq, Repr

/-- Per-owner attributed lines `(ownerId, amount)` from one account (empty when unrated). -/
def WorthAccount.attributed (a : WorthAccount) : List (Nat × Int) :=
  if a.noRate then []
  else
    let parts := ownedShares a.ownerActive a.ownerId a.shares
    let amounts := allocateSigned a.worth (parts.map Prod.snd)
    (parts.map Prod.fst).zip amounts

/-- **Household net-worth conservation**: across any mix of rated and unrated accounts, the sum of
all member worths plus shared worth equals household net worth (`all.Amount`), to the cent. -/
theorem worthAccounts_conserve (accts : List WorthAccount) :
    ((accts.flatMap WorthAccount.attributed).map Prod.snd).sum =
      ((accts.filter fun a => !a.noRate).map (·.worth)).sum := by
  induction accts with
  | nil => simp
  | cons a rest ih =>
    simp only [List.flatMap_cons, List.map_append, List.sum_append, List.filter_cons, ih]
    cases hr : a.noRate
    · simp only [Bool.not_false, ↓reduceIte, List.map_cons, List.sum_cons]
      unfold WorthAccount.attributed
      simp only [hr, Bool.false_eq_true, ↓reduceIte]
      have hge := ownedShares_sum_ge_100 a.ownerActive a.ownerId a.shares
      have hlen : ((ownedShares a.ownerActive a.ownerId a.shares).map Prod.fst).length =
          (allocateSigned a.worth ((ownedShares a.ownerActive a.ownerId a.shares).map Prod.snd)).length := by
        rw [allocateSigned_length, List.length_map, List.length_map]
      rw [List.map_snd_zip (by omega), allocateSigned_sum a.worth _ (by omega)]
    · simp [WorthAccount.attributed, hr]

/-! ### 3. Receipt split proposal (`internal/receiptsplit/receiptsplit.go`) -/

/-- One extracted receipt line entering `receiptsplit.Propose`. -/
structure ReceiptLine where
  cat : String
  cur : String
  amount : Int
  deriving DecidableEq, Repr

/-- Note classification produced by `receiptsplit.buildNote`. -/
inductive ReceiptNote where
  | clean
  | overReceipt
  | underReceipt
  | unmatchedRemainder
  deriving DecidableEq, Repr

/-- Output of `receiptsplit.Propose`. -/
structure ReceiptProposal where
  splits : List (String × Int)
  remainder : Int
  matched : Nat
  note : ReceiptNote
  deriving DecidableEq, Repr

/-- Exact model of `buildNote` (`internal/receiptsplit/receiptsplit.go:170`). -/
def receiptBuildNote (receiptMag txnMag remainderMag : Int) : ReceiptNote :=
  let diff := receiptMag - txnMag
  if 0 < diff then .overReceipt
  else if diff < 0 then .underReceipt
  else if remainderMag ≠ 0 then .unmatchedRemainder
  else .clean

/-- Add `delta` to `cat` in an association list, appending `(cat, delta)` on first sight. -/
def addCatAmount (cat : String) (delta : Int) : List (String × Int) → List (String × Int)
  | [] => [(cat, delta)]
  | (c, a) :: rest =>
    if c == cat then (c, a + delta) :: rest
    else (c, a) :: addCatAmount cat delta rest

def groupReceiptFold (targetCat : String) (lineSign : Int) (items : List ReceiptLine) :
    List (String × Int) × Nat :=
  items.foldl (fun (acc, cnt) it =>
    if it.cat == "" || it.cat == targetCat then (acc, cnt)
    else (addCatAmount it.cat (lineSign * it.amount) acc, cnt + 1)) ([], 0)

/-- Exact model of `receiptsplit.Propose` (`internal/receiptsplit/receiptsplit.go:68`). -/
def receiptPropose (items : List ReceiptLine) (targetAmt : Int) (targetCur targetCat : String) :
    Option ReceiptProposal :=
  if items.isEmpty then none
  else if items.any (fun it => it.cur != "" && it.cur != targetCur) then none
  else
    let sign : Int := if targetAmt < 0 then -1 else 1
    let rawSum : Int := (items.map (·.amount)).sum
    let lineSign : Int := if rawSum < 0 then -1 else 1
    let receiptMag : Int := if rawSum < 0 then -rawSum else rawSum
    let (grouped, matched) := groupReceiptFold targetCat lineSign items
    let kept := grouped.filter fun p => decide (0 < p.2)
    if kept.isEmpty then none
    else
      let txnMag : Int := (targetAmt.natAbs : Int)
      let matchedMag : Int := (kept.map Prod.snd).sum
      let remainderMag : Int := txnMag - matchedMag
      let matchedSplits := kept.map fun (c, a) => (c, sign * a)
      let splits := if remainderMag ≠ 0 then matchedSplits ++ [(targetCat, sign * remainderMag)] else matchedSplits
      some ⟨splits, sign * remainderMag, matched, receiptBuildNote receiptMag txnMag remainderMag⟩

private theorem sum_scale_snd (s : Int) (l : List (String × Int)) :
    ((l.map fun p => (p.1, s * p.2)).map Prod.snd).sum = s * (l.map Prod.snd).sum := by
  induction l with
  | nil => simp
  | cons p rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    rw [Int.mul_add]

/-- **Exact cent conservation of `receiptsplit.Propose`**: whenever a proposal is made, the split
amounts add up to `targetAmt` to the cent (for expenses, income, and zero). -/
theorem receiptPropose_conserves (items : List ReceiptLine) (targetAmt : Int)
    (targetCur targetCat : String) (prop : ReceiptProposal)
    (h : receiptPropose items targetAmt targetCur targetCat = some prop) :
    (prop.splits.map Prod.snd).sum = targetAmt := by
  unfold receiptPropose at h
  by_cases hemp : items.isEmpty = true
  · simp [hemp] at h
  · rw [ite_eq_right hemp] at h
    by_cases hcur : items.any (fun it => it.cur != "" && it.cur != targetCur) = true
    · simp [hcur] at h
    · rw [ite_eq_right hcur] at h
      dsimp only at h
      let sign : Int := if targetAmt < 0 then -1 else 1
      let rawSum : Int := (items.map (·.amount)).sum
      let lineSign : Int := if rawSum < 0 then -1 else 1
      let kept := (groupReceiptFold targetCat lineSign items).1.filter fun p => decide (0 < p.2)
      by_cases hk : kept.isEmpty = true
      · simp [kept, lineSign, rawSum, hk] at h
      · have hneK : ¬((groupReceiptFold targetCat (if (items.map (·.amount)).sum < 0 then -1 else 1) items).1.filter
            fun p => decide (0 < p.2)).isEmpty = true := hk
        rw [ite_eq_right hneK] at h
        cases h
        have hsignMag : (if targetAmt < 0 then (-1 : Int) else 1) * (targetAmt.natAbs : Int) = targetAmt := by
          by_cases hn : targetAmt < 0
          · rw [ite_eq_left hn]; omega
          · rw [ite_eq_right hn]; omega
        dsimp only
        by_cases hrem : (targetAmt.natAbs : Int) - (kept.map Prod.snd).sum ≠ 0
        · rw [ite_eq_left hrem]
          simp only [List.map_append, List.sum_append, List.map_cons, List.map_nil, List.sum_cons,
            List.sum_nil, Int.add_zero]
          rw [sum_scale_snd, ← Int.mul_add]
          have hadd : (kept.map Prod.snd).sum + ((targetAmt.natAbs : Int) - (kept.map Prod.snd).sum) =
              (targetAmt.natAbs : Int) := by omega
          rw [hadd, hsignMag]
        · rw [ite_eq_right hrem]
          rw [sum_scale_snd]
          have heq : (kept.map Prod.snd).sum = (targetAmt.natAbs : Int) := by omega
          rw [heq, hsignMag]

/-- **Currency mismatch refusal**: any line in a different currency produces no proposal. -/
theorem receiptPropose_mismatch_rejected (items : List ReceiptLine) (targetAmt : Int)
    (targetCur targetCat : String)
    (hbad : ∃ it ∈ items, it.cur ≠ "" ∧ it.cur ≠ targetCur) :
    receiptPropose items targetAmt targetCur targetCat = none := by
  unfold receiptPropose
  by_cases hemp : items.isEmpty = true
  · simp [hemp]
  · rw [ite_eq_right hemp]
    have hany : items.any (fun it => it.cur != "" && it.cur != targetCur) = true := by
      rw [List.any_eq_true]
      obtain ⟨it, hit, h1, h2⟩ := hbad
      exact ⟨it, hit, by simp [bne_iff_ne, h1, h2]⟩
    simp [hany]

/-- **Opposite-sign remainder always warns the user**: whenever the auto-balanced remainder is
non-zero (in particular when matched lines exceed `|targetAmt|` and flip the remainder's sign),
`buildNote` never returns `clean`. -/
theorem receiptBuildNote_nonzero_remainder_warns (receiptMag txnMag remainderMag : Int)
    (hrem : remainderMag ≠ 0) :
    receiptBuildNote receiptMag txnMag remainderMag ≠ .clean := by
  unfold receiptBuildNote
  dsimp only
  split
  · decide
  · split
    · decide
    · simp

/-! ### 4. Household settling end-to-end (`internal/settle/even.go`) -/

/-- One cost or payment entering `settle.Balances`. -/
structure PaidEntry where
  payer : Nat
  parts : List (Nat × Nat)
  isPayment : Bool
  deriving DecidableEq, Repr

/-- Insert a person id into a deduplicated list. -/
def insertUnique (p : Nat) : List Nat → List Nat
  | [] => [p]
  | x :: rest => if x = p then x :: rest else x :: insertUnique p rest

private theorem mem_insertUnique (p q : Nat) (l : List Nat) :
    q ∈ insertUnique p l ↔ q = p ∨ q ∈ l := by
  induction l with
  | nil => simp [insertUnique]
  | cons x rest ih =>
    unfold insertUnique
    by_cases hx : x = p
    · subst hx; simp only [↓reduceIte, List.mem_cons]
      constructor
      · intro h; exact Or.inr h
      · rintro (rfl | h); exact Or.inl rfl; exact h
    · simp only [hx, ↓reduceIte, List.mem_cons, ih]
      constructor
      · rintro (rfl | rfl | h)
        · exact Or.inr (Or.inl rfl)
        · exact Or.inl rfl
        · exact Or.inr (Or.inr h)
      · rintro (rfl | rfl | h)
        · exact Or.inr (Or.inl rfl)
        · exact Or.inl rfl
        · exact Or.inr (Or.inr h)

private theorem nodup_insertUnique (p : Nat) (l : List Nat) (h : l.Nodup) :
    (insertUnique p l).Nodup := by
  induction l with
  | nil => simp [insertUnique]
  | cons x rest ih =>
    obtain ⟨hnot, hnd⟩ := List.nodup_cons.mp h
    unfold insertUnique
    by_cases hx : x = p
    · rw [ite_eq_left hx]; exact List.nodup_cons.mpr ⟨hnot, hnd⟩
    · rw [ite_eq_right hx]
      refine List.nodup_cons.mpr ⟨?_, ih hnd⟩
      intro hm
      rcases (mem_insertUnique p x rest).mp hm with rfl | hr
      · exact hx rfl
      · exact hnot hr

/-- Canonical deduplicated participant list of `entries`. -/
def peopleOf (entries : List PaidEntry) : List Nat :=
  entries.foldl (fun acc e =>
    let acc1 := insertUnique e.payer acc
    e.parts.foldl (fun a pt => insertUnique pt.1 a) acc1) []

/-- Flatten `PaidEntry` into `(payer, bearer, amount)` triples for `Settle.net`. -/
def flattenEntries (entries : List PaidEntry) : List (Nat × Nat × Int) :=
  entries.flatMap fun e => e.parts.map fun pt => (e.payer, pt.1, (pt.2 : Int))

/-- Per-person `(paid, part, gave, got)` accumulators mirroring `settle.Balances`. -/
def personPaid (p : Nat) (entries : List PaidEntry) : Int :=
  (entries.map fun e => if !e.isPayment && e.payer == p then ((e.parts.map Prod.snd).sum : Int) else 0).sum

def personPart (p : Nat) (entries : List PaidEntry) : Int :=
  (entries.map fun e => if !e.isPayment then ((e.parts.filter fun pt => pt.1 == p).map Prod.snd |>.sum : Int) else 0).sum

def personGave (p : Nat) (entries : List PaidEntry) : Int :=
  (entries.map fun e => if e.isPayment && e.payer == p then ((e.parts.map Prod.snd).sum : Int) else 0).sum

def personGot (p : Nat) (entries : List PaidEntry) : Int :=
  (entries.map fun e => if e.isPayment then ((e.parts.filter fun pt => pt.1 == p).map Prod.snd |>.sum : Int) else 0).sum

/-- Net balance of person `p` from `PaidEntry` list (`Paid - Part + Gave - Got`). -/
def personNet (p : Nat) (entries : List PaidEntry) : Int :=
  (personPaid p entries + personGave p entries) - (personPart p entries + personGot p entries)

private theorem net_append (p : Nat) (xs ys : List (Nat × Nat × Int)) :
    Settle.net p (xs ++ ys) = Settle.net p xs + Settle.net p ys := by
  induction xs with
  | nil => simp [Settle.net]
  | cons t rest ih =>
    obtain ⟨a, b, n⟩ := t
    simp only [List.cons_append, Settle.net, ih]
    omega

private theorem net_entry_parts (p payer : Nat) (parts : List (Nat × Nat)) :
    Settle.net p (parts.map fun pt => (payer, pt.1, (pt.2 : Int))) =
      (if payer = p then ((parts.map Prod.snd).sum : Int) else 0) -
      (((parts.filter fun pt => pt.1 == p).map Prod.snd).sum : Int) := by
  induction parts with
  | nil => simp [Settle.net]
  | cons pt rest ih =>
    obtain ⟨b, n⟩ := pt
    simp only [List.map_cons, Settle.net, ih, List.sum_cons, List.filter_cons]
    by_cases hp : p = payer <;> by_cases hb : p = b
    · subst hp; subst hb; simp; omega
    · subst hp; have hne : (b == p) = false := beq_false_of_ne (Ne.symm hb)
      simp [hne, hb]; omega
    · subst hb; have hne : ¬(payer = p) := Ne.symm hp
      simp [hp, hne]; omega
    · have hne1 : ¬(payer = p) := Ne.symm hp
      have hne2 : (b == p) = false := beq_false_of_ne (Ne.symm hb)
      simp [hp, hb, hne1, hne2]

/-- **`personNet` matches `Settle.net` identically.** -/
theorem personNet_eq_settle_net (p : Nat) (entries : List PaidEntry) :
    personNet p entries = Settle.net p (flattenEntries entries) := by
  unfold personNet personPaid personPart personGave personGot flattenEntries
  induction entries with
  | nil => simp [Settle.net]
  | cons e rest ih =>
    simp only [List.map_cons, List.sum_cons, List.flatMap_cons, net_append, net_entry_parts]
    cases he : e.isPayment <;> by_cases hp : e.payer = p
    · subst hp; simp at ih ⊢; omega
    · have hne : (e.payer == p) = false := beq_false_of_ne hp
      simp [hp, hne] at ih ⊢; omega
    · subst hp; simp at ih ⊢; omega
    · have hne : (e.payer == p) = false := beq_false_of_ne hp
      simp [hp, hne] at ih ⊢; omega

private theorem foldl_insertUnique_nodup {α : Type} (f : α → Nat) (xs : List α) (acc : List Nat)
    (h : acc.Nodup) : (xs.foldl (fun a x => insertUnique (f x) a) acc).Nodup := by
  induction xs generalizing acc with
  | nil => exact h
  | cons x rest ih => exact ih _ (nodup_insertUnique (f x) acc h)

private theorem foldl_insertUnique_mem {α : Type} (f : α → Nat) (xs : List α) (acc : List Nat) (q : Nat) :
    q ∈ xs.foldl (fun a x => insertUnique (f x) a) acc ↔ q ∈ acc ∨ ∃ x ∈ xs, f x = q := by
  induction xs generalizing acc with
  | nil => simp
  | cons x rest ih =>
    simp only [List.foldl_cons, ih, mem_insertUnique, List.mem_cons]
    constructor
    · rintro ((rfl | ha) | ⟨y, hy, rfl⟩)
      · exact Or.inr ⟨x, Or.inl rfl, rfl⟩
      · exact Or.inl ha
      · exact Or.inr ⟨y, Or.inr hy, rfl⟩
    · rintro (ha | ⟨y, rfl | hy, rfl⟩)
      · exact Or.inl (Or.inr ha)
      · exact Or.inl (Or.inl rfl)
      · exact Or.inr ⟨y, hy, rfl⟩

private theorem peopleOf_aux (entries : List PaidEntry) (acc : List Nat) (h : acc.Nodup) :
    let res := entries.foldl (fun a e => e.parts.foldl (fun b pt => insertUnique pt.1 b) (insertUnique e.payer a)) acc
    res.Nodup ∧ (∀ q ∈ acc, q ∈ res) ∧
    (∀ e ∈ entries, e.payer ∈ res ∧ ∀ pt ∈ e.parts, pt.1 ∈ res) := by
  induction entries generalizing acc with
  | nil => exact ⟨h, fun _ hx => hx, fun _ hm => by simp at hm⟩
  | cons e rest ih =>
    let acc1 := e.parts.foldl (fun b pt => insertUnique pt.1 b) (insertUnique e.payer acc)
    have hnd1 : acc1.Nodup := foldl_insertUnique_nodup Prod.fst e.parts _ (nodup_insertUnique e.payer acc h)
    obtain ⟨hndR, hsubR, hentR⟩ := ih acc1 hnd1
    refine ⟨hndR, ?_, ?_⟩
    · intro q hq
      apply hsubR
      exact (foldl_insertUnique_mem Prod.fst e.parts _ q).mpr (Or.inl ((mem_insertUnique e.payer q acc).mpr (Or.inr hq)))
    · intro x hx
      rcases List.mem_cons.mp hx with rfl | hx'
      · constructor
        · apply hsubR
          exact (foldl_insertUnique_mem Prod.fst x.parts _ x.payer).mpr
            (Or.inl ((mem_insertUnique x.payer x.payer acc).mpr (Or.inl rfl)))
        · intro pt hpt
          apply hsubR
          exact (foldl_insertUnique_mem Prod.fst x.parts _ pt.1).mpr (Or.inr ⟨pt, hpt, rfl⟩)
      · exact hentR x hx'

/-- **What people owe each other always sums to zero (unconditional)** — no external `Nodup` or
membership assumption is needed. -/
theorem balances_sum_zero (entries : List PaidEntry) :
    ((peopleOf entries).map fun p => personNet p entries).sum = 0 := by
  obtain ⟨hnd, _, hmem⟩ := peopleOf_aux entries [] List.nodup_nil
  have hnamed : ∀ x ∈ flattenEntries entries, x.1 ∈ peopleOf entries ∧ x.2.1 ∈ peopleOf entries := by
    intro x hx
    unfold flattenEntries at hx
    obtain ⟨e, he, hpt⟩ := List.mem_flatMap.mp hx
    obtain ⟨pt, hptm, rfl⟩ := List.mem_map.mp hpt
    exact ⟨(hmem e he).1, (hmem e he).2 pt hptm⟩
  have hsumEq : ∀ (ps : List Nat), (ps.map fun p => personNet p entries).sum =
      Settle.sumOver (fun p => Settle.net p (flattenEntries entries)) ps := by
    intro ps
    induction ps with
    | nil => rfl
    | cons p rest ih =>
      simp only [List.map_cons, List.sum_cons, Settle.sumOver]
      rw [personNet_eq_settle_net, ih]
  rw [hsumEq]
  exact Settle.net_zero (peopleOf entries) hnd (flattenEntries entries) hnamed

/-! #### End-to-end settling round-trip: applying `Settle.payments` leaves nobody owing -/

private theorem place_perm {α : Type} (before : α → α → Bool) (x : α) (l : List α) :
    (Settle.place before x l).Perm (x :: l) := by
  induction l with
  | nil => exact List.Perm.refl _
  | cons y rest ih =>
    unfold Settle.place
    split
    · exact (List.Perm.cons y ih).trans (List.Perm.swap x y rest)
    · exact List.Perm.refl _

private theorem sorted_perm {α : Type} (before : α → α → Bool) (l : List α) :
    (Settle.sorted before l).Perm l := by
  induction l with
  | nil => exact List.Perm.refl _
  | cons x rest ih =>
    unfold Settle.sorted
    simp only [List.foldr_cons]
    exact (place_perm before x _).trans (List.Perm.cons x ih)

private theorem total_perm {l m : Settle.Side} (h : l.Perm m) : Settle.total l = Settle.total m := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp [Settle.total, ih]
  | swap x y _ => simp [Settle.total]; omega
  | trans _ _ ih1 ih2 => exact ih1.trans ih2

private theorem held_perm (c : Nat) {l m : Settle.Side} (h : l.Perm m) :
    Settle.held c l = Settle.held c m := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp [Settle.held, ih]
  | swap x y _ => simp [Settle.held]; omega
  | trans _ _ ih1 ih2 => exact ih1.trans ih2

private theorem sent_perm (c : Nat) {l m : List (Nat × Nat × Nat)} (h : l.Perm m) :
    Settle.sent c l = Settle.sent c m := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp [Settle.sent, ih]
  | swap x y _ => simp [Settle.sent]; omega
  | trans _ _ ih1 ih2 => exact ih1.trans ih2

private theorem got_perm (c : Nat) {l m : List (Nat × Nat × Nat)} (h : l.Perm m) :
    Settle.got c l = Settle.got c m := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp [Settle.got, ih]
  | swap x y _ => simp [Settle.got]; omega
  | trans _ _ ih1 ih2 => exact ih1.trans ih2

private theorem owe_owed_balance (l : List (Nat × Int)) :
    (Settle.total ((l.filter fun p => decide (0 < p.2)).map fun p => (p.1, p.2.natAbs)) : Int) -
    (Settle.total ((l.filter fun p => decide (p.2 < 0)).map fun p => (p.1, p.2.natAbs)) : Int) =
    (l.map Prod.snd).sum := by
  induction l with
  | nil => simp [Settle.total]
  | cons x rest ih =>
    obtain ⟨idx, v⟩ := x
    simp only [List.filter_cons, List.map_cons, List.sum_cons]
    rcases Int.lt_trichotomy v 0 with hneg | rfl | hpos
    · have h1 : decide (0 < v) = false := by simp; omega
      have h2 : decide (v < 0) = true := by simp [hneg]
      simp only [h1, h2, Bool.false_eq_true, ↓reduceIte, List.map_cons, Settle.total]
      omega
    · simp; exact ih
    · have h1 : decide (0 < v) = true := by simp [hpos]
      have h2 : decide (v < 0) = false := by simp; omega
      simp only [h1, h2, Bool.false_eq_true, ↓reduceIte, List.map_cons, Settle.total]
      omega

private theorem held_unique_idx (c : Nat) (l : List (Nat × Int)) (hnd : (l.map Prod.fst).Nodup) :
    (∀ v, (c, v) ∈ l →
      Settle.held c ((l.filter fun p => decide (p.2 < 0)).map fun p => (p.1, p.2.natAbs)) =
        (if v < 0 then v.natAbs else 0) ∧
      Settle.held c ((l.filter fun p => decide (0 < p.2)).map fun p => (p.1, p.2.natAbs)) =
        (if 0 < v then v.natAbs else 0)) ∧
    (c ∉ l.map Prod.fst →
      Settle.held c ((l.filter fun p => decide (p.2 < 0)).map fun p => (p.1, p.2.natAbs)) = 0 ∧
      Settle.held c ((l.filter fun p => decide (0 < p.2)).map fun p => (p.1, p.2.natAbs)) = 0) := by
  induction l with
  | nil => simp [Settle.held]
  | cons x rest ih =>
    obtain ⟨idx, val⟩ := x
    simp only [List.map_cons] at hnd
    obtain ⟨hnot, hndR⟩ := List.nodup_cons.mp hnd
    obtain ⟨ihMem, ihNot⟩ := ih hndR
    constructor
    · intro v hv
      rcases List.mem_cons.mp hv with heq | hrest
      · cases heq
        obtain ⟨h1, h2⟩ := ihNot hnot
        simp only [List.filter_cons]
        rcases Int.lt_trichotomy val 0 with hneg | rfl | hpos
        · simp [Settle.held, h1, h2, hneg, show ¬(0 < val) by omega]
        · simp [h1, h2]
        · simp [Settle.held, h1, h2, hpos, show ¬(val < 0) by omega]
      · have hne : idx ≠ c := by
          intro hEq; subst hEq
          exact hnot (List.mem_map.mpr ⟨(idx, v), hrest, rfl⟩)
        obtain ⟨h1, h2⟩ := ihMem v hrest
        simp only [List.filter_cons]
        constructor
        · by_cases h : val < 0 <;> simp [h, Settle.held, hne, h1]
        · by_cases h : 0 < val <;> simp [h, Settle.held, hne, h2]
    · intro hcNot
      simp only [List.map_cons, List.mem_cons, not_or] at hcNot
      obtain ⟨hne, hnotR⟩ := hcNot
      obtain ⟨h1, h2⟩ := ihNot hnotR
      have hne' : idx ≠ c := Ne.symm hne
      simp only [List.filter_cons]
      constructor
      · by_cases h : val < 0 <;> simp [h, Settle.held, hne', h1]
      · by_cases h : 0 < val <;> simp [h, Settle.held, hne', h2]

private theorem map_fst_zip_range (nets : List Int) :
    ((List.range nets.length).zip nets).map Prod.fst = List.range nets.length :=
  List.map_fst_zip (by simp)

private theorem map_snd_zip_range (nets : List Int) :
    ((List.range nets.length).zip nets).map Prod.snd = nets :=
  List.map_snd_zip (by simp)

/-- **Settling with `Settle.payments` leaves nobody owing.**
For any list of zero-sum balances `nets`, applying every proposed payment `(from, to, amt)` in
`Settle.payments nets` brings EVERY person `i` to exact net balance `0`. -/
theorem settle_roundtrip_zero (nets : List Int) (hzero : nets.sum = 0)
    (i : Nat) (hi : i < nets.length) :
    nets[i] + (Settle.sent i (Settle.payments nets) : Int) -
      (Settle.got i (Settle.payments nets) : Int) = 0 := by
  let people := (List.range nets.length).zip nets
  let oweRaw := (people.filter fun p => decide (p.2 < 0)).map fun p => (p.1, p.2.natAbs)
  let owedRaw := (people.filter fun p => decide (0 < p.2)).map fun p => (p.1, p.2.natAbs)
  let owe := Settle.side oweRaw
  let owed := Settle.side owedRaw
  have hPermOwe : owe.Perm oweRaw := sorted_perm _ oweRaw
  have hPermOwed : owed.Perm owedRaw := sorted_perm _ owedRaw
  have hBal := owe_owed_balance people
  rw [map_snd_zip_range, hzero] at hBal
  have hRawEq : Settle.total oweRaw = Settle.total owedRaw := by
    have hInt : (Settle.total oweRaw : Int) = (Settle.total owedRaw : Int) := by
      dsimp only [oweRaw, owedRaw]
      omega
    exact Int.ofNat.inj hInt
  have hTotEq : Settle.total owe = Settle.total owed := by
    rw [total_perm hPermOwe, total_perm hPermOwed, hRawEq]
  have hPermPay : (Settle.payments nets).Perm (Settle.even (owe.length + owed.length) owe owed) :=
    sorted_perm _ _
  have hSent : Settle.sent i (Settle.payments nets) = Settle.held i oweRaw := by
    rw [sent_perm i hPermPay, Settle.even_sent i _ owe owed (Nat.le_refl _) hTotEq,
      held_perm i hPermOwe]
  have hGot : Settle.got i (Settle.payments nets) = Settle.held i owedRaw := by
    rw [got_perm i hPermPay, Settle.even_got i _ owe owed (Nat.le_refl _) hTotEq,
      held_perm i hPermOwed]
  have hnd : (people.map Prod.fst).Nodup := by
    rw [map_fst_zip_range]; exact List.nodup_range
  have hmem : (i, nets[i]) ∈ people := by
    have hidx : i < people.length := by simp [people, hi]
    have hget : people[i] = (i, nets[i]) := by simp [people]
    rw [← hget]
    exact List.getElem_mem hidx
  obtain ⟨hOweVal, hOwedVal⟩ := (held_unique_idx i people hnd).1 nets[i] hmem
  rw [hSent, hGot, hOweVal, hOwedVal]
  rcases Int.lt_trichotomy nets[i] 0 with hneg | hz | hpos
  · simp [hneg, show ¬(0 < nets[i]) by omega]; omega
  · simp [hz]
  · simp [hpos, show ¬(nets[i] < 0) by omega]; omega

/-- **End-to-end unconditional settling theorem**: starting from ANY list of shared costs and
payments (`entries`), computing everyone's balance and applying `Settle.payments` leaves EVERY
participant at exact `0`. -/
theorem paidEntries_settle_to_zero (entries : List PaidEntry) (i : Nat)
    (hi : i < (peopleOf entries).length) :
    let nets := (peopleOf entries).map fun p => personNet p entries
    have hlen : i < nets.length := by simpa [nets] using hi
    nets[i] + (Settle.sent i (Settle.payments nets) : Int) -
      (Settle.got i (Settle.payments nets) : Int) = 0 :=
  settle_roundtrip_zero ((peopleOf entries).map fun p => personNet p entries)
    (balances_sum_zero entries) i (by simpa using hi)

/-! ### 5. Report lists, largest-N collapse & missing FX rates (`internal/kernel/reports/lists.go`) -/

/-- One row entering `report.compare` in `internal/kernel/reports/lists.go:228`. -/
structure RepRow where
  key : String
  noRate : String
  amount : Int
  before : Int
  deriving DecidableEq, Repr

/-- Output of `report.compare`: filtered rated/unrated lines, `Total.Amount`, and `Total.Missing`. -/
structure RepList where
  rated : List (String × Int)
  unrated : List (String × Int)
  total : Int
  missing : List String
  deriving DecidableEq, Repr

/-- Exact model of `report.compare`'s filtering, total accumulation, and missing-rate collection. -/
def buildReportList (rows : List RepRow) : RepList :=
  let kept := rows.filter fun r => !(r.amount == 0 && (r.noRate != "" || r.before == 0))
  let rated := kept.filterMap fun r => if r.noRate == "" then some (r.key, r.amount) else none
  let unrated := kept.filterMap fun r => if r.noRate != "" then some (r.noRate, r.amount) else none
  let total := (rated.map Prod.snd).sum
  let missing := rows.foldl (fun acc r => if r.noRate != "" then insertSorted r.noRate acc else acc) []
  ⟨rated, unrated, total, missing⟩

/-- **The rated rows of a report add up to the exact sum of all rated input rows, to the cent**:
dropping zero-amount uncompared rows never alters the total, so no non-zero rated row is ever
silently omitted from `total`. -/
theorem reportList_rows_sum_to_total (rows : List RepRow) :
    ((buildReportList rows).rated.map Prod.snd).sum =
      ((rows.filter (fun r => r.noRate == "")).map RepRow.amount).sum ∧
    (buildReportList rows).total =
      ((rows.filter (fun r => r.noRate == "")).map RepRow.amount).sum := by
  suffices h :
      (((rows.filter fun r => !(r.amount == 0 && (r.noRate != "" || r.before == 0))).filterMap
        fun r => if r.noRate == "" then some (r.key, r.amount) else none).map Prod.snd).sum =
      ((rows.filter (fun r => r.noRate == "")).map RepRow.amount).sum by
    exact ⟨h, h⟩
  induction rows with
  | nil => rfl
  | cons r rest ih =>
    simp only [List.filter_cons]
    by_cases hnr : r.noRate == ""
    · simp only [hnr, ↓reduceIte, List.map_cons, List.sum_cons]
      by_cases ha : r.amount == 0
      · have haz : r.amount = 0 := beq_iff_eq.mp ha
        by_cases hkeep : (!(r.amount == 0 && (r.noRate != "" || r.before == 0))) = true
        · simp only [hkeep, ↓reduceIte, List.filterMap_cons, hnr, List.map_cons, List.sum_cons, ih]
        · have hf : (!(r.amount == 0 && (r.noRate != "" || r.before == 0))) = false := by
            cases h : !(r.amount == 0 && (r.noRate != "" || r.before == 0)) <;> simp_all
          rw [hf]
          simp only [Bool.false_eq_true, ↓reduceIte, haz, Int.zero_add, ih]
      · have hkeep : (!(r.amount == 0 && (r.noRate != "" || r.before == 0))) = true := by
          simp [ha]
        simp only [hkeep, ↓reduceIte, List.filterMap_cons, hnr, List.map_cons, List.sum_cons, ih]
    · have hnrf : (r.noRate == "") = false := by
        cases h : (r.noRate == "") <;> simp_all
      simp only [hnrf, Bool.false_eq_true, ↓reduceIte]
      by_cases hkeep : (!(r.amount == 0 && (r.noRate != "" || r.before == 0))) = true
      · simp only [hkeep, ↓reduceIte, List.filterMap_cons, hnrf, Bool.false_eq_true, ih]
      · have hf : (!(r.amount == 0 && (r.noRate != "" || r.before == 0))) = false := by
          cases h : !(r.amount == 0 && (r.noRate != "" || r.before == 0)) <;> simp_all
        simp only [hf, Bool.false_eq_true, ↓reduceIte, ih]

private theorem foldl_missing_mem (rows : List RepRow) (acc : List String) (c : String) :
    c ∈ rows.foldl (fun a r => if r.noRate != "" then insertSorted r.noRate a else a) acc ↔
      c ∈ acc ∨ ∃ r ∈ rows, r.noRate ≠ "" ∧ r.noRate = c := by
  induction rows generalizing acc with
  | nil => simp
  | cons r rest ih =>
    simp only [List.foldl_cons, ih]
    by_cases hnr : r.noRate != ""
    · have hne : r.noRate ≠ "" := bne_iff_ne.mp hnr
      simp only [hnr, ↓reduceIte, mem_insertSorted, List.mem_cons]
      constructor
      · rintro ((rfl | ha) | ⟨x, hx, hxn, hxc⟩)
        · exact Or.inr ⟨r, Or.inl rfl, hne, rfl⟩
        · exact Or.inl ha
        · exact Or.inr ⟨x, Or.inr hx, hxn, hxc⟩
      · rintro (ha | ⟨x, rfl | hx, hxn, hxc⟩)
        · exact Or.inl (Or.inr ha)
        · exact Or.inl (Or.inl hxc.symm)
        · exact Or.inr ⟨x, hx, hxn, hxc⟩
    · have heq : r.noRate = "" := by
        cases h : r.noRate == ""
        · simp [bne, h] at hnr
        · exact beq_iff_eq.mp h
      simp only [hnr, Bool.false_eq_true, ↓reduceIte, List.mem_cons]
      constructor
      · rintro (ha | ⟨x, hx, hxn, hxc⟩)
        · exact Or.inl ha
        · exact Or.inr ⟨x, Or.inr hx, hxn, hxc⟩
      · rintro (ha | ⟨x, rfl | hx, hxn, hxc⟩)
        · exact Or.inl ha
        · exact absurd heq hxn
        · exact Or.inr ⟨x, hx, hxn, hxc⟩

/-- **Missing exchange rates are always named, and never added to the total**: a currency appears
in `Total.Missing` iff some input row had that unrated currency. -/
theorem reportList_missing_honest (rows : List RepRow) (c : String) :
    c ∈ (buildReportList rows).missing ↔ ∃ r ∈ rows, r.noRate ≠ "" ∧ r.noRate = c := by
  unfold buildReportList
  dsimp only
  simpa using foldl_missing_mem rows [] c

/-- Exact model of `report.largest` (`internal/kernel/reports/lists.go:295`): collapses rated lines
beyond `most` into a single `Others` line summing both amount and percent. -/
def collapseLargest (rated : List (Int × Nat)) (most : Nat) : List (Int × Nat) :=
  if rated.length ≤ most then rated
  else
    let tail := rated.drop most
    let otherAmt := (tail.map Prod.fst).sum
    let otherPct := (tail.map Prod.snd).sum
    rated.take most ++ [(otherAmt, otherPct)]

/-- **`report.largest` conserves both total amount and total percentage points.** -/
theorem collapseLargest_conserves (rated : List (Int × Nat)) (most : Nat) :
    ((collapseLargest rated most).map Prod.fst).sum = (rated.map Prod.fst).sum ∧
    ((collapseLargest rated most).map Prod.snd).sum = (rated.map Prod.snd).sum := by
  unfold collapseLargest
  split
  · exact ⟨rfl, rfl⟩
  · have hsplit := List.take_append_drop most rated
    have h1 : ((rated.take most).map Prod.fst).sum + ((rated.drop most).map Prod.fst).sum =
        (rated.map Prod.fst).sum := by
      have h := congrArg (fun l => (l.map Prod.fst).sum) hsplit
      rw [List.map_append, List.sum_append] at h
      exact h
    have h2 : ((rated.take most).map Prod.snd).sum + ((rated.drop most).map Prod.snd).sum =
        (rated.map Prod.snd).sum := by
      have h := congrArg (fun l => (l.map Prod.snd).sum) hsplit
      rw [List.map_append, List.sum_append] at h
      exact h
    simp only [List.map_append, List.sum_append, List.map_cons, List.map_nil, List.sum_cons,
      List.sum_nil, Int.add_zero, Nat.add_zero]
    exact ⟨by omega, by omega⟩

/-! ### 6. Estimated tax (`internal/esttax/esttax.go` and `internal/kernel/reports/tax.go`) -/

/-- IRC §6654(d) safe-harbor prior-year income limits, in cents. -/
def highIncomeJoint : Nat := 15000000
def highIncomeSeparate : Nat := 7500000

/-- Safe-harbor percentage of prior-year tax: 110% strictly above the income limit, else 100%. -/
def safePercentOf (separate : Bool) (lastIncome : Option Nat) : Nat :=
  let limit := if separate then highIncomeSeparate else highIncomeJoint
  match lastIncome with
  | none => 100
  | some inc => if limit < inc then 110 else 100

/-- Clamped due amount `max(dueShare - sent, 0)`. -/
def clampDue (dueShare sent : Nat) : Nat :=
  if sent ≤ dueShare then dueShare - sent else 0

private theorem clampDue_mono {d1 d2 : Nat} (sent : Nat) (h : d1 ≤ d2) :
    clampDue d1 sent ≤ clampDue d2 sent := by
  unfold clampDue; split <;> split <;> omega

private theorem clampDue_add_min (dueShare sent : Nat) :
    min sent dueShare + clampDue dueShare sent = dueShare := by
  unfold clampDue; split <;> omega

/-- Complete output of `esttax.For` and `kernel/reports/tax.go:estimate`. -/
structure TaxEstResult where
  yearTax : Nat
  enough : Nat
  safePercent : Nat
  safe : Option Nat
  target : Nat
  dueShare : Nat
  esttaxNow : Int
  reportDue : Nat
  deriving DecidableEq, Repr

/-- Exact model of `esttax.For` + `kernel/reports/tax.go:estimate`. -/
def taxEstimate (income deductions : Int) (days passed rateBps : Nat)
    (lastTax lastIncome : Option Nat) (separate : Bool) (payment : Nat) (sent : Nat) :
    TaxEstResult :=
  let net := income - deductions
  let taxable : Nat := if 0 < net then net.natAbs else 0
  let yearTax := roundNat (taxable * days * rateBps) (passed * 10000)
  let enough := roundNat (yearTax * 90) 100
  let safePct := safePercentOf separate lastIncome
  let safe := lastTax.map fun lt => roundNat (lt * safePct) 100
  let target := match safe with
    | none => enough
    | some s => min enough s
  let dueShare := roundNat (target * payment) 4
  let esttaxNow : Int := (dueShare : Int) - (sent : Int)
  let reportDue : Nat := clampDue dueShare sent
  ⟨yearTax, enough, safePct, safe, target, dueShare, esttaxNow, reportDue⟩

private theorem target_mono_left {e1 e2 : Nat} (safe : Option Nat) (h : e1 ≤ e2) :
    (match safe with | none => e1 | some s => min e1 s) ≤
    (match safe with | none => e2 | some s => min e2 s) := by
  cases safe <;> dsimp only <;> omega

/-- **Estimated tax never falls when income rises.** Holds for every field (`yearTax`, `enough`,
`target`, `dueShare`, `esttaxNow`, `reportDue`), including across zero/loss and with or without
safe harbor. -/
theorem taxEstimate_mono_income (inc1 inc2 deductions : Int) (hinc : inc1 ≤ inc2)
    (days passed rateBps : Nat) (lastTax lastIncome : Option Nat)
    (separate : Bool) (payment sent : Nat) :
    let r1 := taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent
    let r2 := taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent
    r1.yearTax ≤ r2.yearTax ∧
    r1.enough ≤ r2.enough ∧
    r1.target ≤ r2.target ∧
    r1.dueShare ≤ r2.dueShare ∧
    r1.esttaxNow ≤ r2.esttaxNow ∧
    r1.reportDue ≤ r2.reportDue := by
  have htaxable : (if 0 < inc1 - deductions then (inc1 - deductions).natAbs else 0) ≤
      (if 0 < inc2 - deductions then (inc2 - deductions).natAbs else 0) := by
    split <;> split <;> omega
  have hyt : (taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent).yearTax ≤
      (taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent).yearTax :=
    roundNat_mono_num (passed * 10000) (Nat.mul_le_mul_right rateBps (Nat.mul_le_mul_right days htaxable))
  have hen : (taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent).enough ≤
      (taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent).enough :=
    roundNat_mono_num 100 (Nat.mul_le_mul_right 90 hyt)
  have htgt : (taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent).target ≤
      (taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent).target :=
    target_mono_left _ hen
  have hds : (taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent).dueShare ≤
      (taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent).dueShare :=
    roundNat_mono_num 4 (Nat.mul_le_mul_right payment htgt)
  refine ⟨hyt, hen, htgt, hds, ?_, clampDue_mono sent hds⟩
  have h1 : (taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent).esttaxNow =
      ((taxEstimate inc1 deductions days passed rateBps lastTax lastIncome separate payment sent).dueShare : Int) - (sent : Int) := rfl
  have h2 : (taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent).esttaxNow =
      ((taxEstimate inc2 deductions days passed rateBps lastTax lastIncome separate payment sent).dueShare : Int) - (sent : Int) := rfl
  omega

/-- **Estimated tax never falls across the safe-harbor income threshold** (`$150,000` joint/single
or `$75,000` separate — the edge where safe harbor steps from 100% to 110%). -/
theorem taxEstimate_mono_lastIncome (income deductions : Int)
    (days passed rateBps : Nat) (lastTax : Option Nat) (li1 li2 : Nat) (hli : li1 ≤ li2)
    (separate : Bool) (payment sent : Nat) :
    let r1 := taxEstimate income deductions days passed rateBps lastTax (some li1) separate payment sent
    let r2 := taxEstimate income deductions days passed rateBps lastTax (some li2) separate payment sent
    r1.safePercent ≤ r2.safePercent ∧
    r1.target ≤ r2.target ∧
    r1.dueShare ≤ r2.dueShare ∧
    r1.esttaxNow ≤ r2.esttaxNow ∧
    r1.reportDue ≤ r2.reportDue := by
  have hsp : safePercentOf separate (some li1) ≤ safePercentOf separate (some li2) := by
    cases separate <;> simp only [safePercentOf, Bool.false_eq_true, ↓reduceIte] <;> split <;> split <;> omega
  have htgt : (taxEstimate income deductions days passed rateBps lastTax (some li1) separate payment sent).target ≤
      (taxEstimate income deductions days passed rateBps lastTax (some li2) separate payment sent).target := by
    unfold taxEstimate
    dsimp only
    cases lastTax with
    | none => exact Nat.le_refl _
    | some lt =>
      simp only [Option.map_some]
      have hs : roundNat (lt * safePercentOf separate (some li1)) 100 ≤
          roundNat (lt * safePercentOf separate (some li2)) 100 :=
        roundNat_mono_num 100 (Nat.mul_le_mul_left lt hsp)
      omega
  have hds : (taxEstimate income deductions days passed rateBps lastTax (some li1) separate payment sent).dueShare ≤
      (taxEstimate income deductions days passed rateBps lastTax (some li2) separate payment sent).dueShare :=
    roundNat_mono_num 4 (Nat.mul_le_mul_right payment htgt)
  refine ⟨hsp, htgt, hds, ?_, clampDue_mono sent hds⟩
  have h1 : (taxEstimate income deductions days passed rateBps lastTax (some li1) separate payment sent).esttaxNow =
      ((taxEstimate income deductions days passed rateBps lastTax (some li1) separate payment sent).dueShare : Int) - (sent : Int) := rfl
  have h2 : (taxEstimate income deductions days passed rateBps lastTax (some li2) separate payment sent).esttaxNow =
      ((taxEstimate income deductions days passed rateBps lastTax (some li2) separate payment sent).dueShare : Int) - (sent : Int) := rfl
  omega

/-- **Estimated tax never falls when the tax rate rises.** -/
theorem taxEstimate_mono_rate (income deductions : Int) (days passed r1 r2 : Nat) (hr : r1 ≤ r2)
    (lastTax lastIncome : Option Nat) (separate : Bool) (payment sent : Nat) :
    let e1 := taxEstimate income deductions days passed r1 lastTax lastIncome separate payment sent
    let e2 := taxEstimate income deductions days passed r2 lastTax lastIncome separate payment sent
    e1.yearTax ≤ e2.yearTax ∧ e1.target ≤ e2.target ∧ e1.dueShare ≤ e2.dueShare ∧ e1.reportDue ≤ e2.reportDue := by
  have hyt : (taxEstimate income deductions days passed r1 lastTax lastIncome separate payment sent).yearTax ≤
      (taxEstimate income deductions days passed r2 lastTax lastIncome separate payment sent).yearTax :=
    roundNat_mono_num (passed * 10000) (Nat.mul_le_mul_left _ hr)
  have hen : (taxEstimate income deductions days passed r1 lastTax lastIncome separate payment sent).enough ≤
      (taxEstimate income deductions days passed r2 lastTax lastIncome separate payment sent).enough :=
    roundNat_mono_num 100 (Nat.mul_le_mul_right 90 hyt)
  have htgt : (taxEstimate income deductions days passed r1 lastTax lastIncome separate payment sent).target ≤
      (taxEstimate income deductions days passed r2 lastTax lastIncome separate payment sent).target :=
    target_mono_left _ hen
  have hds : (taxEstimate income deductions days passed r1 lastTax lastIncome separate payment sent).dueShare ≤
      (taxEstimate income deductions days passed r2 lastTax lastIncome separate payment sent).dueShare :=
    roundNat_mono_num 4 (Nat.mul_le_mul_right payment htgt)
  exact ⟨hyt, htgt, hds, clampDue_mono sent hds⟩

/-- **Nothing earned or net loss owes zero tax**: whenever `income ≤ deductions` (including
`income = 0` or deductions/refunds covering income), `yearTax`, `enough`, `target`, `dueShare`,
and `reportDue` are all `0`, and `esttaxNow = -sent`. -/
theorem taxEstimate_zero_or_loss (income deductions : Int) (hle : income ≤ deductions)
    (days passed rateBps : Nat) (hp : 0 < passed) (lastTax lastIncome : Option Nat)
    (separate : Bool) (payment sent : Nat) :
    let r := taxEstimate income deductions days passed rateBps lastTax lastIncome separate payment sent
    r.yearTax = 0 ∧ r.enough = 0 ∧ r.target = 0 ∧ r.dueShare = 0 ∧
    r.esttaxNow = -(sent : Int) ∧ r.reportDue = 0 := by
  unfold taxEstimate
  have hnot : ¬(0 < income - deductions) := by omega
  have hyt : roundNat (0 * days * rateBps) (passed * 10000) = 0 := by
    simp only [Nat.zero_mul]; exact roundNat_zero _ (by omega)
  have hen : roundNat (0 * 90) 100 = 0 := roundNat_zero 100 (by decide)
  have hds : roundNat (0 * payment) 4 = 0 := by
    simp only [Nat.zero_mul]; exact roundNat_zero 4 (by decide)
  have htgt : (match lastTax.map fun lt => roundNat (lt * safePercentOf separate lastIncome) 100 with
      | none => 0 | some s => min 0 s) = 0 := by
    cases lastTax <;> simp
  have hcd : clampDue 0 sent = 0 := by unfold clampDue; split <;> omega
  simp only [hnot, ↓reduceIte, hyt, hen, htgt, hds, hcd]
  exact ⟨trivial, trivial, trivial, trivial, by omega, trivial⟩

/-- **Paid plus due equals the estimate**:
1. In `esttax.For`, `sent + esttaxNow = dueShare` ALWAYS (even when withholding/sent exceeds the tax).
2. In `kernel/reports/tax.go`, `min(sent, dueShare) + reportDue = dueShare` ALWAYS: when `sent ≤ dueShare`,
   `sent + reportDue = dueShare`; when `sent > dueShare`, `reportDue = 0` and the excess is `-esttaxNow`.
3. On payment 4 (`payment = 4`), `dueShare = target`. -/
theorem taxEstimate_paid_plus_due (income deductions : Int) (days passed rateBps : Nat)
    (lastTax lastIncome : Option Nat) (separate : Bool) (payment sent : Nat) :
    let r := taxEstimate income deductions days passed rateBps lastTax lastIncome separate payment sent
    (sent : Int) + r.esttaxNow = (r.dueShare : Int) ∧
    min sent r.dueShare + r.reportDue = r.dueShare ∧
    (sent ≤ r.dueShare → sent + r.reportDue = r.dueShare) ∧
    (r.dueShare < sent → r.reportDue = 0 ∧ (sent : Int) - (r.dueShare : Int) = -r.esttaxNow) ∧
    (payment = 4 → r.dueShare = r.target) := by
  unfold taxEstimate
  dsimp only
  refine ⟨by omega, clampDue_add_min _ sent, ?_, ?_, ?_⟩
  · intro h; unfold clampDue; rw [ite_eq_left h]; omega
  · intro h; unfold clampDue; rw [ite_eq_right (by omega : ¬(sent ≤ _))]; omega
  · intro hp4; subst hp4; exact roundNat_exact _ 4 (by decide)

/-- Missing-rate currencies on `Estimate.Missing`: sorted deduplicated union of income,
deductible, and entered-draft missing currencies. -/
def taxMissing (inMiss dedMiss draftMiss : List String) : List String :=
  unionSorted (unionSorted inMiss dedMiss) draftMiss

/-- **Missing-rate honesty on the tax estimate**: a currency appears in `Estimate.Missing` iff
it was missing from income, deductions, or entered draft amounts. -/
theorem taxMissing_mem (inMiss dedMiss draftMiss : List String) (c : String) :
    c ∈ taxMissing inMiss dedMiss draftMiss ↔ c ∈ inMiss ∨ c ∈ dedMiss ∨ c ∈ draftMiss := by
  unfold taxMissing
  rw [mem_unionSorted, mem_unionSorted]
  constructor
  · rintro ((h | h) | h)
    · exact Or.inl h
    · exact Or.inr (Or.inl h)
    · exact Or.inr (Or.inr h)
  · rintro (h | h | h)
    · exact Or.inl (Or.inl h)
    · exact Or.inl (Or.inr h)
    · exact Or.inr h

/-! ### 7. Slice-8 Health & CreditHealth primitives -/

/-- Factor key for `healthscore.Level` (`internal/healthscore/target.go:18`). -/
inductive LevelKey where
  | savings | emergency | debt | budget | utilization | nwTrend
  deriving DecidableEq, Repr

/-- Exact model of `healthscore.Level` returning `(at, good)` on `[0, 100]`. -/
def healthLevel (key : LevelKey) (val held limited : Int) (zeroIncHasDebts : Bool) : Int × Int :=
  let (raw, good) : Int × Int := match key with
    | .savings => (val, 20)
    | .emergency => (Int.tdiv (min val 60 * 100) 60, 50)
    | .debt => (if zeroIncHasDebts then 100 else val, 36)
    | .budget => (Int.tdiv (held * 100) (max limited 1), 100)
    | .utilization => (val, 30)
    | .nwTrend => (val, 50)
  (min (max raw 0) 100, good)

/-- **`healthscore.Level` always lands in `[0, 100]`.** -/
theorem healthLevel_bounds (key : LevelKey) (val held limited : Int) (z : Bool) :
    0 ≤ (healthLevel key val held limited z).1 ∧ (healthLevel key val held limited z).1 ≤ 100 := by
  unfold healthLevel
  dsimp only
  omega

/-- Exact model of `credithealth.checkedTarget` (`internal/credithealth/checked.go:57`). -/
def creditTarget (owed limit pct : Nat) : Nat :=
  let threshold := limit * pct / 100
  if owed ≤ threshold then 0 else owed - threshold

/-- **`checkedTarget` is the exact least paydown to reach `pct%` utilization.** -/
theorem creditTarget_spec (owed limit pct : Nat) :
    (creditTarget owed limit pct = 0 ↔ owed ≤ limit * pct / 100) ∧
    owed - creditTarget owed limit pct ≤ limit * pct / 100 ∧
    (∀ less, less < creditTarget owed limit pct → limit * pct / 100 < owed - less) := by
  unfold creditTarget
  dsimp only
  split <;> refine ⟨by omega, by omega, fun less h => by omega⟩

/-- Exact model of `credithealth.monthsBetween` (`internal/credithealth/credithealth.go:636`). -/
def monthsBetween (y1 m1 d1 y2 m2 d2 : Int) : Int :=
  (y2 - y1) * 12 + (m2 - m1) - (if d2 < d1 then 1 else 0)

/-- **`monthsBetween` is non-negative for ordered calendar dates (`m ∈ [1, 12]`), and equals 12
for the exact same month and day one year later.** -/
theorem monthsBetween_properties (y1 m1 d1 y2 m2 d2 : Int)
    (hm1 : 1 ≤ m1 ∧ m1 ≤ 12) (hm2 : 1 ≤ m2 ∧ m2 ≤ 12) :
    ((y1 < y2 ∨ (y1 = y2 ∧ (m1 < m2 ∨ (m1 = m2 ∧ d1 ≤ d2)))) →
      0 ≤ monthsBetween y1 m1 d1 y2 m2 d2) ∧
    monthsBetween y1 m1 d1 (y1 + 1) m1 d1 = 12 := by
  unfold monthsBetween
  constructor
  · intro h
    split <;> rcases h with hy | ⟨rfl, hm | ⟨rfl, hd⟩⟩ <;> omega
  · rw [ite_eq_right (by omega)]; omega

/-- Exact model of `kernel/health/history.go:compare` (`usual` midpoint median of sorted months). -/
def healthCompareUsual (low high : Nat) : Nat :=
  low + roundNat (high - low) 2

/-- **The median midpoint lies between `low` and `high`.** -/
theorem healthCompareUsual_between (low high : Nat) (h : low ≤ high) :
    low ≤ healthCompareUsual low high ∧ healthCompareUsual low high ≤ high := by
  unfold healthCompareUsual roundNat
  omega

end CashFlux.SharedCosts
