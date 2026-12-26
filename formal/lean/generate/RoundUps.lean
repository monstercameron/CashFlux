/-
SPDX-License-Identifier: MIT

Writes the round-up, accrual, observed-rate, and goal-acceleration vectors that internal/roundups
compares against.
-/
import CashFlux.RoundUps
import CashFlux.Testing

open CashFlux CashFlux.RoundUps CashFlux.Testing

def showTxns (txns : List Txn) : String :=
  ",".intercalate (txns.map fun t => s!"{t.amount}:{if t.included then 1 else 0}")

def showInts (xs : List Int) : String :=
  ",".intercalate (xs.map toString)

/-- kind, amount, step, roundUp, expenseRoundUp -/
def deltaRows : List String :=
  let edgeAmounts : List Int :=
    [0, 1, -1, 2, -2, 99, -99, 100, -100, 101, -101, 347, -347, 499, -499,
      500, -500, 501, -501, 999, -999, 1000, -1000, 2 ^ 63 - 1, -(2 ^ 63)]
  let edgeSteps : List Int := [-100, 0, 1, 5, 100, 500, 1000, 2 ^ 63 - 1]
  let small := edgeSteps.flatMap fun step => edgeAmounts.map fun amt => (amt, step)
  let random := (randoms 81 250).map fun s =>
    let one := next s
    let mag : Int := (draw one 62 : Int)
    let amt : Int := if s % 3 = 0 then mag else -mag
    let step : Int := match s / 3 % 6 with
      | 0 => 1
      | 1 => 5
      | 2 => 100
      | 3 => 500
      | 4 => 1000
      | _ => (draw (next one) 40 : Int) + 1
    (amt, step)
  (small ++ random).map fun (amt, step) =>
    s!"delta\t{amt}\t{step}\t{roundUp amt step}\t{expenseRoundUp amt step}"

/-- kind, step, txns (amount:included), total, contributions -/
def accrueRows : List String :=
  let small : List (Int × List Txn) :=
    [(100, []),
     (100, [⟨-347, true⟩, ⟨-1299, true⟩, ⟨-500, true⟩, ⟨20000, true⟩, ⟨-10000, false⟩]),
     (500, [⟨-347, true⟩, ⟨-500, true⟩, ⟨-501, true⟩, ⟨-1299, true⟩, ⟨250, true⟩]),
     (1000, [⟨-1, true⟩, ⟨-999, true⟩, ⟨-1000, true⟩, ⟨-1001, true⟩]),
     (1, [⟨-347, true⟩, ⟨-999, true⟩, ⟨-1, true⟩]),
     (0, [⟨-347, true⟩, ⟨-1299, true⟩]),
     (-100, [⟨-347, true⟩]),
     (100, [⟨-(2 ^ 63), true⟩, ⟨-1, true⟩, ⟨-500, true⟩]),
     (500, [⟨-(2 ^ 63), true⟩, ⟨-(2 ^ 63 - 1), true⟩]),
     (100, [⟨0, true⟩, ⟨100, true⟩, ⟨347, true⟩, ⟨-347, false⟩])]
  let random := (randoms 82 200).map fun s =>
    let step : Int := match s % 5 with
      | 0 => 1
      | 1 => 5
      | 2 => 100
      | 3 => 500
      | _ => 1000
    let k : Nat := s / 5 % 8 + 1
    let txns : List Txn := (randoms (next s) k).map fun r =>
      let mag : Int := (draw (next r) 30 : Int)
      let amt : Int := if r % 5 = 0 then mag else -mag
      let inc : Bool := r / 5 % 4 != 0
      ⟨amt, inc⟩
    (step, txns)
  (small ++ random).map fun (step, txns) =>
    s!"accrue\t{step}\t{showTxns txns}\t{accrueTotal step txns}\t{showInts (contributions step txns)}"

/-- kind, total, count, days, monthlyRate -/
def rateRows : List String :=
  let small : List (Int × Nat × Nat) :=
    [(0, 10, 90), (-100, 10, 90), (4000, 12, 14), (4000, 12, 59), (4000, 12, 60),
     (4000, 12, 90), (300, 2, 120), (300, 5, 120), (300, 6, 120),
     (2 ^ 63 - 1, 10, 60), (2 ^ 63 - 1, 10, 90), (2 ^ 63 - 1, 10, 365)]
  let random := (randoms 83 150).map fun s =>
    let one := next s
    let two := next one
    let total : Int := if s % 10 = 0 then 0 else (draw one 62 : Int)
    let count : Nat := two % 20
    let days : Nat := (next two) % 400
    (total, count, days)
  (small ++ random).map fun (total, count, days) =>
    s!"rate\t{total}\t{count}\t{days}\t{monthlyRate total count days}"

/-- kind, remaining, monthly, rate, monthsSooner -/
def soonerRows : List String :=
  let small : List (Int × Int × Int) :=
    [(0, 10000, 5000), (120000, 0, 5000), (120000, 10000, 0), (-100, 10000, 5000),
     (120000, 10000, 5000), (120000, 10000, 10), (100, 100, 100), (101, 100, 1),
     (2 ^ 63 - 1, 100, 100), (2 ^ 63 - 1, 2 ^ 63 - 1, 2 ^ 63 - 1),
     (2 ^ 63 - 1, 2 ^ 62, 2 ^ 62), (2 ^ 63 - 1, 2 ^ 60, 2 ^ 63 - 1)]
  let random := (randoms 84 150).map fun s =>
    let one := next s
    let two := next one
    let three := next two
    let rem : Int := (draw one 60 : Int) + 1
    let mon : Int := (draw two 40 : Int) + 1
    let rate : Int := (draw three 40 : Int) + 1
    (rem, mon, rate)
  (small ++ random).map fun (rem, mon, rate) =>
    s!"sooner\t{rem}\t{mon}\t{rate}\t{monthsSooner rem mon rate}"

def main (args : List String) : IO Unit :=
  write args "round-ups.tsv" (deltaRows ++ accrueRows ++ rateRows ++ soonerRows)
