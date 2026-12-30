/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/allocation-pages.tsv for CashFlux.AllocationPages: a household with a checking and a
savings account, a card, an investment account and goals, an amount from checking, and what each place is to get.
Go test: internal/kernel/allocation/pages_model_test.go (TestAllocationPagesMatchTheProvedModel).

Columns: checking, savings, what is kept, goals as `target:have:a month:gets`, owed on the card, what the card,
the investment account and savings get, the amount | spare, free, what is offered, concern (0 none, 1 short,
2 spoken, 3 goals, 4 keep), its amount, the part of it that only moves to savings.
-/
import CashFlux.AllocationPages
import CashFlux.Testing

open CashFlux.Testing CashFlux.AllocationPages

private structure Wish where
  target : Nat
  has : Nat
  monthly : Nat
  gets : Nat

/-- What a goal still asks for this month when nothing was set aside for it since the first. -/
private def Wish.needs (g : Wish) : Nat := min g.monthly (g.target - g.has)

private def row (checking savings keep : Nat) (goals : List Wish) (owed card invest saves : Nat) (amount : Nat) : String :=
  let aside := (goals.map (·.has)).sum
  let asks := (goals.map Wish.needs).sum
  let spare : Int := (checking + savings : Nat) - (aside + asks : Nat)
  let free : Int := (checking : Int) - aside
  let places := goals.map (fun g => (⟨g.gets, g.needs, true⟩ : Place)) ++
    (if owed = 0 then [] else [⟨card, 0, true⟩]) ++ [⟨invest, 0, true⟩, ⟨saves, 0, false⟩]
  let (kind, much) : Nat × Int := match concern amount free spare asks keep places with
    | .none => (0, 0) | .short n => (1, n) | .spoken n => (2, n) | .goals n => (3, n) | .keep n => (4, n)
  let list := if goals.isEmpty then "-" else
    ",".intercalate (goals.map fun g => s!"{g.target}:{g.has}:{g.monthly}:{g.gets}")
  s!"{checking}\t{savings}\t{keep}\t{list}\t{owed}\t{card}\t{invest}\t{saves}\t{amount}\t{spare}\t{free}\t{available free (spare - keep)}\t{kind}\t{much}\t{if kind = 2 then CashFlux.AllocationPages.savings much places else 0}"

private def fixed : List String := [
  row 500000 0 0 [] 0 0 100000 0 100000,                                   -- nothing to say
  row 500000 0 0 [] 0 0 500000 0 500000, row 500000 0 0 [] 0 0 0 0 500001,  -- all of it, and a cent more
  row 500000 0 0 [⟨900000, 0, 30000, 30000⟩] 0 0 0 0 30000,                 -- just what the goal asks for
  row 500000 0 0 [⟨900000, 0, 30000, 30001⟩] 0 0 469999 0 500000,           -- a cent more than that
  row 500000 0 0 [⟨900000, 0, 30000, 0⟩] 0 0 470001 0 470001,               -- a cent of what the goal asks for
  row 500000 0 0 [⟨900000, 0, 30000, 0⟩, ⟨50000, 0, 60000, 50000⟩] 900000 420001 0 0 470001,
  row 500000 0 0 [⟨900000, 0, 30000, 30000⟩] 0 0 470000 0 500000,
  row 500000 0 100000 [] 0 0 400000 0 400000,                              -- just what is kept stays
  row 500000 0 100000 [] 0 0 400001 0 400001,                              -- a cent less stays
  row 500000 0 100000 [] 0 0 0 450000 450000,                              -- savings are kept too
  row 500000 0 0 [⟨900000, 0, 200000, 0⟩] 0 0 0 400000 400000,             -- only to savings, and more than can be spent
  row 500000 0 0 [⟨900000, 0, 200000, 0⟩] 0 0 350000 90000 440000,         -- too much for both
  row 500000 0 0 [⟨900000, 0, 200000, 0⟩] 0 0 450000 90000 540000,         -- more than there is
  row 500000 0 100000 [] 900000 400001 0 0 400001,
  row 500000 200000 100000 [] 900000 500000 0 0 500000,
  row 500000 0 600000 [] 0 0 1 0 1,                                        -- there is less than is kept already
  row 500000 0 0 [⟨700000, 450000, 100000, 0⟩] 0 0 1 0 1,                   -- goals ask for more than there is
  row 500000 0 100000 [⟨700000, 300000, 0, 150000⟩] 0 0 0 0 150000,
  row 500000 0 100000 [⟨700000, 300000, 50000, 0⟩, ⟨40000, 39000, 9000, 1000⟩] 100 100 0 0 1100]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def random : List String := (randoms 1681 120).map fun s =>
  let top := if pick s 1 % 7 == 0 then 20000000000 else 600000
  let checking := pick s 2 % top + 1000
  let savings := if pick s 3 % 2 == 0 then 0 else pick s 4 % top
  let keep := if pick s 5 % 2 == 0 then 0 else pick s 6 % top
  let goals := (List.range (pick s 7 % 3)).map fun i =>
    let k := 20 + 10 * i
    let has := if pick s k % 2 == 0 then 0 else pick s (k + 1) % (checking / 3)
    let target := has + pick s (k + 2) % top + 1
    let monthly := if pick s (k + 3) % 3 == 0 then 0 else pick s (k + 4) % (top / 3) + 1
    let need := min monthly (target - has)
    let gets := match pick s (k + 5) % 4 with
      | 0 => 0 | 1 => need | _ => pick s (k + 6) % (min (target - has) (checking / 3) + 1)
    (⟨target, has, monthly, gets⟩ : Wish)
  let owed := if pick s 8 % 2 == 0 then 0 else pick s 9 % top + 1
  let card := if pick s 10 % 2 == 0 then 0 else pick s 11 % (min owed (checking / 2) + 1)
  let invest := if pick s 12 % 2 == 0 then 0 else pick s 13 % (checking / 2)
  let saves := if pick s 14 % 3 != 0 then 0 else pick s 15 % (checking / 3)
  let all := (goals.map (·.gets)).sum + card + invest + saves
  row checking savings keep goals owed card invest saves (all + (if pick s 16 % 3 == 0 then pick s 17 % 5000 else 0) + (if all = 0 then 1 else 0))

def main (args : List String) : IO Unit := write args "allocation-pages.tsv" (fixed ++ random)
