/-
SPDX-License-Identifier: MIT

Writes test numbers for `Gone.stands`: the limit, what was spent, paid by transfer and put aside, and then all
that is gone, what is left and whether it is over. And for `Gone.gone`: a yearly bill, the month in which it is
due, how many months are over, what else each of twelve months spent, and then what is gone of each.
Go: internal/budgeting/stands_test.go.
-/
import CashFlux.Gone
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Gone

def tabs (values : List Int) : String := "\t".intercalate (values.map toString)

def standing (limit spent paid aside : Nat) : String :=
  let p : Period := ⟨limit, spent, paid, aside⟩
  tabs [limit, spent, paid, aside, (stands p).spent, left (stands p), if over p then 1 else 0]

def year (bill due over : Nat) (others : List Nat) : String :=
  let other := fun k => (others.getD k 0 : Int)
  tabs ([(bill : Int), (due : Int), (over : Int)] ++ others.map Int.ofNat ++ (List.range 12).map (gone bill due over other))

def standings : List String :=
  [standing 10000 5000 0 10000, standing 100000 25000 70000 0, standing 100000 25000 75000 0, standing 0 0 0 1,
   standing 10000 10000 0 0, standing 10000 9999 1 1, standing 10000 0 0 0] ++
  (randoms 77 300).map fun s => standing (draw s 18) (draw (next s) 17) (draw (next (s + 1)) 16) (draw (next (s + 2)) 16)

def years : List String :=
  [year 120000 4 12 (List.replicate 12 0), year 100001 0 5 (List.replicate 12 7), year 100001 11 0 (List.replicate 12 7)] ++
  (randoms 78 60).map fun s =>
    year (100000 + draw s 20) (next s / 64 % 12) (next (s + 1) / 64 % 13) ((List.range 12).map fun k => draw (next (s + 31 * k + 2)) 15)

def main (args : List String) : IO Unit := do
  write args "gone.tsv" standings
  write args "gone-year.tsv" years
