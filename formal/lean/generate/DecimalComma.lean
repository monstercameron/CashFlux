/-
SPDX-License-Identifier: MIT

Writes the numbers that internal/money/comma_model_test.go compares money.PointDecimals with.
-/
import CashFlux.DecimalComma
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.DecimalComma

def digit (seed : Nat) : Char := Char.ofNat (48 + next seed / 2 ^ 20 % 10)

def digits (seed count : Nat) : List Char := (List.range count).map fun i => digit (seed + 97 * i)

/-- Points and commas anywhere between the first and the last digit. -/
def noise (seed : Nat) : List Char :=
  digit seed :: ((List.range (next seed / 2 ^ 30 % 9)).map fun i =>
    let n := next (seed + 131 * i + 1) / 2 ^ 24 % 14
    if n = 10 || n = 11 then ',' else if n ≥ 12 then '.' else Char.ofNat (48 + n)) ++ [digit (seed + 5)]

/-- Up to three groups with one sign between them and up to five digits after the other. -/
def grouped (seed : Nat) : List Char :=
  let sep := if seed % 2 = 0 then '.' else ','
  let mark := if seed / 2 % 4 = 0 then sep else if sep = '.' then ',' else '.'
  let groups := (List.range (next seed / 2 ^ 30 % 3)).flatMap fun i => sep :: digits (seed + 1000 * (i + 1)) 3
  digits seed (next (seed + 1) / 2 ^ 30 % 4 + 1) ++ groups ++ mark :: digits (seed + 7) (next (seed + 2) / 2 ^ 30 % 5 + 1)

def row (cs : List Char) (decimals : Nat) : String :=
  s!"{String.ofList cs}\t{decimals}\t{(pointDecimals cs decimals).elim "" String.ofList}"

def main (args : List String) : IO Unit := write args "decimal-comma.tsv"
  (((randoms 805 700).map noise ++ (randoms 806 1000).map grouped).flatMap fun cs => [row cs 2, row cs 8])
