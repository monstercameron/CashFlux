/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/aicost compares its costs with.
-/
import CashFlux.AssistantCost
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- price in, price out, tokens in, tokens out, cost, cents -/
def costs : List String :=
  let small := [0, 1, 75, 9999999].flatMap fun p => [0, 1, 2, 133334].flatMap fun n => [(p, 600, n, 0), (p, 4500, n, 2000)]
  let random := (randoms 5 600).map fun seed =>
    let one := next seed
    let two := next one
    let three := next two
    (draw seed 18, draw one 18, draw two 20, draw three 14)
  (small ++ random).map fun (pi, po, i, o) =>
    let c := AssistantCost.cost pi po i o
    s!"{pi}\t{po}\t{i}\t{o}\t{c}\t{AssistantCost.cents c}"

/-- limit, booked, open, at most, left in cents, allowed -/
def limits : List String :=
  let steps := [0, 1, 9999999, 10000000, 10000001, 50000000]
  let small := [1, 10000000, 50000000].flatMap fun l => steps.flatMap fun b => steps.flatMap fun o => steps.map fun a => (l, b, o, a)
  let random := (randoms 29 400).map fun seed =>
    let one := next seed
    let two := next one
    let three := next two
    (draw seed 34 + 1, draw one 33, draw two 32, draw three 32)
  (small ++ random).map fun (l, b, o, a) =>
    s!"{l}\t{b}\t{o}\t{a}\t{AssistantCost.left l b o}\t{if AssistantCost.allowed l b o a then 1 else 0}"

def main (args : List String) : IO Unit := do
  write args "ai-cost.tsv" costs
  write args "ai-limit.tsv" limits
