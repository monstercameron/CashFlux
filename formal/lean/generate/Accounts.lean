/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/reconcile compares its corrections with, and
internal/transfer its transfers.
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

def main (args : List String) : IO Unit := do
  write args "correction.tsv" corrections
  write args "transfer.tsv" transfers
