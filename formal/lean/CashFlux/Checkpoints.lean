/-
SPDX-License-Identifier: MIT

Checkpoint-anchored per-account balance series and household net worth at a day.
Go: BalanceMinorAt, Series, NetWorthMinorAt in internal/checkpoints/checkpoints.go.
-/
import CashFlux.Accounts

namespace CashFlux.Checkpoints

open CashFlux.Accounts (flip flip_add)

/-- A transaction on an account on calendar day `day` (integer day ordinal). -/
structure Txn where
  acctId : Nat
  day : Int
  amount : Int
  deriving DecidableEq, Repr

/-- A confirmed balance checkpoint on calendar day `day`. -/
structure Snapshot where
  acctId : Nat
  day : Int
  balance : Int
  deriving DecidableEq, Repr

/-- An account for `NetWorthMinorAt`. `owed = true` iff `a.InflowSign() < 0`
(a liability storing money owed as positive); `owed = false` for assets and
ADR 0002 Rule 1 liabilities storing money owed as negative. -/
structure Account where
  acctId : Nat
  opening : Int
  archived : Bool
  owed : Bool
  deriving DecidableEq, Repr

/-- Ascending order predicate on checkpoint days (guaranteed by `checkpoints.ForAccount`). -/
def SortedByDay : List Snapshot → Prop
  | [] => True
  | [_] => True
  | a :: b :: rest => a.day ≤ b.day ∧ SortedByDay (b :: rest)

/-- Walk ascending `anchors` to find the latest checkpoint with `c.day ≤ day`, stopping at the
first anchor strictly after `day`. Mirrors `nearestAnchor` in `internal/checkpoints/checkpoints.go`. -/
def nearestWalk (day : Int) : Option Snapshot → List Snapshot → Option Snapshot
  | acc, [] => acc
  | acc, c :: rest =>
    if c.day ≤ day then nearestWalk day (some c) rest
    else acc

/-- Latest checkpoint at or before `day`. Mirrors `nearestAnchor`. -/
def nearestAnchor (anchors : List Snapshot) (day : Int) : Option Snapshot :=
  nearestWalk day none anchors

/-- Signed sum of transactions for `acctId` in the half-open day window `(after, upto]`.
Mirrors `txnDeltaMinor`. -/
def txnDelta (txns : List Txn) (acctId : Nat) (after upto : Int) : Int :=
  ((txns.filter fun t => decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ upto)).map Txn.amount).sum

/-- Sum of transactions for `acctId` occurring on exact calendar day `day`. -/
def dayTxnSum (txns : List Txn) (acctId : Nat) (day : Int) : Int :=
  ((txns.filter fun t => decide (t.acctId = acctId) && decide (t.day = day)).map Txn.amount).sum

/-- Plain opening-balance plus transactions-through-day fold (pre-anchor fallback).
Mirrors `ledgerFoldMinor`. -/
def ledgerFold (acctId : Nat) (opening : Int) (txns : List Txn) (day : Int) : Int :=
  opening + ((txns.filter fun t => decide (t.acctId = acctId) && decide (t.day ≤ day)).map Txn.amount).sum

