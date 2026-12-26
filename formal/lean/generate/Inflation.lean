/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/inflation/model_test.go compares against.
Run with `lake env lean --run generate/Inflation.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.Inflation
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Inflation

/-- Percentages in hundredths of a percent, from -20.00% to +20.00%, with frequent 0%. -/
def bpsOf (seed : Nat) : Int :=
  if seed % 6 = 0 then 0 else ((next seed / 2 ^ 20 % 4001 : Nat) : Int) - 2000

/-- Edge cases covering zero/negative/positive amounts, whole years, sub-year horizons, zero rate,
inflation, and severe deflation. -/
def edgeInputs : List (Int × Int × Nat) := [
  (0, 300, 0),
  (0, 300, 12),
  (0, 300, 6),
  (0, -500, 17),
  (12345, 0, 0),
  (12345, 0, 6),
  (12345, 0, 480),
  (-12345, 0, 480),
  (12345, 300, 0),
  (-12345, -500, 0),
  (10000000, 300, 6),
  (-10000000, 300, 6),
  (10000000, 300, 12),
  (10000000, 300, 1),
  (10000000, 300, 11),
  (10000000, 300, 13),
  (10000000, -300, 6),
  (-10000000, -300, 6),
  (10000000, -300, 12),
  (3, 4400, 6),
  (-3, 4400, 6),
  (1, 300, 12),
  (-1, 300, 12),
  (1, -5000, 12),
  (7000, -5000, 601),
  (-7000, -5000, 601),
  (7, -9000, 217),
  (-7, -9000, 217),
  (100000000, 300, 2400),
  (100000000, 300, 2399),
  (100000000, 100000, 12),
  (100000000, 100000, 6)
]

/-- amount, inflation in basis points, months; what the amount is worth in today's money -/
def edgeRows : List String :=
  edgeInputs.map fun (amount, bps, months) =>
    let out := inTodayMonths (factor bps) bpBase amount months
    s!"{amount}\t{bps}\t{months}\t{out}"

/-- Whole-year random cases (0 to 59 years). -/
def wholeYearRows : List String :=
  (randoms 83 600).map fun s =>
    let size : Int := draw (next s) 40
    let amount := if s % 2 = 0 then size else -size
    let bps := bpsOf (next (s + 1))
    let years := next (s + 2) / 2 ^ 20 % 60
    let months := years * 12
    let out := inTodayMonths (factor bps) bpBase amount months
    s!"{amount}\t{bps}\t{months}\t{out}"

/-- Sub-year random cases (1 to 181 months, never a multiple of 12). -/
def subYearRows : List String :=
  (randoms 89 600).map fun s =>
    let size : Int := draw (next s) 38
    let amount := if s % 2 = 0 then size else -size
    let bps := bpsOf (next (s + 1))
    let raw := next (s + 2) / 2 ^ 20 % 180 + 1
    let months := if raw % 12 = 0 then raw + 1 else raw
    let out := inTodayMonths (factor bps) bpBase amount months
    s!"{amount}\t{bps}\t{months}\t{out}"

def main (args : List String) : IO Unit :=
  write args "inflation.tsv" (edgeRows ++ wholeYearRows ++ subYearRows)
