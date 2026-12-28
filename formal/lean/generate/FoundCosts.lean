/-
SPDX-License-Identifier: MIT

Writes payments of one payee, and what each comes to when it is entered as a regular one.
Go: internal/recurdiscover/found_costs_model_test.go.

A line: the amounts with spaces between them, the oldest first; the kind (fixed, banded, stepped, or none), the usual,
the lowest and the highest amount, how far a payment usually is from the usual one; and the price before a change, the
price since then and how many payments came before it, or three times 0 without a change.
-/
import CashFlux.FoundCosts
import CashFlux.Testing

open CashFlux.Testing CashFlux.FoundCosts

def kindText : Kind → String
  | .fixed => "fixed"
  | .banded => "banded"
  | .stepped => "stepped"

def line (l : List Nat) : String :=
  let cells := match cost l with
    | none => ["none", "0", "0", "0", "0"]
    | some c => [kindText c.kind, toString c.typical, toString c.low, toString c.high, toString c.tolerance]
  let moved := match change l with
    | none => [0, 0, 0]
    | some (before, after) => [median before, median after, before.length]
  "\t".intercalate (" ".intercalate (l.map toString) :: cells ++ moved.map toString)

def chosen : List (List Nat) :=
  [ [], [1599], [1599, 1599], [1599, 1599, 1599], [1000, 2000], [1000, 3001], [1, 2, 3],
    -- A new price that came once, twice, and one that went back.
    [1599, 1599, 1599, 1799], [1599, 1599, 1799, 1799], [1599, 1799, 1799, 1799], [1599, 1599, 1799, 1799, 1599, 1599],
    -- Exactly 6 % and a little more, from both sides.
    [100, 100, 94, 94], [1000, 1000, 939, 939], [94, 94, 100, 100], [9399, 9399, 10000, 10000], [9400, 9400, 10000, 10000],
    -- Two prices after each other, and one that creeps up.
    [1000, 1000, 1100, 1100, 1210, 1210], [1000, 1050, 1100, 1150, 1200], [1000, 1059, 1100, 1160],
    -- The change of a price with small differences in both parts, also with an even number of payments.
    [1000, 1010, 1500, 1521, 1530, 1495], [1000, 1011, 1020, 1501, 1520],
    -- One odd payment, and so far apart that there is no usual amount. Exactly half is not too far.
    [1000, 1000, 9000, 1000, 1000], [1000, 500, 1500], [1000, 499, 1501], [100, 9000, 300, 7000, 20], [2, 1, 3], [3, 1, 5] ]

def main (args : List String) : IO Unit := do
  let r := ((randoms 122806 6000).map (· / 2 ^ 20)).toArray
  let drawn := (List.range 480).map fun i =>
    let at' := fun k => r[i * 12 + k]!
    let base := 1 + at' 0 % (10 ^ (1 + at' 1 % 5))
    let later := match at' 2 % 5 with
      | 0 => base
      | 1 => base + base * (at' 2 / 5 % 30) / 100
      | 2 => base - base * (at' 2 / 5 % 30) / 100
      | 3 => base + base * 6 / 94
      | _ => base * (1 + at' 2 / 5 % 3)
    let wide := [0, 0, 1, 5, 12, 60, 200, 200][at' 3 % 8]!
    let count := 2 + at' 1 / 5 % 8
    let cut := at' 3 / 8 % 9
    (List.range count).map fun k =>
      let price := if k < cut then base else later
      max 1 (price - price * wide / 200 + if wide == 0 then 0 else at' (4 + k) % (price * wide / 100 + 1))
  write args "found-costs.tsv" ((chosen ++ drawn).map line)
