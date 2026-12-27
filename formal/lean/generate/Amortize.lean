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

/-- balance, rate, term, payment, extra, and two later rates with the payments they begin with; then the
summary, with no months when the debt does not end within 1200. A loan has a term or a payment, the other
one is 0. -/
def later : List String :=
  (randoms 73 1300).map fun seed =>
    let balance := draw (next seed) 30 + 1
    let rate := rateOf (next (seed + 1))
    let first := next (seed + 2) / 2 ^ 20 % 40 + 2
    let second := first + next (seed + 3) / 2 ^ 20 % 60 + 1
    let rate1 := rateOf (next (seed + 4))
    let rate2 := rateOf (next (seed + 5))
    let changes (k : Nat) : Option Nat := if k = first then some rate1 else if k = second then some rate2 else none
    let withTerm := seed % 2 = 0
    let term := if withTerm then next (seed + 6) / 2 ^ 20 % 200 + 1 else 0
    let payment := if withTerm then 0 else balance / (next (seed + 7) / 2 ^ 20 % 150 + 1) + 1
    let regular := if withTerm then level rate 120000 term balance else payment
    let extra := if seed % 3 = 0 then next (seed + 8) / 2 ^ 20 % (regular + 1) else 0
    let rows := payLater 120000 extra withTerm changes (if withTerm then term else 1200) 1 rate (regular + extra) balance
    let rows := if left rows balance = 0 then rows else []
    s!"{balance}\t{rate}\t{term}\t{payment}\t{extra}\t{first}\t{rate1}\t{second}\t{rate2}\t{summary rows}"

def main (args : List String) : IO Unit := do
  write args "amortize-term.tsv" terms
  write args "amortize-payment.tsv" fixed
  write args "amortize-later.tsv" later
