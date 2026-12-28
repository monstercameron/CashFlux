/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/debt-rest.tsv for CashFlux.DebtRest.
Columns: what is owed, the payment that is due each month, transfers as `kind:amount;...` (kind 0 in dollars, 1
in euros that are two dollars each, 2 in a currency without a rate, 3 that nobody knows the source of), the
amounts a month of the goals | what goes to the debt anyway, and for each goal `needs:next:rest`, the last for
1,200 months.
Go test: internal/safespend/rest_model_test.go (TestWhatGoalsForADebtFindMatchesTheProvedModel).
-/
import CashFlux.DebtRest
import CashFlux.Testing

open CashFlux.Testing CashFlux.DebtRest

private def row (owed bill : Nat) (transfers : List (Nat × Nat)) (parts : List Nat) : String :=
  let decided := (transfers.map fun t => match t.1 with | 0 => t.2 | 1 => 2 * t.2 | _ => 0).sum
  let due := anyway bill decided
  let told := tell 1200 owed due bill (parts.map fun p => ((min p owed : Nat) : Int))
  let list := if transfers.isEmpty then "-" else ";".intercalate (transfers.map fun t => s!"{t.1}:{t.2}")
  "\t".intercalate [toString owed, toString bill, list, ",".intercalate (parts.map toString), toString due,
    ",".intercalate (told.map fun x => s!"{x.needs}:{x.next}:{x.rest}")]

private def fixed : List String := [
  row 120000 0 [] [30000], row 120000 0 [] [50000, 50000], row 120000 0 [] [50000, 80000],
  row 100000 0 [] [60000, 60000], row 100000 0 [] [60000, 100000],                 -- paid off this month
  row 120000 20000 [] [30000], row 120000 20000 [] [20000], row 120000 20000 [] [60000, 30000],
  row 120000 20000 [(0, 25000)] [30000, 40000], row 120000 0 [(0, 25000)] [30000, 40000],
  row 120000 20000 [(1, 25000), (2, 90000), (3, 90000)] [70000], row 120000 20000 [(0, 10000)] [30000],
  row 140000 25000 [] [100000], row 120000 20000 [] [25000],                         -- the bill pays a part of the last month
  row 120000 120000 [] [30000, 40000], row 120000 1 [(0, 119999)] [120000, 5], row 7 2 [] [3, 4, 5]]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def anyRow (s : Nat) : String :=
  let owed := pick s 1 % 300000 + 1000
  row owed (if pick s 2 % 2 == 0 then 0 else pick s 3 % (owed / 2) + 1)
    ((List.range (pick s 4 % 3)).map fun (i : Nat) => (pick s (10 + i) % 4, pick s (20 + i) % (owed / 4) + 1))
    ((List.range (pick s 5 % 4 + 1)).map fun (i : Nat) => pick s (30 + i) % (owed / 2) + 1)

def main (args : List String) : IO Unit := write args "debt-rest.tsv" (fixed ++ (randoms 1731 90).map anyRow)
