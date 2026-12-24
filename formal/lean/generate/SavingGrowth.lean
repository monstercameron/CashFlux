/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/money and internal/goalinterest compare their figures
with.
-/
import CashFlux.SavingGrowth
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.SavingGrowth

/-- number, divisor, which root; the root in units of 10^-30 -/
def roots : List String :=
  (randoms 61 1000).map fun seed =>
    let num := draw (next seed) 40
    let den := draw (next (seed + 1)) 40 + 1
    let n := next (seed + 2) / 2 ^ 20 % 12 + 1
    s!"{num}\t{den}\t{n}\t{root n (num * (10 ^ 30) ^ n / den)}"

/-- start, contribution, target, yield; months from now or -1 for never, balance, interest -/
def savings : List String :=
  (randoms 67 1500).map fun seed =>
    let start := draw (next seed) 32
    let contribution := if seed % 5 = 0 then 0 else draw (next (seed + 1)) 24 + 1
    let target := start + 1 + if seed % 3 = 0 then draw (next (seed + 2)) 34 else contribution * (seed / 7 % 200)
    let yield := if seed % 11 = 0 then 0 else next (seed + 3) / 2 ^ 20 % 1500
    let factor := monthly (10 ^ 30) (10000 + yield) 10000
    match search factor (10 ^ 30) contribution target 1201 0 (start + contribution) 0 with
    | some (month, balance, earned) => s!"{start}\t{contribution}\t{target}\t{yield}\t{month}\t{balance}\t{earned}"
    | none => s!"{start}\t{contribution}\t{target}\t{yield}\t-1\t0\t0"

def main (args : List String) : IO Unit := do
  write args "root.tsv" roots
  write args "goal-growth.tsv" savings
