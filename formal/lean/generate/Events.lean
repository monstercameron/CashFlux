/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/kernel/events compares its arithmetic with.
Run with `lake env lean --run generate/Events.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.Events
import CashFlux.Testing

open CashFlux.Events CashFlux.Testing

def bit (b : Bool) : String := if b then "1" else "0"

def formatEntry (e : Entry) : String :=
  s!"{e.amount}:{bit e.taken}:{bit e.transfer}:{bit e.knownRate}"

/-- planned, comma-separated entries (amount:taken:transfer:knownRate), net, cost, spent, gained,
incomplete, focusGained, focusAmount, left, remaining, over, usedPct -/
def formatRow (planned : Int) (entries : List Entry) : String :=
  let n := net entries
  let c := cost entries
  let s := spent entries
  let g := gained entries
  let inc := incomplete entries
  let fg := focusGained entries
  let fa := focusAmount entries
  let l := left planned c
  let rem := remaining planned c
  let ov := over planned c
  let u := usedPct planned c
  let listText := ",".intercalate (entries.map formatEntry)
  s!"{planned}\t{listText}\t{n}\t{c}\t{s}\t{g}\t{bit inc}\t{bit fg}\t{fa}\t{l}\t{rem}\t{ov}\t{u}"

def edgeCases : List (Int × List Entry) :=
  [ (0, [])
  , (5000, [])
  , (5000, [Entry.mk (-1000) true false true, Entry.mk (-2000) true false true])
  , (3001, [Entry.mk (-1000) true false true, Entry.mk (-2000) true false true])
  , (3000, [Entry.mk (-1000) true false true, Entry.mk (-2000) true false true])
  , (2000, [Entry.mk (-1000) true false true, Entry.mk (-2000) true false true])
  , (0, [Entry.mk (-3000) true false true])
  , (0, [Entry.mk 3000 true false true])
  , (1000, [Entry.mk (-1000) true false true, Entry.mk (-2000) true false true, Entry.mk 9000 true false true])
  , (5000, [Entry.mk (-1000) true false true, Entry.mk 1000 true false true])
  , (5000, [Entry.mk (-1000) true false true, Entry.mk (-500) true true true, Entry.mk (-700) false false true])
  , (5000, [Entry.mk (-1000) true false true, Entry.mk (-5000) true false false])
  , (5000, [Entry.mk (-1000) true false true, Entry.mk 0 true false false])
  , (5000, [Entry.mk (-1000) true false true, Entry.mk (-5000) true true false, Entry.mk (-5000) false false false])
  , (1, [Entry.mk (-30000000) true false true])
  ]

def randomCases : List (Int × List Entry) :=
  (randoms 73 400).map fun seed =>
    let bits := if seed % 3 = 0 then 10 else 30
    let planned : Int := if seed % 7 = 0 then 0 else (draw (next seed) bits : Int)
    let count : Nat := seed / 16 % 8 + 1
    let entries : List Entry := (randoms (next (next seed)) count).map fun s =>
      let mag : Int := (draw (next s) bits : Int)
      let amount : Int := if s % 4 = 0 then mag else -mag
      let taken : Bool := decide (s / 4 % 5 ≠ 0)
      let transfer : Bool := decide (s / 32 % 6 = 0)
      let knownRate : Bool := decide (s / 256 % 5 ≠ 0)
      Entry.mk amount taken transfer knownRate
    (planned, entries)

def rows : List String :=
  (edgeCases ++ randomCases).map fun (planned, entries) => formatRow planned entries

def main (args : List String) : IO Unit :=
  write args "events.tsv" rows
