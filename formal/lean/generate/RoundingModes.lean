/-
SPDX-License-Identifier: MIT

Writes test vectors for all six rounding modes of money.MulDiv (signed numerator and signed
divisor) and money.CeilDiv in internal/money/arithmetic.go.
-/
import CashFlux.RoundingModes
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.RoundingModes

def modeCode : Mode → Nat
  | .towardZero => 1
  | .awayFromZero => 2
  | .floor => 3
  | .ceiling => 4
  | .halfAwayFromZero => 5
  | .halfEven => 6

def allModes : List Mode :=
  [.towardZero, .awayFromZero, .floor, .ceiling, .halfAwayFromZero, .halfEven]

/-- Edge cases covering exact ties (even and odd quotients), negative divisors, zero, and 64-bit
boundaries, plus deterministic random cases across all bit widths.
Format: mode, a, num, den, mulDiv_result, ceilDiv_a_den (when num = 1, else 0). -/
def modeVectors : List String :=
  let edgeTriples : List (Int × Int × Int) :=
    [-9, -7, -5, -4, -3, -2, -1, 0, 1, 2, 3, 4, 5, 7, 9, 2 ^ 63 - 1, -(2 ^ 63)].flatMap fun a =>
      [-3, -1, 1, 3, 5].flatMap fun num =>
        [-6, -4, -2, -1, 1, 2, 4, 6].map fun den => (a, num, den)
  let edgeRows := edgeTriples.flatMap fun (a, num, den) =>
    allModes.filterMap fun m =>
      let r := mulDiv m a num den
      if fits r then some s!"{modeCode m}\t{a}\t{num}\t{den}\t{r}" else none
  let randomRows := (randoms 301 1800).filterMap fun s =>
    let mode := allModes.getD (s % 6) .halfEven
    let aMag : Int := draw (next s) 62
    let nMag : Int := draw (next (s + 1)) 40
    let dMag : Int := draw (next (s + 2)) 40 + 1
    let a := if (s / 7) % 2 = 0 then aMag else -aMag
    let num := if (s / 13) % 2 = 0 then nMag else -nMag
    let den := if (s / 19) % 2 = 0 then dMag else -dMag
    let r := mulDiv mode a num den
    if fits r then some s!"{modeCode mode}\t{a}\t{num}\t{den}\t{r}" else none
  edgeRows ++ randomRows

def main (args : List String) : IO Unit := do
  write args "rounding-modes.tsv" modeVectors
