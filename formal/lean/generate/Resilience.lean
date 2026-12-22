/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/resilience compares its figures with.
-/
import CashFlux.Resilience
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Resilience

/-- cash, income, cost, percent less income, bill, owed and rate of two cards in hundredths of a percent,
points; then spare, tenths (-1 when nothing is missing), left, debt, interest (-1 when the cash covers the bill),
more in a month, more in a year -/
def shocks : List String :=
  (randoms 83 1500).map fun s =>
    let cash := draw (next s) 40
    let income := draw (next (s + 1)) 36
    let cost := draw (next (s + 2)) 36
    let percent := next (s + 3) / 2 ^ 20 % 101
    let bill := draw (next (s + 4)) 42
    -- Nothing is owed on the cards of every tenth household.
    let owes := if next (s + 10) / 2 ^ 20 % 10 = 0 then 0 else 1
    let cards := [(owes * draw (next (s + 5)) 34, next (s + 6) / 2 ^ 20 % 4000), (owes * draw (next (s + 7)) 34, next (s + 8) / 2 ^ 20 % 4000)]
    let points := next (s + 9) / 2 ^ 20 % 31
    let over := spare income cost percent
    let lasts : Int := if over < 0 then tenths cash over.natAbs else -1
    let (left, debt) := pay cash bill
    let monthly := if debt = 0 then -1 else interest 10000 cards debt
    let (month, year) := dearer (cards.map Prod.fst).sum points
    let row : List Int := [(cash : Int), income, cost, percent, bill] ++ (cards.flatMap fun c => [(c.1 : Int), (c.2 : Int)])
      ++ [(points : Int), over, lasts, left, debt, monthly, month, year]
    "\t".intercalate (row.map toString)

def main (args : List String) : IO Unit := write args "shocks.tsv" shocks
