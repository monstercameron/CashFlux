/-
SPDX-License-Identifier: MIT

Writes the numbers that internal/currency compares its own with.
-/
import CashFlux.Reread
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Reread

/-- decimals of then, decimals of the answer, stored number, number in the answer -/
def readings : List String :=
  let edge : List (Nat × Nat × Nat) := [(2, 0, 100000), (0, 3, 100000), (2, 3, 100000), (2, 0, 150), (2, 0, 149), (3, 0, 500), (3, 2, 5), (0, 2, 0)]
  let random := (randoms 71 400).map fun s => ([0, 2, 3].getD (s % 3) 2, [0, 2, 3].getD (s / 8 % 3) 2, draw (next s) 48)
  (edge ++ random).map fun (from_, to, n) => s!"{from_}\t{to}\t{n}\t{reread from_ to n}"

def main (args : List String) : IO Unit := write args "reread.tsv" readings