/-- Anchored balance at `day`: nearest checkpoint on or before `day` plus transactions in
`(anchor.day, day]`, falling back to `ledgerFold` before the first checkpoint.
Mirrors `checkpoints.BalanceMinorAt`. -/
def balanceMinorAt (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (day : Int) : Int :=
  match nearestAnchor anchors day with
  | some a => a.balance + txnDelta txns acctId a.day day
  | none => ledgerFold acctId opening txns day

/-- Daily anchored balance series across the inclusive day range `[start, finish]`.
Inverted ranges (`finish < start`) return `[]`. Mirrors `checkpoints.Series`. -/
def series (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (start finish : Int) : List (Int × Int) :=
  if finish < start then []
  else
    (List.range (finish - start + 1).toNat).map fun (i : Nat) =>
      let d := start + (i : Int)
      (d, balanceMinorAt acctId opening txns anchors d)

/-- Household net worth at `day` across non-archived accounts, respecting each account's stored
liability sign (`owed = true` flips positive-owed debt; `owed = false` keeps ADR 0002 Rule 1
negative-owed debt as-is). Mirrors `checkpoints.NetWorthMinorAt`. -/
def netWorthMinorAt (accounts : List Account) (txns : List Txn)
    (anchorsOf : Nat → List Snapshot) (day : Int) : Int :=
  ((accounts.filter fun a => !a.archived).map fun a =>
    flip a.owed (balanceMinorAt a.acctId a.opening txns (anchorsOf a.acctId) day)).sum

/-! ### BalanceMinorAt theorems -/

/-- **No checkpoints equals plain ledger fold.** -/
theorem balanceMinorAt_no_anchors (acctId : Nat) (opening : Int) (txns : List Txn) (day : Int) :
    balanceMinorAt acctId opening txns [] day = ledgerFold acctId opening txns day := by
  simp [balanceMinorAt, nearestAnchor, nearestWalk]

/-- **Before the first checkpoint, `balanceMinorAt` falls back to `ledgerFold`.** -/
theorem balanceMinorAt_before_first (acctId : Nat) (opening : Int) (txns : List Txn)
    (first : Snapshot) (rest : List Snapshot) (day : Int) (hbefore : day < first.day) :
    balanceMinorAt acctId opening txns (first :: rest) day = ledgerFold acctId opening txns day := by
  have hnot : ¬(first.day ≤ day) := by omega
  simp [balanceMinorAt, nearestAnchor, nearestWalk, hnot]

/-- Helper: `txnDelta` over the empty window `(d, d]` is always 0. -/
theorem txnDelta_self (txns : List Txn) (acctId : Nat) (d : Int) :
    txnDelta txns acctId d d = 0 := by
  unfold txnDelta
  induction txns with
  | nil => simp
  | cons t rest ih =>
    by_cases h1 : d < t.day
    · have h2 : ¬(t.day ≤ d) := by omega
      simp [h1, h2, ih]
    · simp [h1, ih]

/-- **On an anchor's own day, `balanceMinorAt` equals the anchor balance exactly.** Same-day
transactions are already folded into the confirmed balance and are never double-counted. -/
theorem balanceMinorAt_at_anchor (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (a : Snapshot) (h : nearestAnchor anchors a.day = some a) :
    balanceMinorAt acctId opening txns anchors a.day = a.balance := by
  unfold balanceMinorAt
  rw [h]
  dsimp only
  rw [txnDelta_self]
  omega

/-- **Honest flat stretch.** With no transactions in `(a.day, day]`, `balanceMinorAt` stays
exactly at the confirmed anchor balance `a.balance`. -/
theorem balanceMinorAt_flat_without_txns (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (day : Int) (a : Snapshot)
    (ha : nearestAnchor anchors day = some a)
    (hnone : ∀ t ∈ txns, t.acctId = acctId → ¬(a.day < t.day ∧ t.day ≤ day)) :
    balanceMinorAt acctId opening txns anchors day = a.balance := by
  unfold balanceMinorAt
  rw [ha]
  dsimp only
  suffices hz : txnDelta txns acctId a.day day = 0 by omega
  unfold txnDelta
  induction txns with
  | nil => simp
  | cons t rest ih =>
    have hrest := ih fun r hr => hnone r (List.mem_cons_of_mem _ hr)
    have ht := hnone t List.mem_cons_self
    by_cases hid : t.acctId = acctId
    · have hfalse : (decide (a.day < t.day) && decide (t.day ≤ day)) = false := by
        by_cases h1 : a.day < t.day
        · have h2 : ¬(t.day ≤ day) := fun hle => ht hid ⟨h1, hle⟩
          simp [h1, h2]
        · simp [h1]
      simp [hid, hfalse, hrest]
    · simp [hid, hrest]

/-- Helper: advancing `upto` by one day in `txnDelta` adds exactly that day's transactions. -/
private theorem txnDelta_step (txns : List Txn) (acctId : Nat) (after d : Int) (hle : after ≤ d) :
    txnDelta txns acctId after (d + 1) = txnDelta txns acctId after d + dayTxnSum txns acctId (d + 1) := by
  unfold txnDelta dayTxnSum
  induction txns with
  | nil => simp
  | cons t rest ih =>
    by_cases hid : t.acctId = acctId
    · by_cases heq : t.day = d + 1
      · have hb1 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d + 1)) = true := by
          simp; omega
        have hb2 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d)) = false := by
          simp; omega
        have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = true := by
          simp; omega
        simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
        omega
      · by_cases hlt : t.day ≤ d
        · by_cases hgt : after < t.day
          · have hb1 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d + 1)) = true := by
              simp; omega
            have hb2 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d)) = true := by
              simp; omega
            have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = false := by
              simp; omega
            simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
            omega
          · have hb1 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d + 1)) = false := by
              simp; omega
            have hb2 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d)) = false := by
              simp; omega
            have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = false := by
              simp; omega
            simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte]
            exact ih
        · have hb1 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d + 1)) = false := by
            simp; omega
          have hb2 : (decide (t.acctId = acctId) && decide (after < t.day) && decide (t.day ≤ d)) = false := by
            simp; omega
          have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = false := by
            simp; omega
          simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte]
          exact ih
    · simp [hid, ih]

