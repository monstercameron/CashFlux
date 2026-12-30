/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/reconcile compares its corrections with, and
internal/transfer its transfers, and internal/sweep what it moves.
-/
import CashFlux.Accounts
import CashFlux.Testing

open CashFlux CashFlux.Testing

/-- debt stored as a positive number, booked, stated, correction -/
def corrections : List String :=
  let small := [true, false].flatMap fun owed => edges.flatMap fun b => edges.map fun s => (owed, b, s)
  let random := (randoms 3 1500).map fun seed =>
    let sign (n : Nat) (s : Nat) : Int := if s % 2 = 0 then n else -(n : Int)
    let one := next seed
    let two := next one
    (seed % 3 == 0, sign (draw one 62) seed, sign (draw two 62) (seed / 2))
  (small ++ random).filterMap fun (owed, booked, stated) =>
    let r := Accounts.correction owed booked stated
    if fits r && fits (Accounts.flip owed stated) then
      some s!"{if owed then 1 else 0}\t{booked}\t{stated}\t{r}" else none

/-- debt that sends, debt that receives (1 = stored as a positive number), amount, fee, booked where it
leaves, booked where it arrives, booked fee -/
def transfers : List String :=
  let sides := [true, false].flatMap fun f => [true, false].map fun t => (f, t)
  (randoms 11 400).flatMap fun seed =>
    let one := next seed
    let amount : Int := draw one 62 + 1
    let fee : Int := if seed % 3 == 0 then 0 else draw (next one) 40
    sides.map fun (f, t) =>
      let bit (b : Bool) := if b then 1 else 0
      s!"{bit f}\t{bit t}\t{amount}\t{fee}\t{Accounts.leaving f amount}\t{Accounts.arriving t amount}\t{Accounts.leaving f fee}"

/-- debt that sends, debt that receives (1 = stored as a positive number), amount, fee,
rate numerator, rate denominator, booked where it leaves, booked where it arrives, booked fee,
exchange drift (in `den`-scaled destination minor units) -/
def transfersFX : List String :=
  let sides := [true, false].flatMap fun f => [true, false].map fun t => (f, t)
  let bit (b : Bool) := if b then 1 else 0
  let edgeCases : List (Int × Int × Int × Nat) :=
    [ (100, 0, 1, 1)
    , (100, 25, 100, 100)
    , (1, 0, 1, 2)
    , (3, 10, 1, 2)
    , (1, 5, 5, 10)
    , (1, 0, 1, 3)
    , (1, 50, 2, 5)
    , (2, 0, 1, 5)
    , (5000, 0, 1, 2)
    , (5000, 150, 92, 100)
    , (10000, 250, 1085, 1000)
    , (1000, 100, 3, 2)
    , (1000, 100, 2, 3)
    ]
  let randomCases : List (Int × Int × Int × Nat) :=
    (randoms 31 300).map fun seed =>
      let one := next seed
      let two := next one
      let three := next two
      let amount : Int := draw one 40 + 1
      let fee : Int := if seed % 3 == 0 then 0 else draw two 30
      let num : Int := draw three 20 + 1
      let den : Nat := draw (next three) 20 + 1
      (amount, fee, num, den)
  (edgeCases ++ randomCases).flatMap fun (amount, fee, num, den) =>
    let arr := Accounts.convertedArriving num den amount
    let drift := Accounts.fxDrift num den amount arr
    if fits arr && fits drift then
      sides.map fun (f, t) =>
        s!"{bit f}\t{bit t}\t{amount}\t{fee}\t{num}\t{den}\t{Accounts.leaving f amount}\t{Accounts.arrivingFX t num den amount}\t{Accounts.leaving f fee}\t{drift}"
    else
      []

/-- balance, amount to keep, reserved, leaves this month, decided, lowest day ahead, what stays for that, what
can leave -/
def excesses : List String :=
  let small := edges.flatMap fun b => [0, 1, 500].flatMap fun k => [-3, 0, 7].flatMap fun r =>
    [(0, 0, b), (5, 0, b), (5, 3, b - 4), (0, 0, b - 90), (12, 12, b + 8)].map fun (l, d, low) =>
      ((b, k, r, l, d, low) : Int × Int × Int × Int × Int × Int)
  let random := (randoms 17 800).map fun seed =>
    let one := next seed
    let two := next one
    let three := next two
    let four := next three
    let five := next four
    let balance : Int := draw one 40
    let balance := if seed % 5 == 0 then -balance else balance
    let decided : Int := if seed % 3 == 0 then 0 else draw three 36
    let leaves : Int := decided + draw four 38
    ((balance, (draw two 39 : Int), (draw (next five) 38 : Int), leaves, decided,
      if seed % 2 == 0 then balance - draw five 39 else balance + draw five 30) : Int × Int × Int × Int × Int × Int)
  (small ++ random).filterMap fun (balance, keep, reserved, leaves, decided, low) =>
    let c := Accounts.coming balance leaves decided low
    let r := Accounts.excess balance keep reserved c
    if fits low && fits (balance - low) && fits c && fits (keep + max 0 reserved + c) && fits r then
      some s!"{balance}\t{keep}\t{reserved}\t{leaves}\t{decided}\t{low}\t{c}\t{r}" else none

/-- spent, step, what rounding up adds -/
def roundUps : List String :=
  [1, 5, 100, 500, 1000].flatMap fun step =>
    ([0, 1, 99, 100, 101, 499, 500, 501, 999, 1000] ++ (randoms 23 60).map fun seed => draw (next seed) 60).map fun spent =>
      s!"{spent}\t{step}\t{Accounts.roundUp spent step}"

def main (args : List String) : IO Unit := do
  write args "correction.tsv" corrections
  write args "transfer.tsv" transfers
  write args "transfer-fx.tsv" transfersFX
  write args "sweep.tsv" excesses
  write args "round-up.tsv" roundUps
