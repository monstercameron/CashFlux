/-
SPDX-License-Identifier: MIT

Helpers for the files in `generate`, which write the numbers the Go tests compare against.
-/
namespace CashFlux.Testing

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

/-- Writes lines to a file in the folder given on the command line. -/
def write (args : List String) (name : String) (lines : List String) : IO Unit := do
  let dir : System.FilePath := args.headD "vectors"
  IO.FS.createDirAll dir
  IO.FS.withFile (dir / name) .write fun h => h.write ("\n".intercalate lines ++ "\n").toUTF8

end CashFlux.Testing
