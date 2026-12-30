/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/home-ahead.tsv for CashFlux.HomeAhead: what a checking account opened with, its
payments as `state:due:paid on:amount` (0 open, 1 marked as paid, 2 matched to a transaction, 3 only entered),
and the cash today and in 30, 60 and 90 days. Go test: internal/kernel/dashboard/ahead_model_test.go
(TestTheCashAheadMatchesTheProvedModel).
-/
import CashFlux.HomeAhead
import CashFlux.Testing

open CashFlux.Testing CashFlux.HomeAhead

private structure Spec where
  state : Nat
  due : Int
  on : Int
  amount : Int

private def Spec.payment (s : Spec) : Payment :=
  ⟨match s.state with | 0 => .openDue s.due | 1 => .marked | 2 => .matched s.on | _ => .entered s.on, s.amount⟩

private def row (opening : Int) (specs : List Spec) : String :=
  let all := specs.map Spec.payment
  let list := if specs.isEmpty then "-" else
    ",".intercalate (specs.map fun s => s!"{s.state}:{s.due}:{s.on}:{s.amount}")
  "\t".intercalate ([toString opening, list, toString (today opening all)]
    ++ ([30, 60, 90] : List Int).map fun d => toString (ahead opening d all))

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

def main (args : List String) : IO Unit := do
  let fixed := [
    row 100000 [], row 100000 [⟨0, 7, 0, -3000⟩], row 100000 [⟨1, 7, 0, -3000⟩], row 100000 [⟨2, 7, -1, -3000⟩],
    row 100000 [⟨2, 7, 3, -3000⟩],                                   -- the payment is entered for a day to come
    row 100000 [⟨0, 30, 0, -1⟩, ⟨0, 31, 0, -20⟩, ⟨0, 60, 0, -300⟩, ⟨0, 61, 0, -4000⟩, ⟨0, 90, 0, -50000⟩, ⟨0, 91, 0, -600000⟩],
    row 100000 [⟨0, -9, 0, -3000⟩], row 100000 [⟨0, -9, 0, 3000⟩],     -- a late bill counts today, late income not
    row 100000 [⟨0, 0, 0, -3000⟩, ⟨0, 0, 0, 7000⟩],
    row (-5000) [⟨0, 3, 0, -3000⟩, ⟨0, 33, 0, 90000⟩],
    row 100000 [⟨3, 0, 40, 5000⟩, ⟨3, 0, -2, -700⟩]]
  let random := (randoms 1691 60).map fun s =>
    row ((pick s 1 % 900000 : Nat) - 100000) ((List.range (pick s 2 % 7)).map fun i =>
      let k := 10 + 10 * i
      let amount : Int := (pick s k % 80000 : Nat) + 1
      let due : Int := (pick s (k + 1) % 110 : Nat)
      -- somebody pays up to four days before or after the due date
      let on := due + (pick s (k + 2) % 9 : Nat) - 4
      let state := pick s (k + 3) % 4
      ⟨state, due, if state = 3 then (pick s (k + 4) % 130 : Nat) - 20 else on, if pick s (k + 5) % 3 == 0 then amount else -amount⟩)
  write args "home-ahead.tsv" (fixed ++ random)
