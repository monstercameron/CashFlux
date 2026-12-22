/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/safespend compares its verdict with.
-/
import CashFlux.SafeSpend
import CashFlux.Testing

open CashFlux CashFlux.Testing

def name : SafeSpend.Verdict → String
  | .free => "free" | .spent => "spent" | .goalsShort => "goals-short" | .short => "short"

def line (cash bills goals : Int) : String :=
  s!"{cash}\t{bills}\t{goals}\t{name (SafeSpend.verdict cash bills goals)}\t{SafeSpend.left cash bills goals}\t{SafeSpend.lacking cash bills goals}"

/-- cash, bills, goals, verdict, what is left, what is missing -/
def verdicts : List String :=
  (randoms 23 1500).map fun seed =>
    let bills := draw (next seed) 60
    let goals := if seed % 4 = 0 then 0 else draw (next (seed + 1)) 60
    let near : Int := bills + goals + draw (next (seed + 2)) 3 - 3
    let free : Int := draw (next (seed + 3)) 61
    line (match seed / 7 % 4 with | 0 => near | 1 => near - goals | 2 => -free | _ => free) bills goals

def main (args : List String) : IO Unit := write args "verdicts.tsv" verdicts