/-- Helper: advancing `day` by one day in `ledgerFold` adds exactly that day's transactions. -/
private theorem ledgerFold_step (acctId : Nat) (opening : Int) (txns : List Txn) (d : Int) :
    ledgerFold acctId opening txns (d + 1) =
      ledgerFold acctId opening txns d + dayTxnSum txns acctId (d + 1) := by
  unfold ledgerFold dayTxnSum
  suffices h :
      ((txns.filter fun t => decide (t.acctId = acctId) && decide (t.day ≤ d + 1)).map Txn.amount).sum =
      ((txns.filter fun t => decide (t.acctId = acctId) && decide (t.day ≤ d)).map Txn.amount).sum +
      ((txns.filter fun t => decide (t.acctId = acctId) && decide (t.day = d + 1)).map Txn.amount).sum by
    omega
  induction txns with
  | nil => simp
  | cons t rest ih =>
    by_cases hid : t.acctId = acctId
    · by_cases heq : t.day = d + 1
      · have hb1 : (decide (t.acctId = acctId) && decide (t.day ≤ d + 1)) = true := by simp; omega
        have hb2 : (decide (t.acctId = acctId) && decide (t.day ≤ d)) = false := by simp; omega
        have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = true := by simp; omega
        simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
        omega
      · by_cases hlt : t.day ≤ d
        · have hb1 : (decide (t.acctId = acctId) && decide (t.day ≤ d + 1)) = true := by simp; omega
          have hb2 : (decide (t.acctId = acctId) && decide (t.day ≤ d)) = true := by simp; omega
          have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = false := by simp; omega
          simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
          omega
        · have hb1 : (decide (t.acctId = acctId) && decide (t.day ≤ d + 1)) = false := by simp; omega
          have hb2 : (decide (t.acctId = acctId) && decide (t.day ≤ d)) = false := by simp; omega
          have hb3 : (decide (t.acctId = acctId) && decide (t.day = d + 1)) = false := by simp; omega
          simp only [List.filter_cons, hb1, hb2, hb3, Bool.false_eq_true, ↓reduceIte]
          exact ih
    · simp [hid, ih]

/-- Helper: any anchor returned by `nearestWalk` has `a.day ≤ day`. -/
private theorem nearestWalk_le (day : Int) (acc : Option Snapshot) (anchors : List Snapshot)
    (hacc : ∀ s, acc = some s → s.day ≤ day) (a : Snapshot)
    (h : nearestWalk day acc anchors = some a) : a.day ≤ day := by
  induction anchors generalizing acc with
  | nil =>
    simp [nearestWalk] at h
    exact hacc a h
  | cons c rest ih =>
    unfold nearestWalk at h
    split at h
    · rename_i hle
      exact ih (some c) (fun s hs => by cases hs; exact hle) h
    · exact hacc a h

