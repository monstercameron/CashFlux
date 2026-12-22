/-
SPDX-License-Identifier: MIT

Writes the payments that internal/settle compares its own with.
-/
import CashFlux.Settle
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- balances that add up to zero, payments as from>to:amount -/
def rows : List String :=
  let small : List (List Int) := [[], [0], [5, -5], [-5, 5], [0, 7, 0, -7], [-3000, 6000, -3000], [10, 10, -10, -10],
    [1, 2, 3, -6], [-1, -2, -3, 6], [4, -3, 2, -3], [2 ^ 62, -(2 ^ 62)], [2 ^ 62, -1, 1 - 2 ^ 62]]
  let random := (randoms 97 200).map fun seed =>
    let some := (randoms seed (seed % 7 + 1)).map fun s =>
      if s % 2 = 0 then (draw (next s) (seed % 50 + 4) : Int) else -(draw (next s) (seed % 50 + 4) : Int)
    some ++ [-some.sum]
  (small ++ random).map fun nets =>
    let paid := (Settle.payments nets).map fun (p, q, x) => s!"{p}>{q}:{x}"
    ",".intercalate (nets.map toString) ++ "\t" ++ ",".intercalate paid

def main (args : List String) : IO Unit := write args "settle.tsv" rows
