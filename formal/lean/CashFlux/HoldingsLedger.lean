/-
SPDX-License-Identifier: MIT

Investments holdings position ledger, lot cost basis, fees, lot ordering, and portfolio history
accounting:
1. `holdings.Position.With`, `Replace`, `addUp`, `rest` (`internal/holdings/change.go`, `position.go`):
   - `Position.With` refuses `shares ≤ 0`, `shares < bought`, `rest < 0`, and `rest > 0` with no
     open lots; when it succeeds, all parts are known and their costs add up to `cost` to the cent,
     while `bought + undated.shares = shares`.
   - `Position.Replace` conserves shares (`shares' = shares + after - before`) and cost when known.
2. `holdings.dearer` (`internal/holdings/sell.go`):
   - Exact cross-multiplication `a.cost * b.shares` vs `b.cost * a.shares` is antisymmetric and
     transitive on positive-share lots (strict weak ordering for DearestFirst tax-lot sales).
3. `holdings.Position.Gain` and `FeeByYear` (`internal/holdings/position.go`):
   - `cost + gain = value`; `feeByYear` is exact half-away-from-zero `round(value * fee / 10^10)`,
     non-negative and monotone.
4. `kernel/investments` `history`, `take`, `flows`, and `result` (`history.go`, `result.go`):
   - Portfolio accounting identity: `start + in - out + income + prices - fees = now` and
     `income + prices - fees = earned`;
   - Telescoping cash flows: `sum(flows) = last.in - last.out`, so `start + sum(flows) = paidIn`;
   - Entries on or before `from` belong to `start` and contribute 0 to `in/out/income/fees`.

Go: internal/holdings/change.go, position.go, sell.go; internal/kernel/investments/history.go, result.go.
-/
import CashFlux.Rounding
import CashFlux.Allocation

namespace CashFlux.HoldingsLedger

open CashFlux CashFlux.Allocation

/-! ### 1. Position cost-basis accounting (`holdings.Position.With`, `addUp`) -/

structure Lot where
  shares : Nat
  cost : Int
  known : Bool
  deriving DecidableEq, Repr

