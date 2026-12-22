/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/carduse compares its own with.
-/
import CashFlux.Credit
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Credit

/-- owed, limit; the percentage and the payment. Every second one is close to 30% or to the limit. -/
def cards : List String :=
  (randoms 79 1500).map fun seed =>
    let limit := draw (next seed) 45 + 1
    let near := next (seed + 1) / 2 ^ 20 % 5
    let owed := if seed % 4 = 0 then limit * 30 / 100 + near - 2
      else if seed % 4 = 1 then limit + near - 2
      else draw (next (seed + 2)) 45
    s!"{owed}\t{limit}\t{percent owed limit}\t{pay owed limit}"

def main (args : List String) : IO Unit := write args "card-use.tsv" cards
