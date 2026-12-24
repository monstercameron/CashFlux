/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/retirement compares its figures with.
-/
import CashFlux.Retirement
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Retirement

/-- Return and inflation in hundredths of a percent, so the yearly factor is `(10000 + x) / 10000`. -/
def factor (x : Int) : Nat := (10000 + x).toNat

/-- balance, spending, years until, horizon, return, inflation; years paid, what is left, in today's money -/
def drawdowns : List String :=
  (randoms 41 1500).filterMap fun seed =>
    let spending := draw (next seed) 28 + 1
    let balance := if seed % 3 = 0 then spending * (seed / 7 % 50) else spending * (seed / 7 % 50) + draw (next (seed + 1)) 30
    let until' := next (seed + 2) / 2 ^ 20 % 45
    let horizon := next (seed + 3) / 2 ^ 20 % 50 + 1
    let returns : Int := (next (seed + 4) / 2 ^ 20 % 1700 : Nat) - 400
    let prices : Int := (next (seed + 5) / 2 ^ 20 % 900 : Nat) - 100
    let returns := if seed % 5 = 0 then 0 else returns
    let prices := if seed % 7 = 0 then 0 else prices
    let out := spend (convert (factor returns) 10000) balance (wants (factor prices) 10000 spending until' horizon)
    let left := if out.years = horizon then out.left else 0
    some s!"{balance}\t{spending}\t{until'}\t{horizon}\t{returns}\t{prices}\t{out.years}\t{left}\t{inToday (factor prices) 10000 left (until' + horizon)}"

/-- start, contribution, target, return, inflation; years, or -1 for never -/
def targets : List String :=
  (randoms 43 1200).map fun seed =>
    let start := draw (next seed) 34
    let contribution := draw (next (seed + 1)) 26
    let target := if seed % 3 = 0 then draw (next (seed + 2)) 36 + 1 else start + contribution * (seed / 7 % 80) + 1
    let returns : Int := (next (seed + 4) / 2 ^ 20 % 1700 : Nat) - 400
    let prices : Int := (next (seed + 5) / 2 ^ 20 % 900 : Nat) - 100
    -- The balances are worked out once each, not again from the start for every year.
    let balances := (List.range 120).foldl (init := #[(start : Int)]) fun done _ =>
      done.push (save (factor returns) 10000 contribution done.back!)
    let year := reach (fun y => balances[y]!) (inYear (factor prices) 10000 target) 121 0
    s!"{start}\t{contribution}\t{target}\t{returns}\t{prices}\t{match year with | some y => toString y | none => "-1"}"

def main (args : List String) : IO Unit := do
  write args "drawdown.tsv" drawdowns
  write args "independence.tsv" targets
