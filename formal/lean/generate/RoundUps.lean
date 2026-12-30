/-
SPDX-License-Identifier: MIT

Writes the round-up vectors for live internal/roundups functions linked into cmd/cashflux-web:
Delta / upToWhole and Rule.Waiting.
-/
import CashFlux.RoundUps
import CashFlux.Testing

open CashFlux CashFlux.RoundUps CashFlux.Testing

def showTxns (txns : List Txn) : String :=
  ",".intercalate (txns.map fun t => s!"{t.amount}:{if t.included then 1 else 0}")

def showInts (xs : List Int) : String :=
  ",".intercalate (xs.map toString)

/-- kind, amount, step, roundUp -/
def deltaRows : List String :=
  let edgeAmounts : List Int :=
    [0, 1, -1, 2, -2, 99, -99, 100, -100, 101, -101, 347, -347, 499, -499,
      500, -500, 501, -501, 999, -999, 1000, -1000, 2 ^ 63 - 1, -(2 ^ 63)]
  let edgeSteps : List Int := [1, 100, 1000]
  let small := edgeSteps.flatMap fun step => edgeAmounts.map fun amt => (amt, step)
  let random := (randoms 81 250).map fun s =>
    let one := next s
    let mag : Int := (draw one 62 : Int)
    let amt : Int := if s % 3 = 0 then mag else -mag
    let step : Int := match s / 3 % 3 with
      | 0 => 1
      | 1 => 100
      | _ => 1000
    (amt, step)
  (small ++ random).map fun (amt, step) =>
    s!"delta\t{amt}\t{step}\t{roundUp amt step}"

/-- kind, step, txns (amount:included), total, change -/
def waitingRows : List String :=
  let small : List (Int × List Txn) :=
    [(100, []),
     (100, [⟨-347, true⟩, ⟨-1299, true⟩, ⟨-500, true⟩, ⟨20000, true⟩, ⟨-10000, false⟩]),
     (1000, [⟨-1, true⟩, ⟨-999, true⟩, ⟨-1000, true⟩, ⟨-1001, true⟩]),
     (1, [⟨-347, true⟩, ⟨-999, true⟩, ⟨-1, true⟩]),
     (100, [⟨-(2 ^ 63), true⟩, ⟨-1, true⟩, ⟨-500, true⟩]),
     (1000, [⟨-(2 ^ 63), true⟩, ⟨-(2 ^ 63 - 1), true⟩]),
     (100, [⟨0, true⟩, ⟨100, true⟩, ⟨347, true⟩, ⟨-347, false⟩])]
  let random := (randoms 82 200).map fun s =>
    let step : Int := match s % 3 with
      | 0 => 1
      | 1 => 100
      | _ => 1000
    let k : Nat := s / 3 % 8 + 1
    let txns : List Txn := (randoms (next s) k).map fun r =>
      let mag : Int := (draw (next r) 30 : Int)
      let amt : Int := if r % 5 = 0 then mag else -mag
      let inc : Bool := r / 5 % 4 != 0
      ⟨amt, inc⟩
    (step, txns)
  (small ++ random).map fun (step, txns) =>
    s!"waiting\t{step}\t{showTxns txns}\t{waitingTotal step txns}\t{showInts (waitingChange step txns)}"

def main (args : List String) : IO Unit :=
  write args "round-ups.tsv" (deltaRows ++ waitingRows)
