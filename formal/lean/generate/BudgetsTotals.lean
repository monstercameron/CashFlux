/-
SPDX-License-Identifier: MIT

Writes test vectors for headline budget totals, saving-vs-spending partition,
carried-in completeness, and view-window scaling (week, month, quarter, year).
Go: internal/kernel/budgets/totals_model_test.go.
-/
import CashFlux.BudgetsTotals
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetsTotals

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Encode a scenario:
kind=0: monthly zero-based totals with 2 budgets (b1 spending, b2 saving/spending) + 1 savings account
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
0, income, incomeMiss, gone, carriedIn, carriedMiss, b1Limit, b1Saving, b1Track, b1Miss,
   b2Limit, b2Saving, b2Track, b2Miss, acctSav,
   planned, plannedMiss, saved, savedMiss, hasUnassigned, unassigned, cur -/
def monthlyEdges : List (Nat × Int × Bool × Bool × Int × Bool × Int × Bool × Bool × Bool × Int × Bool × Bool × Bool × Int) :=
  [ (0, 100000, false, false, 0,     false, 60000, false, false, false, 40000, true,  false, false, 0),
    (1, 350000, false, false, 5000,  false, 200000, false, false, false, 100000, true, false, false, 55000), -- JPY (0 decimals) exact
    (2, 1000000, false, false, 25000, false, 600000, false, false, false, 250000, true, false, false, 150000), -- KWD (3 decimals) with carry-in
    (1, 350000, true,  false, 0,     false, 200000, false, false, false, 100000, true, false, false, 0),     -- JPY + missing PLN income rate
    (2, 1000000, false, false, 0,    true,  600000, false, false, false, 250000, true, false, false, 0),     -- KWD + missing PLN carry rate
    (0, 100000, false, false, 5000,  false, 60000, false, false, false, 20000, true,  false, false, 15000),
    (0, 100000, false, false, 0,     false, 80000, false, false, false, 30000, true,  false, false, 10000),
    (0, 0,      false, false, 0,     false, 50000, false, false, false, 0,     true,  false, false, 0),
    (0, 0,      false, true,  25000, false, 10000, false, false, false, 0,     true,  false, false, 0),
    (0, 80000,  false, true,  0,     false, 50000, false, false, false, 10000, true,  false, false, 0),
    (0, 100000, true,  false, 0,     false, 50000, false, false, false, 10000, true,  false, false, 0),
    (0, 100000, false, false, 0,     true,  50000, false, false, false, 10000, true,  false, false, 0),
    (0, 100000, false, false, 0,     false, 50000, false, false, true,  10000, true,  false, false, 0),
    (0, 100000, false, false, 0,     false, 50000, false, false, false, 10000, true,  false, true,  0),
    (0, 100000, false, false, 0,     false, 50000, false, true,  false, 30000, true,  true,  false, 20000),
    (0, 0,      false, false, 30000, false, 20000, false, false, false, 10000, true,  false, false, 0) ]

def monthlyRow (t : Nat × Int × Bool × Bool × Int × Bool × Int × Bool × Bool × Bool × Int × Bool × Bool × Bool × Int) : String :=
  let (cur, inc, incM, gone, car, carM, b1, b1S, b1T, b1M, b2, b2S, b2T, b2M, acct) := t
  let i1 : BudgetItem := ⟨b1S, b1T, !b1M, b1, 0, false⟩
  let i2 : BudgetItem := ⟨b2S, b2T, !b2M, b2, 0, false⟩
  let items := [i1, i2]
  let pAmt := plannedMonthly items
  let pMiss := (!b1S && b1M) || (!b2S && b2M)
  let sAmt := savedMonthly items [acct]
  let sMiss := (b1S && b1M) || (b2S && b2M)
  let u := unassigned ⟨inc, incM⟩ ⟨car, carM⟩ ⟨pAmt, pMiss⟩ ⟨sAmt, sMiss⟩ gone
  let (hasU, uVal) := match u with | none => (0, (0 : Int)) | some v => (1, v)
  s!"0\t{inc}\t{bool01 incM}\t{bool01 gone}\t{car}\t{bool01 carM}\t{b1}\t{bool01 b1S}\t{bool01 b1T}\t{bool01 b1M}\t{b2}\t{bool01 b2S}\t{bool01 b2T}\t{bool01 b2M}\t{acct}\t{pAmt}\t{bool01 pMiss}\t{sAmt}\t{bool01 sMiss}\t{hasU}\t{uVal}\t{cur}"

