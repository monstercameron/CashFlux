/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/safespend compares its verdict with.
-/
import CashFlux.SafeSpend
import CashFlux.Testing

open CashFlux CashFlux.Testing

def name : SafeSpend.Verdict → String
  | .free => "free" | .spent => "spent" | .keepShort => "keep-short"
  | .goalsShort => "goals-short" | .asideShort => "aside-short" | .short => "short"

def line (cash : Int) (w : SafeSpend.Wants) : String :=
  s!"{cash}\t{w.overdrawn}\t{w.bills}\t{w.aside}\t{w.goals}\t{w.keep}\t{name (SafeSpend.verdict cash w)}\t{SafeSpend.left cash w}\t{SafeSpend.taken cash w}\t{SafeSpend.lacking cash w}"

/-- cash, overdrawn accounts, bills, what is set aside, what goals ask for, what is to stay, verdict,
what is left, what stays, what is missing -/
def verdicts : List String :=
  (randoms 23 1500).map fun seed =>
    let overdrawn := if seed / 3 % 3 = 0 then 0 else draw (next (seed + 6)) 60
    let bills := draw (next seed) 60
    let goals := if seed % 4 = 0 then 0 else draw (next (seed + 1)) 60
    let aside := if seed / 5 % 3 = 0 then 0 else draw (next (seed + 4)) 60
    let keep := if seed / 11 % 3 = 0 then 0 else draw (next (seed + 5)) 60
    let near : Int := overdrawn + bills + aside + goals + keep + draw (next (seed + 2)) 3 - 3
    let free : Int := draw (next (seed + 3)) 62
    let cash := match seed / 7 % 6 with
      | 0 => near | 1 => near - keep | 2 => near - keep - goals | 3 => near - keep - goals - aside | 4 => -free | _ => free
    line cash ⟨overdrawn, bills, aside, goals, keep⟩

/-- balance, what is set aside in it, what it keeps -/
def keeps : List String :=
  (randoms 29 400).map fun seed =>
    let balance : Int := draw (next seed) 40 - draw (next (seed + 1)) 20
    let reserved : Int := match seed % 3 with
      | 0 => balance + draw (next (seed + 2)) 3 - 3 | 1 => 0 | _ => draw (next (seed + 3)) 40
    s!"{balance}\t{reserved}\t{SafeSpend.kept balance reserved}"

/-- the cash elsewhere, an account and what is set aside in it, the bills, what is to stay; and then what is
taken off for the goal, what stays, what is left and what is missing -/
def once : List String :=
  (randoms 31 600).map fun seed =>
    let elsewhere : Int := draw (next seed) 50
    let balance : Int := draw (next (seed + 1)) 50
    let reserved : Int := if seed % 4 = 0 then balance else draw (next (seed + 2)) 60
    let bills : Int := draw (next (seed + 3)) 40
    let keep : Int := if seed / 4 % 2 = 0 then elsewhere + balance - SafeSpend.kept balance reserved - bills + draw (next (seed + 4)) 3 - 3
      else draw (next (seed + 5)) 60
    let w : SafeSpend.Wants := ⟨0, bills, SafeSpend.kept balance reserved, 0, max keep 0⟩
    let cash := elsewhere + balance
    s!"{elsewhere}\t{balance}\t{reserved}\t{bills}\t{w.keep}\t{w.aside}\t{SafeSpend.taken cash w}\t{SafeSpend.left cash w}\t{SafeSpend.lacking cash w}"

def main (args : List String) : IO Unit := do
  write args "verdicts.tsv" verdicts
  write args "kept-aside.tsv" keeps
  write args "each-cent-once.tsv" once
