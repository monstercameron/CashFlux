/-
SPDX-License-Identifier: MIT

Writes test vectors for live core ledger arithmetic:
- kind 0: ledger.BalanceThrough, ledger.ClearedBalanceThrough, and kernel/transactions/answer.go:balances
- kind 2: ledger.PeriodTotals
- kind 3: ledger.SavingsRate and ledger.Utilization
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

/-- Kind 0: BalanceThrough, ClearedBalanceThrough, and running balances (`kernel/transactions/answer.go:balances`).
3 transactions on account 1 in strictly ascending day order (`d1 < d2 < d3`, plus a noise txn on account 2).
Format (16 fields):
0, opening, hasCutoff, cutoff, d1, a1, cl1, d2, a2, cl2, d3, a3, cl3,
  wantBal, wantCleared, run1_run2_run3 -/
def throughVectors : List String :=
  let edgeCases : List (Int × Bool × Int × List (Int × Int × Bool)) :=
    [ (100000, false, 0, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (100000, true, 5, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (100000, true, 10, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (100000, true, 4, [(5, -5000, true), (10, -2000, true), (20, 50000, false)]),
      (-50000, true, 15, [(10, -1000, false), (15, 2500, true), (16, -300, true)]),
      (0, true, 10, [(1, 0, true), (10, 0, false), (11, 0, true)]) ]
  let randCases := (randoms 801 120).map fun s =>
    let opening := signedDraw s 24
    let hasCutoff := s % 5 != 0
    let d1 : Int := (next (s + 1) / 7) % 8 + 1
    let d2 : Int := d1 + ((next (s + 2) / 7) % 8 + 1)
    let d3 : Int := d2 + ((next (s + 3) / 7) % 8 + 1)
    let cutoff : Int := (s / 5) % 26 + 1
    let a1 := signedDraw (s + 11) 22
    let a2 := signedDraw (s + 12) 22
    let a3 := signedDraw (s + 13) 22
    let cl1 := (next (s + 21) % 2) == 0
    let cl2 := (next (s + 22) % 2) == 0
    let cl3 := (next (s + 23) % 2) == 0
    (opening, hasCutoff, cutoff, [(d1, a1, cl1), (d2, a2, cl2), (d3, a3, cl3)])
  (edgeCases ++ randCases).map fun (opening, hasCutoff, cutoff, rows) =>
    let r1 := rows.getD 0 (1, 0, false)
    let r2 := rows.getD 1 (2, 0, false)
    let r3 := rows.getD 2 (3, 0, false)
    let txns : List Txn :=
      [ ⟨1, r1.1, r1.2.1, r1.2.2⟩,
        ⟨2, r1.1, 999999, true⟩,
        ⟨1, r2.1, r2.2.1, r2.2.2⟩,
        ⟨1, r3.1, r3.2.1, r3.2.2⟩ ]
    let optCut := if hasCutoff then some cutoff else none
    let bal := balanceThrough 1 opening optCut txns
    let cleared := clearedBalanceThrough 1 opening optCut txns
    let run := runningBalances 1 opening txns
    let runStr := ",".intercalate (run.map toString)
    let hc := if hasCutoff then 1 else 0
    let b2n := fun b => if b then 1 else 0
    s!"0\t{opening}\t{hc}\t{cutoff}\t{r1.1}\t{r1.2.1}\t{b2n r1.2.2}\t{r2.1}\t{r2.2.1}\t{b2n r2.2.2}\t{r3.1}\t{r3.2.1}\t{b2n r3.2.2}\t{bal}\t{cleared}\t{runStr}"

/-- Kind 2: PeriodTotals across USD/EUR/JPY/KWD with transfers, report exclusions, moneyBack (#922), and range edges.
flags bit 0 = isTransfer, bit 1 = excludeFromReports, bit 2 = moneyBack.
Format (16 fields):
2, start, finish, d1, a1, cur1, fl1, d2, a2, cur2, fl2, d3, a3, cur3, fl3, wantInc:wantExp -/
def periodTotalsVectors : List String :=
  let edgeCases : List (Int × Int × List (Int × Int × Nat × Nat)) :=
    [ (10, 20, [(9, 1000, 0, 0), (10, 2000, 1, 0), (20, -3000, 0, 0)]),
      (10, 20, [(10, -1, 1, 0), (15, 1, 1, 0), (19, -50, 2, 0)]),
      (10, 20, [(12, 5000, 0, 1), (13, -4000, 0, 2), (14, 1000, 3, 0)]),
      (10, 20, [(11, 0, 0, 0), (12, -100, 3, 0), (19, 100, 2, 0)]),
      -- Money back lowers expense and never adds to income (including negative net expense and FX).
      (10, 20, [(11, 50000, 0, 0), (12, -10000, 0, 0), (15, 3500, 0, 4)]),
      (10, 20, [(11, -2000, 0, 0), (12, 5000, 0, 4), (15, 1000, 1, 4)]),
      (10, 20, [(11, 3500, 0, 5), (12, 3500, 0, 6), (15, -1000, 0, 4)]) ]
  let randCases := (randoms 803 200).map fun (s : Nat) =>
    let start : Int := Int.ofNat ((s % 10) + 5)
    let finish : Int := start + Int.ofNat (((s / 10) % 15) + 1)
    let mkRow := fun (k : Nat) =>
      let d : Int := start - 2 + Int.ofNat ((next (s + k) / 3) % 20)
      let a := signedDraw (s + 10 + k) 22
      let cur := (next (s + 20 + k) / 5) % 4
      let fl := (next (s + 30 + k) / 7) % 8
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
        countsInReports := ((r.2.2.2 / 2) % 2) = 0,
        moneyBack := ((r.2.2.2 / 4) % 2) = 1 : ReportTxn }
    let (inc, exp) := periodTotals start finish [toTxn r1, toTxn r2, toTxn r3]
    s!"2\t{start}\t{finish}\t{r1.1}\t{r1.2.1}\t{r1.2.2.1}\t{r1.2.2.2}\t{r2.1}\t{r2.2.1}\t{r2.2.2.1}\t{r2.2.2.2}\t{r3.1}\t{r3.2.1}\t{r3.2.2.1}\t{r3.2.2.2}\t{inc}:{exp}"

/-- Kind 3: SavingsRate and Utilization.
Format (16 fields):
3, income, expense, wantSR, balance, limit, wantUtilOK, wantUtil, 0..0 -/
def ratioVectors : List String :=
  let edgeCases : List (Int × Int × Int × Int) :=
    [ (0, 500, -500, 0),
      (-100, 50, -500, -100),
      (1000, 800, -5000, 10000),
      (1000, 1200, 5000, 10000),
      (200, 101, -29, 200),
      (200, 201, -1, 200),
      (300, 100, 0, 10000),
      (300, 200, -12000, 10000),
      (2 ^ 63 - 1, 0, -49499999999999999, 100000000000000000),
      (2 ^ 63 - 1, 2 ^ 63 - 1, -50499999999999999, 100000000000000000),
      (1000, 0, -(2 ^ 63), 2 ^ 63 - 1) ]
  let randCases := (randoms 804 250).map fun s =>
    let inc := if s % 9 = 0 then -(draw (next s) 24 : Int) else (draw (next s) 30 : Int)
    let exp := (draw (next (s + 1)) 30 : Int)
    let bal := signedDraw (s + 2) 32
    let lim := if (s / 3) % 9 = 0 then -(draw (next (s + 3)) 20 : Int) else (draw (next (s + 3)) 30 : Int) + 1
    (inc, exp, bal, lim)
  (edgeCases ++ randCases).map fun (inc, exp, bal, lim) =>
    let sr := savingsRate inc exp
    let (uOK, uVal) := match utilization bal lim with
      | none => (0, 0)
      | some v => (1, v)
    s!"3\t{inc}\t{exp}\t{sr}\t{bal}\t{lim}\t{uOK}\t{uVal}\t0\t0\t0\t0\t0\t0\t0\t0"

def main (args : List String) : IO Unit := do
  write args "ledger-core.tsv" (throughVectors ++ periodTotalsVectors ++ ratioVectors)
