/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/goal-rounds.tsv for CashFlux.GoalRounds. Rounding up begins on the first of March.
  kind 0: purchases as `entered:day of March:cents` (entered 1 before and 2 after it was set aside), the days on
          which it is set aside and looked at again | what waits on the first day, and on the second
  kind 1: savings, checking, cents that a purchase of today lacks to a dollar, what goals need this month |
          what each gets, the total with the round-ups, whether they are in it, what is lacking, the case
          (0 nothing needed, 1 nothing free, 2 lacking, 3 enough)
  kind 2: what a goal has in dollars, in euros of two dollars, in a currency without a rate | what is free again
          (-1 for nothing), and whether a currency is missing
  kind 3: what a goal has, its target, its amount a month (0 for none) and another one | outcome (0 never, 1 reached in, 2 sooner, 3 later, 4 the same), by how many months, the months
          to the end with it and without it (-1 for never), how much more it is than there is, and what a goal before it
          gets of the $1,000 that are left in a month
Go test: internal/kernel/goals/rounds_model_test.go (TestSettingAsideTogetherMatchesTheProvedModel).
-/
import CashFlux.GoalRounds
import CashFlux.Testing

open CashFlux.Testing CashFlux.GoalRounds

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def bit (b : Bool) : String := if b then "1" else "0"

private def change (cents : Nat) : Nat := if cents % 100 = 0 then 0 else 100 - cents % 100

private def rounds (buys : List (Nat × Nat × Nat)) (t t' : Nat) : String :=
  let all : List (Nat × Buy) := (List.range buys.length).filterMap fun (i : Nat) =>
    (buys[i]?).map fun b => (b.1, (⟨i, b.2.1, change b.2.2⟩ : Buy))
  let seen := (all.filter fun b => b.1 = 1).map (·.2)
  let start : Rule := ⟨1, []⟩
  let first := waiting start t seen
  -- nothing is set aside, and nothing begins again, when nothing came together
  let rule := if first = 0 then start else after start t seen
  let text := if buys.isEmpty then "-" else ";".intercalate (buys.map fun b => s!"{b.1}:{b.2.1}:{b.2.2}")
  s!"0\t{text}\t{t}\t{t'}\t{first}\t{waiting rule t' (all.map (·.2))}"

private def plans (savings : Nat) (checking : Int) (ups : Nat) (needs : List Nat) : String :=
  let free := ((savings : Int) + checking).toNat
  let p := plan savings free ups needs
  let short := (p.gets.zip needs).any fun x => x.1 < x.2
  let case_ := if needs.sum = 0 then 0 else if free = 0 then 1 else if short then 2 else 3
  s!"1\t{savings}\t{checking}\t{ups}\t{",".intercalate (needs.map toString)}\t{",".intercalate (p.gets.map toString)}\t{p.total}\t{bit p.roundUp}\t{lacking free needs}\t{case_}"

private def freed (dollars euros yen : Nat) : String :=
  let any := dollars + euros + yen ≠ 0
  s!"2\t{dollars}\t{euros}\t{yen}\t{if any then toString (dollars + 2 * euros) else "-1"}\t{bit (yen ≠ 0)}"

/-- `first` is what a goal before this one gets of the $1,000 each month. -/
private def otherAfter (first has target now try_ : Nat) : String :=
  let missing := target - has
  let left := 100000 - first
  let too := min try_ missing - left
  -- an amount that is too much is judged as if there were enough, and so is the one of today beside it
  let gets (each : Nat) : Nat := if too = 0 then min each left else each
  let to (each : Nat) : Int := if gets each = 0 then -1 else (monthsTo missing (min (gets each) missing) : Nat)
  let (kind, months) : Nat × Nat :=
    if try_ = 0 then (0, 0) else if to now < 0 then (1, 0)
    else if to try_ < to now then (2, (to now - to try_).toNat)
    else if to now < to try_ then (3, (to try_ - to now).toNat) else (4, 0)
  let before := if try_ = 0 then -1 else to now
  s!"3\t{has}\t{target}\t{now}\t{try_}\t{kind}\t{months}\t{to try_}\t{before}\t{if try_ = 0 then 0 else too}\t{first}"

private def other : Nat → Nat → Nat → Nat → String := otherAfter 0

private def fixed : List String := [
  rounds [] 10 12, rounds [(1, 5, 150), (1, 10, 275), (2, 10, 310), (2, 11, 401)] 10 12,
  rounds [(1, 10, 150), (2, 10, 150)] 10 10,                 -- one more on the same day
  rounds [(1, 14, 150)] 10 14, rounds [(1, 14, 150), (1, 3, 250)] 10 14,  -- dated ahead
  rounds [(1, 5, 300)] 10 12, rounds [(2, 5, 350)] 10 12,       -- nothing was set aside, so the rule goes on
  rounds [(1, 9, 101), (2, 9, 350)] 10 12,                    -- entered late, for a day that is over
  plans 100000 0 0 [30000, 30000], plans 60000 0 0 [30000, 30000], plans 59999 0 0 [30000, 30000],
  plans 60000 500000 50 [30000, 30000], plans 60050 500000 50 [30000, 30000], plans 60000 (-20000) 0 [30000, 30000],
  plans 60000 (-60000) 0 [100], plans 5000 0 40 [0, 0], plans 0 5000 40 [100], plans 100 (-61) 40 [0],
  freed 0 0 0, freed 5000 0 0, freed 5000 700 0, freed 0 0 900, freed 100 1 900,
  other 0 120000 30000 40000, other 0 120000 30000 30000, other 0 120000 30000 20000, other 0 120000 30000 0,
  other 0 120000 0 30000, other 0 400000 50000 100000, other 0 400000 50000 100001, other 0 150000 50000 900000,
  other 119999 120000 30000 1, other 0 100001 50000 50001,
  otherAfter 60000 0 400000 50000 40000, otherAfter 60000 0 400000 50000 40001, otherAfter 60000 0 400000 10000 30000]

private def anyRow (s : Nat) : String :=
  match pick s 1 % 4 with
  | 0 | 1 =>
    if pick s 1 % 4 = 0 then
      let t := pick s 2 % 12 + 5
      rounds ((List.range (pick s 3 % 7)).map fun (i : Nat) =>
        (pick s (10 + i) % 2 + 1, pick s (20 + i) % 22 + 1, pick s (30 + i) % 900 + 1)) t (t + pick s 4 % 4)
    else plans (pick s 2 % 90000) ((pick s 3 % 120000 : Nat) - 30000) (if pick s 4 % 2 = 0 then 0 else pick s 5 % 99 + 1)
      ((List.range (pick s 6 % 4 + 1)).map fun (i : Nat) => if pick s (10 + i) % 4 = 0 then 0 else pick s (20 + i) % 50000 + 1)
  | 2 => freed (pick s 2 % 3 * (pick s 3 % 9000)) (pick s 4 % 2 * (pick s 5 % 9000)) (pick s 6 % 2 * (pick s 7 % 9000))
  | _ =>
    let target := pick s 2 % 900000 + 1000
    let has := pick s 3 % target
    let now := if pick s 4 % 5 = 0 then 0 else pick s 5 % 99000 + 1000
    otherAfter (if pick s 8 % 2 = 0 then 0 else pick s 9 % 80000 + 1) has target now (if pick s 6 % 9 = 0 then 0 else pick s 7 % 150000 + 1000)

def main (args : List String) : IO Unit := write args "goal-rounds.tsv" (fixed ++ (randoms 1741 130).map anyRow)
