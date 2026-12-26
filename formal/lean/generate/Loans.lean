/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/repay compares its own with.
-/
import CashFlux.Loans
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Amortize CashFlux.Loans

/-- A yearly rate in hundredths of a percent; a month's rate is a 120000th of it. -/
def rateOf (seed : Nat) : Nat :=
  if seed % 9 = 0 then 0 else next seed / 2 ^ 20 % (if seed % 5 = 0 then 9000 else 3000)

/-- payment; half of it, what 26 halves are more in a year, and that for each month -/
def weeks : List String :=
  ((List.range 200) ++ (randoms 71 1000).map (draw · 40)).map fun payment =>
    s!"{payment}\t{half payment}\t{moreAYear payment}\t{weeksExtra payment}"

/-- The $16,200 at 7.4% car-loan figures (April, May, June in order and June with May removed). -/
def fixedBooking : List (Nat × Nat × Nat) :=
  [(1620000, 740, 1), (1567990, 740, 1), (1515659, 740, 1), (1567990, 740, 2)]

/-- balance, rate, months; the interest that is booked with a payment -/
def booking : List String :=
  (fixedBooking.map fun (balance, rate, months) =>
    s!"{balance}\t{rate}\t{months}\t{since rate 120000 months balance}") ++
  (randoms 73 1500).map fun seed =>
    let balance := draw (next seed) 40
    let rate := rateOf (next (seed + 1))
    let months := if seed % 2 = 0 then 1 else next (seed + 2) / 2 ^ 20 % 25
    s!"{balance}\t{rate}\t{months}\t{since rate 120000 months balance}"

def main (args : List String) : IO Unit := do
  write args "loan-weeks.tsv" weeks
  write args "loan-interest.tsv" booking
