/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/kernel/duplicates compares what it says with.
-/
import CashFlux.Duplicates
import CashFlux.Testing

open CashFlux.Testing CashFlux.Duplicates

def name : Case → String
  | .holds => "holds"
  | .owes => "owes"
  | .turns => "turns"

/-- the opening balance, another entry, the amount, how many entries of it there are, then what is
shown before and after, the change, and the case -/
def merges : List String :=
  (randoms 71 300).map fun seed =>
    let sign (n : Nat) (value : Nat) : Int := if n % 2 == 0 then value else -value
    let a := next seed
    let b := next a
    let c := next b
    let other := sign (b / 5) (draw b 30)
    let amount := sign (c / 5) (draw c 30 + 1)
    let count := seed % 3 + 2
    -- One in four is close to zero, where an account goes from having money to owing it.
    let start := if a % 4 == 0 then -other - amount * (count - 1) else sign (a / 5) (draw a 30)
    let copies := List.replicate count amount
    let before := balance start (other :: copies)
    let after := balance start [other, amount]
    let figures := shown before after
    s!"{start}\t{other}\t{amount}\t{count}\t{figures.1}\t{figures.2}\t{change copies [amount]}\t{name (caseOf before after)}"

def main (args : List String) : IO Unit := write args "merges.tsv" merges
