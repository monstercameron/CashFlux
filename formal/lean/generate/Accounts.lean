/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/reconcile compares its corrections with.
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

def main (args : List String) : IO Unit := write args "correction.tsv" corrections
