/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/safespend compares its verdict with.
-/
import CashFlux.SafeSpend
import CashFlux.Testing

open CashFlux CashFlux.Testing

def name : SafeSpend.Verdict → String
  | .free => "free" | .spent => "spent" | .goalsShort => "goals-short" | .asideShort => "aside-short" | .short => "short"

def line (cash : Int) (w : SafeSpend.Wants) : String :=
  s!"{cash}\t{w.bills}\t{w.aside}\t{w.goals}\t{name (SafeSpend.verdict cash w)}\t{SafeSpend.left cash w}\t{SafeSpend.lacking cash w}"

/-- cash, bills, what is set aside, what goals ask for, verdict, what is left, what is missing -/
def verdicts : List String :=
  (randoms 23 1500).map fun seed =>
    let bills := draw (next seed) 60
    let goals := if seed % 4 = 0 then 0 else draw (next (seed + 1)) 60
    let aside := if seed / 5 % 3 = 0 then 0 else draw (next (seed + 4)) 60
    let near : Int := bills + aside + goals + draw (next (seed + 2)) 3 - 3
    let free : Int := draw (next (seed + 3)) 62
    let cash := match seed / 7 % 5 with
      | 0 => near | 1 => near - goals | 2 => near - goals - aside | 3 => -free | _ => free
    line cash ⟨bills, aside, goals⟩

/-- balance, what is set aside in it, what it keeps -/
def keeps : List String :=
  (randoms 29 400).map fun seed =>
    let balance : Int := draw (next seed) 40 - draw (next (seed + 1)) 20
    let reserved : Int := match seed % 3 with
      | 0 => balance + draw (next (seed + 2)) 3 - 3 | 1 => 0 | _ => draw (next (seed + 3)) 40
    s!"{balance}\t{reserved}\t{SafeSpend.kept balance reserved}"

def main (args : List String) : IO Unit := do
  write args "verdicts.tsv" verdicts
  write args "kept-aside.tsv" keeps
