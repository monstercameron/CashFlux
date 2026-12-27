/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/payoff compares its plans for several debts with.
-/
import CashFlux.PayoffPlan
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.PayoffPlan

/-- The month in which each debt is paid off, 0 for a debt that never was one. -/
def cleared (avalanche : Bool) (budget : Nat) (debts : List Debt) : List Nat := Id.run do
  let mut now := debts
  let mut out := debts.map fun _ => 0
  for m in [1:1201] do
    if owed now = 0 then break
    let next := (month avalanche 120000 budget now).1
    out := (out.zipIdx).map fun (known, i) =>
      let was := ((now.find? (·.id = i)).map Debt.balance).getD 0
      let is := ((next.find? (·.id = i)).map Debt.balance).getD 0
      if was > 0 && is = 0 then m else known
    now := next
  return out

/-- avalanche, extra, and four times balance, rate and minimum; then the months, the interest, and
the month in which each debt is paid off. No months means that it never ends. -/
def plans : List String :=
  (randoms 71 1100).map fun seed =>
    let avalanche := seed / 2 ^ 20 % 2 = 0
    let number := next seed / 2 ^ 20 % 4 + 1
    let debts : List Debt := (List.range 4).map fun i =>
      let s := next (seed + 10 * i + 1)
      let balance := if i < number then draw (next s) 26 + 1 else 0
      let rate := if s % 6 = 0 then 0 else if s % 6 = 1 then 1200 else next (s + 1) / 2 ^ 20 % 3000
      let minimum := if i ≥ number || s % 7 = 0 then 0 else balance / (next (s + 2) / 2 ^ 20 % 60 + 10) + next (s + 3) / 2 ^ 20 % 50
      ⟨i, balance, rate, minimum⟩
    let extra := if seed % 3 = 0 then 0 else owed debts / (next (seed + 5) / 2 ^ 20 % 90 + 10)
    let budget := extra + (debts.map Debt.minimum).sum
    let out := run avalanche 120000 budget 1200 debts
    let ends := owed out.debts = 0
    let months := if ends then cleared avalanche budget debts else [0, 0, 0, 0]
    let inputs := debts.map fun d => s!"{d.balance}\t{d.rate}\t{d.minimum}"
    s!"{if avalanche then 1 else 0}\t{extra}\t{"\t".intercalate inputs}\t{if ends then out.months else 0}\t{if ends then out.interest else 0}\t{"\t".intercalate (months.map toString)}"

/-- As `plans` without the months of each debt, and with a month and a new rate for each debt after its
minimum; month 0 is none. -/
def laterPlans : List String :=
  (randoms 79 1100).map fun seed =>
    let avalanche := seed / 2 ^ 20 % 2 = 0
    let number := next seed / 2 ^ 20 % 4 + 1
    let made := (List.range 4).map fun i =>
      let s := next (seed + 10 * i + 1)
      let balance := if i < number then draw (next s) 26 + 1 else 0
      let minimum := if i ≥ number || s % 7 = 0 then 0 else balance / (next (s + 2) / 2 ^ 20 % 60 + 10) + next (s + 3) / 2 ^ 20 % 50
      let at' := if s % 3 = 0 then 0 else next (s + 4) / 2 ^ 20 % 30 + 2
      ((⟨i, balance, next (s + 1) / 2 ^ 20 % 3000, minimum⟩ : Debt), at', next (s + 5) / 2 ^ 20 % 3000)
    let debts := made.map (·.1)
    let changes (m id : Nat) : Option Nat := (made[id]?).bind fun (_, at', rate) => if m = at' then some rate else none
    let extra := if seed % 3 = 0 then 0 else owed debts / (next (seed + 5) / 2 ^ 20 % 90 + 10)
    let budget := extra + (debts.map Debt.minimum).sum
    let out := runLater changes avalanche 120000 budget 1200 1 debts
    let ends := owed out.debts = 0
    let inputs := made.map fun (d, at', rate) => s!"{d.balance}\t{d.rate}\t{d.minimum}\t{at'}\t{rate}"
    s!"{if avalanche then 1 else 0}\t{extra}\t{"\t".intercalate inputs}\t{if ends then out.months else 0}\t{if ends then out.interest else 0}"

def main (args : List String) : IO Unit := do
  write args "payoff-plan.tsv" plans
  write args "payoff-plan-later.tsv" laterPlans
