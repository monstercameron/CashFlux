/-
SPDX-License-Identifier: MIT

Writes test vectors for core ledger arithmetic (internal/ledger: BalanceThrough,
ClearedBalanceThrough, FutureNet, RunningBalances, AdjustmentToTarget, PeriodTotals,
SavingsRate, Utilization, PercentChange, SplitBySharesChecked, NetByOwner).
-/
import CashFlux.LedgerCore
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.LedgerCore

/-- Signed pseudo-random integer up to `2^bits`, with sign chosen by `seed`. -/
def signedDraw (seed bits : Nat) : Int :=
  let m : Int := draw (next seed) bits
  if seed % 3 = 0 then -m else m

/-- Currency catalog for multi-currency tests (base USD = 2 decimals):
0 = USD (2 dec, rate 1/1)
1 = EUR (2 dec, quote 1.125 -> minor rate 1125/1000)
2 = JPY (0 dec, quote 0.0067 -> minor rate 67/100)
3 = KWD (3 dec, quote 3.25 -> minor rate 325/1000) -/
def curRate (c : Nat) : Nat × Nat :=
  match c % 4 with
  | 0 => (1, 1)
  | 1 => (1125, 1000)
  | 2 => (67, 100)
  | _ => (325, 1000)

/-- Kind 0: BalanceThrough, ClearedBalanceThrough, FutureNet, RunningBalances.
3 transactions on account 1 (plus a fixed noise transaction on account 2 tested in Go).
Format (18 fields):
0, opening, hasCutoff, cutoff, d1, a1, cl1, d2, a2, cl2, d3, a3, cl3,
  wantBal, wantCleared, wantFutSum, wantFutCnt, run1_run2_run3 -/
