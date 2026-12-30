/-
SPDX-License-Identifier: MIT

Writes lives of bills for `Fund.run`. A line has the months, and then what each of them counts. A month is what its due
days ask, what is back in the fund, what the next due day asks, the months until then, what a steady bill has before
and after it (or -1 twice), whether the bill has stopped, and what was paid in advance. What it counts is put aside,
free again, spent, and what is in the fund after it. And days of a month for `Fund.days`: amount, days, from, to, part.
Go: internal/smoothing/fund_model_test.go.
-/
import CashFlux.Fund
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Fund

def cells (values : List Int) : String := ",".intercalate (values.map toString)

def monthRow (m : Month) : String :=
  let (now, later) := match m.steady with
    | some (a, b) => ((a : Int), (b : Int))
    | none => (-1, -1)
  cells [m.due, m.back, m.next, m.left, now, later, if m.stops then 1 else 0, m.ahead]

def lifeRow (l : List Month) : String := Id.run do
  let mut fund := 0
  let mut out := #[]
  for m in l do
    let (rest, f) := step fund m
    out := out.push (cells [f.aside, f.free, f.lost, rest])
    fund := rest
  return ";".intercalate (l.map monthRow) ++ "\t" ++ ";".intercalate out.toList

/-- The months to a due day that is `left` months away, and the month of that day. -/
def cycle (ask left : Nat) : List Month :=
  (List.range left).map (fun k => ⟨0, 0, ask, left - k + 1, none, false, 0⟩) ++ [⟨ask, 0, 0, 0, none, false, 0⟩]

def stop (due ahead : Nat) : Month := ⟨due, 0, 0, 0, none, true, ahead⟩

/-- The histories that were worked out by hand: see the comments in the Go test. -/
def byHand : List (List Month) :=
  [(cycle 60000 5).take 2 ++ [stop 0 0],
   (cycle 60000 3).take 3 ++ [stop 0 60000],
   cycle 60000 1 ++ [steadyMonth 60000 12 2 0, stop 0 0],
   (cycle 60000 5).take 3 ++ cycle 90000 2,
   cycle 65000 12, cycle 100000 2, [stop 60000 0], (cycle 60000 1).take 1 ++ [stop 60000 0],
   (cycle 60000 5).take 4 ++ [{ (steadyMonth 60000 12 6 0) with back := 0, left := 3 }, { stop 0 0 with back := 100 }]]

def anyMonth (s : Nat) : Month :=
  let bits := if s % 3 = 0 then 6 else 30
  let ask := draw (next s) bits + 1
  match s / 64 % 8 with
  | 0 | 1 => ⟨ask, 0, 0, 0, none, false, 0⟩
  | 2 => stop 0 (draw (next (s + 1)) bits)
  | 3 => stop ask (draw (next (s + 1)) bits)
  | 4 => ⟨0, draw (next (s + 1)) bits, ask, next (s + 2) / 64 % 14 + 1, none, false, 0⟩
  | _ => ⟨0, 0, ask, next (s + 2) / 64 % 14 + 1, none, false, 0⟩

def lives : List String :=
  (byHand ++
   (randoms 91 60).map (fun s =>
     let every := [3, 6, 12].getD (s / 64 % 3) 12
     (List.range every).map (fun k => if k + 1 = every then ⟨draw s 25 + 1, 0, 0, 0, none, false, 0⟩ else steadyMonth (draw s 25 + 1) every (next s / 64 % 12) k)) ++
   (randoms 92 300).map (fun s => (randoms s (s / 64 % 12 + 1)).map anyMonth)).map lifeRow

def dayRows : List String :=
  (randoms 93 200).map fun s =>
    let n := next s / 64 % 31 + 1
    let a := next (s + 1) / 64 % (n + 1)
    let b := a + next (s + 2) / 64 % (n - a + 1)
    let amount : Int := if s / 64 % 4 = 0 then -(draw (next (s + 3)) 30 : Int) else draw (next (s + 3)) 30
    cells [amount, n, a, b, days amount n a b]

def main (args : List String) : IO Unit := do
  write args "bill-fund.tsv" lives
  write args "bill-fund-days.tsv" dayRows
