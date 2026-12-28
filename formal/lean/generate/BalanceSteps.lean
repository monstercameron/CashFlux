/-
SPDX-License-Identifier: MIT

Writes files of banks whose amounts have no sign, with a balance beside each line, and which way the money of each went.
Files that fit equally well with the oldest and with the newest line first are left out.
Go: internal/statement/balance_steps_model_test.go.

A line: 1 for a debt and 0 for any other account, the balance before the file or -, the sizes of the amounts, the balances
beside them, and the directions (1 in, -1 out, 0 unknown), or - when the balances say nothing. Lists have spaces.
-/
import CashFlux.BalanceSteps
import CashFlux.Testing

open CashFlux.Testing CashFlux.BalanceSteps

def words (l : List Int) : String := " ".intercalate (l.map toString)

def line (debt : Bool) (opening : Option Int) (lines : List Line) : Option String :=
  let result := match read debt opening lines with
    | .either => none
    | .nothing => some "-"
    | .ways ds => some (words (ds.map fun d : Option Int => d.getD 0))
  result.map fun r => "\t".intercalate [if debt then "1" else "0", (opening.map toString).getD "-",
    words (lines.map fun l : Line => (l.size : Int)), words (lines.map Line.balance), r]

/-- The lines that were booked with these directions and sizes from a balance on. -/
def book (owed : Bool) : Int → List (Int × Nat) → List Line
  | _, [] => []
  | b, (d, size) :: rest => let after := b + moves owed d size; ⟨size, after⟩ :: book owed after rest

def chosen : List (Option String) :=
  let paid := book false 10000 [(1, 200000), (-1, 4500), (-1, 90000), (1, 2000)]
  let card := book true 5000 [(-1, 4500), (1, 5000), (-1, 700)]
  [ line false none paid, line false none paid.reverse, line false (some 10000) paid, line false (some 10000) paid.reverse,
    line true none card, line true none card.reverse, line true (some (-5000)) card, line true (some (-5000)) card.reverse,
    -- One line, and a balance that is not in the file.
    line false none (paid.take 1), line false none (paid.eraseIdx 1), line false none (paid.eraseIdx 2),
    -- A debt that was paid too much for a while.
    line true none (book true 100 [(1, 300), (-1, 900)]), line true none (book false (-100) [(1, 30), (-1, 900), (1, 70)]) ]

def drawn (r : Array Nat) : Option String :=
  let pick := fun (i n : Nat) => r[i]! / 2 ^ 20 % n
  let owed := pick 0 4 == 0
  let debt := owed || pick 0 4 == 1
  let few := pick 1 3 == 0
  let moved := (List.range (2 + pick 2 6)).map fun k =>
    (if pick (10 + k) 2 == 0 then (1 : Int) else -1, if few then 100 * (1 + pick (20 + k) 3) else 1 + pick (20 + k) 90000)
  let start : Int := (if debt && !owed then -400000 else 400000) + (pick 3 1000 : Nat)
  let lines := book owed start moved
  -- Some files lack a line, and in some a balance is wrong.
  let lines := if pick 4 4 == 0 then lines.eraseIdx (pick 5 8) else lines
  let lines := if pick 6 5 == 0 then lines.modify (pick 7 8) (fun l => { l with balance := l.balance + 1 + (pick 8 3 : Nat) }) else lines
  let opening := if pick 9 3 == 0 then some (if owed then -start else start) else none
  line debt opening (if pick 5 2 == 0 then lines.reverse else lines)

def main (args : List String) : IO Unit := do
  let numbers := (randoms 1228 (600 * 30)).toArray
  let random := (List.range 600).map fun i => drawn (numbers.extract (i * 30) (i * 30 + 30))
  write args "balance-steps.tsv" ((chosen ++ random).filterMap id)
