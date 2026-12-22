/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/attribution compares its bridge with.
-/
import CashFlux.NetWorth
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- debt stored as a positive number, opening, booked before, booked during, first balance, last
balance, paid off, newly borrowed -/
def steps : List String :=
  (randoms 17 1500).filterMap fun seed =>
    let amounts (from_ count : Nat) : List Int :=
      (randoms from_ count).map fun s => let n : Int := draw s 58; if s % 2 = 0 then n else -n
    let one := next seed
    let opening : Int := if seed % 5 = 0 then 0 else (amounts one 1).headD 0
    let a : NetWorth.Account := {
      owed := seed % 3 = 0, opening
      before := amounts (one + 1) (seed / 7 % 4), during := amounts (one + 2) (seed / 31 % 6) }
    let list (l : List Int) := ",".intercalate (l.map toString)
    if fits a.start && fits a.finish then
      some s!"{if a.owed then 1 else 0}\t{a.opening}\t{list a.before}\t{list a.during}\t{a.start}\t{a.finish}\t{NetWorth.gains a.effects}\t{NetWorth.losses a.effects}"
    else none

def main (args : List String) : IO Unit := write args "steps.tsv" steps
