/-
SPDX-License-Identifier: MIT

Writes the inputs and results the Go tests compare against. Run it with
`lake env lean --run Vectors.lean <directory>`; tools/kernelgate does.
-/
import CashFlux

open CashFlux

/-- A small deterministic generator, so the files are the same on every run. -/
def next (seed : Nat) : Nat := (seed * 6364136223846793005 + 1442695040888963407) % 2 ^ 64

/-- A number below `2 ^ bits`, with the size spread over all bit lengths. -/
def draw (seed bits : Nat) : Nat := (seed / 2 ^ 8) % 2 ^ ((seed / 2 ^ 56) % (bits + 1))

def randoms (seed count : Nat) : List Nat := Id.run do
  let mut s := seed
  let mut out := #[]
  for _ in [0:count] do
    s := next s
    out := out.push s
  return out.toList

def fits (n : Int) : Bool := -(2 ^ 63) ≤ n && n < 2 ^ 63

def edges : List Int := [0, 1, -1, 2, 3, -5, 99, 100, 101, 2 ^ 63 - 1, -(2 ^ 63)]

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
  let dir : System.FilePath := args.headD "vectors"
  IO.FS.createDirAll dir
  let write (name : String) (lines : List String) :=
    IO.FS.withFile (dir / name) .write fun h => h.write ("\n".intercalate lines ++ "\n").toUTF8
  write "convert.tsv" conversions
  write "allocate.tsv" allocations
