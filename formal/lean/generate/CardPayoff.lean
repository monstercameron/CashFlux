/-
SPDX-License-Identifier: MIT

Writes test numbers for `CardPayoff.beyond`: owed, paid, bought, how many payments (at most five), the payments,
zeros up to five, and what goes on. A second file has what paid bills before the result (`CardPayoff.withBills`). Go: internal/cashflow/cards_test.go.
-/
import CashFlux.CardPayoff
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.CardPayoff

def row (owed paid bought : Int) (ps : List Nat) : String :=
  "\t".intercalate ([toString owed, toString paid, toString bought, toString ps.length]
    ++ (ps ++ List.replicate (5 - ps.length) 0).map toString ++ [toString (beyond owed paid bought ps)])

def sumOf (ps : List Nat) : Int := (ps.sum : Nat)

def cases : List String :=
  let one (owed bought : Int) (ps : List Nat) := row owed (sumOf ps) bought ps
  [ one 100000 0 [], one 100000 0 [5000, 5000, 5000], one 100000 90000 [35000, 35000, 35000],
    one 100000 90000 [30000, 30000, 30000], one 100000 0 [100000], one 100000 0 [5000, 5000, 80000],
    one 100000 0 [10000, 20000], one 100000 0 [10000, 20001], one 100000 0 [60000, 60000, 60000],
    one 0 0 [5000, 5000], one (-7000) 0 [5000, 5000], one 100000 (-2000) [5000, 5000],
    one 100000 100000 [5000, 5000, 105000], row 100000 (-3000) 0 [], row 100000 7000 0 [5000, 5000] ]

def drawn : List String :=
  (randoms 922 400).map fun s =>
    let n := s % 6
    let ps := (List.range n).map fun i => draw (next (s + 7 * i)) 18
    let owed : Int := (draw (next (s + 50)) 20 : Int) - (draw (next (s + 51)) 12 : Int)
    let bought : Int := draw (next (s + 52)) 18
    let out : Int := if s % 5 = 0 then draw (next (s + 53)) 12 else 0 -- cash taken out with the card
    row owed (sumOf ps - out) bought ps

def rowBills (owed paid bought : Int) (ps : List Nat) (bills : Int) : String :=
  "\t".intercalate ([toString owed, toString paid, toString bought, toString ps.length]
    ++ (ps ++ List.replicate (5 - ps.length) 0).map toString
    ++ [toString bills, toString (withBills owed paid bought ps bills)])

def billCases : List String :=
  [ rowBills 600000 120000 0 [120000] 120000, rowBills 600000 500000 0 [500000] 120000, rowBills 600000 120000 50000 [120000] 120000,
    rowBills 60000 120000 0 [120000] 120000, rowBills 600000 120000 0 [40000, 40000, 40000] 0 ]

def drawnBills : List String :=
  (randoms 923 400).map fun s =>
    let n := 1 + s % 5
    let ps := (List.range n).map fun i => draw (next (s + 7 * i)) 18
    let paid : Int := sumOf ps
    let bought : Int := if s % 3 = 0 then 0 else draw (next (s + 52)) 17
    rowBills (draw (next (s + 50)) 21) paid bought ps (min paid (draw (next (s + 54)) 19))

def main (args : List String) : IO Unit := do
  write args "card-payoff.tsv" (cases ++ drawn)
  write args "card-payoff-bills.tsv" (billCases ++ drawnBills)
