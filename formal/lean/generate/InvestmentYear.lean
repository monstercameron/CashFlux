/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/investment-year.tsv for CashFlux.InvestmentYear. Today is the twentieth of June 2026.
  kind 0: accounts as `opening:rate:day/amount/kind;...` joined by `|` (kind 0 paid, 1 income, 2 cost, 3 a stated
          balance, 4 a transfer to or from the other account, 5 a transfer from outside), an index as
          `day:value,...` | the day the window opens, whether there is a year, what it earned, over how many
          months, whether the index can be compared, up to which day, the same money in it, and the gap
  kind 1: holdings as `word:written:worth`, what is not invested, wanted classes as `word:hundredths` (a dash
          for a split by industry) | the parts as `word:written:worth:percent`, word -1 for what is not invested
Go test: internal/kernel/investments/year_model_test.go (TestTheYearAndTheMixMatchTheProvedModel).
-/
import CashFlux.InvestmentYear
import CashFlux.Allocation
import CashFlux.Testing

open CashFlux.Testing CashFlux.InvestmentYear

/-- The days one to twelve months before the twentieth of June 2026. -/
private def ends : List Int := [-31, -61, -92, -120, -151, -182, -212, -243, -273, -304, -335, -365]

private def dash (parts : List String) (between : String) : String :=
  if parts.isEmpty then "-" else between.intercalate parts

private structure Raw where
  day : Int
  amount : Int
  code : Nat

private def Raw.entry (r : Raw) : Entry :=
  ⟨r.day, r.amount, match r.code with | 0 | 5 => .paid | 1 => .income | 2 => .spent | _ => .other⟩

private def yearRow (accounts : List (Int × Nat × List Raw)) (index : List Point) : String :=
  let all : List Account := accounts.map fun a => ⟨a.1, a.2.1, a.2.2.map Raw.entry⟩
  let first := (all.map fun a => firstDay a.entries).foldl min 1
  let from_ := if first > 0 then 0 else opens 365 first
  let has := decide (from_ < 0)
  let text := "|".intercalate (accounts.map fun a =>
    s!"{a.1}:{a.2.1}:{dash (a.2.2.map fun r => s!"{r.day}/{r.amount}/{r.code}") ";"}")
  let (ok, until_, same, gap) := match (if has then lastCompared index from_ else none) with
    | none => (0, 0, 0, 0)
    | some u => match compare index from_ u all with
      | none => (0, 0, 0, 0)
      | some (s, g) => (1, u, s, g)
  "\t".intercalate ["0", text, dash (index.map fun p => s!"{p.day}:{p.value}") ",", toString from_,
    if has then "1" else "0", toString (if has then earnedBy from_ all else 0),
    toString (monthsOf from_ (ends.take 11)), toString ok, toString until_, toString same, toString gap]

private def mixRow (holdings : List Holding) (rest : Nat) (wanted : Option (List (Nat × Nat))) : String :=
  let sorted := holdings.mergeSort fun a b => b.worth ≤ a.worth
  let parts := gather sorted
  let parts : List Part := match wanted with
    | none => parts
    | some w => withWanted parts (w.map Prod.fst)
  let percents := CashFlux.Allocation.allocate 100 (parts.map (·.worth) ++ [rest])
  let listed := (parts.zip percents).mergeSort fun a b => b.1.worth ≤ a.1.worth
  let out := listed.map (fun p => s!"{p.1.word}:{p.1.written}:{p.1.worth}:{p.2}")
    ++ [s!"-1:0:{rest}:{percents.getLastD 0}"]
  "\t".intercalate ["1", ",".intercalate (holdings.map fun h => s!"{h.word}:{h.written}:{h.worth}"), toString rest,
    match wanted with | none => "-" | some w => ",".intercalate (w.map fun x => s!"{x.1}:{x.2}"),
    ",".intercalate out]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def flat : List Point := [⟨-400, 100⟩, ⟨0, 100⟩]
private def grows : List Point := [⟨-400, 100⟩, ⟨-200, 110⟩, ⟨-30, 125⟩, ⟨-3, 120⟩]

