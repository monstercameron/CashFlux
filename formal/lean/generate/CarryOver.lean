/-
SPDX-License-Identifier: MIT

Writes test numbers for `CarryOver.spent` and `CarryOver.leftAfter`: the plan of a week, today, how many payments
(at most five), a day and an amount for each and zeros up to five, and then for each of five weeks what it spent
and what is left at its end.
Go: internal/budgeting/carry_over_model_test.go.
-/
import CashFlux.CarryOver
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.CarryOver

def row (base today : Nat) (pays : List Payment) : String :=
  let filled := pays ++ List.replicate (5 - pays.length) (0, 0)
  let weeks := (List.range 5).map fun k => [spent (k * 7) ((k + 1) * 7) today pays, leftAfter base 7 today pays (k + 1)]
  "\t".intercalate ([base, today, pays.length].map toString ++ (filled.map fun p => s!"{p.1}\t{p.2}") ++ weeks.flatten.map toString)

def cases : List String :=
  [ row 10000 17 [], row 10000 17 [(19, 6000)], row 10000 19 [(19, 6000)], row 10000 18 [(19, 6000)],
    row 10000 17 [(3, 12000), (17, 500), (18, 500), (30, 700)], row 10000 34 [(0, 1), (6, 2), (7, 4), (13, 8), (34, 16)],
    row 10000 0 [(0, 100), (1, 100)], row 0 20 [(5, 100), (20, -100), (21, -50)] ]

def drawn : List String :=
  (randoms 1010 400).map fun s =>
    let pays := (List.range (s % 6)).map fun i =>
      let r := next (s + 13 * i + 5)
      (r / 64 % 35, if r / 4096 % 7 = 0 then -(draw r 14 : Int) else (draw r 16 : Int))
    row (draw (next s) 17) (next (s + 1) / 64 % 35) pays

def main (args : List String) : IO Unit := write args "carry-over.tsv" (cases ++ drawn)
