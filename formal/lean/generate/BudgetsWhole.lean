/-
SPDX-License-Identifier: MIT

Writes test vectors for Whole budget summary (Limit, Spent, Left, Bills, PaidByTransfer,
free, PerDay, EndsWith, Lasts, RunsOut, and multi-period wholeLimit).
Go: internal/kernel/budgets/whole_model_test.go.
-/
import CashFlux.BudgetsWhole
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetsWhole

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Part 1 (kind=0): Whole summary + RunsOut over March 2026 (Mar 1..31, today = Mar 18 12:00 UTC).
Days remaining including today = 14 (Mar 18..31), daysLeft = 13.
Ticks from Mar 18 12:00 to Apr 1 00:00 = 27 half-days (den = 27); end of day d (d=0..13) is 2*d + 1 half-days!
Two optional bills:
  - bill1 due on Mar 20 (day offset 2, amount b1)
  - bill2 due on Mar 26 (day offset 8, amount b2)
  - optional late bill due on Mar 10 (day offset 0, amount bLate)
  - optional smoothed monthly set-aside (amount bSmooth)
  - optional paidByTransfer (amount pbt)
  - non-recurring expense on Mar 5 (amount expMar5)
  - paceProjected computed via exact linear pace:
    Wait: for clean testing against real Go `budgets.API.Page`, we test:
    (a) pure `evalWhole` + `wholeRunsOut` directly across 100 varied vectors, AND
    (b) real `budgets.API.Page` end-to-end with concrete bills, spending, transfers, and multi-period wholeLimit!
Format (kind=0):
0, limit, spent, bLate, b1, b2, bSmooth, pbt, projected, daysLeft,
   left, bills, free, perDay, endsWith, lasts, hasRunsOut, runsOutOffset, cur -/
def wholeSteps (bLate b1 b2 : Int) (daysLeft : Nat) : List DayStep :=
  let count := daysLeft + 1
  (List.range count).map fun d =>
    let due : Int :=
      (if d == 0 then bLate else 0) +
      (if d == 2 then b1 else 0) +
      (if d == 8 then b2 else 0)
    ⟨due, 2 * d + 1⟩

def wholeEdgeInputs : List (Nat × Int × Int × Int × Int × Int × Int × Int × Int × Nat) :=
  -- (cur, limit, spent, bLate, b1, b2, bSmooth, pbt, projected, daysLeft)
  -- cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals)
  [ (0, 160000, 122000, 0,     5000,  0,     0,    0,      145000, 13), -- USD: lasts, has bills + perDay
    (1, 160000, 122000, 0,     5000,  0,     0,    0,      145000, 13), -- JPY (0 decimals): lasts
    (2, 160000, 122000, 0,     5000,  0,     0,    0,      145000, 13), -- KWD (3 decimals): lasts
    (1, 130000, 0,      0,     30000, 0,     1000, 110000, 141000, 5),  -- JPY: PaidByTransfer + bill + smoothed
    (2, 160000, 150000, 0,     5000,  0,     0,    0,      180000, 13), -- KWD: runs out mid-month
    (0, 160000, 150000, 0,     5000,  0,     0,    0,      180000, 13), -- runs out mid-month
    (0, 160000, 160001, 0,     5000,  0,     0,    0,      200000, 13), -- already over -> today (0), perDay=0
    (0, 5000,   0,      6000,  0,     0,     0,    0,      6000,   13), -- late bill uses it up today (0)
    (0, 5000,   0,      0,     0,     6000,  0,    0,      6000,   13), -- bill on day 8 uses it up on day 8
    (0, 130000, 0,      0,     0,     0,     0,    110000, 110000, 5),  -- PaidByTransfer $1100 -> free $200, 6 days
    (0, 130000, 0,      0,     30000, 0,     1000, 110000, 141000, 5),  -- PaidByTransfer + bill + smoothed
    (0, 10000,  8000,   0,     0,     0,     3000, 0,      11000,  13), -- short ONLY because of smoothed -> runsOut=none
    (0, 10000,  10000,  0,     0,     0,     0,    0,      10000,  0),  -- exact zero on last day
    (0, 10000,  9999,   0,     0,     0,     0,    0,      9999,   0),  -- 1 cent on last day -> perDay = 1
    (0, 10000,  5000,   5000,  0,     0,     0,    0,      10000,  13), -- free = 0 because bills = left
    (0, 10000,  5000,   6000,  0,     0,     0,    0,      11000,  13) ]

def wholeRow (t : Nat × Int × Int × Int × Int × Int × Int × Int × Int × Nat) : String :=
  let (cur, lim, sp, bL, b1, b2, bSm, pbt, proj, dl) := t
  let bills := bL + b1 + b2 + bSm
  let w := evalWhole lim sp bills pbt proj dl
  let den := 2 * dl + 1
  let steps := wholeSteps bL b1 b2 dl
  let ro := wholeRunsOut lim sp bills pbt proj den steps
  let (hasRo, roDay) := match ro with | none => (0, 0) | some d => (1, d)
  s!"0\t{lim}\t{sp}\t{bL}\t{b1}\t{b2}\t{bSm}\t{pbt}\t{proj}\t{dl}\t{w.left}\t{w.bills}\t{w.free}\t{w.perDay}\t{w.endsWith}\t{bool01 w.lasts}\t{hasRo}\t{roDay}\t{cur}"

