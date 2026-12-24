/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/statement compares its checks with.
-/
import CashFlux.Documents
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Documents

/-- the lines as amount:balance, the place of the first break, the start, the end, and how far off -/
def checks : List String :=
  (randoms 53 900).map fun seed => Id.run do
    let mut balance : Int := draw (next seed) 36
    let mut steps : Array Step := #[]
    for i in [0:seed % 8 + 1] do
      let one := next (seed + 7919 * (i + 1))
      let size : Int := draw (next one) 30
      let amount := if one % 3 == 0 then size else -size
      -- Now and then a line is missing in the file, so that the balance jumps.
      balance := balance + amount + (if one % 11 == 0 then 1700 else 0)
      steps := steps.push ⟨amount, balance⟩
    match steps.toList with
    | [] => ""
    | first :: rest =>
      let start := first.balance - first.amount
      let stop := last first.balance rest
      let amounts := first.amount :: rest.map Step.amount
      let shown := String.intercalate "," ((first :: rest).map fun s => s!"{s.amount}:{s.balance}")
      s!"{shown}\t{firstBreak first.balance 2 rest}\t{start}\t{stop}\t{off start stop amounts}\t{moneyIn amounts}\t{moneyOut amounts}"

def main (args : List String) : IO Unit := write args "import-checks.tsv" checks
