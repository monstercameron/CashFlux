/-
SPDX-License-Identifier: MIT

Writes what internal/accountflow compares the flow of an account with.
-/
import CashFlux.AccountFlow
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.AccountFlow

def bit (b : Bool) : String := if b then "1" else "0"

/-- first day, day after the last, entries as day:amount:transfer:left out:correction, then in, out, brought, took, how
many are left out, and what is in none of the figures -/
def flows : List String :=
  (randoms 41 500).map fun seed => Id.run do
    let first : Int := (seed / 2 ^ 20 % 10 : Nat)
    let last : Int := first + (seed / 2 ^ 30 % 25 : Nat)
    let mut s := next seed
    let mut entries : List Entry := []
    for _ in [0 : seed / 2 ^ 40 % 12] do
      let two := next s
      let size : Int := draw two 40
      let how := s / 2 ^ 34 % 8
      entries := entries ++ [⟨(s / 2 ^ 20 % 40 : Nat), if s / 2 ^ 45 % 2 = 0 then size else -size, how == 0 || how == 1, how == 1 || how == 2 || how == 4, how == 3 || how == 4⟩]
      s := next two
    let f := flow first last entries
    let shown := entries.map fun e => s!"{e.day}:{e.amount}:{bit e.transfer}:{bit e.leftOut}:{bit e.corrects}"
    return s!"{first}\t{last}\t{" ".intercalate shown}\t{f.in_}\t{f.out}\t{f.brought}\t{f.took}\t{f.count}\t{f.rest}"

def main (args : List String) : IO Unit := write args "account-flow.tsv" flows
