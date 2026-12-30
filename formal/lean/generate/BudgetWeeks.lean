/-
SPDX-License-Identifier: MIT

Writes budgets whose first day of the week and payday change up to three times, often in one week, and what their
periods and the amounts added to them are after that.
Go: internal/budgeting/budget_weeks_model_test.go.

A line: the rhythm before and since a day (-1: there was no other), that day, the first day, whether the budget says by
which weeks it counts, those weeks (first day, payday or -1), the day of an older change of the weeks or -1 and the
weeks before it, a list of (period, amount added), a list of
(day, first day of the week, payday or -1), a list of (day, first and last day of its period), and the list of added
amounts after it. Each list begins with its length. Day 0 is January 7, 2024.
-/
import CashFlux.BudgetWeeks
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetWeeks

def rhythm : Nat → Rhythm
  | 0 => .weekly
  | 1 => .biweekly
  | 2 => .semimonthly
  | 3 => .monthly
  | 4 => .quarterly
  | _ => .yearly

structure Change where
  day : Int
  grid : Grid

/-- A household that is asked for: the numbers of two rhythms, the day between them, the first day, and so on. -/
structure Story where
  before : Nat
  since : Nat
  parted : Int
  first : Int
  says : Bool
  home : Grid
  /-- The weeks before an older change of them, and its day. -/
  older : Option (Int × Grid) := none
  added : List (Int × Int)
  changes : List Change

def Story.budget (s : Story) : Budget :=
  { rhythm := rhythm s.since
    rhythms := if s.parted < 0 then [] else [(s.parted, rhythm s.since), (s.first, rhythm s.before)]
    grids := match s.says, s.older with
      | true, some (day, was) => [(day, s.home), (s.first, was)]
      | true, none => [(s.first, s.home)]
      | false, _ => []
    added := [] }

def monthOf (day : Int) : Int := (whole .monthly ⟨0, none⟩ day).1

/-- Amounts for one period are one amount, in the order of the periods. -/
def together (l : List (Int × Int)) : List (Int × Int) :=
  let keys := (l.map Prod.fst).mergeSort.eraseDups
  keys.map fun k => (k, ((l.filter fun x => x.1 == k).map Prod.snd).sum)

def gridText (g : Grid) : List Int := [(g.weekStart : Int), g.payday.getD (-1)]

def Story.line (s : Story) : String := Id.run do
  let start := s.budget
  let added := s.added.map fun (day, amount) => ((range start s.home day).1, amount)
  let mut b := { start with added := together added }
  let mut home := s.home
  for c in s.changes do
    b := changeGrid b home c.grid c.day (monthOf c.day)
    home := c.grid
  let last := (s.changes.getLast?.map (·.day)).getD 800
  let asked := [last - 402, last - 393, last - 45, last - 20, last - 13, last - 7, last - 3, last - 1, last, last + 1, last + 4, last + 9, last + 30]
  let periods := asked.flatMap fun d => let r := range b home d; [d, r.1, r.2]
  let list (l : List (Int × Int)) : List Int := (l.length : Int) :: l.flatMap fun (k, a) => [k, a]
  let fields : List Int := [(s.before : Int), (s.since : Int), s.parted, s.first, if s.says then 1 else 0] ++ gridText s.home ++
    (match s.older with
      | some (day, was) => day :: gridText was
      | none => [-1]) ++ list (together added) ++ ((s.changes.length : Int) :: s.changes.flatMap fun c => c.day :: gridText c.grid) ++
    ((asked.length : Int) :: periods) ++ list (together b.added)
  return "\t".intercalate (fields.map toString)

def sunday : Grid := ⟨0, none⟩
def monday : Grid := ⟨1, none⟩
def wednesday : Grid := ⟨3, none⟩