def throughVectors : List String :=
  let edgeCases : List (Int × Bool × Int × List (Int × Int × Bool)) :=
    [ (100000, false, 0, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (100000, true, 5, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (100000, true, 10, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (100000, true, 4, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (-50000, true, 15, [(15, -1000, false), (15, 2500, true), (16, -300, true)]),
      (0, true, 10, [(1, 0, true), (10, 0, false), (11, 0, true)]) ]
  let randCases := (randoms 801 250).map fun s =>
    let opening := signedDraw s 24
    let hasCutoff := s % 5 != 0
    let cutoff : Int := (s / 5) % 20 + 1
    let mkTxn := fun (k : Nat) =>
      let d : Int := (next (s + k) / 7) % 25 + 1
      let a := signedDraw (s + 10 + k) 22
      let cl := (next (s + 20 + k) % 2) == 0
      (d, a, cl)
    (opening, hasCutoff, cutoff, [mkTxn 1, mkTxn 2, mkTxn 3])
  (edgeCases ++ randCases).map fun (opening, hasCutoff, cutoff, rows) =>
    let r1 := rows.getD 0 (1, 0, false)
    let r2 := rows.getD 1 (1, 0, false)
    let r3 := rows.getD 2 (1, 0, false)
    let txns : List Txn :=
      [ ⟨1, r1.1, r1.2.1, r1.2.2⟩,
        ⟨2, r1.1, 999999, true⟩,
        ⟨1, r2.1, r2.2.1, r2.2.2⟩,
        ⟨1, r3.1, r3.2.1, r3.2.2⟩ ]
    let optCut := if hasCutoff then some cutoff else none
    let bal := balanceThrough 1 opening optCut txns
    let cleared := clearedBalanceThrough 1 opening optCut txns
    let (fSum, fCnt) := futureNet 1 optCut txns
    let run := runningBalances 1 opening txns
    let runStr := ",".intercalate (run.map toString)
    let hc := if hasCutoff then 1 else 0
    let b2n := fun b => if b then 1 else 0
    s!"0\t{opening}\t{hc}\t{cutoff}\t{r1.1}\t{r1.2.1}\t{b2n r1.2.2}\t{r2.1}\t{r2.2.1}\t{b2n r2.2.2}\t{r3.1}\t{r3.2.1}\t{b2n r3.2.2}\t{bal}\t{cleared}\t{fSum}\t{fCnt}\t{runStr}"

/-- Kind 1: AdjustmentToTarget.
Format (18 fields): 1, current, target, wantOK, wantDelta, 0..0 -/
def adjustmentVectors : List String :=
  let edgePairs : List (Int × Int) :=
    [ (0, 0), (14000, 14000), (14000, 12500), (-5000, 5000), (5000, -5000),
      (-1000, -1000), (0, 2 ^ 63 - 1), (0, -(2 ^ 63)), (-(2 ^ 62), 2 ^ 62 - 1),
      (2 ^ 62, -(2 ^ 62)) ]
  let randPairs := (randoms 802 150).map fun s =>
    let cur := signedDraw s 40
    let tgt := if s % 7 = 0 then cur else signedDraw (s + 1) 40
    (cur, tgt)
  (edgePairs ++ randPairs).map fun (cur, tgt) =>
    match adjustmentToTarget cur tgt with
    | none => s!"1\t{cur}\t{tgt}\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0"
    | some d => s!"1\t{cur}\t{tgt}\t1\t{d}\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0"

/-- Kind 2: PeriodTotals across USD/EUR/JPY/KWD with transfers, report exclusions, and range edges.
flags bit 0 = isTransfer, bit 1 = excludeFromReports.
Format (18 fields):
2, start, finish, d1, a1, cur1, fl1, d2, a2, cur2, fl2, d3, a3, cur3, fl3, wantInc, wantExp, 0 -/
def periodTotalsVectors : List String :=
  let edgeCases : List (Int × Int × List (Int × Int × Nat × Nat)) :=
    [ (10, 20, [(9, 1000, 0, 0), (10, 2000, 1, 0), (20, -3000, 0, 0)]),
      (10, 20, [(10, -1, 1, 0), (15, 1, 1, 0), (19, -50, 2, 0)]),
      (10, 20, [(12, 5000, 0, 1), (13, -4000, 0, 2), (14, 1000, 3, 0)]),
      (10, 20, [(11, 0, 0, 0), (12, -100, 3, 0), (19, 100, 2, 0)]) ]
  let randCases := (randoms 803 250).map fun (s : Nat) =>
    let start : Int := Int.ofNat ((s % 10) + 5)
    let finish : Int := start + Int.ofNat (((s / 10) % 15) + 1)
    let mkRow := fun (k : Nat) =>
      let d : Int := start - 2 + Int.ofNat ((next (s + k) / 3) % 20)
      let a := signedDraw (s + 10 + k) 22
      let cur := (next (s + 20 + k) / 5) % 4
      let fl := (next (s + 30 + k) / 7) % 4
      (d, a, cur, fl)
    (start, finish, [mkRow 1, mkRow 2, mkRow 3])
  (edgeCases ++ randCases).map fun (start, finish, rows) =>
    let r1 := rows.getD 0 (10, 0, 0, 0)
    let r2 := rows.getD 1 (10, 0, 0, 0)
    let r3 := rows.getD 2 (10, 0, 0, 0)
    let toTxn := fun (r : Int × Int × Nat × Nat) =>
      let (rn, rd) := curRate r.2.2.1
      { day := r.1, amount := r.2.1, rateNum := rn, rateDen := rd,
        isTransfer := (r.2.2.2 % 2) = 1,
        countsInReports := ((r.2.2.2 / 2) % 2) = 0 : ReportTxn }
    let (inc, exp) := periodTotals start finish [toTxn r1, toTxn r2, toTxn r3]
    s!"2\t{start}\t{finish}\t{r1.1}\t{r1.2.1}\t{r1.2.2.1}\t{r1.2.2.2}\t{r2.1}\t{r2.2.1}\t{r2.2.2.1}\t{r2.2.2.2}\t{r3.1}\t{r3.2.1}\t{r3.2.2.1}\t{r3.2.2.2}\t{inc}\t{exp}\t0"

/-- Kind 3: SavingsRate, Utilization, and PercentChange (signed baseline).
Format (18 fields):
3, income, expense, wantSR, balance, limit, wantUtilOK, wantUtil, curr, prev, wantPCOK, wantPC, 0..0 -/
def ratioVectors : List String :=
  let edgeCases : List (Int × Int × Int × Int × Int × Int) :=
    [ (0, 500, -500, 0, 500, 0),
      (-100, 50, -500, -100, -50, -100),
      (1000, 800, -5000, 10000, -150, -100),
      (1000, 1200, 5000, 10000, 50, -100),
      (200, 101, -29, 200, 150, 100),
      (200, 201, -1, 200, 50, 100),
      (300, 100, 0, 10000, 100, 100),
      (300, 200, -12000, 10000, 133, 100),
      (2 ^ 63 - 1, 0, -49499999999999999, 100000000000000000, 0, -(2 ^ 63)),
      (2 ^ 63 - 1, 2 ^ 63 - 1, -50499999999999999, 100000000000000000, 2 ^ 63 - 1, -(2 ^ 63)),
      (1000, 0, -(2 ^ 63), 2 ^ 63 - 1, -(2 ^ 63), 2 ^ 63 - 1) ]
  let randCases := (randoms 804 350).map fun s =>
    let inc := if s % 9 = 0 then -(draw (next s) 24 : Int) else (draw (next s) 30 : Int)
    let exp := (draw (next (s + 1)) 30 : Int)
    let bal := signedDraw (s + 2) 32
    let lim := if (s / 3) % 9 = 0 then -(draw (next (s + 3)) 20 : Int) else (draw (next (s + 3)) 30 : Int) + 1
    let curr := signedDraw (s + 4) 36
    let prev := if (s / 7) % 11 = 0 then 0 else signedDraw (s + 5) 36
    (inc, exp, bal, lim, curr, prev)
  (edgeCases ++ randCases).map fun (inc, exp, bal, lim, curr, prev) =>
    let sr := savingsRate inc exp
    let (uOK, uVal) := match utilization bal lim with
      | none => (0, 0)
      | some v => (1, v)
    let (pcOK, pcVal) := match percentChange curr prev with
      | none => (0, 0)
      | some v => (1, v)
    s!"3\t{inc}\t{exp}\t{sr}\t{bal}\t{lim}\t{uOK}\t{uVal}\t{curr}\t{prev}\t{pcOK}\t{pcVal}\t0\t0\t0\t0\t0\t0"

/-- Kind 4: SplitBySharesChecked across 3 lexically ordered members (alice, bob, carol).
Format (18 fields): 4, amount, w1, w2, w3, wantOK, p1, p2, p3, 0..0 -/
def splitVectors : List String :=
  let weightSets : List (Nat × Nat × Nat) :=
    [ (50, 50, 0), (60, 40, 0), (33, 33, 34), (34, 33, 33), (0, 100, 0),
      (0, 0, 100), (100, 0, 0), (25, 25, 50), (1, 1, 98), (33, 33, 33), (50, 50, 1), (0, 0, 0) ]
  let edgeAmounts : List Int :=
    [0, 1, -1, 2, -2, 3, -3, 99, -99, 100, -100, 101, -101, 2 ^ 63 - 1, -(2 ^ 63)]
  let edges := edgeAmounts.flatMap fun amt =>
    weightSets.map fun (w1, w2, w3) => (amt, w1, w2, w3)
  let rands := (randoms 805 250).map fun s =>
    let amt := signedDraw s 48
    let w1 := (next (s + 1)) % 101
    let w2 := (next (s + 2)) % (101 - w1)
    let w3 := if s % 10 = 0 then (100 - w1 - w2 + 1) else (100 - w1 - w2)
    (amt, w1, w2, w3)
  (edges ++ rands).map fun (amt, w1, w2, w3) =>
    match splitByShares amt [w1, w2, w3] with
    | none => s!"4\t{amt}\t{w1}\t{w2}\t{w3}\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0\t0"
    | some ps =>
      let p1 := ps.getD 0 0
      let p2 := ps.getD 1 0
      let p3 := ps.getD 2 0
      s!"4\t{amt}\t{w1}\t{w2}\t{w3}\t1\t{p1}\t{p2}\t{p3}\t0\t0\t0\t0\t0\t0\t0\t0\t0"

/-- Kind 5: NetByOwner across 3 accounts (binary asset, liability stored positive or negative,
joint 3-way asset) and multiple currencies (USD, EUR, JPY, KWD).
Format (18 fields):
5, a1Bal, a1Cur, a1Excl, a2Bal, a2Cur, a2PosOwed, a2Shared,
  a3Bal, a3Cur, w1, w2, w3, wantAlice, wantBob, wantCarol, wantNetWorth, 0 -/
def ownerVectors : List String :=
  let cases := (randoms 806 250).map fun s =>
    let a1Bal := signedDraw s 24
    let a1Cur := (next (s + 1)) % 4
    let a1Excl := (next (s + 2)) % 6 == 0
    let a2Bal := signedDraw (s + 3) 24
    let a2Cur := (next (s + 4)) % 4
    let a2PosOwed := (next (s + 5)) % 2 == 0
    let a2Shared := (next (s + 6)) % 2 == 0
    let a3Bal := signedDraw (s + 7) 24
    let a3Cur := (next (s + 8)) % 4
    let w1 := (next (s + 9)) % 101
    let w2 := (next (s + 10)) % (101 - w1)
    let w3 := 100 - w1 - w2
    (a1Bal, a1Cur, a1Excl, a2Bal, a2Cur, a2PosOwed, a2Shared, a3Bal, a3Cur, w1, w2, w3)
  cases.map fun (a1Bal, a1Cur, a1Excl, a2Bal, a2Cur, a2PosOwed, a2Shared, a3Bal, a3Cur, w1, w2, w3) =>
    let (n1, d1) := curRate a1Cur
    let (n2, d2) := curRate a2Cur
    let (n3, d3) := curRate a3Cur
    let acc1 : OwnerAccount :=
      { countsInNetWorth := !a1Excl, owed := false, balance := a1Bal,
        rateNum := n1, rateDen := d1, owner := 1, shares := [] }
    let acc2 : OwnerAccount :=
      { countsInNetWorth := true, owed := a2PosOwed, balance := a2Bal,
        rateNum := n2, rateDen := d2, owner := 2,
        shares := if a2Shared then [(1, 60), (2, 40)] else [] }
    let acc3 : OwnerAccount :=
      { countsInNetWorth := true, owed := false, balance := a3Bal,
        rateNum := n3, rateDen := d3, owner := 3,
        shares := [(1, w1), (2, w2), (3, w3)] }
    let accts := [acc1, acc2, acc3]
    let alice := netByOwnerFor 1 accts
    let bob := netByOwnerFor 2 accts
    let carol := netByOwnerFor 3 accts
    let nw := householdNetWorth accts
    let b2n := fun b => if b then 1 else 0
    s!"5\t{a1Bal}\t{a1Cur}\t{b2n a1Excl}\t{a2Bal}\t{a2Cur}\t{b2n a2PosOwed}\t{b2n a2Shared}\t{a3Bal}\t{a3Cur}\t{w1}\t{w2}\t{w3}\t{alice}\t{bob}\t{carol}\t{nw}\t0"

def main (args : List String) : IO Unit := do
  write args "ledger-core.tsv"
    (throughVectors ++ adjustmentVectors ++ periodTotalsVectors ++ ratioVectors ++ splitVectors ++ ownerVectors)