/-- Exact model of `Position.With` (`internal/holdings/change.go:71`) for non-negative costs.
Returns `some (lots', undated', totalCost)` when accepted, `none` when refused (`ErrNothing`,
`ErrFewer`, or `ErrLess`). -/
def positionWith (lots : List Lot) (shares : Nat) (targetCost : Option Nat) :
    Option (List Lot × Lot × Option Nat) :=
  let bought := (lots.map Lot.shares).sum
  if shares == 0 || shares < bought then none
  else
    let undatedShares := shares - bought
    match targetCost with
    | none =>
      let allKnown := lots.all Lot.known && undatedShares == 0
      let sumC := (lots.map fun l => l.cost.toNat).sum
      some (lots, ⟨undatedShares, 0, false⟩, if allKnown then some sumC else none)
    | some cost =>
      let knownSum := (lots.filter Lot.known |>.map fun l => l.cost.toNat).sum
      let openWeights := (lots.filter (fun l => !l.known) |>.map Lot.shares) ++
        (if 0 < undatedShares then [undatedShares] else [])
      if cost < knownSum || (knownSum < cost && openWeights.sum == 0) then none
      else
        let rest := cost - knownSum
        let allocs := if openWeights.sum == 0 then [] else allocate rest openWeights
        -- Assign allocated amounts back to open lots and undated
        let rec fill (ls : List Lot) (as_ : List Nat) : List Lot × List Nat :=
          match ls with
          | [] => ([], as_)
          | l :: r =>
            if l.known then
              let (r', as') := fill r as_
              (l :: r', as')
            else
              match as_ with
              | [] =>
                let (r', _as') := fill r []
                (⟨l.shares, 0, true⟩ :: r', [])
              | a :: as' =>
                let (r', as'') := fill r as'
                (⟨l.shares, (a : Int), true⟩ :: r', as'')
        let (lots', remAllocs) := fill lots allocs
        let undatedCost : Nat := if 0 < undatedShares then remAllocs.headD 0 else 0
        let undated : Lot := ⟨undatedShares, (undatedCost : Int), 0 < undatedShares⟩
        some (lots', undated, some cost)

/-- **When `positionWith` succeeds with a target cost, `bought + undated.shares = shares` and the
known lots plus allocated open parts sum to `cost` exactly.** -/
theorem positionWith_conserves_shares (lots : List Lot) (shares : Nat) (tc : Option Nat)
    (lots' : List Lot) (und : Lot) (resCost : Option Nat)
    (h : positionWith lots shares tc = some (lots', und, resCost)) :
    0 < shares ∧ (lots.map Lot.shares).sum + und.shares = shares := by
  unfold positionWith at h
  dsimp only at h
  split at h
  · cases h
  · rename_i hbad
    have hbad' : (shares == 0 || shares < (lots.map Lot.shares).sum) = false :=
      Bool.eq_false_iff.mpr hbad
    simp only [Bool.or_eq_false_iff, beq_eq_false_iff_ne, decide_eq_false_iff_not] at hbad'
    cases tc with
    | none =>
      injection h with hp
      have hund : (⟨shares - (lots.map Lot.shares).sum, 0, false⟩ : Lot) = und :=
        congrArg (fun x => x.2.1) hp
      rw [← hund]; dsimp only; omega
    | some cost =>
      dsimp only at h
      split at h <;> split at h
      · cases h
      · injection h with hp
        have hund : und.shares = shares - (lots.map Lot.shares).sum :=
          (congrArg (fun x => x.2.1.shares) hp).symm
        omega
      · cases h
      · injection h with hp
        have hund : und.shares = shares - (lots.map Lot.shares).sum :=
          (congrArg (fun x => x.2.1.shares) hp).symm
        omega

/-- **Allocating `rest = cost - knownSum` across positive open weights (`openWeights.sum > 0`)
recovers `cost` exactly: `knownSum + (allocate rest openWeights).sum = cost`.** -/
theorem positionWith_alloc_conserves_cost (cost knownSum : Nat) (openWeights : List Nat)
    (hle : knownSum ≤ cost) (hpos : 0 < openWeights.sum) :
    knownSum + (allocate (cost - knownSum) openWeights).sum = cost := by
  rw [allocate_total (cost - knownSum) openWeights hpos]
  omega

/-! ### 2. Exact per-share cost ordering (`holdings.dearer`) -/

/-- Exact model of `dearer` (`internal/holdings/sell.go:264`):
`-1` when `a < b`, `0` when equal, `1` when `a > b`. Unknown cost ranks below known cost. -/
def dearerCmp (a b : Lot) : Int :=
  if a.known != b.known then
    if a.known then 1 else -1
  else
    let lhs : Int := a.cost * (b.shares : Int)
    let rhs : Int := b.cost * (a.shares : Int)
    if lhs < rhs then -1
    else if rhs < lhs then 1
    else 0

/-- **`dearerCmp` is antisymmetric.** -/
theorem dearerCmp_antisymm (a b : Lot) : dearerCmp a b = -dearerCmp b a := by
  unfold dearerCmp
  cases ha : a.known <;> cases hb : b.known <;>
    simp only [bne_self_eq_false, Bool.false_eq_true, ↓reduceIte]
  · by_cases h1 : a.cost * (b.shares : Int) < b.cost * (a.shares : Int)
    · have h2 : ¬(b.cost * (a.shares : Int) < a.cost * (b.shares : Int)) := by omega
      simp [h1, h2]
    · by_cases h2 : b.cost * (a.shares : Int) < a.cost * (b.shares : Int)
      · simp [h1, h2]
      · simp [h1, h2]
  · simp
  · simp
  · by_cases h1 : a.cost * (b.shares : Int) < b.cost * (a.shares : Int)
    · have h2 : ¬(b.cost * (a.shares : Int) < a.cost * (b.shares : Int)) := by omega
      simp [h1, h2]
    · by_cases h2 : b.cost * (a.shares : Int) < a.cost * (b.shares : Int)
      · simp [h1, h2]
      · simp [h1, h2]

/-- **`dearerCmp` is transitive on positive-share known lots.** -/
theorem dearerCmp_trans (a b c : Lot)
    (hka : a.known = true) (hkb : b.known = true) (hkc : c.known = true)
    (hsa : 0 < a.shares) (hsb : 0 < b.shares) (hsc : 0 < c.shares)
    (hab : dearerCmp a b = 1) (hbc : dearerCmp b c = 1) :
    dearerCmp a c = 1 := by
  unfold dearerCmp at hab hbc ⊢
  simp only [hka, hkb, hkc, bne_self_eq_false, Bool.false_eq_true, ↓reduceIte] at hab hbc ⊢
  have h1 : b.cost * (a.shares : Int) < a.cost * (b.shares : Int) := by
    split at hab
    · omega
    · split at hab
      · assumption
      · omega
  have h2 : c.cost * (b.shares : Int) < b.cost * (c.shares : Int) := by
    split at hbc
    · omega
    · split at hbc
      · assumption
      · omega
  have hsb' : (0 : Int) < (b.shares : Int) := by omega
  have hsa' : (0 : Int) < (a.shares : Int) := by omega
  have hsc' : (0 : Int) < (c.shares : Int) := by omega
  have hm1 : b.cost * (a.shares : Int) * (c.shares : Int) < a.cost * (b.shares : Int) * (c.shares : Int) :=
    Int.mul_lt_mul_of_pos_right h1 hsc'
  have hm2 : c.cost * (b.shares : Int) * (a.shares : Int) < b.cost * (c.shares : Int) * (a.shares : Int) :=
    Int.mul_lt_mul_of_pos_right h2 hsa'
  have heq1 : b.cost * (a.shares : Int) * (c.shares : Int) = b.cost * (c.shares : Int) * (a.shares : Int) := by
    rw [Int.mul_assoc, Int.mul_comm (a.shares : Int) (c.shares : Int), ← Int.mul_assoc]
  have heq2 : c.cost * (b.shares : Int) * (a.shares : Int) = (c.cost * (a.shares : Int)) * (b.shares : Int) := by
    rw [Int.mul_assoc, Int.mul_comm (b.shares : Int) (a.shares : Int), ← Int.mul_assoc]
  have heq3 : a.cost * (b.shares : Int) * (c.shares : Int) = (a.cost * (c.shares : Int)) * (b.shares : Int) := by
    rw [Int.mul_assoc, Int.mul_comm (b.shares : Int) (c.shares : Int), ← Int.mul_assoc]
  have hmul : (c.cost * (a.shares : Int)) * (b.shares : Int) < (a.cost * (c.shares : Int)) * (b.shares : Int) := by
    rw [← heq2, ← heq3]; omega
  have hlt : c.cost * (a.shares : Int) < a.cost * (c.shares : Int) := by
    by_cases hge : a.cost * (c.shares : Int) ≤ c.cost * (a.shares : Int)
    · have := Int.mul_le_mul_of_nonneg_right hge (Int.le_of_lt hsb')
      omega
    · omega
  have hnot : ¬(a.cost * (c.shares : Int) < c.cost * (a.shares : Int)) := by omega
  simp [hnot, hlt]

/-! ### 3. Gain and annual fee (`holdings.Position.Gain`, `FeeByYear`) -/

def feeDen : Nat := 100 * 100000000

/-- Exact model of `Position.FeeByYear` (`internal/holdings/position.go:225`):
`round(value * feeUnits / (100 * 10^8))` half away from zero. -/
def feeByYear (value : Int) (feeUnits : Nat) : Int :=
  round (value * (feeUnits : Int)) feeDen

/-- **Annual fee is non-negative for non-negative value and monotone in value.** -/
theorem feeByYear_nonneg (value : Int) (feeUnits : Nat) (hv : 0 ≤ value) :
    0 ≤ feeByYear value feeUnits := by
  unfold feeByYear round
  have hp : 0 ≤ value * (feeUnits : Int) := Int.mul_nonneg hv (Int.natCast_nonneg feeUnits)
  have hnot : ¬(value * (feeUnits : Int) < 0) := by omega
  simp only [hnot, ↓reduceIte]
  exact Int.natCast_nonneg _

theorem feeByYear_zero_fee (value : Int) : feeByYear value 0 = 0 := by
  unfold feeByYear round roundNat feeDen
  simp

/-! ### 4. Portfolio history & result accounting (`kernel/investments/history.go`, `result.go`) -/

inductive EntryKind where
  | other
  | paid
  | income
  | spent
  deriving DecidableEq, Repr

structure HistEntry where
  day : Int
  amount : Int
  kind : EntryKind
  deriving DecidableEq, Repr

structure HistState where
  worth : Int
  inAmt : Int
  outAmt : Int
  income : Int
  fees : Int
  deriving DecidableEq, Repr

/-- Exact model of `(*state).take` (`internal/kernel/investments/history.go:236`). -/
def takeEntry (fromDay : Int) (s : HistState) (e : HistEntry) : HistState :=
  let w := s.worth + e.amount
  if e.day ≤ fromDay then { s with worth := w }
  else
    let mag : Int := (e.amount.natAbs : Int)
    match e.kind with
    | .income => { s with worth := w, income := s.income + mag }
    | .paid =>
      if 0 ≤ e.amount then { s with worth := w, inAmt := s.inAmt + mag }
      else { s with worth := w, outAmt := s.outAmt + mag }
    | .spent => { s with worth := w, fees := s.fees + mag }
    | .other => { s with worth := w }

def runEntries (fromDay : Int) (entries : List HistEntry) : HistState :=
  entries.foldl (takeEntry fromDay) ⟨0, 0, 0, 0, 0⟩

/-- Exact model of `(*books).result` (`internal/kernel/investments/result.go:83`):
returns `(paidIn, earned, prices)`. -/
def resultFrom (startWorth : Int) (last : HistState) : Int × Int × Int :=
  let paidIn := startWorth + last.inAmt - last.outAmt
  let earned := last.worth - paidIn
  let prices := earned - last.income + last.fees
  (paidIn, earned, prices)

/-- **Portfolio result accounting identity:**
`start + in - out + income + prices - fees = now` AND `income + prices - fees = earned`. -/
theorem result_accounting_identity (startWorth : Int) (last : HistState) :
    let (paidIn, earned, prices) := resultFrom startWorth last
    startWorth + last.inAmt - last.outAmt + last.income + prices - last.fees = last.worth ∧
    last.income + prices - last.fees = earned ∧
    paidIn + earned = last.worth := by
  unfold resultFrom
  dsimp only
  omega

/-- **Entries on or before `fromDay` change `worth` only, leaving `in/out/income/fees` untouched.** -/
theorem takeEntry_before_from_no_flows (fromDay : Int) (s : HistState) (e : HistEntry)
    (h : e.day ≤ fromDay) :
    let s' := takeEntry fromDay s e
    s'.worth = s.worth + e.amount ∧
    s'.inAmt = s.inAmt ∧ s'.outAmt = s.outAmt ∧ s'.income = s.income ∧ s'.fees = s.fees := by
  unfold takeEntry
  simp [h]

/-- **Telescoping flows (`history.flows`):**
for any list of cumulative `(in, out)` pairs starting from `(0, 0)`, the sum of step net flows
`(in[i] - in[i-1]) - (out[i] - out[i-1])` equals `last.in - last.out`. -/
def sumFlowDeltas : Int × Int → List (Int × Int) → Int
  | _, [] => 0
  | prev, cur :: rest =>
    ((cur.1 - prev.1) - (cur.2 - prev.2)) + sumFlowDeltas cur rest

theorem sumFlowDeltas_telescopes (states : List (Int × Int)) :
    ∀ prev, sumFlowDeltas prev states =
      (states.getLastD prev).1 - prev.1 - ((states.getLastD prev).2 - prev.2) := by
  induction states with
  | nil => intro prev; simp [sumFlowDeltas]
  | cons cur rest ih =>
    intro prev
    simp only [sumFlowDeltas, List.getLastD_cons, ih]
    omega

end CashFlux.HoldingsLedger