/-- Day 800 is Tuesday, March 17, 2026, and day 784 is Sunday, the first of that month. -/
def chosen : List Story :=
  let weekly (added : List (Int × Int)) (changes : List Change) : Story := ⟨0, 0, -1, 330, true, sunday, none, added, changes⟩
  [ weekly [(800, 5000), (790, 100), (807, -300)] [⟨800, monday⟩],
    weekly [(800, 5000), (790, 100), (807, -300)] [⟨800, monday⟩, ⟨800, sunday⟩],
    weekly [(800, 5000)] [⟨800, monday⟩, ⟨801, wednesday⟩, ⟨801, sunday⟩],
    weekly [(800, 5000)] [⟨800, monday⟩, ⟨807, sunday⟩],
    -- The week that runs began in the month before: the new one begins with the month.
    weekly [(815, 700), (814, 1)] [⟨815, wednesday⟩],
    weekly [(815, 700)] [⟨815, wednesday⟩, ⟨815, sunday⟩],
    weekly [(813, 700)] [⟨813, wednesday⟩, ⟨815, sunday⟩],
    -- Another payday, and the same one two weeks later.
    ⟨1, 1, -1, 330, true, ⟨0, some 760⟩, none, [(800, 5000), (820, 10)], [⟨800, ⟨0, some 774⟩⟩]⟩,
    ⟨1, 1, -1, 330, true, ⟨0, some 760⟩, none, [(800, 5000), (820, 10)], [⟨800, ⟨0, some 767⟩⟩]⟩,
    ⟨1, 1, -1, 330, true, ⟨0, some 760⟩, none, [(800, 5000)], [⟨800, ⟨0, some 767⟩⟩, ⟨801, ⟨0, some 760⟩⟩]⟩,
    -- A budget from an older version does not say by which weeks it counts.
    ⟨0, 0, -1, 330, false, sunday, none, [(800, 5000)], [⟨800, monday⟩, ⟨800, wednesday⟩]⟩,
    -- A month needs no weeks, but the two weeks before it did.
    ⟨1, 3, 784, 330, true, sunday, none, [(800, 5000), (770, 3)], [⟨800, monday⟩, ⟨801, sunday⟩]⟩,
    ⟨3, 0, 784, 330, true, sunday, none, [(800, 5000), (770, 3)], [⟨786, monday⟩]⟩,
    -- The weeks changed long ago, when the budget still counted by them.
    ⟨0, 3, 784, 330, true, monday, some (404, sunday), [(800, 5000)], [⟨800, wednesday⟩]⟩ ]

def gridFor (n : Nat) (day : Int) : Grid :=
  ⟨n % 7, if n / 7 % 2 == 0 then none else some (day + ((n / 14 % 29 : Nat) : Int) - 14)⟩

/-- Every fourth one keeps to the smallest steps, so that changes meet in one week and at the ends of months. -/
def drawn (r : Array Nat) : Story :=
  let pick (i n : Nat) : Nat := (r[i]! / 2 ^ 20) % n
  let day0 : Int := 790 + (pick 0 60 : Nat)
  let day1 : Int := day0 + (pick 1 9 : Nat)
  let day2 : Int := day1 + (pick 2 40 : Nat)
  let home := gridFor (pick 3 1000) 700
  let change (i : Nat) (day : Int) : Change :=
    ⟨day, if pick (i + 1) 4 == 0 then home else gridFor (pick i 1000) day⟩
  let since := if pick 4 3 == 0 then pick 5 6 else pick 5 2
  let parted : Int := if pick 6 3 == 0 then 700 + (pick 7 90 : Nat) else -1
  { before := pick 8 6, since, parted, first := 300 + (pick 9 40 : Nat), says := pick 10 5 != 0, home
    older := if pick 23 3 == 0 then some (380 + (pick 24 50 : Nat), gridFor (pick 25 1000) 700) else none
    added := [(day0, 100 + pick 11 9000), (day0 - 8, 1 + pick 12 900), (day0 + pick 13 30, 1 + pick 14 5000), (day0 + 40, -(pick 15 500 : Nat))]
    changes := ([change 16 day0, change 18 day1, change 20 day2]).take (1 + pick 22 3) }

def main (args : List String) : IO Unit := do
  let numbers := (randoms 20261228 (420 * 26)).toArray
  let random := (List.range 420).map fun i => (drawn (numbers.extract (i * 26) (i * 26 + 26))).line
  write args "budget-weeks.tsv" (chosen.map Story.line ++ random)
