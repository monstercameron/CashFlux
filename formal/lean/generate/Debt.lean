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

/-- Consolidation schedule vectors comparing a saved 3-debt plan (1 kept + 2 replaced) against
replacing the 2 debts with a fixed-term consolidation loan with origination fee and carried-over
ahead payments.
Fields (26):
  avalanche, extra,
  kept(bal, rate, min, ahead), r1(bal, rate, min, ahead), r2(bal, rate, min, ahead),
  fee, loanRate, loanTerm, loanMin,
  savedEnds, savedMonths, savedInterest, savedPaid,
  nextEnds, nextMonths, nextInterest, nextPaid -/
def combines : List String :=
  (randoms 89 400).map fun seed =>
    let avalanche := seed / 2 ^ 20 % 2 = 0
    let part (i k : Nat) := next (seed + 13 * i + k) / 2 ^ 20
    let mkDebt (i : Nat) : Debt :=
      let balance := draw (next (seed + 13 * i)) 22 + 500
      ⟨i, balance, if part i 1 % 5 = 0 then 0 else part i 2 % 2800, balance / (part i 3 % 40 + 10) + part i 4 % 50 + 1⟩
    let kept := mkDebt 0
    let r1 := mkDebt 1
    let r2 := mkDebt 2
    let orig := [kept, r1, r2]
    let extra := if seed % 3 = 0 then 0 else owed orig / (part 5 1 % 60 + 10)
    let aheadOf (d : Debt) (i : Nat) := match part i 6 % 4 with
      | 0 => 0
      | 1 => d.minimum / 2
      | 2 => d.minimum
      | _ => d.minimum + part i 7 % (extra + 100)
    let a0 := aheadOf kept 0
    let a1 := aheadOf r1 1
    let a2 := aheadOf r2 2
    let fee := if part 6 1 % 4 = 0 then 0 else part 6 2 % 50000
    let loanRate := if part 6 3 % 5 = 0 then 0 else part 6 4 % 2200
    let loanTerm := (part 6 5 % 48) + 3
    let loanBal := r1.balance + r2.balance + fee
    let loanMin := Amortize.level loanRate 120000 loanTerm loanBal
    let loan : Debt := ⟨3, loanBal, loanRate, loanMin⟩
    let origBudget := extra + kept.minimum + r1.minimum + r2.minimum
    let newMinSum := kept.minimum + loanMin
    let newExtra := origBudget - newMinSum
    let newBudget := newExtra + newMinSum
    let goneAhead := a1 + a2
    let origAhead (i : Nat) := if i = 0 then a0 else if i = 1 then a1 else if i = 2 then a2 else 0
    let origMin (i : Nat) := if i = 0 then kept.minimum else if i = 1 then r1.minimum else if i = 2 then r2.minimum else 0
    let zeroTerm (_ : Nat) := 0
    let newAhead (i : Nat) := if i = 0 then a0 else 0
    let newMin (i : Nat) := if i = 0 then kept.minimum else if i = 3 then loanMin else 0
    let newTerm (i : Nat) := if i = 3 then loanTerm else 0
    let saved := runPlan avalanche 120000 origBudget 0 origAhead origMin zeroTerm 1199 orig
    let nextP := runPlan avalanche 120000 newBudget goneAhead newAhead newMin newTerm 1199 [kept, loan]
    let savedEnds := owed saved.debts = 0
    let nextEnds := owed nextP.debts = 0
    let cols : List String :=
      [ toString (if avalanche then 1 else 0), toString extra,
        toString kept.balance, toString kept.rate, toString kept.minimum, toString a0,
        toString r1.balance, toString r1.rate, toString r1.minimum, toString a1,
        toString r2.balance, toString r2.rate, toString r2.minimum, toString a2,
        toString fee, toString loanRate, toString loanTerm, toString loanMin,
        toString (if savedEnds then 1 else 0),
        toString (if savedEnds then saved.months else 0),
        toString (if savedEnds then saved.interest else 0),
        toString (if savedEnds then saved.paid else 0),
        toString (if nextEnds then 1 else 0),
        toString (if nextEnds then nextP.months else 0),
        toString (if nextEnds then nextP.interest else 0),
        toString (if nextEnds then nextP.paid else 0) ]
    "\t".intercalate cols

/-- Paid-ahead vectors for `Debts.plan` in `internal/kernelread/debtplan.go`, covering taxes and
insurance (`includes`), part payments, exact full payments, overpayments, manually marked due dates,
and autopost items.
Fields (5): payment, includes, found, done (0/1), ahead. -/
def paidAheads : List String :=
  let fixed : List (Nat × Nat × Nat × Bool) := [
    (110000, 40000, 0, false),
    (110000, 40000, 39999, false),
    (110000, 40000, 40000, false),
    (110000, 40000, 40001, false),
    (110000, 40000, 149999, false),
    (110000, 40000, 150000, true),
    (110000, 40000, 150001, true),
    (110000, 40000, 160000, true),
    (110000, 40000, 0, true),
    (110000, 40000, 50000, true),
    (110000, 40000, 150000, false),
    (10000, 5000, 14999, false),
    (10000, 5000, 15000, true),
    (5000, 0, 4999, false),
    (5000, 0, 5000, true),
    (5000, 0, 6500, true)
  ]
  let rand : List (Nat × Nat × Nat × Bool) := (randoms 97 200).map fun seed =>
    let part (k : Nat) := next (seed + 7 * k) / 2 ^ 20
    let payment := (part 1 % 200000) + 100
    let includes := if part 2 % 5 = 0 then 0 else (part 3 % 80000) + 1
    let least := payment + includes
    match part 4 % 6 with
    | 0 => (payment, includes, part 5 % least, false)
    | 1 => (payment, includes, if includes = 0 then 0 else part 5 % (includes + 1), false)
    | 2 => (payment, includes, least, true)
    | 3 => (payment, includes, least + (part 5 % 50000) + 1, true)
    | 4 => (payment, includes, part 5 % least, true)
    | _ => (payment, includes, least + (part 5 % 10000), false)
  (fixed ++ rand).map fun (payment, includes, found, done) =>
    let rest := restOf payment includes found done
    let out := paidAhead payment rest.1 rest.2
    s!"{payment}\t{includes}\t{found}\t{if done then 1 else 0}\t{out}"

def main (args : List String) : IO Unit := do
  write args "debt-ahead.tsv" plans
  write args "debt-combine.tsv" combines
  write args "debt-paid-ahead.tsv" paidAheads
