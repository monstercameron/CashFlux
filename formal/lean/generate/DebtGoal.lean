/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/goalplan compares a goal that pays off a debt with.
-/
import CashFlux.DebtGoal
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.DebtGoal

/-- target, the debt it began with, owed now, what was paid off; needs, what others pay, what it still
asks for -/
def rows : List String :=
  (randoms 83 1500).map fun seed =>
    let target := draw (next seed) 30
    let base := if seed % 3 = 0 then target else target + draw (next (seed + 1)) 28
    let owed := draw (next (seed + 2)) 31
    let needs := lacks target base owed
    let others := draw (next (seed + 3)) 29
    s!"{target}\t{base}\t{owed}\t{paid target base owed}\t{needs}\t{others}\t{asks needs others}"

def main (args : List String) : IO Unit := do
  write args "debt-goal.tsv" rows
