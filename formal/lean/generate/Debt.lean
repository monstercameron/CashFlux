/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/payoff compares its plans with when something was paid ahead.
-/
import CashFlux.Debt
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.PayoffPlan CashFlux.Debt

/-- avalanche, extra, and three times balance, rate, minimum and what was paid ahead; then the months, the
interest and all payments. No months means that it never ends. -/
def plans : List String :=
  (randoms 83 1000).map fun seed =>
    let avalanche := seed / 2 ^ 20 % 2 = 0
    let part (i k : Nat) := next (seed + 10 * i + k) / 2 ^ 20
    let debts : List Debt := (List.range 3).map fun i =>
      let balance := draw (next (seed + 10 * i)) 26 + 1
      ⟨i, balance, if part i 1 % 6 = 0 then 0 else part i 2 % 3000, balance / (part i 3 % 60 + 10) + part i 4 % 50⟩
    let extra := if seed % 3 = 0 then 0 else owed debts / (part 5 1 % 90 + 10)
    let minimum (i : Nat) := ((debts.find? (·.id = i)).map Debt.minimum).getD 0
    -- Nothing, a part of the minimum, or more than the minimum.
    let ahead (i : Nat) := match part i 6 % 4 with
      | 0 => 0
      | 1 => minimum i / 2
      | 2 => minimum i
      | _ => minimum i + part i 7 % (extra + 100)
    let budget := extra + (debts.map Debt.minimum).sum
    let out := runAhead avalanche 120000 budget ahead minimum 1199 debts
    let ends := owed out.debts = 0
    let inputs := debts.map fun d => s!"{d.balance}\t{d.rate}\t{d.minimum}\t{ahead d.id}"
    s!"{if avalanche then 1 else 0}\t{extra}\t{"\t".intercalate inputs}\t{if ends then out.months else 0}\t{if ends then out.interest else 0}\t{if ends then out.paid else 0}"

def main (args : List String) : IO Unit := write args "debt-ahead.tsv" plans