def wholeRandoms : List String :=
  (randoms 721 100).map fun s =>
    let cur := s % 3
    let dl := 9 + (s % 10) -- 9..18 so day offsets 0, 2, 8 are all inside window
    let lim : Int := Int.ofNat (draw (next s) 18 + 100)
    let sp : Int := Int.ofNat (draw (next (s + 1)) 18)
    let bL : Int := if (s / 3) % 4 == 0 then Int.ofNat (draw (next (s + 2)) 15) else 0
    let b1 : Int := if (s / 5) % 2 == 0 then Int.ofNat (draw (next (s + 3)) 15) else 0
    let b2 : Int := if (s / 7) % 2 == 0 then Int.ofNat (draw (next (s + 4)) 15) else 0
    let bSm : Int := if (s / 11) % 4 == 0 then Int.ofNat (draw (next (s + 5)) 14) else 0
    let pbt : Int := if (s / 13) % 3 == 0 then Int.ofNat (draw (next (s + 6)) 15) else 0
    let extra : Int := Int.ofNat (draw (next (s + 7)) 17)
    let proj := sp + bL + b1 + b2 + bSm + pbt + extra
    wholeRow (cur, lim, sp, bL, b1, b2, bSm, pbt, proj, dl)

/-- Part 2 (kind=1): multi-period wholeLimit (planned + 3 overlapping periods of a weekly budget).
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
1, planned, b0, c0, hasC0, ov0, pd0, b1, c1, ov1, pd1, b2, c2, ov2, pd2, wantLimit, cur -/
def wholeLimitVectors : List String :=
  let edges : List (Nat × Int × Int × Int × Bool × Nat × Nat × Int × Int × Nat × Nat × Int × Int × Nat × Nat) :=
    [ (0, 10000, 2500, 4000, true,  31, 31, 0,    0,    7, 7, 0,    0,    7, 7),
      (1, 30000, 1000, 500,  true,  4,  7,  2000, 9999, 7, 7, 3000, 8888, 3, 7), -- JPY
      (2, 30000, -500, -200, true,  5,  7,  1000, 500,  7, 7, -300, 400,  2, 7), -- KWD
      (0, 30000, 1000, 500,  true,  4,  7,  2000, 9999, 7, 7, 3000, 8888, 3, 7),
      (0, 30000, 0,    0,    false, 7,  7,  0,    7777, 7, 7, 0,    6666, 7, 7),
      (0, 30000, -500, -200, true,  5,  7,  1000, 500,  7, 7, -300, 400,  2, 7) ]
  let rands := (randoms 722 60).map fun s =>
    let cur := s % 3
    let pl : Int := Int.ofNat (draw (next s) 18 + 100)
    let b0 : Int := Int.ofNat (draw (next (s + 1)) 14) - 2000
    let c0 : Int := Int.ofNat (draw (next (s + 2)) 14) - 2000
    let hasC0 := (s / 3) % 2 == 0
    let ov0 := 1 + (s / 5) % 7
    let b1 : Int := Int.ofNat (draw (next (s + 3)) 14) - 2000
    let c1 : Int := Int.ofNat (draw (next (s + 4)) 14)
    let b2 : Int := Int.ofNat (draw (next (s + 5)) 14) - 2000
    let c2 : Int := Int.ofNat (draw (next (s + 6)) 14)
    let ov2 := 1 + (s / 11) % 7
    (cur, pl, b0, c0, hasC0, ov0, 7, b1, c1, 7, 7, b2, c2, ov2, 7)
  (edges ++ rands).map fun (cur, pl, b0, c0, hasC0, ov0, pd0, b1, c1, ov1, pd1, b2, c2, ov2, pd2) =>
    let ps : List PeriodAdj :=
      [ ⟨true, b0, hasC0, c0, ov0, pd0⟩,
        ⟨true, b1, true,  c1, ov1, pd1⟩,
        ⟨true, b2, true,  c2, ov2, pd2⟩ ]
    let tot := wholeLimitTotal pl [ps]
    s!"1\t{pl}\t{b0}\t{c0}\t{bool01 hasC0}\t{ov0}\t{pd0}\t{b1}\t{c1}\t{ov1}\t{pd1}\t{b2}\t{c2}\t{ov2}\t{pd2}\t{tot}\t{cur}"

def main (args : List String) : IO Unit := do
  write args "budgets-whole.tsv" (wholeEdgeInputs.map wholeRow ++ wholeRandoms ++ wholeLimitVectors)
