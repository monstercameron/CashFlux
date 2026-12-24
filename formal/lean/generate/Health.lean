/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/healthscore compares its figures with.
-/
import CashFlux.Health
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Health

/-- an amount, a percentage and a whole; then what is missing to reach it, and to stay within it -/
def targets : List String :=
  (randoms 61 1500).map fun s =>
    let size : Int := draw (next s) 44
    let amount := if next (s + 1) / 2 ^ 20 % 3 = 0 then -size else size
    let whole := draw (next (s + 2)) 44
    let percent := match next (s + 3) / 2 ^ 20 % 5 with
      | 0 => 20 | 1 => 30 | 2 => 36 | 3 => 105 | _ => 300
    let row : List Int := [amount, (percent : Nat), whole, toReach amount percent whole, toStay amount percent whole]
    "\t".intercalate (row.map toString)

def main (args : List String) : IO Unit := write args "health-targets.tsv" targets
