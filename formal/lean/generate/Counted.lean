/-
SPDX-License-Identifier: MIT

Writes the parts of payments that internal/counted compares its own with.
-/
import CashFlux.Counted
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- rate, parts, converted parts -/
def rows : List String :=
  let rates : List (Int × Nat) := [(1, 1), (217, 200), (1085, 1000), (1, 3), (2, 3), (157, 10000), (100, 1), (7, 1000)]
  let small : List (List Int) := [[], [0], [-1000], [-333, -333, -334], [-1200, 200], [-1, -1, -1, -1], [500, -700, 0, -1], [1, 2, 3]]
  let random := (randoms 41 150).map fun seed =>
    (randoms seed (seed % 6 + 1)).map fun s => (if s % 5 = 0 then (draw (next s) 30 : Int) else -(draw (next s) 30 : Int))
  rates.flatMap fun (num, den) => (small ++ random).map fun parts =>
    let text (l : List Int) := ",".intercalate (l.map toString)
    s!"{num}\t{den}\t{text parts}\t{text (Counted.shares num den 0 parts)}"

def main (args : List String) : IO Unit := write args "counted-shares.tsv" rows
