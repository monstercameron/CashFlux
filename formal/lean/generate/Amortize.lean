/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/payoff compares its schedules of one debt with.
-/
import CashFlux.Amortize
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Amortize

/-- Yearly rates are in hundredths of a percent, so a month's rate is `apr / 120000`. -/
def rateOf (seed : Nat) : Nat :=
  if seed % 9 = 0 then 0 else next seed / 2 ^ 20 % (if seed % 5 = 0 then 9000 else 3000)

/-- Months, interest, all payments and the last payment. -/
def summary (rows : List Row) : String :=
  s!"{rows.length}\t{(rows.map Row.interest).sum}\t{(rows.map Row.paid).sum}\t{(rows.getLast?.map Row.paid).getD 0}"

/-- balance, rate, term, extra; the level payment, and the summary -/
def terms : List String :=
  (randoms 61 1200).map fun seed =>
    let balance := draw (next seed) 34 + 1
    let rate := rateOf (next (seed + 1))
    let term := next (seed + 2) / 2 ^ 20 % (if seed % 3 = 0 then 480 else 72) + 1
    let payment := level rate 120000 term balance
    let extra := if seed % 2 = 0 then 0 else next (seed + 3) / 2 ^ 20 % (payment + 1)
    s!"{balance}\t{rate}\t{term}\t{extra}\t{payment}\t{summary (pay rate 120000 (payment + extra) true term balance)}"

/-- balance, rate, payment; the summary, with no months when the debt does not end within 1200 -/
def fixed : List String :=
  (randoms 67 1200).map fun seed =>
    let balance := draw (next seed) 34 + 1
    let rate := rateOf (next (seed + 1))
    let first := interest rate 120000 balance
    -- Close to the interest in one case of four, and otherwise a payment for some months or years.
    let payment := if seed % 4 = 0 then first + next (seed + 2) / 2 ^ 20 % 3 else first + balance / (next (seed + 3) / 2 ^ 20 % 90 + 1) + 1
    let rows := if payment ≤ first then [] else pay rate 120000 payment false 1200 balance
    let rows := if left rows balance = 0 then rows else []
    s!"{balance}\t{rate}\t{payment}\t{summary rows}"

def main (args : List String) : IO Unit := do
  write args "amortize-term.tsv" terms
  write args "amortize-payment.tsv" fixed
