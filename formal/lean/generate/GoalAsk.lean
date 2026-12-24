/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/goalplan compares what a goal asks for with.
-/
import CashFlux.GoalAsk
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.GoalAsk

/-- start, target, payments, growth a year in hundredths of a percent; the amount each month with that
growth, and without any -/
def asks : List String :=
  (randoms 71 1500).map fun seed =>
    let start := draw (next seed) 30
    let target := start + draw (next (seed + 1)) 32 + 1
    let more := next (seed + 2) / 2 ^ 20 % 90
    let growth := if seed % 6 = 0 then 0 else next (seed + 3) / 2 ^ 20 % 3000 + 1
    let half : Int → Int → Int := fun low high => low + (high - low) / 2
    let each := ask ((120000 + growth : Nat) : Int) 120000 half start target more
    s!"{start}\t{target}\t{more + 1}\t{growth}\t{each}\t{flat (target - start) (more + 1)}"

def main (args : List String) : IO Unit := do
  write args "goal-ask.tsv" asks
