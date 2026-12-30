/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/health-worth.tsv for CashFlux.HealthWorth. The window opens 168 days ago, on the
first of October 2025; today is the eighteenth of March 2026.
Columns: accounts as `kind:counts:rated:opening:day/amount;...` joined by `|` (kind 0 is money, 1 a debt stored
above zero, 2 one stored below) | why (0 it counts, 1 no rate, 2 no start, 3 nothing owned then), what there was,
what there is, the change in tenths of a percent, what is missing (0 when it is good).
Go test: internal/kernel/health/worth_model_test.go (TestTheChangeOfNetWorthMatchesTheProvedModel).
-/
import CashFlux.HealthWorth
import CashFlux.Testing

open CashFlux.Testing CashFlux.HealthWorth

private def opens : Int := -168

private def bit (b : Bool) : String := if b then "1" else "0"

private def row (list : List (Nat × Account)) : String :=
  let accounts := list.map Prod.snd
  let text := "|".intercalate (list.map fun a =>
    let entries := if a.2.entries.isEmpty then "-" else ";".intercalate (a.2.entries.map fun e => s!"{e.1}/{e.2}")
    s!"{a.1}:{bit a.2.counts}:{bit a.2.rated}:{a.2.opening}:{entries}")
  let before := netBefore opens accounts
  let net := netBefore 1 accounts
  let cells : List Int := match why opens accounts with
    | .noRate => [1, 0, 0, 0, 0]
    | .noStart => [2, 0, 0, 0, 0]
    | .below => [3, 0, 0, 0, 0]
    | .counted => [0, before, net, growth before (net - before), if good before net then 0 else short before net]
  "\t".intercalate (text :: cells.map toString)

private def money (opening : Int) (entries : List (Int × Int)) : Nat × Account := (0, ⟨false, true, true, opening, entries⟩)
private def loan (above : Bool) (owed : Int) (entries : List (Int × Int)) : Nat × Account :=
  (if above then 1 else 2, ⟨above, true, true, if above then owed else -owed, entries⟩)

private def fixed : List String := [
  row [money 100000 [(-200, 0), (-10, 5000)]], row [money 100000 [(-200, 0), (-10, 4999)]],  -- 5%, and a cent less
  row [money 100000 [(-200, 0), (-10, 1)]], row [money 100000 [(-200, 0), (-10, -1)]], row [money 100000 [(-200, 0)]],
  row [money 100000 [(-168, 0), (-10, 700)]], row [money 100000 [(-167, 0), (-10, 700)]],    -- a day too late
  row [money 100000 [(-169, 900), (-168, 700), (0, 50), (1, 9999)]],                      -- both ends of the window
  row [money 100000 [(-200, 0)], loan true 40000 [(-100, -10000)]], row [money 100000 [(-200, 0)], loan false 40000 [(-100, 10000)]],
  row [money 30000 [(-200, 0)], loan true 30000 []], row [money 30000 [(-200, 0)], loan true 50000 []],
  row [money 100000 [(-200, 0), (-20, 9000)], (0, ⟨false, false, true, 70000, [(-20, 90000)]⟩)],
  row [money 100000 [(-200, 0), (-20, 9000)], (0, ⟨false, true, false, 70000, [(-300, 90000)]⟩)],
  row [(0, ⟨false, true, false, 70000, [(-300, 90000)]⟩)],
  row [(0, ⟨false, true, false, 70000, [(-300, 9)]⟩), (0, ⟨false, false, true, 70000, [(-300, 9)]⟩)],
  row [money 5 [(-200, 0), (-10, 90000000000)]], row [money 90000000000 [(-200, 0), (-10, -89999999999)]]]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def anyAccount (s k : Nat) : Nat × Account :=
  let kind := if pick s k % 3 == 0 then pick s (k + 1) % 2 + 1 else 0
  let size : Int := (pick s (k + 2) % 900000 : Nat)
  let opening := if kind = 0 then size else if kind = 1 then size / 4 else -(size / 4)
  let entries := (List.range (pick s (k + 3) % 6)).map fun (i : Nat) =>
    let amount : Int := (pick s (k + 10 + i) % 60000 : Nat)
    ((-((pick s (k + 20 + i) % 330 : Nat) : Int), if pick s (k + 30 + i) % 5 < 2 then -amount else amount) : Int × Int)
  (kind, ⟨kind == 1, pick s (k + 4) % 7 != 0, pick s (k + 5) % 8 != 0, opening, entries⟩)

private def anyRow (s : Nat) : String :=
  row (money (pick s 1 % 700000 : Nat) [(-(160 + (pick s 2 % 60 : Nat) : Int), 0)]
    :: (List.range (pick s 3 % 4)).map fun (i : Nat) => anyAccount s (100 * (i + 1)))

def main (args : List String) : IO Unit := write args "health-worth.tsv" (fixed ++ (randoms 1721 90).map anyRow)
