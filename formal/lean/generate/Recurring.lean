/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/recurringview compares
its arithmetic with.
-/
import CashFlux.Recurring
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Recurring

def signed (l : List Int) : String := ",".intercalate (l.map toString)

/-- amount, times a year, by year, by month -/
def regulars : List String :=
  let small := (edges ++ [5, 6, 7, 17, 18, 19, -6, -18]).flatMap fun a => [365, 52, 26, 24, 12, 4, 1].map fun t => (a, t)
  let random := (randoms 21 1500).map fun s =>
    let size : Int := (draw (next s) 62 : Nat)
    (if s % 2 = 0 then size else -size, [365, 52, 26, 24, 12, 4, 1].getD (s / 16 % 7) 1)
  (small ++ random).filterMap fun (a, t) =>
    let y := yearly a t
    if fits y then some s!"{a}\t{t}\t{y}\t{monthly y}" else none

/-- cash at the start, what moves on each day (days end with ;), balances, lowest balance -/
def forecasts : List String :=
  (randoms 22 1500).map fun s =>
    let start : Int := (draw (next s) 50 : Nat) - (draw (next (next s)) 40 : Nat)
    let days := (randoms (next (next (next s))) (s / 16 % 9 + 1)).map fun d =>
      (randoms d (d / 64 % 4)).map fun e => if e % 3 = 0 then (draw e 45 : Int) else -(draw e 45 : Int)
    let balances := play start days
    let first := balances.headD start
    s!"{start}\t{"".intercalate (days.map fun d => signed d ++ ";")}\t{signed balances}\t{low first balances}"

def formatDayFlow (d : DayFlow) : String := s!"{d.income},{d.bills};"

def formatCashline (accounts : List Int) (days : List DayFlow) : String :=
  let pos := positiveCash accounts
  let over := overdrawnCash accounts
  let start := cashStart accounts
  let balances := cashLine start days
  let lowest := cashLow start days
  let depth := overdraftDepth lowest
  s!"{signed accounts}\t{"".intercalate (days.map formatDayFlow)}\t{pos}\t{over}\t{start}\t{signed balances}\t{lowest}\t{depth}"

/-- cash accounts, daily income/bills (days end with ;), positiveCash, overdrawnCash, start, balances, low, overdraftDepth -/
def cashlines : List String :=
  let cases : List (List Int × List DayFlow) := [
    ([208000, -50000], [⟨0, 0⟩, ⟨0, 40000⟩, ⟨0, 0⟩, ⟨0, 150000⟩]),
    ([-50000], [⟨0, 0⟩, ⟨0, 10000⟩, ⟨0, 25000⟩]),
    ([-50000, -12500], [⟨0, 5000⟩, ⟨100000, 0⟩, ⟨0, 80000⟩]),
    ([100000, -100000], [⟨0, 0⟩, ⟨0, 1⟩, ⟨0, 0⟩]),
    ([50000, 0, -20000], [⟨0, 30000⟩, ⟨0, 1⟩, ⟨50000, 10000⟩]),
    ([30000], [⟨0, 10000⟩, ⟨0, 20000⟩, ⟨0, 15000⟩]),
    ([-1, -1, -1], [⟨3, 0⟩, ⟨0, 5⟩]),
    ([0], [⟨0, 0⟩, ⟨0, 0⟩]),
    ([250000, -75000, 10000, -15000], [⟨0, 170000⟩, ⟨0, 5000⟩, ⟨0, 0⟩])
  ]
  let edgeLines := cases.map fun (accts, days) => formatCashline accts days
  let randomLines := (randoms 23 1200).map fun s =>
    let accts := (randoms (next s) (s / 16 % 5 + 1)).map fun a =>
      let size : Int := (draw a 42 : Nat)
      if a % 3 = 0 then -size else size
    let billsOnly := s % 2 = 0
    let days := (randoms (next (next s)) (s / 64 % 8 + 1)).map fun d =>
      let inc : Int := if billsOnly then 0 else if d % 3 = 0 then (draw (next d) 40 : Nat) else 0
      let bill : Int := if d % 4 = 0 then 0 else (draw (next (next d)) 40 : Nat)
      DayFlow.mk inc bill
    formatCashline accts days
  edgeLines ++ randomLines

def main (args : List String) : IO Unit := do
  write args "regular.tsv" regulars
  write args "forecast.tsv" forecasts
  write args "cashline.tsv" cashlines
