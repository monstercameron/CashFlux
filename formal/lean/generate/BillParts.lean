/-
SPDX-License-Identifier: MIT

Writes test numbers for `BillParts.after`: three bills of a month, the largest first, how many payments (at most
five), the payments, zeros up to five, and what is missing for each bill then.
Go: internal/budgeting/debt_payments_test.go.
-/
import CashFlux.BillParts
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BillParts

def row (a b c : Nat) (pays : List Nat) : String :=
  let left := after pays [(a, a), (b, b), (c, c)]
  "\t".intercalate ([a, b, c, pays.length].map toString ++ (pays ++ List.replicate (5 - pays.length) 0).map toString
    ++ left.map fun l => toString l.2)

def cases : List String :=
  [ row 70000 10000 5000 [], row 70000 10000 5000 [20000, 50000], row 70000 10000 5000 [10000, 20000],
    row 35000 35000 5000 [35000, 35000], row 70000 10000 5000 [70000, 10000, 5000, 30000], row 70000 10000 5000 [70000, 4000, 4000],
    row 70000 10000 5000 [70700], row 70000 10000 5000 [70701], row 70000 10000 5000 [69300], row 70000 10000 5000 [69299],
    row 70000 10000 5000 [70000, 70000], row 99 50 1 [98, 51, 2], row 70000 10000 5000 [90000, 90000] ]

def drawn : List String :=
  (randoms 924 400).map fun s =>
    let c := 1 + draw (next s) 14
    let b := c + draw (next (s + 1)) 15
    let a := b + draw (next (s + 2)) 16
    let n := s % 6
    let pays := (List.range n).map fun i =>
      let r := next (s + 11 * i + 3)
      match r / 16 % 5 with
      | 0 => a | 1 => b | 2 => c + r / 128 % 3 | 3 => a / 2 | _ => 1 + draw r 16
    row a b c pays

def main (args : List String) : IO Unit := write args "bill-parts.tsv" (cases ++ drawn)
