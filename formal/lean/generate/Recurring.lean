/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/recurringview compares
its arithmetic with.
-/
import CashFlux.Recurring
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Recurring

def signed (l : List Int) : String := ",".intercalate (l.map toString)

/-- amount, times a year, by year, by month -/
def regulars : List String :=
  let small := (edges ++ [5, 6, 7, 17, 18, 19, -6, -18]).flatMap fun a => [365, 52, 26, 24, 12, 4, 1].map fun t => (a, t)
  let random := (randoms 21 1500).map fun s =>
    let size : Int := (draw (next s) 62 : Nat)
    (if s % 2 = 0 then size else -size, [365, 52, 26, 24, 12, 4, 1].getD (s / 16 % 7) 1)
  (small ++ random).filterMap fun (a, t) =>
    let y := yearly a t
    if fits y then some s!"{a}\t{t}\t{y}\t{monthly y}" else none

/-- cash at the start, what moves on each day (days end with ;), balances, lowest balance -/
def forecasts : List String :=
  (randoms 22 1500).map fun s =>
    let start : Int := (draw (next s) 50 : Nat) - (draw (next (next s)) 40 : Nat)
    let days := (randoms (next (next (next s))) (s / 16 % 9 + 1)).map fun d =>
      (randoms d (d / 64 % 4)).map fun e => if e % 3 = 0 then (draw e 45 : Int) else -(draw e 45 : Int)
    let balances := play start days
    let first := balances.headD start
    s!"{start}\t{"".intercalate (days.map fun d => signed d ++ ";")}\t{signed balances}\t{low first balances}"

def main (args : List String) : IO Unit := do
  write args "regular.tsv" regulars
  write args "forecast.tsv" forecasts
