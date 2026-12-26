/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/money/bounds_test.go compares against.
Run with `lake env lean --run generate/Bounds.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.Bounds
import CashFlux.Testing

open CashFlux.Bounds CashFlux.Testing

/-- comma-separated amounts, any exceeds MaxMinor (0/1), sum (when bounded, else 0), all prefix
sums fit int64 (0/1) -/
def rows : List String :=
  let edgeSingles : List (List Int) := [
    [0], [1], [-1],
    [maxMinor - 1], [maxMinor], [maxMinor + 1],
    [-maxMinor + 1], [-maxMinor], [-maxMinor - 1],
    [maxInt64], [minInt64],
    [maxMinor, maxMinor], [-maxMinor, -maxMinor],
    [maxMinor, -maxMinor, maxMinor],
    [maxMinor, maxMinor + 1], [-maxMinor, -maxMinor - 1],
    [maxMinor, maxMinor, maxMinor, maxMinor, maxMinor]
  ]
  let boundedRandom : List (List Int) :=
    (randoms 41 900).map fun seed =>
      let count := seed % 12 + 1
      (randoms seed count).map fun s =>
        let mag : Int := (draw s 47) % 100000000000001
        if s % 2 = 0 then mag else -mag
  let mixedRandom : List (List Int) :=
    (randoms 97 300).map fun seed =>
      let count := seed % 5 + 1
      (randoms seed count).map fun s =>
        let mag : Int := draw s 62
        if s % 2 = 0 then mag else -mag
  (edgeSingles ++ boundedRandom ++ mixedRandom).map fun xs =>
    let anyExceeds := xs.any exceedsMax
    let allFit := (prefixSums xs).all fitsInt64
    let sumText := if anyExceeds then "0" else toString xs.sum
    let listText := ",".intercalate (xs.map toString)
    s!"{listText}\t{if anyExceeds then 1 else 0}\t{sumText}\t{if allFit then 1 else 0}"

def main (args : List String) : IO Unit :=
  write args "bounds.tsv" rows
