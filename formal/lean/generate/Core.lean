/-
SPDX-License-Identifier: MIT

Writes the inputs and results the Go tests compare against. Each area has its own file here.
Run one with `lake env lean --run generate/Core.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.Conversion
import CashFlux.Allocation
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- amount, numerator, denominator, result -/
def conversions : List String :=
  let small := edges.flatMap fun a => [1, 2, 3, 5, 200, 1005].flatMap fun (n : Int) =>
    [1, 2, 3, 6, 1000].map fun d => (a, n, d)
  let random := (randoms 1 4000).map fun s =>
    let a : Int := draw (next s) 62
    let n : Int := draw (next (next s)) 40
    ((if s % 2 = 0 then a else -a), n, draw (next (next (next s))) 40 + 1)
  (small ++ random).filterMap fun (a, n, d) =>
    let r := convert n d a
    if fits r then some s!"{a}\t{n}\t{d}\t{r}" else none

/-- amount, weights, parts -/
def allocations : List String :=
  let small := [0, 1, 2, 5, 100, 101].flatMap fun a =>
    [[1], [1, 1], [1, 1, 1], [0, 1, 0, 1], [3, 1], [1, 2, 3, 4], [7, 0]].map fun ws => (a, ws)
  let random := (randoms 2 1500).map fun s =>
    let ws := (randoms s (s % 9 + 1)).map fun w => draw w (if s % 3 = 0 then 3 else 50)
    (draw (next s) 62, ws)
  (small ++ random).filterMap fun (a, ws) =>
    if ws.sum = 0 then none else
      let show' (l : List Nat) := ",".intercalate (l.map toString)
      some s!"{a}\t{show' ws}\t{show' (Allocation.allocate a ws)}"

def main (args : List String) : IO Unit := do
  write args "convert.tsv" conversions
  write args "allocate.tsv" allocations
