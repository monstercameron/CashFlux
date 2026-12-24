/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/attribution compares its bridge with, and
internal/balancesheet and internal/ledger the two sides.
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

/-- what accounts add to net worth, those of a debt marked with "d"; everything owned, everything
owed -/
def sides : List String :=
  (randoms 29 600).filterMap fun seed =>
    let entries : List NetWorth.Entry := (randoms seed (seed / 7 % 6)).map fun s =>
      let n : Int := if s % 7 = 0 then 0 else draw s 60
      (s / 2 % 2 = 0, if s % 2 = 0 then n else -n)
    let text := ",".intercalate (entries.map fun e => (if e.1 then "d" else "") ++ toString e.2)
    if fits (NetWorth.owned entries) && fits (NetWorth.owing entries) then
      some s!"{text}\t{NetWorth.owned entries}\t{NetWorth.owing entries}"
    else none

def main (args : List String) : IO Unit := do
  write args "steps.tsv" steps
  write args "sides.tsv" sides
