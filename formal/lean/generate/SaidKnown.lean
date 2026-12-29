/-
SPDX-License-Identifier: MIT

Writes what internal/provisional compares the correction of a day with after its entries have changed.
-/
import CashFlux.SaidKnown
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.SaidKnown

def bit (b : Bool) : String := if b then "1" else "0"

def shown (rows : List Entry) : String :=
  " ".intercalate (rows.map fun e => s!"{e.id}:{e.day}:{e.amount}:{bit e.arrived}")

def amount (seed : Nat) : Int := if seed % 5 = 0 then (draw seed 34 : Nat) else -(draw seed 30 : Nat)

/-- stored above zero, opening, balance said for day 5, whether the ids are lost, entries by then as id:day:amount:from a
file, entries afterwards, then what was entered, how many are known, what comes on top, and the correction -/
def lines : List String :=
  (randoms 83 700).map fun seed => Id.run do
    let owed := seed / 2 ^ 21 % 3 == 0
    let lost := seed / 2 ^ 23 % 3 == 0
    let mut s := next seed
    let opening := amount s
    s := next s
    let stated := -(amount s)
    let mut rows : List Entry := []
    for id in [0 : seed / 2 ^ 25 % 6] do
      s := next s
      rows := rows ++ [⟨id, (s / 2 ^ 41 % 3 + 4 : Nat), amount s, s / 2 ^ 44 % 5 == 0⟩]
    let mut said := say 5 stated rows
    if lost then said := said.forgotten
    let mut now : List Entry := []
    for e in rows do
      s := next s
      let mut is := e
      match s / 2 ^ 41 % 6 with
      | 0 => continue
      | 1 => is := { e with amount := amount (next s) }
      | 2 => is := { e with day := (s / 2 ^ 45 % 3 + 4 : Nat) }
      | _ => pure ()
      if e.day < is.day && is.day == 5 then said := said.knowing e.id
      now := now ++ [is]
    for id in [0 : seed / 2 ^ 31 % 4] do
      s := next s
      now := now ++ [⟨10 + id, (s / 2 ^ 41 % 3 + 4 : Nat), amount s, s / 2 ^ 44 % 5 == 0⟩]
    return s!"{bit owed}\t{opening}\t{stated}\t{bit lost}\t{shown rows}\t{shown now}\t{said.entered}\t{said.known.length}\t{onTop now said}\t{SaidKnown.correction owed opening 0 now said}"

def main (args : List String) : IO Unit := write args "said-known.tsv" lines
