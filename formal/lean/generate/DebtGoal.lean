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

def main (args : List String) : IO Unit := do
  write args "debt-goal.tsv" rows
