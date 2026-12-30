/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/debt-repairs.tsv for CashFlux.DebtRepairs.
Columns: what was owed at first | entries, the oldest first, as `day letter amount` joined by `;` (day 0 is the
first of January 2026; x moved, s read from a statement, f typed, m typed and matched, u unclear, c a correction)
| how many are asked about | the balance before | and then for the answer "as shown" and the answer "as typed":
the balance after, how many entries change, and the months that do as `month:earned before/after,spent
before/after` joined by `;`.
Go test: internal/kernel/accounts/debts_model_test.go.
-/
import CashFlux.DebtRepairs
import CashFlux.Testing

open CashFlux.Testing CashFlux.DebtRepairs

private def monthOf (day : Nat) : Nat := if day < 31 then 0 else if day < 59 then 1 else 2

private def letter : Source → String
  | .transfer => "x" | .scanned => "s" | .typed => "f" | .matched => "m" | .unclear => "u" | .set => "c"

private def answer (opening : Int) (asShown : Bool) (entries : List Entry) : List String :=
  let now := new opening asShown entries
  let months := (List.range 3).filterMap fun m =>
    let was := month m (old entries)
    let is := month m now
    if was = is then none else some s!"{m}:{was.1}/{is.1},{was.2}/{is.2}"
  [toString (after opening asShown entries), toString (changed now), if months.isEmpty then "-" else ";".intercalate months]

private def row (opening : Int) (list : List (Nat × Source × Int)) : String :=
  let entries := list.map fun e => (⟨monthOf e.1, e.2.1, e.2.2⟩ : Entry)
  let text := if list.isEmpty then "-" else ";".intercalate (list.map fun e => s!"{e.1} {letter e.2.1} {e.2.2}")
  "\t".intercalate ([toString opening, text, toString (asked entries).length, toString (before opening entries)]
    ++ answer opening true entries ++ answer opening false entries)

private def fixed : List String := [
  row 100000 [], row 0 [], row (-500) [],
  row 100000 [(4, .typed, -5000)], row 100000 [(4, .scanned, 5000)], row 100000 [(4, .transfer, -20000)],
  row 100000 [(4, .unclear, -500)], row 100000 [(4, .unclear, 500)], row 100000 [(4, .typed, 500)],
  row 100000 [(4, .unclear, 0)], row 100000 [(4, .scanned, 0)],
  row 100000 [(4, .matched, -700), (9, .typed, -300)],
  row 100000 [(4, .unclear, -500), (9, .set, 700)], row 100000 [(4, .set, 700), (9, .unclear, -500)],
  row 100000 [(4, .typed, 500), (9, .set, -700), (40, .typed, 500)],
  row 100000 [(4, .scanned, 5000), (10, .scanned, -5000)],              -- a refund: the month counts the same
  row 100000 [(30, .scanned, 5000), (31, .scanned, 100), (58, .unclear, 7), (59, .unclear, 8)],  -- ends of months
  row 100000 [(4, .set, 300), (9, .typed, -100), (20, .set, 300), (31, .typed, -100), (44, .set, -5)],
  row 9000000000000 [(4, .typed, -4000000000000), (9, .unclear, 1)]]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def anyList (s : Nat) : List (Nat × Source × Int) :=
  (List.range (pick s 0 % 8)).map fun (i : Nat) =>
    let source := match pick s (10 * i + 1) % 11 with
      | 0 => Source.set | 1 | 2 => .transfer | 3 | 4 => .scanned | 5 | 6 | 7 => .typed | 8 => .matched | _ => .unclear
    let size : Int := (pick s (10 * i + 2) % 90000 + 1 : Nat)
    let up := if source == .typed then pick s (10 * i + 3) % 5 == 0 else pick s (10 * i + 3) % 3 != 0
    (9 * i + pick s (10 * i + 4) % 9, source, if up then size else -size)

def main (args : List String) : IO Unit :=
  write args "debt-repairs.tsv" (fixed ++ (randoms 880 100).map fun s => row (pick s 7 % 2000000 : Nat) (anyList s))