def monthlyRandoms : List String :=
  (randoms 711 100).map fun s =>
    let cur := s % 3
    let inc : Int := if s % 9 == 0 then 0 else Int.ofNat (draw (next s) 19 + 100)
    let incM := (s / 3) % 11 == 0
    let gone := (s / 5) % 13 == 0
    let car : Int := if (s / 7) % 3 == 0 then Int.ofNat (draw (next (s + 1)) 15) else 0
    let carM := (s / 17) % 11 == 0
    let b1 : Int := Int.ofNat (draw (next (s + 2)) 18 + 1)
    let b1S := (s / 19) % 4 == 0
    let b1T := (s / 23) % 9 == 0
    let b1M := (s / 29) % 11 == 0
    let b2 : Int := Int.ofNat (draw (next (s + 3)) 18 + 1)
    let b2S := (s / 31) % 3 != 0
    let b2T := (s / 37) % 9 == 0
    let b2M := (s / 41) % 11 == 0
    let acct : Int := Int.ofNat (draw (next (s + 4)) 16)
    monthlyRow (cur, inc, incM, gone, car, carM, b1, b1S, b1T, b1M, b2, b2S, b2T, b2M, acct)

/-- Window kinds for scaling vectors:
0 = 7-day March week (Mar 1..Mar 7, 7/31)
1 = cross-month week (Mar 29..Apr 4, 3/31 + 4/30)
2 = full month (Mar 1..Mar 31, 31/31)
3 = full quarter (Jan 1..Mar 31, 31/31 + 28/28 + 31/31)
4 = full year 2026 (12 full months) -/
def segsOf (wkind : Nat) : List MonthSeg :=
  match wkind with
  | 0 => [⟨7, 31⟩]
  | 1 => [⟨3, 31⟩, ⟨4, 30⟩]
  | 2 => [⟨31, 31⟩]
  | 3 => [⟨31, 31⟩, ⟨28, 28⟩, ⟨31, 31⟩]
  | _ => [⟨31, 31⟩, ⟨28, 28⟩, ⟨31, 31⟩, ⟨30, 30⟩, ⟨31, 31⟩, ⟨30, 30⟩,
          ⟨31, 31⟩, ⟨31, 31⟩, ⟨30, 30⟩, ⟨31, 31⟩, ⟨30, 30⟩, ⟨31, 31⟩]

/-- kind=1: window scaling vectors comparing Income, WindowPlan([b1, b2]), Saved, Unassigned.
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
1, wkind, inc, b1, b2, acctSav,
   scaledInc, scaledPlan, scaledSav, hasUnassigned, unassigned, cur -/
def scalingVectors : List String :=
  let edges : List (Nat × Nat × Int × Int × Int × Int) :=
    [ (0, 0, 100000, 50000, 0,     50000),  -- USD +1 cent drift
      (1, 0, 100000, 50000, 0,     50000),  -- JPY +1 yen drift
      (2, 0, 1000000, 500000, 0,   500000), -- KWD (3 decimals) week scaling
      (1, 3, 350000, 200000, 100000, 50000), -- JPY full quarter exact
      (2, 4, 1000000, 333333, 333334, 333333), -- KWD full year exact
      (0, 0, 200000, 100000, 0,    100000), -- -1 cent drift
      (0, 0, 100000, 30000, 70000, 0),
      (0, 1, 100000, 50000, 0,     50000),
      (0, 2, 100000, 50000, 0,     50000),
      (0, 3, 100000, 50000, 0,     50000),
      (0, 4, 100000, 50000, 0,     50000),
      (0, 2, 100000, 33333, 33334, 33333),
      (0, 3, 100000, 33333, 33334, 33333),
      (0, 4, 100000, 33333, 33334, 33333),
      (0, 0, 100000, 33333, 33334, 33333),
      (0, 1, 100000, 33333, 33334, 33333) ]
  let rands := (randoms 712 80).map fun s =>
    let cur := s % 3
    let wk := s % 5
    let b1 : Int := Int.ofNat (draw (next s) 17 + 100)
    let b2 : Int := Int.ofNat (draw (next (s + 1)) 17 + 100)
    let sv : Int := Int.ofNat (draw (next (s + 2)) 17)
    let inc : Int := if (s / 5) % 2 == 0 then b1 + b2 + sv else Int.ofNat (draw (next (s + 3)) 18 + 100)
    (cur, wk, inc, b1, b2, sv)
  (edges ++ rands).map fun (cur, wk, inc, b1, b2, sv) =>
    let segs := segsOf wk
    let lims := if b2 == 0 then [b1] else [b1, b2]
    let sInc := scaleMonthly inc segs
    let sPlan := windowPlan lims segs
    let sSav := scaleMonthly sv segs
    let u := unassigned ⟨sInc, false⟩ ⟨0, false⟩ ⟨sPlan, false⟩ ⟨sSav, false⟩ false
    let (hasU, uVal) := match u with | none => (0, (0 : Int)) | some v => (1, v)
    s!"1\t{wk}\t{inc}\t{b1}\t{b2}\t{sv}\t{sInc}\t{sPlan}\t{sSav}\t{hasU}\t{uVal}\t{cur}"

def main (args : List String) : IO Unit := do
  write args "budgets-totals.tsv" (monthlyEdges.map monthlyRow ++ monthlyRandoms ++ scalingVectors)
