/-
SPDX-License-Identifier: MIT

Writes the totals of nested categories that internal/kernel/categories compares its own with.
-/
import CashFlux.Categories
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Categories

/-- The category with a number: what is filed in it, and those that say they are in it. A category
always comes after the one it is in, so there are fewer than `fuel` steps. -/
def build (above : Array Int) (own : Array Int) : Nat → Nat → Tree
  | 0, i => .node own[i]! []
  | fuel + 1, i => .node own[i]! (((List.range above.size).filter fun j => above[j]! = (i : Int)).map (build above own fuel))

/-- what each is in, or -1; what is filed in each; the total of each -/
def rows : List String :=
  (randoms 57 200).map fun seed =>
    let size := seed / 2 ^ 20 % 12 + 1
    let above := (((randoms seed size).zipIdx).map fun (s, i) => ((s / 2 ^ 20 % (i + 1) : Nat) : Int) - 1).toArray
    let own := ((randoms (next seed) size).map fun s =>
      if s % 7 = 0 then (0 : Int) else if s % 3 = 0 then -(draw (next s) 30 : Int) else (draw (next s) 40 : Int)).toArray
    let totals := (List.range size).map fun i => total (build above own size i)
    let text (l : List Int) := ",".intercalate (l.map toString)
    s!"{text above.toList}\t{text own.toList}\t{text totals}"

def main (args : List String) : IO Unit := write args "category-totals.tsv" rows
