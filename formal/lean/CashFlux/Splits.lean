/-
SPDX-License-Identifier: MIT

Transaction splits and linked refund netting in exact integer minor units.
Go: internal/split (ByWeights, ByPercents, Reconcile), internal/txnlinks (RefundNet,
NetAdjustmentsAsOf, NetTransactionsAsOf, ScaleSplits, RemainingRefundable).
-/
import CashFlux.Allocation

namespace CashFlux.Splits

open CashFlux.Allocation

/-! ### Split allocation and cent conservation -/

/-- Basis-point scale for percentage splits (`split.PercentScale`): 100.00% = 10000. -/
def percentScale : Nat := 10000

/-- Positive weights kept as natural numbers; non-positive weights receive nothing. -/
def cleanWeights (weights : List Int) : List Nat :=
  weights.map fun w => if 0 < w then w.natAbs else 0

/-- Effective weight of a split line: positive weights stand as given, non-positive weights are zero. -/
def effectiveWeight (w : Int) : Int :=
  if 0 < w then w else 0

/-- Splits a signed transaction amount (in minor units) across `weights` using largest remainders
(Hamilton's method), preserving the parent sign and breaking ties by lowest index. Returns `[]` when
no weight is positive. -/
def splitWeights (amount : Int) (weights : List Int) : List Int :=
  let ws := cleanWeights weights
  if ws.sum = 0 then []
  else
    let parts := allocate amount.natAbs ws
    if amount < 0 then parts.map fun (p : Nat) => -(p : Int)
    else parts.map fun (p : Nat) => (p : Int)

/-- Splits a signed transaction amount equally across `n` lines, preserving the parent sign. -/
def splitEqual (amount : Int) (n : Nat) : List Int :=
  splitWeights amount (List.replicate n (1 : Int))

/-- Splits a signed transaction amount by basis-point shares totaling `10000`.
Returns `[]` unless every share is positive and their sum equals `percentScale`. -/
def splitPercents (amount : Int) (bps : List Int) : List Int :=
  if bps.all (fun b => decide (0 < b)) && (cleanWeights bps).sum == percentScale then
    splitWeights amount bps
  else []

/-- Scales a transaction's same-sign split lines proportionally from `oldTotal` to `newTotal`
using largest remainders (`txnlinks.ScaleSplits`). Zero totals yield all-zero lines. -/
def scaleSplit (splits : List Int) (oldTotal newTotal : Int) : List Int :=
  if oldTotal = 0 ∨ newTotal = 0 then splits.map fun _ => 0
  else splitWeights newTotal (if oldTotal < 0 then splits.map fun x => -x else splits)

theorem sum_map_ofNat (l : List Nat) : (l.map fun (n : Nat) => (n : Int)).sum = (l.sum : Int) := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    omega

theorem sum_map_neg_ofNat (l : List Nat) : (l.map fun (n : Nat) => -(n : Int)).sum = -(l.sum : Int) := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    omega

/-- **Cent conservation.** The signed split parts sum to the exact parent transaction minor units:
no cent is ever created or destroyed. -/
theorem splitWeights_sum (amount : Int) (weights : List Int) (hw : 0 < (cleanWeights weights).sum) :
    (splitWeights amount weights).sum = amount := by
  unfold splitWeights
  simp only
  split
  · omega
  · split
    · rw [sum_map_neg_ofNat, allocate_total amount.natAbs (cleanWeights weights) hw]
      omega
    · rw [sum_map_ofNat, allocate_total amount.natAbs (cleanWeights weights) hw]
      omega

theorem cleanWeights_replicate_one (n : Nat) :
    cleanWeights (List.replicate n (1 : Int)) = List.replicate n 1 := by
  unfold cleanWeights
  induction n with
  | zero => rfl
  | succ k ih =>
    rw [List.replicate_succ, List.replicate_succ, List.map_cons, ih]
    rfl

theorem sum_replicate_one (n : Nat) : (List.replicate n (1 : Nat)).sum = n := by
  induction n with
  | zero => rfl
  | succ k ih =>
    rw [List.replicate_succ, List.sum_cons, ih]
    omega

/-- **Equal split conservation.** Dividing a transaction equally across `n > 0` lines preserves the
exact minor-unit total. -/
theorem splitEqual_sum (amount : Int) (n : Nat) (hn : 0 < n) :
    (splitEqual amount n).sum = amount := by
  unfold splitEqual
  apply splitWeights_sum
  rw [cleanWeights_replicate_one, sum_replicate_one]
  exact hn

/-- **Percentage split conservation.** Dividing a transaction across positive basis-point shares
that sum to `10000` (100.00%) preserves the exact minor-unit total. -/
theorem splitPercents_sum (amount : Int) (bps : List Int)
    (hpos : bps.all (fun b => decide (0 < b)) = true)
    (hsum : (cleanWeights bps).sum = percentScale) :
    (splitPercents amount bps).sum = amount := by
  unfold splitPercents
  rw [ite_eq_left (by simp [hpos, hsum])]
  exact splitWeights_sum amount bps (by rw [hsum]; decide)

/-- **Per-part rounding bound and sign preservation.** For every weighted line `i`, the assigned
part is strictly within 1 minor unit of its exact proportional share `amount * effectiveWeight w / W`,
keeps the sign of `amount`, and is zero whenever `w ≤ 0`. -/
theorem splitWeights_bound (amount : Int) (weights : List Int) (i : Nat) (w : Int)
    (hw : 0 < (cleanWeights weights).sum) (hi : weights[i]? = some w) :
    ∃ part, (splitWeights amount weights)[i]? = some part ∧
      -((cleanWeights weights).sum : Int) <
        part * ((cleanWeights weights).sum : Int) - amount * effectiveWeight w ∧
      part * ((cleanWeights weights).sum : Int) - amount * effectiveWeight w <
        ((cleanWeights weights).sum : Int) ∧
      (0 ≤ amount → 0 ≤ part) ∧
      (amount ≤ 0 → part ≤ 0) ∧
      (w ≤ 0 → part = 0) := by
  let wNat : Nat := if 0 < w then w.natAbs else 0
  have hwEff : (wNat : Int) = effectiveWeight w := by
    unfold effectiveWeight
    by_cases hpos : 0 < w
    · simp only [wNat, ite_eq_left hpos]; omega
    · simp only [wNat, ite_eq_right hpos]; rfl
  have hws : (cleanWeights weights)[i]? = some wNat := by
    simp [cleanWeights, wNat, hi]
  have start : (floors amount.natAbs (cleanWeights weights).sum (cleanWeights weights))[i]? =
      some (amount.natAbs * wNat / (cleanWeights weights).sum,
        amount.natAbs * wNat % (cleanWeights weights).sum) := by
    simp [floors, hws]
  obtain ⟨after, ha, fair⟩ :=
    awards_fair (amount.natAbs - total (floors amount.natAbs (cleanWeights weights).sum (cleanWeights weights)))
      _ i _ start
  have hpart : (allocate amount.natAbs (cleanWeights weights))[i]? = some after.1 := by
    simp [allocate, ha]
  have hdm : amount.natAbs * wNat / (cleanWeights weights).sum * (cleanWeights weights).sum +
      amount.natAbs * wNat % (cleanWeights weights).sum = amount.natAbs * wNat := by
    have h := Nat.div_add_mod (amount.natAbs * wNat) (cleanWeights weights).sum
    rw [Nat.mul_comm] at h
    exact h
  have hlt : amount.natAbs * wNat % (cleanWeights weights).sum < (cleanWeights weights).sum :=
    Nat.mod_lt _ hw
  have hnat :
      -((cleanWeights weights).sum : Int) <
        (after.1 : Int) * ((cleanWeights weights).sum : Int) - (amount.natAbs : Int) * (wNat : Int) ∧
      (after.1 : Int) * ((cleanWeights weights).sum : Int) - (amount.natAbs : Int) * (wNat : Int) <
        ((cleanWeights weights).sum : Int) ∧
      (w ≤ 0 → after.1 = 0) := by
    have hcast :
        ((amount.natAbs * wNat / (cleanWeights weights).sum * (cleanWeights weights).sum +
          amount.natAbs * wNat % (cleanWeights weights).sum : Nat) : Int) =
        ((amount.natAbs * wNat : Nat) : Int) :=
      congrArg (fun n : Nat => (n : Int)) hdm
    rw [Int.natCast_add, Int.natCast_mul, Int.natCast_mul] at hcast
    rcases fair with rfl | ⟨hrem, rfl⟩
    · simp only
      refine ⟨by omega, by omega, ?_⟩
      intro hwle
      have hwn0 : wNat = 0 := by simp [wNat, ite_eq_right (by omega : ¬ 0 < w)]
      simp [hwn0]
    · simp only at hrem ⊢
      have hsucc :
          ((amount.natAbs * wNat / (cleanWeights weights).sum + 1 : Nat) : Int) *
            ((cleanWeights weights).sum : Int) =
          ((amount.natAbs * wNat / (cleanWeights weights).sum : Nat) : Int) *
            ((cleanWeights weights).sum : Int) + ((cleanWeights weights).sum : Int) := by
        push_cast
        rw [Int.add_mul, Int.one_mul]
      rw [hsucc]
      refine ⟨by omega, by omega, ?_⟩
      intro hwle
      have hwn0 : wNat = 0 := by simp [wNat, ite_eq_right (by omega : ¬ 0 < w)]
      rw [hwn0] at hrem
      simp at hrem
  obtain ⟨hlo, hhi, hzero⟩ := hnat
  have hne : ¬ (cleanWeights weights).sum = 0 := by omega
  unfold splitWeights
  simp only
  rw [ite_eq_right hne]
  split
  · refine ⟨-(after.1 : Int), by simp [hpart], ?_, ?_, ?_, ?_, ?_⟩
    · have ha1 : (amount.natAbs : Int) = -amount := by omega
      rw [Int.neg_mul]
      rw [ha1, hwEff, Int.neg_mul] at hhi
      omega
    · have ha1 : (amount.natAbs : Int) = -amount := by omega
      rw [Int.neg_mul]
      rw [ha1, hwEff, Int.neg_mul] at hlo
      omega
    · intro hge; omega
    · intro _; omega
    · intro hwle; rw [hzero hwle]; omega
  · refine ⟨(after.1 : Int), by simp [hpart], ?_, ?_, ?_, ?_, ?_⟩
    · have ha1 : (amount.natAbs : Int) = amount := by omega
      rw [ha1, hwEff] at hlo
      omega
    · have ha1 : (amount.natAbs : Int) = amount := by omega
      rw [ha1, hwEff] at hhi
      omega
    · intro _; omega
    · intro hle
      have ha0 : amount.natAbs = 0 := by omega
      have hmul0 : (amount.natAbs : Int) * (wNat : Int) = 0 := by simp [ha0]
      rw [hmul0] at hhi
      have h1 : (after.1 : Int) * ((cleanWeights weights).sum : Int) <
          1 * ((cleanWeights weights).sum : Int) := by omega
      have h2 := Int.lt_of_mul_lt_mul_right h1 (by omega)
      omega
    · intro hwle; rw [hzero hwle]; omega

theorem replicate_getElem? {α : Type} (n : Nat) (x : α) (i : Nat) (h : i < n) :
    (List.replicate n x)[i]? = some x := by
  induction n generalizing i with
  | zero => omega
  | succ k ih =>
    cases i with
    | zero => rfl
    | succ j =>
      rw [List.replicate_succ]
      exact ih j (by omega)

/-- **Equal split per-part bound.** Every line in an equal `n`-way split is strictly within 1 minor
unit of `amount / n`. -/
theorem splitEqual_bound (amount : Int) (n i : Nat) (hn : 0 < n) (hi : i < n) :
    ∃ part, (splitEqual amount n)[i]? = some part ∧
      -(n : Int) < part * (n : Int) - amount ∧
      part * (n : Int) - amount < (n : Int) := by
  have hw : 0 < (cleanWeights (List.replicate n (1 : Int))).sum := by
    rw [cleanWeights_replicate_one, sum_replicate_one]; exact hn
  have hget := replicate_getElem? n (1 : Int) i hi
  obtain ⟨part, hp, hlo, hhi, _, _, _⟩ :=
    splitWeights_bound amount (List.replicate n (1 : Int)) i 1 hw hget
  rw [cleanWeights_replicate_one, sum_replicate_one] at hlo hhi
  have heff : effectiveWeight 1 = 1 := rfl
  rw [heff, Int.mul_one] at hlo hhi
  exact ⟨part, hp, hlo, hhi⟩

/-- **Equal split spread.** Any two lines of an equal split differ by at most 1 minor unit. -/
theorem splitEqual_spread (amount : Int) (n i j : Nat) (hn : 0 < n) (hi : i < n) (hj : j < n) :
    ∃ pi pj, (splitEqual amount n)[i]? = some pi ∧ (splitEqual amount n)[j]? = some pj ∧
      pi - pj ≤ 1 ∧ pj - pi ≤ 1 := by
  obtain ⟨pi, hpi, hloI, hhiI⟩ := splitEqual_bound amount n i hn hi
  obtain ⟨pj, hpj, hloJ, hhiJ⟩ := splitEqual_bound amount n j hn hj
  have key : (pi - pj) * (n : Int) = pi * (n : Int) - pj * (n : Int) := Int.sub_mul ..
  have hup : (pi - pj) * (n : Int) < 2 * (n : Int) := by omega
  have hdn : (-2) * (n : Int) < (pi - pj) * (n : Int) := by omega
  have a := Int.lt_of_mul_lt_mul_right hup (by omega)
  have b := Int.lt_of_mul_lt_mul_right hdn (by omega)
  exact ⟨pi, pj, hpi, hpj, by omega, by omega⟩

theorem sum_map_zero {α : Type} (l : List α) : (l.map fun _ => (0 : Int)).sum = 0 := by
  induction l with
  | nil => simp
  | cons _ rest ih => simp only [List.map_cons, List.sum_cons, ih]; omega

/-- **Scaled split conservation.** Scaling same-sign splits to a new transaction total (such as
after refund netting) preserves the exact new total to the minor unit. -/
theorem scaleSplit_sum (splits : List Int) (oldTotal newTotal : Int)
    (hw : 0 < (cleanWeights (if oldTotal < 0 then splits.map fun x => -x else splits)).sum)
    (hold : oldTotal ≠ 0) :
    (scaleSplit splits oldTotal newTotal).sum = newTotal := by
  unfold scaleSplit
  split
  · rename_i hz
    rcases hz with h1 | h2
    · exact absurd h1 hold
    · rw [sum_map_zero, h2]
  · exact splitWeights_sum newTotal (if oldTotal < 0 then splits.map fun x => -x else splits) hw

/-! ### Linked refund bounds, net spend, and unlinking -/

/-- Netted refund magnitude for a single `(original, refund, explicit)` link (`txnlinks.RefundNet`).
Non-expense originals (`0 ≤ original`) and non-income refunds (`refund ≤ 0`) net zero.
An explicit cap of `0` nets up to the refund's full amount; otherwise up to `|explicit|`.
The result is capped at both the refund amount and the original expense magnitude. -/
def refundNet (original refund explicit : Int) : Int :=
  if original < 0 ∧ 0 < refund then
    let e := (explicit.natAbs : Int)
    let want := if e = 0 then refund else min e refund
    min want (-original)
  else 0

/-- Cumulative refunded minor units applied to one original transaction across a sequence of
`(refundAmount, explicitCap)` links (`txnlinks.NetAdjustmentsAsOf` / `txnlinks.RemainingRefundable`). -/
def refundedFrom (original used : Int) : List (Int × Int) → Int
  | [] => used
  | (refund, explicit) :: rest =>
    let n := refundNet original refund explicit
    let room := max (-original - used) 0
    refundedFrom original (used + min n room) rest

/-- Total linked refund minor units credited to `original` across `links`. -/
def totalRefunded (original : Int) (links : List (Int × Int)) : Int :=
  refundedFrom original 0 links

/-- Net category spend magnitude for an expense after linked refunds:
`originalMagnitude - totalRefunded` (zero for non-expenses). -/
def netSpend (original : Int) (links : List (Int × Int)) : Int :=
  if original < 0 then -original - totalRefunded original links else 0

/-- Signed transaction amount after linked refunds are folded in (`txnlinks.NetTransactionsAsOf`). -/
def netOriginal (original : Int) (links : List (Int × Int)) : Int :=
  original + totalRefunded original links

/-- Remaining refundable minor units on `original` (`txnlinks.RemainingRefundable`). -/
def remainingRefundable (original : Int) (links : List (Int × Int)) : Int :=
  netSpend original links

/-- **Single-link refund bounds.** A single refund link nets a non-negative amount bounded by both
the original expense magnitude and the refund amount, and nets zero for invalid directions. -/
theorem refundNet_bounds (original refund explicit : Int) :
    0 ≤ refundNet original refund explicit ∧
    (original < 0 → refundNet original refund explicit ≤ -original) ∧
    (0 < refund → refundNet original refund explicit ≤ refund) ∧
    (0 ≤ original ∨ refund ≤ 0 → refundNet original refund explicit = 0) := by
  unfold refundNet
  split
  · simp only
    split <;>
      refine ⟨by omega, by intro _; omega, by intro _; omega, by intro h; cases h <;> omega⟩
  · refine ⟨by omega, by intro h; omega, by intro h; omega, by intro _; rfl⟩

/-- **A refund follows its payments.** A link without an amount of its own takes the smaller of the two
payments off the purchase, whatever they are corrected to. -/
theorem refundNet_worked_out (original refund : Int) (h : original < 0) (hr : 0 < refund) :
    refundNet original refund 0 = min refund (-original) := by
  unfold refundNet
  simp [h, hr]

/-- **An amount that was only worked out can be forgotten** (`txnlinks.WorkedOut`). A link that kept the smaller of
the refund and the room that earlier refunds had left takes the same without it. -/
theorem forget_worked_out (original refund room : Int) (h : original < 0) (hr : 0 < refund)
    (hroom : 0 < room) (hle : room ≤ -original) :
    min (refundNet original refund (min refund room)) room =
      min (refundNet original refund 0) room := by
  rw [refundNet_worked_out original refund h hr]
  unfold refundNet
  rw [ite_eq_left ⟨h, hr⟩]
  simp only
  split <;> omega

theorem refundedFrom_bounds (original : Int) (links : List (Int × Int)) :
    ∀ used, 0 ≤ used → (original < 0 → used ≤ -original) → (0 ≤ original → used = 0) →
      used ≤ refundedFrom original used links ∧
      (original < 0 → refundedFrom original used links ≤ -original) ∧
      (0 ≤ original → refundedFrom original used links = 0) := by
  induction links with
  | nil =>
    intro used _ hneg hnonneg
    exact ⟨Int.le_refl _, hneg, hnonneg⟩
  | cons p rest ih =>
    intro used hge hneg hnonneg
    obtain ⟨refund, explicit⟩ := p
    obtain ⟨hn0, _, _, hnz⟩ := refundNet_bounds original refund explicit
    have hstep0 : 0 ≤ min (refundNet original refund explicit) (max (-original - used) 0) := by omega
    have h1 : 0 ≤ used + min (refundNet original refund explicit) (max (-original - used) 0) := by omega
    have h2 : original < 0 →
        used + min (refundNet original refund explicit) (max (-original - used) 0) ≤ -original := by
      intro hlt
      have := hneg hlt
      omega
    have h3 : 0 ≤ original →
        used + min (refundNet original refund explicit) (max (-original - used) 0) = 0 := by
      intro hpos
      have hu := hnonneg hpos
      have hn := hnz (Or.inl hpos)
      omega
    obtain ⟨a, b, c⟩ := ih _ h1 h2 h3
    simp only [refundedFrom]
    exact ⟨by omega, b, c⟩

/-- **Linked refund bound.** Total linked refund amount is non-negative, never exceeds the original
expense magnitude, and is zero for non-expenses. -/
theorem totalRefunded_bounds (original : Int) (links : List (Int × Int)) :
    0 ≤ totalRefunded original links ∧
    (original < 0 → totalRefunded original links ≤ -original) ∧
    (0 ≤ original → totalRefunded original links = 0) :=
  refundedFrom_bounds original links 0 (by omega) (by intro h; omega) (by intro _; rfl)

theorem sum_refundNet_nonneg (original : Int) (links : List (Int × Int)) :
    0 ≤ (links.map fun p => refundNet original p.1 p.2).sum := by
  induction links with
  | nil => simp
  | cons p rest ih =>
    obtain ⟨hn0, _, _, _⟩ := refundNet_bounds original p.1 p.2
    simp only [List.map_cons, List.sum_cons]
    omega

theorem refundedFrom_eq_min_sum (original : Int) (links : List (Int × Int)) :
    ∀ used, 0 ≤ used → used ≤ -original →
      refundedFrom original used links =
        min (-original) (used + (links.map fun p => refundNet original p.1 p.2).sum) := by
  induction links with
  | nil =>
    intro used _ hle
    dsimp only [refundedFrom]
    simp only [List.map_nil, List.sum_nil]
    omega
  | cons p rest ih =>
    intro used hge hle
    obtain ⟨refund, explicit⟩ := p
    obtain ⟨hn0, _, _, _⟩ := refundNet_bounds original refund explicit
    have hrest := sum_refundNet_nonneg original rest
    simp only [refundedFrom, List.map_cons, List.sum_cons]
    rw [ih _ (by omega) (by omega)]
    omega

/-- For any expense (`original < 0`), total linked refunds equal the sum of individual link nets
capped at the original expense magnitude. -/
theorem totalRefunded_eq_min_sum (original : Int) (h : original < 0) (links : List (Int × Int)) :
    totalRefunded original links =
      min (-original) (links.map fun p => refundNet original p.1 p.2).sum := by
  unfold totalRefunded
  rw [refundedFrom_eq_min_sum original links 0 (by omega) (by omega)]
  omega

/-- **Net category spend invariant.** For an expense, net category spend equals original magnitude
minus total linked refunds, is non-negative, and never exceeds the original expense magnitude. -/
theorem netSpend_bounds (original : Int) (links : List (Int × Int)) (h : original < 0) :
    netSpend original links = -original - totalRefunded original links ∧
    0 ≤ netSpend original links ∧
    netSpend original links ≤ -original := by
  obtain ⟨hlo, hhi, _⟩ := totalRefunded_bounds original links
  have hcap := hhi h
  unfold netSpend
  rw [ite_eq_left h]
  omega

/-- **No phantom income.** Folding linked refunds into an expense never flips it positive, and its
signed netted amount equals `-netSpend`. -/
theorem netOriginal_nonpos (original : Int) (links : List (Int × Int)) (h : original < 0) :
    netOriginal original links ≤ 0 ∧ netOriginal original links = -(netSpend original links) := by
  obtain ⟨_, hhi, _⟩ := totalRefunded_bounds original links
  have hcap := hhi h
  unfold netOriginal netSpend
  rw [ite_eq_left h]
  omega

/-- **Unlinking all refunds restores exact original spend.** -/
theorem unlink_all_restores (original : Int) (h : original < 0) :
    netSpend original [] = -original ∧ netOriginal original [] = original := by
  unfold netSpend netOriginal totalRefunded refundedFrom
  rw [ite_eq_left h]
  omega

/-- **Unlinking a refund never reduces net spend, and restores exact spend when uncapped.** -/
theorem unlink_one_restores (original : Int) (h : original < 0)
    (before after : List (Int × Int)) (link : Int × Int) :
    netSpend original (before ++ link :: after) ≤ netSpend original (before ++ after) ∧
    (((before ++ link :: after).map fun p => refundNet original p.1 p.2).sum ≤ -original →
      netSpend original (before ++ after) =
        netSpend original (before ++ link :: after) + refundNet original link.1 link.2) := by
  obtain ⟨hn0, _, _, _⟩ := refundNet_bounds original link.1 link.2
  have hwith := totalRefunded_eq_min_sum original h (before ++ link :: after)
  have hwithout := totalRefunded_eq_min_sum original h (before ++ after)
  have hmap1 : ((before ++ link :: after).map fun p => refundNet original p.1 p.2).sum =
      (before.map fun p => refundNet original p.1 p.2).sum +
      refundNet original link.1 link.2 +
      (after.map fun p => refundNet original p.1 p.2).sum := by
    simp only [List.map_append, List.map_cons, List.sum_append, List.sum_cons]
    omega
  have hmap2 : ((before ++ after).map fun p => refundNet original p.1 p.2).sum =
      (before.map fun p => refundNet original p.1 p.2).sum +
      (after.map fun p => refundNet original p.1 p.2).sum := by
    simp only [List.map_append, List.sum_append]
  rw [hmap1] at hwith
  rw [hmap2] at hwithout
  unfold netSpend
  rw [ite_eq_left h, ite_eq_left h, hwith, hwithout]
  constructor
  · omega
  · intro hcap
    rw [hmap1] at hcap
    omega

/-- **Zero-sum pair netting.** Adding `+amt` to the original and `-amt` to the refund keeps total
ledger cash flow unchanged and preserves both transaction directions. -/
theorem pair_cash_conservation (original refund explicit : Int)
    (ho : original < 0) (hr : 0 < refund) :
    let amt := refundNet original refund explicit
    (original + amt) + (refund - amt) = original + refund ∧
    original + amt ≤ 0 ∧
    0 ≤ refund - amt := by
  obtain ⟨_, hcapO, hcapR, _⟩ := refundNet_bounds original refund explicit
  have a := hcapO ho
  have b := hcapR hr
  simp only
  omega

/-- **Netted split conservation.** Scaling a split expense after refund netting yields category
splits whose sum equals the exact netted transaction amount (`-netSpend`). -/
theorem netted_split_conservation (original : Int) (links : List (Int × Int))
    (splits : List Int) (ho : original < 0)
    (hw : 0 < (cleanWeights (splits.map fun x => -x)).sum) :
    (scaleSplit splits original (netOriginal original links)).sum = -(netSpend original links) := by
  have hne : original ≠ 0 := by omega
  have hw' : 0 < (cleanWeights (if original < 0 then splits.map fun x => -x else splits)).sum := by
    rw [ite_eq_left ho]
    exact hw
  rw [scaleSplit_sum splits original (netOriginal original links) hw' hne]
  exact (netOriginal_nonpos original links ho).2

end CashFlux.Splits
