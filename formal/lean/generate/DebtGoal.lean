/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/goalplan compares a goal that pays off a debt with.
-/
import CashFlux.DebtGoal
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.DebtGoal

/-- target, the debt it began with, owed now, what was paid off; needs, what others pay, what it still
asks for; yearly APR in hundredths of a percent, target months, exact monthly debt ask, a test
payment, and months to reach (or -1 when never reached within 1201 months) -/
def rows : List String :=
  (randoms 83 1500).map fun seed =>
    let target := draw (next seed) 30
    let base := if seed % 3 = 0 then target else target + draw (next (seed + 1)) 28
    let owed := draw (next (seed + 2)) 31
    let needs := lacks target base owed
    let others := draw (next (seed + 3)) 29
    let apr := if seed % 6 = 0 then 0 else next (seed + 4) / 2 ^ 20 % 3600 + 1
    let more := next (seed + 5) / 2 ^ 20 % 90
    let half : Int → Int → Int := fun low high => low + (high - low) / 2
    let ask := debtAsk apr 120000 half owed needs more
    let tryPay : Int := if seed % 4 = 0 then ask / 2 else if seed % 4 = 1 then max (ask - 1) 0 else ask
    let reach := match debtMonths apr 120000 tryPay (debtFloor owed needs) (debtStart owed needs) 1201 with
      | some m => s!"{m}"
      | none => "-1"
    s!"{target}\t{base}\t{owed}\t{paid target base owed}\t{needs}\t{others}\t{asks needs others}\t{apr}\t{more + 1}\t{ask}\t{tryPay}\t{reach}"

/-- owed now and what is missing; yearly rate, a month and the rate from it on, another month and rate;
target months, the exact ask, a test payment, and months to reach, or -1 when not within 1201 -/
def laterRows : List String :=
  (randoms 89 1200).map fun seed =>
    let owed := draw (next seed) 30 + 1
    let missing := if seed % 3 = 0 then owed else owed / (next (seed + 1) / 2 ^ 20 % 5 + 1) + 1
    let missing := min missing owed
    let apr := if seed % 5 = 0 then 0 else next (seed + 2) / 2 ^ 20 % 3000
    let one := next (seed + 3) / 2 ^ 20 % 30 + 1
    let two := one + next (seed + 4) / 2 ^ 20 % 40 + 1
    let apr1 := if seed % 7 = 0 then 0 else next (seed + 5) / 2 ^ 20 % 3000
    let apr2 := next (seed + 6) / 2 ^ 20 % 3000
    let rate (m : Nat) : Nat := if two ≤ m then apr2 else if one ≤ m then apr1 else apr
    let more := next (seed + 7) / 2 ^ 20 % 90
    let half : Int → Int → Int := fun low high => low + (high - low) / 2
    let ask := debtAskBy rate 120000 half owed missing more
    let tryPay : Int := if seed % 4 = 0 then ask / 2 else if seed % 4 = 1 then max (ask - 1) 0 else ask
    let reach := match debtMonthsBy rate 120000 tryPay (debtFloor owed missing) 1201 0 (debtStart owed missing) with
      | some m => s!"{m}"
      | none => "-1"
    s!"{owed}\t{missing}\t{apr}\t{one}\t{apr1}\t{two}\t{apr2}\t{more + 1}\t{ask}\t{tryPay}\t{reach}"

/-- owed now on a card, what was paid on it this month, what was entered as interest or -1; yearly rate in hundredths of a
percent; what the bank still charges this month, and what the payment of the next month is charged -/
def bankRows : List String :=
  (randoms 97 1000).map fun seed =>
    let owed : Int := draw (next seed) 32 + 1
    let paid : Int := if seed % 3 = 0 then 0 else draw (next (seed + 1)) 28
    let entered : Option Int := if seed % 4 = 0 then some (draw (next (seed + 2)) 20 + 1) else none
    let apr := if seed % 7 = 0 then 0 else next (seed + 3) / 2 ^ 20 % 3600 + 1
    s!"{owed}\t{paid}\t{entered.getD (-1)}\t{apr}\t{expected apr 120000 owed paid entered}\t{nextCharge apr 120000 owed paid entered}"

def main (args : List String) : IO Unit := do
  write args "debt-goal.tsv" rows
  write args "debt-goal-later.tsv" laterRows
  write args "bank-charge.tsv" bankRows
