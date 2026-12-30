/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/goals compares its arithmetic with.
-/
import CashFlux.Goals
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Goals

def row (l : List Nat) : String := ",".intercalate (l.map toString)

/-- what a purchase costs, what is in each place, what each place gives -/
def spending : List String :=
  (randoms 31 1500).map fun s =>
    let bits := if s % 3 = 0 then 4 else 40
    let places := (randoms (next s) (s / 16 % 5 + 1)).map fun a => draw a bits + 1
    let want := draw (next (next s)) (bits + 2) + 1
    s!"{want}\t{row places}\t{row (takes want places)}"

/-- what came back, what the purchase took in each place, what each place gets -/
def refunds : List String :=
  (randoms 83 1500).map fun s =>
    let bits := if s % 3 = 0 then 4 else 40
    let took := (randoms (next s) (s / 16 % 5 + 1)).map fun a => draw a bits + 1
    let came := draw (next (next s)) (bits + 1) + 1
    s!"{came}\t{row took}\t{row (refunded came took)}"

/-- target, what it has, what of that was set aside this month, months left, the part, what is still
asked for -/
def parts : List String :=
  (randoms 47 1500).map fun s =>
    let bits := if s % 3 = 0 then 5 else 40
    let target := draw s bits + 1
    let now := draw (next s) bits
    let aside := if s % 4 = 0 then 0 else draw (next (next s)) bits % (now + 1)
    let months := s / 16 % (if s % 5 = 0 then 400 else 14) + 1
    s!"{target}\t{now}\t{aside}\t{months}\t{part (target - (now - aside)) months}\t{needs target now aside months}"

def main (args : List String) : IO Unit := do
  write args "fund-spending.tsv" spending
  write args "fund-refund.tsv" refunds
  write args "goal-parts.tsv" parts
