/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/allocate compares its split with.
-/
import CashFlux.AllocationShare
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.AllocationShare

def row (l : List Nat) : String := ",".intercalate (l.map toString)

/-- the amount, how much each place counts, the most it can take, what each gets, and what each gets
one after the other -/
def shares : List String :=
  (randoms 61 1500).map fun s =>
    let bits := if s % 3 = 0 then 5 else 40
    let places := (randoms (next s) (s / 16 % 6 + 1)).map fun a =>
      (if a % 5 = 0 then 0 else a / 8 % 101, if a % 7 = 0 then 0 else draw (next a) bits)
    let amount := draw (next (next s)) (bits + 1)
    let most := places.map Prod.snd
    s!"{amount}\t{row (places.map Prod.fst)}\t{row most}\t{row (share amount places)}\t{row (inOrder amount most)}"

def main (args : List String) : IO Unit := write args "allocate-share.tsv" shares
