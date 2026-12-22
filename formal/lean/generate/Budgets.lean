/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/budgeting compares its arithmetic with.
-/
import CashFlux.Budgets
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Budgets

def row (l : List Nat) : String := ",".intercalate (l.map toString)
def signed (l : List Int) : String := ",".intercalate (l.map toString)

/-- limit, hundredths of a percent, limit after the change -/
def adjustments : List String :=
  let small := ([1, 2, 3, 49, 50, 51, 99, 100, 101, 33333, 2 ^ 62] : List Int).flatMap fun a =>
    ([-9000, -5000, -3333, -50, -1, 1, 49, 50, 150, 3333, 10000, 50000] : List Int).map fun h => (a, h)
  let random := (randoms 11 2000).map fun s =>
    let h : Nat := draw (next s) 16 % 50000 + 1
    ((draw (next (next s)) 58 : Int) + 1, if s % 2 = 0 then (h : Int) else -((h % 9000 + 1 : Nat) : Int))
  (small ++ random).filterMap fun (a, h) =>
    let r := adjusted a h
    if fits r then some s!"{a}\t{h}\t{r}" else none

/-- Descending, so that the sources are already in the order in which they are asked. -/
def descending (l : List Nat) : List Nat := (l.toArray.qsort (· > ·)).toList

/-- amount needed, what pinned sources have, weights, caps, given by the pinned ones, given -/
def covers : List String :=
  (randoms 12 2000).map fun s =>
    let bits := if s % 3 = 0 then 5 else 40
    let weights := descending ((randoms (next s) (s / 16 % 6 + 1)).map fun w => draw w (if s % 2 = 0 then 2 else 30) + 1)
    let caps := (randoms (next (next s)) weights.length).map fun c => draw c bits
    let pins := (randoms (next (next (next s))) (s / 1024 % 3)).map fun c => draw c bits
    let need := draw (next (next (next (next s)))) bits + 1
    let first := pinned need pins
    let sources := (weights.zip caps).map fun (w, c) => { weight := w, cap := c, given := 0 : Source }
    let rest := rounds (sources.length + 1) (need - first.sum) sources
    s!"{need}\t{row pins}\t{row weights}\t{row caps}\t{row first}\t{row (rest.map Source.given)}"

/-- how many plans may be carried (0: no limit), plans, spending, what is left after each period -/
def carries : List String :=
  (randoms 13 2000).map fun s =>
    let count : Nat := s / 16 % 12 + 1
    let n : Nat := s / 1024 % 4
    let amounts (seed : Nat) := (randoms seed count).map fun a => (draw a 40 : Int)
    let periods := (amounts (next s)).zip (amounts (next (next s)))
    let after := (List.range count).map fun i => roll n 0 (periods.take (i + 1))
    s!"{n}\t{signed (periods.map Prod.fst)}\t{signed (periods.map Prod.snd)}\t{signed after}"

/-- amount, what each month of its cycle sets aside -/
def setAsides : List String :=
  let amounts := [0, 1, 2, 5, 6, 7, 100, 10001, 2 ^ 63 - 1] ++ (randoms 14 700).map fun s => draw s 62
  [3, 12].flatMap fun n => amounts.map fun a =>
    s!"{a}\t{row ((List.range n).map fun x => saved a 0 (x + 1) n - saved a 0 x n)}"

def main (args : List String) : IO Unit := do
  write args "adjust.tsv" adjustments
  write args "cover.tsv" covers
  write args "carry.tsv" carries
  write args "set-aside.tsv" setAsides