private def fixedYears : List String := [
  yearRow [(100000, 1, [⟨-500, 0, 3⟩, ⟨-100, 50000, 0⟩, ⟨-50, 700, 1⟩, ⟨-20, -300, 2⟩, ⟨-1, 9000, 3⟩])] flat,
  yearRow [(100000, 1, [⟨-500, 0, 3⟩, ⟨-100, 50000, 0⟩, ⟨-50, -20000, 5⟩])] grows,
  yearRow [(100000, 1, [⟨-40, 25, 1⟩])] grows,                    -- the account began in the window
  yearRow [(100000, 1, [⟨-500, 0, 3⟩]), (70000, 2, [⟨-90, 0, 3⟩])] flat,  -- and so did the second one
  yearRow [(100000, 1, [⟨-500, 0, 3⟩, ⟨-10, -40000, 4⟩]), (0, 1, [⟨-500, 0, 3⟩, ⟨-10, 40000, 4⟩])] grows,
  yearRow [(100000, 1, [⟨-365, 500, 0⟩, ⟨-364, 700, 0⟩, ⟨0, 900, 1⟩])] grows, -- the first and the last day
  yearRow [(100000, 1, [⟨-500, 1, 1⟩, ⟨0, 5000, 0⟩])] grows,        -- a payment on the last day
  yearRow [(100000, 1, [⟨0, 900, 1⟩])] flat, yearRow [(100000, 1, [])] flat,  -- nothing is known before today
  yearRow [(100000, 1, [⟨-61, 900, 0⟩])] flat, yearRow [(100000, 1, [⟨-62, 900, 0⟩])] flat,
  yearRow [(100000, 1, [⟨-500, 1, 1⟩])] [⟨-300, 100⟩, ⟨0, 100⟩],   -- the index begins too late
  yearRow [(100000, 1, [⟨-500, 1, 1⟩, ⟨-4, 800, 0⟩])] [⟨-400, 100⟩, ⟨-8, 90⟩], -- it ended eight days ago
  yearRow [(100000, 1, [⟨-500, 1, 1⟩, ⟨-4, 800, 0⟩])] [⟨-400, 100⟩, ⟨-7, 90⟩], -- and seven days ago
  yearRow [(100000, 1, [⟨-500, 1, 1⟩])] [], yearRow [(100000, 1, [⟨-500, 1, 1⟩])] [⟨-400, 100⟩, ⟨-390, 100⟩]]

private def anyIndex (s : Nat) : List Point :=
  let step : Int := (pick s 2 % 90 : Nat)
  let all := (List.range (pick s 1 % 6 + 2)).map fun (i : Nat) =>
    (⟨-450 + (i : Int) * (step + 1), pick s (3 + i) % 900 + 50⟩ : Point)
  all.filter fun p => decide (p.day ≤ 0)

private def anyEntry (s j : Nat) : Raw :=
  let code := if pick s j % 5 = 4 then 5 else pick s j % 5
  let size : Int := (pick s (j + 1) % 90000 : Nat) + 1
  let takes := code == 2 || (code != 1 && pick s (j + 3) % 3 == 0)
  ⟨-((pick s (j + 2) % 480 : Nat) : Int), if takes then -size else size, code⟩

private def anyAccount (s k : Nat) : Int × Nat × List Raw :=
  ((pick s k % 900000 : Nat), pick s (k + 1) % 2 + 1,
    (List.range (pick s (k + 2) % 7)).map fun (i : Nat) => anyEntry s (k + 10 + 5 * i))

private def anyYear (s : Nat) : String :=
  let index := anyIndex s
  let a := anyAccount s 100
  let b := anyAccount s 200
  let day : Int := -((pick s 11 % 300 : Nat) : Int)
  if pick s 9 % 3 == 0 then yearRow [a] index
  else if pick s 9 % 3 == 1 && a.2.1 == b.2.1 then
    yearRow [(a.1, a.2.1, a.2.2 ++ [⟨day, -777, 4⟩]), (b.1, b.2.1, b.2.2 ++ [⟨day, 777, 4⟩])] index
  else yearRow [a, b] index

private def years : List String := fixedYears ++ (randoms 1701 60).map anyYear

private def mixes : List String :=
  let fixed := [
    mixRow [⟨1, 0, 5000⟩, ⟨1, 1, 3000⟩, ⟨2, 2, 1000⟩] 1000 none,
    mixRow [⟨1, 1, 5001⟩, ⟨1, 0, 5000⟩, ⟨0, 0, 7000⟩] 0 none,
    mixRow [⟨1, 0, 1000⟩, ⟨2, 0, 1001⟩, ⟨3, 0, 1002⟩] 0 none,
    mixRow [⟨1, 0, 5000⟩] 0 (some [(1, 6000), (2, 4000)]),
    mixRow [⟨1, 0, 5000⟩, ⟨3, 0, 100⟩] 900 (some [(2, 10000)]),
    mixRow [⟨2, 0, 40000000000⟩] 1 (some [(1, 3333), (2, 3333), (3, 3334)])]
  let random := (randoms 1702 50).map fun s =>
    let byClass := pick s 1 % 2 == 0
    let holdings := (List.range (pick s 2 % 6 + 1)).map fun i =>
      -- no two are worth the same, so that their order is known
      let word := pick s (10 + i) % 4
      ⟨if byClass then word + 1 else word, if byClass || word = 0 then 0 else pick s (20 + i) % 3,
        (pick s (30 + i) % 50000 + 1) * 8 + i⟩
    let holdings : List Holding := if holdings.any (·.word ≠ 0) then holdings else [⟨1, 0, 800⟩]
    let share := pick s 40 % 9999 + 1
    mixRow holdings (pick s 41 % 3 * 5000) (if byClass then some [(pick s 42 % 2 + 1, share), (pick s 43 % 2 + 5, 10000 - share)] else none)
  fixed ++ random

def main (args : List String) : IO Unit := write args "investment-year.tsv" (years ++ mixes)
