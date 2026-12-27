/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/goal-pages.tsv for CashFlux.GoalPages: goals with their entries, and what
the page and the drawer say about them. Go test: internal/kernel/goals/pages_model_test.go
(TestGoalPagesMatchTheProvedModel).

Columns: currency, have, target, set, due (`month:day` or `-`), created (`month:day` or `-`), moves
(`month:day:amount:kind;...`), pauses (`month:day:month:day;...`), days gone and in all since it was
added (-1 -1 when not known), what is free | part (-1 without one), needs, later (-1 without one), aside,
used, percent, expected, months met, months, past (`month:amount;...`), case, amount of the case.
-/
import CashFlux.GoalPages
import CashFlux.Testing

open CashFlux.Testing CashFlux.GoalPages

private def kindNumber : Kind → Nat
  | .aside => 0 | .opening => 1 | .out => 2 | .spent => 3 | .back => 4 | .old => 5

private def join (parts : List String) : String := if parts.isEmpty then "-" else ";".intercalate parts

private def dayCell : Option (Int × Int) → String
  | none => "-"
  | some d => s!"{d.1}:{d.2}"

/-- Days since a fixed day of the first of a month near June 2026 (month 0). -/
private def dayNumber (d : Int × Int) : Int :=
  let y := 2026 + (d.1 + 5) / 12
  let m := (d.1 + 5) % 12 + 1
  let y' := if m ≤ 2 then y - 1 else y
  let m' := if m ≤ 2 then m + 9 else m - 3
  365 * y' + y' / 4 - y' / 100 + y' / 400 + (153 * m' + 2) / 5 + d.2

/-- Today is the fifteenth of June 2026. -/
private def today : Int := dayNumber (0, 15)

private def caseNumber : Case → Nat
  | .done => 0 | .lacking => 1 | .open_ => 2 | .partly => 3

private def row (cur : Nat) (free : Int) (g : Goal) : String :=
  let opt (o : Option Int) : Int := o.getD (-1)
  let late := match g.due with | none => false | some d => dayNumber d < today
  let expect := match added g, g.due with
    | some a, some d => if late then 0 else expected (today - dayNumber a) (dayNumber d - dayNumber a)
    | _, _ => 0
  let (met, months) := monthsMet g
  let (said, amount) := answer (needs g) (aside g) free
  let past := (pastMonths g).map fun m => s!"{m}:{hadAfter g m}"
  "\t".intercalate [toString cur, toString g.have_, toString g.target, toString g.set, dayCell g.due,
    dayCell g.created,
    join (g.moves.map fun m => s!"{m.month}:{m.day}:{m.amount}:{kindNumber m.kind}"),
    join (g.pauses.map fun p => s!"{p.fromMonth}:{p.fromDay}:{p.toMonth}:{p.toDay}"),
    toString free,
    toString (opt (monthly g)), toString (needs g), toString (opt (later g)), toString (aside g),
    toString (used g), toString (percent g.have_ g.target), toString expect, toString met, toString months,
    join past, toString (caseNumber said), toString amount]

private def goal (has target : Int) (set : Int := 0) (due created : Option (Int × Int) := none)
    (moves : List Move := []) (pauses : List Pause := []) : Goal := ⟨has, target, set, due, created, moves, pauses⟩

private def fixed : List String := [
  row 0 33334 (goal 0 100000 0 (some (2, 31)) (some (0, 15))),           -- just as much is free as it needs
  row 0 500000 (goal 30000 100000 0 (some (2, 31)) (some (-1, 31))       -- a third of this month's entries was added up
    [⟨0, 28, 10000, .old⟩, ⟨0, 9, 20000, .aside⟩]),
  row 0 500000 (goal 90000 100000 0 (some (0, 30)) (some (-1, 3))        -- more came back than the part takes off
    [⟨-1, 5, 40000, .aside⟩, ⟨0, 3, 50000, .back⟩]),
  row 0 500000 (goal 0 120000),
  row 0 500000 (goal 0 120000 0 (some (0, 30))),
  row 0 500000 (goal 0 100000 0 (some (2, 31)) (some (0, 15))),          -- three months, $333.34 each
  row 0 20000 (goal 0 100000 0 (some (2, 31)) (some (0, 15))),           -- less free than that
  row 0 500000 (goal 33334 100000 0 (some (2, 31)) (some (-1, 31)) [⟨0, 1, 33334, .aside⟩]),
  row 0 500000 (goal 10000 100000 0 (some (2, 31)) (some (-1, 31)) [⟨0, 1, 10000, .aside⟩]),
  row 0 500000 (goal 0 100000 0 (some (3, 1)) (some (-1, 31))),          -- the first of a month is the end of the one before
  row 0 500000 (goal 0 100000 0 (some (3, 2)) (some (-1, 31))),
  row 1 1000000 (goal 40000 100000 0 (some (5, 20)) (some (-2, 1))       -- a purchase this month, in yen
    [⟨-2, 5, 50000, .aside⟩, ⟨-1, 31, 10000, .old⟩, ⟨0, 2, 20000, .spent⟩]),
  row 0 500000 (goal 30000 100000 0 (some (5, 20)) (some (-2, 1))        -- part of it came back
    [⟨-2, 5, 50000, .aside⟩, ⟨0, 2, 30000, .spent⟩, ⟨0, 9, 10000, .back⟩]),
  row 2 9000000 (goal 45000 100000 25000 none (some (-6, 1))             -- a set amount, met in some months, in dinars
    [⟨-6, 1, 25000, .aside⟩, ⟨-5, 28, 24999, .aside⟩, ⟨-3, 1, 25000, .aside⟩, ⟨-3, 9, 5000, .out⟩, ⟨-2, 1, 25000, .spent⟩, ⟨-1, 31, 1, .aside⟩]),
  row 0 500000 (goal 45000 100000 25000 none (some (-6, 2))              -- added on the second: that month does not count
    [⟨-6, 2, 45000, .opening⟩]),
  row 0 500000 (goal 30000 100000 10000 none (some (-6, 1)) [⟨-6, 3, 10000, .aside⟩, ⟨-4, 3, 10000, .aside⟩, ⟨-2, 3, 10000, .aside⟩]
    [⟨-5, 1, -4, 1⟩, ⟨-3, 30, -2, 1⟩]),                                   -- paused for a whole month and for one day
  row 0 500000 (goal 99999 100000 0 (some (0, 15)) (some (-3, 1))),      -- 99%, not 100%, on its very day
  row 0 500000 (goal 100000 100000 0 (some (4, 1)) (some (-3, 1))),
  row 0 500000 (goal 5000 100000 0 (some (4, 1)) none [⟨-30, 7, 40000, .old⟩, ⟨-26, 3, 5000, .aside⟩]), -- older than the line goes
  row 0 0 (goal 0 100000000000000 0 (some (1200, 1)) (some (-1, 1))),    -- the largest amount, a hundred years
  row 0 500000 (goal 0 7 0 (some (11, 28)) (some (-1, 1)))]              -- a cent a month is more than enough

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def random : List String := (randoms 1651 130).map fun s =>
  let has (k n : Nat) : Bool := pick s k % n == 0
  let small (k n : Nat) : Int := (pick s k % n : Nat)
  let top : Nat := if has 1 6 then 40000000000 else 60000
  let created : Option (Int × Int) := if has 2 4 then none else some (small 3 12 - 11, small 4 28 + 1)
  let created := created.map fun d => if d.1 = 0 then (0, min d.2 15) else d
  let count := pick s 5 % 8
  let moves : List Move := (List.range count).map fun i =>
    let k := 20 + 10 * i
    let month : Int := small k 9 - 8
    let day : Int := small (k + 1) (if month = 0 then 15 else 28) + 1
    let amount : Int := small (k + 2) top + 1
    match pick s (k + 3) % 10 with
    | 0 => ⟨month, day, amount, .spent⟩
    | 1 => ⟨month, day, amount, .back⟩
    | 2 => ⟨month, day, amount, .out⟩
    | 3 => ⟨month, 28, amount, .old⟩
    | 4 => ⟨month, day, amount, .opening⟩
    | _ => ⟨month, day, amount, .aside⟩
  -- mostly everything was written down, sometimes the goal has more than its entries say
  let sum := addUp Move.net (fun _ => true) moves
  let has' : Int := max sum 0 + (if has 6 4 then small 7 top else 0)
  let due : Option (Int × Int) := if has 8 4 then none else
    some (small 9 14, if has 10 4 then 1 else small 11 28 + 1)
  let due := due.map fun d => if d.1 = 0 then (0, max d.2 15) else d
  let set : Int := if has 12 3 then small 13 top + 1 else 0
  let pauses : List Pause := if has 14 3 then
      let from_ : Int := small 15 7 - 7
      [⟨from_, small 16 28 + 1, from_ + 1 + small 17 2, small 18 28 + 1⟩].filter fun p => p.toMonth < 0
    else []
  row (pick s 19 % 3) (small 90 (if has 92 2 then 2 * top else 30 * top)) (goal has' (small 91 (9 * top) + 1) set due created moves pauses)

def main (args : List String) : IO Unit := write args "goal-pages.tsv" (fixed ++ random)