/-- **Exact daily recurrence.** Whenever no new checkpoint takes effect on day `d + 1` (so the
same anchor — or none — governs both `d` and `d + 1`), the daily balance changes by exactly the
sum of transactions dated `d + 1`. -/
theorem balanceMinorAt_step (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (d : Int)
    (hsame : nearestAnchor anchors (d + 1) = nearestAnchor anchors d) :
    balanceMinorAt acctId opening txns anchors (d + 1) =
      balanceMinorAt acctId opening txns anchors d + dayTxnSum txns acctId (d + 1) := by
  unfold balanceMinorAt
  rw [hsame]
  cases ha : nearestAnchor anchors d with
  | none => exact ledgerFold_step acctId opening txns d
  | some a =>
    dsimp only
    have hle : a.day ≤ d := nearestWalk_le d none anchors (by simp) a ha
    rw [txnDelta_step txns acctId a.day d hle]
    omega

/-- **Account isolation.** A transaction on another account does not affect `balanceMinorAt`. -/
theorem balanceMinorAt_other_account (acctId : Nat) (opening : Int) (t : Txn)
    (hne : t.acctId ≠ acctId) (txns : List Txn) (anchors : List Snapshot) (day : Int) :
    balanceMinorAt acctId opening (t :: txns) anchors day =
      balanceMinorAt acctId opening txns anchors day := by
  unfold balanceMinorAt
  cases nearestAnchor anchors day with
  | none => simp [ledgerFold, hne]
  | some a => simp [txnDelta, hne]

/-! ### Series theorems -/

/-- **Inverted range returns empty series.** -/
theorem series_inverted (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (start finish : Int) (h : finish < start) :
    series acctId opening txns anchors start finish = [] := by
  simp [series, h]

/-- **Series length and pointwise agreement with `balanceMinorAt`.** For `start ≤ finish`,
`series` has exactly `finish - start + 1` entries, and entry `k` is `(start + k, balanceMinorAt ... (start + k))`. -/
theorem series_spec (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (start finish : Int) (hle : start ≤ finish) :
    (series acctId opening txns anchors start finish).length = (finish - start + 1).toNat ∧
    ∀ k, k < (finish - start + 1).toNat →
      (series acctId opening txns anchors start finish)[k]? =
        some (start + (k : Int), balanceMinorAt acctId opening txns anchors (start + (k : Int))) := by
  have hnot : ¬(finish < start) := by omega
  unfold series
  simp only [hnot, ↓reduceIte, List.length_map, List.length_range, true_and]
  intro k hk
  simp [hk]

/-! ### NetWorthMinorAt theorems (ADR 0002 Rule 1) -/

/-- Negate all amounts on transactions for `acctId`. -/
def negTxnsFor (acctId : Nat) (txns : List Txn) : List Txn :=
  txns.map fun t => if t.acctId = acctId then { t with amount := -t.amount } else t

/-- Negate all checkpoint balances in a list. -/
def negSnapshots (snaps : List Snapshot) : List Snapshot :=
  snaps.map fun s => { s with balance := -s.balance }

private theorem nearestWalk_negSnapshots (day : Int) (acc : Option Snapshot) (snaps : List Snapshot) :
    nearestWalk day (acc.map fun s => { s with balance := -s.balance }) (negSnapshots snaps) =
      (nearestWalk day acc snaps).map fun s => { s with balance := -s.balance } := by
  induction snaps generalizing acc with
  | nil => simp [negSnapshots, nearestWalk]
  | cons c rest ih =>
    simp only [negSnapshots, List.map_cons, nearestWalk]
    split
    · exact ih (some c)
    · rfl

private theorem txnDelta_neg (txns : List Txn) (acctId : Nat) (after upto : Int) :
    txnDelta (negTxnsFor acctId txns) acctId after upto = -txnDelta txns acctId after upto := by
  unfold txnDelta negTxnsFor
  induction txns with
  | nil => simp
  | cons t rest ih =>
    by_cases hid : t.acctId = acctId
    · by_cases h1 : after < t.day <;> by_cases h2 : t.day ≤ upto <;>
        simp [hid, h1, h2, ih] <;> omega
    · simp [hid, ih]

private theorem ledgerFold_neg (acctId : Nat) (opening : Int) (txns : List Txn) (day : Int) :
    ledgerFold acctId (-opening) (negTxnsFor acctId txns) day =
      -ledgerFold acctId opening txns day := by
  unfold ledgerFold negTxnsFor
  suffices h :
      (((txns.map fun t => if t.acctId = acctId then { t with amount := -t.amount } else t).filter
        fun t => decide (t.acctId = acctId) && decide (t.day ≤ day)).map Txn.amount).sum =
      -((txns.filter fun t => decide (t.acctId = acctId) && decide (t.day ≤ day)).map Txn.amount).sum by
    omega
  induction txns with
  | nil => simp
  | cons t rest ih =>
    by_cases hid : t.acctId = acctId
    · by_cases hd : t.day ≤ day <;> simp [hid, hd, ih] <;> omega
    · simp [hid, ih]

/-- **Negating an account's stored convention negates `balanceMinorAt`.** -/
theorem balanceMinorAt_neg_convention (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (day : Int) :
    balanceMinorAt acctId (-opening) (negTxnsFor acctId txns) (negSnapshots anchors) day =
      -balanceMinorAt acctId opening txns anchors day := by
  unfold balanceMinorAt nearestAnchor
  have hwalk := nearestWalk_negSnapshots day none anchors
  simp only [Option.map_none] at hwalk
  rw [hwalk]
  cases nearestWalk day none anchors with
  | none => exact ledgerFold_neg acctId opening txns day
  | some a =>
    simp only [Option.map_some]
    rw [txnDelta_neg]
    omega

/-- **ADR 0002 Rule 1 invariance.** A debt stored as positive (`owed = true`, balance `+d`) and
the same debt stored as negative (`owed = false`, balance `-d`, negated checkpoints & txns)
contribute the exact same signed amount to `netWorthMinorAt`. -/
theorem netWorthMinorAt_sign_convention_invariant (acctId : Nat) (opening : Int) (txns : List Txn)
    (anchors : List Snapshot) (day : Int) :
    flip false (balanceMinorAt acctId (-opening) (negTxnsFor acctId txns) (negSnapshots anchors) day) =
      flip true (balanceMinorAt acctId opening txns anchors day) := by
  rw [balanceMinorAt_neg_convention]
  simp [Accounts.flip]

/-- **A negative-stored debt subtracts from net worth.** With an asset holding `assetBal` and a
Rule 1 debt (`owed = false`) holding `-debtMag` (`debtMag ≥ 0`), net worth is `assetBal - debtMag`,
never `assetBal + debtMag`. -/
theorem netWorthMinorAt_rule1_debt_subtracts (assetBal debtMag : Int) (day : Int) :
    let asset : Account := ⟨1, 0, false, false⟩
    let debt : Account := ⟨2, 0, false, false⟩
    let anchorsOf : Nat → List Snapshot := fun id =>
      if id = 1 then [⟨1, day, assetBal⟩] else [⟨2, day, -debtMag⟩]
    netWorthMinorAt [asset, debt] [] anchorsOf day = assetBal - debtMag := by
  simp [netWorthMinorAt, balanceMinorAt, nearestAnchor, nearestWalk, txnDelta, Accounts.flip]
  omega

/-- **Archived accounts are excluded from `netWorthMinorAt`.** -/
theorem netWorthMinorAt_skips_archived (a : Account) (rest : List Account) (txns : List Txn)
    (anchorsOf : Nat → List Snapshot) (day : Int) (harch : a.archived = true) :
    netWorthMinorAt (a :: rest) txns anchorsOf day =
      netWorthMinorAt rest txns anchorsOf day := by
  simp [netWorthMinorAt, harch]

end CashFlux.Checkpoints
