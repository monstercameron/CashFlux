/-
SPDX-License-Identifier: MIT

Writes test vectors for cash runway (internal/runway: DaysAtBurn, MonthsAtBurn) and daily
balance / coverage / monthly-average arithmetic (internal/cashflow: DailyBalancesChecked,
MonthsCovered, AverageMonths).
-/
import CashFlux.Runway
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Runway

/-- Kind 0: runway.DaysAtBurn and runway.MonthsAtBurn.
Includes exact-multiple cases that tripped float64 truncation (e.g. 290000 / (290000/30.0) = 29.999999999999996).
Format: 0, liquid, burn, wantDays, wantMonths, 0, 0, 0, 0, 0, 0, 0 -/
def burnVectors : List String :=
  let edges : List (Nat × Nat) :=
    [ (0, 1), (0, 150000), (29, 29), (2900, 2900), (290000, 290000),
      (7, 7), (3, 3), (300000, 150000), (220000, 150000),
      (1000000000, 100), (2 ^ 62, 1), (2 ^ 62, 2 ^ 62), (2 ^ 62, 30) ]
  let rand := (randoms 701 600).map fun s =>
    let liquid := draw (next s) 40
    let burn := draw (next (s + 1)) 36 + 1
    (liquid, burn)
  (edges ++ rand).map fun (l, b) =>
    s!"0\t{l}\t{b}\t{daysAtBurn l b}\t{monthsAtBurn l b}\t0\t0\t0\t0\t0\t0\t0"

/-- Kind 1: cashflow.MonthsCovered and cashflow.AverageMonths (3 months).
Format: 1, cash, cost, m1, m2, m3, wantTenths, wantAvg, 0, 0, 0, 0 -/
def coverageVectors : List String :=
  (randoms 702 500).map fun s =>
    let cashMag : Int := draw (next s) 36
    let cash : Int := if s % 5 = 0 then -cashMag else cashMag
    let cost := draw (next (s + 1)) 32 + 1
    let m1 : Int := draw (next (s + 2)) 30
    let m2 : Int := draw (next (s + 3)) 30
    let m3 : Int := draw (next (s + 4)) 30
    let tenths := monthsCoveredTenths cash cost
    let avg := averageMonths [m1, m2, m3]
    s!"1\t{cash}\t{cost}\t{m1}\t{m2}\t{m3}\t{tenths}\t{avg}\t0\t0\t0\t0"

/-- Kind 2: cashflow.DailyBalancesChecked over 5 days.
Format: 2, start, buffer, d0, d1, d2, d3, d4, endBal, minBal, minDay, breachDay, breachShortfall
Wait — keep 12 fields uniformly:
Format: 2, start, buffer, d0, d1, d2, d3, endBal, minBal, minDay, breachDay, breachShortfall -/
def dailyVectors : List String :=
  (randoms 703 500).map fun s =>
    let sMag : Int := draw (next s) 26
    let start : Int := if s % 4 = 0 then -sMag else sMag
    let bMag : Int := draw (next (s + 1)) 24
    let buffer : Int := if (s / 4) % 5 = 0 then -bMag else bMag
    let signed := fun seed =>
      let m : Int := draw (next seed) 24
      if seed % 2 = 0 then m else -m
    let d0 := signed (s + 2)
    let d1 := signed (s + 3)
    let d2 := signed (s + 4)
    let d3 := signed (s + 5)
    let res := projectDaily start buffer [d0, d1, d2, d3]
    s!"2\t{start}\t{buffer}\t{d0}\t{d1}\t{d2}\t{d3}\t{res.endBal}\t{res.minBal}\t{res.minDay}\t{res.breachDay}\t{res.breachShortfall}"

def main (args : List String) : IO Unit := do
  write args "runway.tsv" (burnVectors ++ coverageVectors ++ dailyVectors)
