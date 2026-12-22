/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/debtsign compares its conversions with.
-/
import CashFlux.DebtSign
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.DebtSign

/-- starting amount, rows (s = as stored, f = money in or out, c = correction), new amounts, new balance -/
def conversions : List String :=
  (randoms 41 1200).map fun seed =>
    let opening : Int := draw (next seed) 30
    let rows : List Row := (List.range (seed % 7)).map fun i =>
      let one := next (seed + 977 * (i + 1))
      let size : Int := draw (next one) 30
      let kind := if one % 5 == 0 then Booking.correction else if one % 2 == 0 then .asStored else .asFlow
      { kind := kind, amount := if (one / 7) % 3 == 0 then -size else size }
    let letter (r : Row) := match r.kind with | .asStored => "s" | .asFlow => "f" | .correction => "c"
    let start : Debt := ⟨true, opening, rows⟩
    let result := convert start
    let line := fun (l : List String) => String.intercalate "," l
    s!"{opening}\t{line (rows.map fun r => letter r ++ toString r.amount)}\t{line (result.rows.map fun r => toString r.amount)}\t{shown start}\t{shown result}"

def main (args : List String) : IO Unit := write args "debt-sign.tsv" conversions
