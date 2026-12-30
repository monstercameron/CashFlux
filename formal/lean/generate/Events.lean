/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/kernel/events compares its arithmetic with.
Run with `lake env lean --run generate/Events.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.EventsRefunds
import CashFlux.Testing

open CashFlux.Events CashFlux.Testing

def bit (b : Bool) : String := if b then "1" else "0"

/-- The currencies of the cases, with what a minor unit is worth in cents: euros at 1.1, yen at 0.0067
(no decimals), dinars at 3.25 (three decimals) and francs without a rate. -/
def money : List (String × Option (Nat × Nat)) :=
  [("USD", some (1, 1)), ("EUR", some (11, 10)), ("JPY", some (67, 100)), ("KWD", some (13, 40)), ("CHF", none)]

/-- A household on one day. Day 0 is today. `other` are the transactions of a second event. -/
structure Case where
  planned : Int := 50000
  entries : List Entry
  links : List Link := []
  other : List Nat := []

/-- own:currency:numerator:divisor:day:taken:other event:transfer:left out:correction -/
def formatEntry (other : List Nat) (e : Entry) : String :=
  let (num, den) := e.rate.getD (0, 0)
  ":".intercalate [toString e.own, (money.getD e.currency ("", none)).1, toString num, toString den, toString e.day,
    bit e.taken, bit (other.contains e.id), bit e.transfer, bit e.leftOut, bit e.correction]

/-- planned, entries, links (purchase:refund:amount), then net, cost, spent, gained, incomplete, focusGained,
focusAmount, left, remaining, over, usedPct, transactions, counted, leftOut, later, and net and incomplete of
the other event -/
def formatRow (c : Case) : String :=
  let after := settled 0 c.entries c.links
  let others := settled 0 (retag c.other.contains c.entries) c.links
  let k := cost 0 after
  "\t".intercalate [toString c.planned,
    ",".intercalate (c.entries.map (formatEntry c.other)),
    ",".intercalate (c.links.map fun l => s!"{l.purchase}:{l.refund}:{l.amount}"),
    toString (net 0 after), toString k, toString (spent 0 after), toString (gained 0 after),
    bit (incomplete 0 after), bit (focusGained 0 after), toString (focusAmount 0 after),
    toString (left c.planned k), toString (remaining c.planned k), toString (over c.planned k),
    toString (usedPct c.planned k), toString (tagged after), toString (countedNow 0 after),
    toString (leftOutNow 0 after), toString (later 0 after),
    toString (net 0 others), bit (incomplete 0 others)]

/-- An entry of the event, of today and in dollars unless said otherwise. -/
def entry (id : Nat) (own : Int) (cur : Nat := 0) (day : Int := 0) (taken : Bool := true) (transfer : Bool := false)
    (leftOut : Bool := false) (correction : Bool := false) : Entry :=
  ⟨id, own, cur, (money.getD cur ("", none)).2, day, taken, transfer, leftOut, correction⟩

/-- Every way in which one entry can count or not, on the days around today. -/
def oneEntry : List Case := Id.run do
  let both := [false, true]
  let mut out := #[]
  for taken in both do for transfer in both do for leftOut in both do for correction in both do
    for day in [(-1 : Int), 0, 1] do
      out := out.push { entries := [entry 0 (-1000), entry 1 (-2500) 0 day taken transfer leftOut correction] }
  return out.toList

/-- One purchase with money back. -/
def refundCases : List Case :=
  [ -- $100.00 with $30.00 back: only the purchase tagged, both, only the refund, neither
    { entries := [entry 0 (-10000), entry 1 3000 (taken := false)], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 3000], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) (taken := false), entry 1 3000], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) (taken := false), entry 1 3000 (taken := false)], links := [⟨0, 1, 0⟩] }
    -- the refund comes tomorrow, then today
  , { entries := [entry 0 (-10000) 0 (-3), entry 1 3000 0 1 false], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 0 (-4), entry 1 3000 0 0 false], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 0 1, entry 1 3000], links := [⟨0, 1, 0⟩] }
    -- one side is left out of reports, or only corrects a balance
  , { entries := [entry 0 (-10000), entry 1 3000 0 0 false false true], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 0 0 true false true, entry 1 3000], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 3000 0 0 false false false true], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 0 0 true false false true, entry 1 3000], links := [⟨0, 1, 0⟩] }
    -- $130.00 back: the purchase alone, and both
  , { entries := [entry 0 (-10000), entry 1 13000 (taken := false)], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 13000], links := [⟨0, 1, 0⟩] }
    -- two refunds of $60.00: both are here, only the second is, only the first is
  , { entries := [entry 0 (-10000), entry 1 6000 (taken := false), entry 2 6000], links := [⟨0, 1, 0⟩, ⟨0, 2, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 6000 0 1 false, entry 2 6000 (taken := false)], links := [⟨0, 1, 0⟩, ⟨0, 2, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 6000 (taken := false), entry 2 6000 0 1 false], links := [⟨0, 1, 0⟩, ⟨0, 2, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 6000 0 1, entry 2 6000], links := [⟨0, 1, 0⟩, ⟨0, 2, 0⟩] }
    -- an amount that a person typed: smaller than the refund, larger than it, larger than the purchase
  , { entries := [entry 0 (-10000), entry 1 3000 (taken := false)], links := [⟨0, 1, 1200⟩] }
  , { entries := [entry 0 (-10000), entry 1 3000], links := [⟨0, 1, 1200⟩] }
  , { entries := [entry 0 (-10000), entry 1 3000 (taken := false)], links := [⟨0, 1, 9000⟩] }
  , { entries := [entry 0 (-10000), entry 1 13000], links := [⟨0, 1, 12000⟩] }
    -- rounded once, after the refund: €6.68 is $7.35, while $11.04 less $3.70 is $7.34
  , { entries := [entry 0 (-1004) 1, entry 1 336 1 0 false], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-1004) 1, entry 1 336 1], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-1001) 1, entry 1 334 1 0 false], links := [⟨0, 1, 0⟩] }
    -- yen and dinars
  , { entries := [entry 0 (-1550) 2, entry 1 775 2 0 false], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-12345) 3, entry 1 2346 3 0 false], links := [⟨0, 1, 0⟩] }
    -- no exchange rate: some of it back, all of it back, and more than all of it
  , { entries := [entry 0 (-10000) 4, entry 1 3000 4], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 4, entry 1 10000 4], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 4, entry 1 13000 4 0 false], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000) 4, entry 1 13000 4], links := [⟨0, 1, 0⟩] }
    -- $100.00 with €30.00 back: two currencies are never set off
  , { entries := [entry 0 (-10000), entry 1 3000 1 0 false], links := [⟨0, 1, 0⟩] }
  , { entries := [entry 0 (-10000), entry 1 3000 1], links := [⟨0, 1, 0⟩] }
    -- one purchase in two events, and the refund in the other one
  , { entries := [entry 0 (-10000), entry 1 3000 (taken := false)], links := [⟨0, 1, 0⟩], other := [0, 1] }
  , { entries := [entry 0 (-10000), entry 1 13000 (taken := false)], links := [⟨0, 1, 0⟩], other := [1] }
  , { entries := [entry 0 (-10000), entry 1 13000 (taken := false)], links := [⟨0, 1, 0⟩], other := [0, 1] }
  ]

/-- The plan, and what is at the edge of it. -/
def planCases : List Case :=
  [ { planned := 0, entries := [] }
  , { planned := 5000, entries := [] }
  , { planned := 5000, entries := [entry 0 (-1000), entry 1 (-2000)] }
  , { planned := 3001, entries := [entry 0 (-1000), entry 1 (-2000)] }
  , { planned := 3000, entries := [entry 0 (-1000), entry 1 (-2000)] }
  , { planned := 2000, entries := [entry 0 (-1000), entry 1 (-2000)] }
  , { planned := 0, entries := [entry 0 (-3000)] }
  , { planned := 0, entries := [entry 0 3000] }
  , { planned := 1000, entries := [entry 0 (-1000), entry 1 (-2000), entry 2 9000] }
  , { planned := 5000, entries := [entry 0 (-1000), entry 1 1000] }
  , { planned := 5000, entries := [entry 0 (-1000), entry 1 (-5000) 4] }
  , { planned := 5000, entries := [entry 0 (-1000), entry 1 0 4] }
  , { planned := 1, entries := [entry 0 (-30000000)] }
  ]

/-- Up to eight entries of one or two currencies, three of four times with a link for what came in. -/
def randomCases : List Case :=
  (randoms 73 400).map fun seed =>
    let bits := if seed % 3 = 0 then 10 else 30
    let count := seed / 16 % 8 + 1
    let main := seed / 1024 % 5
    let draws := (randoms (next (next seed)) count).zipIdx
    let entries := draws.map fun (s, i) =>
      let size : Int := (draw (next s) bits : Int)
      entry i (if s % 5 < 2 then size else -size) (if s / 5 % 5 = 0 then s / 25 % 5 else main)
        ((s / 128 % 8 : Nat) - 5 : Int) (s / 1024 % 4 ≠ 0) (s / 4096 % 9 = 0) (s / 65536 % 8 = 0) (s / 524288 % 10 = 0)
    let links := draws.filterMap fun (s, i) =>
      let e := entries.getD i (entry i 0)
      let buys := entries.filter fun p => decide (p.own < 0) && !p.transfer && p.currency == e.currency
      if 0 < e.own && !e.transfer && s / 2 ^ 24 % 4 ≠ 0 && !buys.isEmpty then
        let p := buys.getD (s / 2 ^ 28 % buys.length) e
        some ⟨p.id, i, if s / 2 ^ 32 % 4 = 0 then (draw (next (next s)) bits : Int) else 0⟩
      else none
    { planned := if seed % 7 = 0 then 0 else (draw (next seed) bits : Int), entries, links
      other := draws.filterMap fun (s, i) => if s / 2 ^ 36 % 3 = 0 then some i else none }

def main (args : List String) : IO Unit :=
  write args "events.tsv" ((planCases ++ oneEntry ++ refundCases ++ randomCases).map formatRow)
