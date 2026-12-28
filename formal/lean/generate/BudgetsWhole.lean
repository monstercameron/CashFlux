/-
SPDX-License-Identifier: MIT

Writes test vectors for Whole budget summary (Limit, Spent, Left, Bills, PaidByTransfer,
free, PerDay, EndsWith, Lasts, RunsOut, and multi-period wholeLimit, and what was added to one period).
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

/-- Part 2 (kind=1): multi-period wholeLimit (planned + the first, a middle and the last week of a month).
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals). len is the number of days of the month, and
ov0 and ov2 how many of them the first and the last week have.
Format:
1, planned, len, b0, c0, hasC0, ov0, b1, c1, b2, c2, ov2, wantLimit, cur -/
def wholeLimitVectors : List String :=
  let edges : List (Nat × Int × Nat × Int × Int × Bool × Nat × Int × Int × Int × Int) :=
    [ (0, 10000, 31, 2500, 4000, true,  7, 0,    0,    0,    0),
      (1, 30000, 30, 1000, 500,  true,  4, 2000, 9999, 3000, 8888), -- JPY
      (2, 30000, 28, -500, -200, true,  5, 1000, 500,  -300, 400),  -- KWD
      (0, 30000, 31, 1000, 500,  true,  4, 2000, 9999, 3000, 8888),
      (0, 30000, 28, 0,    0,    false, 7, 0,    7777, 0,    6666),
      (0, 30000, 30, -500, -200, true,  5, 1000, 500,  -300, 400) ]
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
    let len := if (s / 11) % 3 == 0 then 28 else if (s / 11) % 3 == 1 then 30 else 31
    (cur, pl, len, b0, c0, hasC0, ov0, b1, c1, b2, c2)
  (edges ++ rands).map fun (cur, pl, len, b0, c0, hasC0, ov0, b1, c1, b2, c2) =>
    let ov2 := if (len - ov0) % 7 == 0 then 7 else (len - ov0) % 7
    let week (by_ : Int) (d : Nat) := raiseInWindow by_ 52 7 7 [(d, len)]
    let ps : List PeriodAdj :=
      [ ⟨true, week b0 ov0, hasC0, week c0 ov0⟩,
        ⟨true, week b1 7,   true,  week c1 7⟩,
        ⟨true, week b2 ov2, true,  week c2 ov2⟩ ]
    let tot := wholeLimitTotal pl [ps]
    s!"1\t{pl}\t{len}\t{b0}\t{c0}\t{bool01 hasC0}\t{ov0}\t{b1}\t{c1}\t{b2}\t{c2}\t{ov2}\t{tot}\t{cur}"

/-- Periods of 2026 in a window: rhythm (0 week, 1 two weeks, 2 half a month, 3 month, 4 quarter, 5 year), first day,
day after the last, window, whether another rhythm cut the end, periods a year, whole days, days, and months. -/
def raisePeriods : List (Nat × Nat × Nat × Nat × Nat × Bool × Nat × Nat × Nat × List (Nat × Nat)) :=
  let year := [(31, 31), (28, 28), (31, 31), (30, 30), (31, 31), (30, 30), (31, 31), (31, 31), (30, 30), (31, 31), (30, 30), (31, 31)]
  [ (0, 20260329, 20260405, 20260301, 20260401, false, 52, 7,   7,   [(3, 31)]),
    (0, 20260301, 20260308, 20260301, 20260401, false, 52, 7,   7,   [(7, 31)]),
    (0, 20260329, 20260405, 20260101, 20270101, false, 52, 7,   7,   [(3, 31), (4, 30)]),
    (1, 20260201, 20260215, 20260201, 20260301, false, 26, 14,  14,  [(14, 28)]),
    (2, 20260216, 20260301, 20260201, 20260301, false, 24, 13,  13,  [(13, 28)]),
    (3, 20260401, 20260501, 20260401, 20260501, false, 12, 30,  30,  [(30, 30)]),
    (4, 20260101, 20260401, 20260201, 20260301, false, 4,  90,  90,  [(28, 28)]),
    (4, 20260101, 20260401, 20260101, 20270101, false, 4,  90,  90,  [(31, 31), (28, 28), (31, 31)]),
    (5, 20260101, 20270101, 20261201, 20270101, false, 1,  365, 365, [(31, 31)]),
    (5, 20260101, 20270101, 20260101, 20270101, false, 1,  365, 365, year),
    (3, 20260401, 20260405, 20260401, 20260501, true,  12, 30,  4,   [(4, 30)]),
    (4, 20260401, 20260503, 20260401, 20260501, true,  4,  91,  32,  [(30, 30)]),
    (5, 20260101, 20260405, 20260401, 20260501, true,  1,  365, 94,  [(4, 30)]) ]

/-- Part 3 (kind=2): what was added to one period, for every rhythm.
Format: 2, rhythm, start, end, from, to, cut, by, want, cur -/
def raiseVectors : List String :=
  raisePeriods.flatMap fun (rhythm, start, stop, from_, to, cut, perYear, whole, days, months) =>
    ([1000, -1000, 1, 7, 999983] ++ (randoms (731 + start % 97 + from_ % 89) 3).map fun s => Int.ofNat (draw (next s) 20) - 300000).zipIdx.map
      fun (by_, i) =>
        s!"2\t{rhythm}\t{start}\t{stop}\t{from_}\t{to}\t{bool01 cut}\t{by_}\t{raiseInWindow by_ perYear whole days months}\t{i % 3}"

def main (args : List String) : IO Unit := do
  write args "budgets-whole.tsv" (wholeEdgeInputs.map wholeRow ++ wholeRandoms ++ wholeLimitVectors ++ raiseVectors)
