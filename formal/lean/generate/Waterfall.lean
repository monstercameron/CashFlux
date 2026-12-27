/-
SPDX-License-Identifier: MIT

Writes test vectors for payday goal-funding waterfall (internal/waterfall.Compute).
3 goals across 2 accounts (acct 0 = none, acct 1 = "a1", acct 2 = "a2") so shared-account
XC7 caps, already-funded quotas, zero/negative income, zero/negative free balances, and
priority-order cascades are all exercised.
-/
import CashFlux.Waterfall
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Waterfall

/-- Build free-balance map for accounts 1 and 2. -/
def freeMap (f1 f2 : Int) : Nat → Int
  | 1 => f1
  | 2 => f2
  | _ => 0

/-- Find amount funded to goalId in plan lines (0 if skipped). -/
def lineFor (lines : List PlanLine) (gid : Nat) : Int :=
  match lines.find? (fun l => l.goalId == gid) with
  | some l => l.amount
  | none => 0

/-- Format: income, f1, f2,
    q1, af1, a1, q2, af2, a2, q3, af3, a3,
    wantFunded, wantRem, wantL1, wantL2, wantL3, wantLineCount -/
def makeVector (income f1 f2 q1 af1 q2 af2 q3 af3 : Int) (a1 a2 a3 : Nat) : String :=
  let goals : List GoalQuota :=
    [⟨1, q1, af1, a1⟩, ⟨2, q2, af2, a2⟩, ⟨3, q3, af3, a3⟩]
  let p := compute income goals (freeMap f1 f2)
  let fields :=
    [ toString income, toString f1, toString f2,
      toString q1, toString af1, toString a1,
      toString q2, toString af2, toString a2,
      toString q3, toString af3, toString a3,
      toString p.funded, toString p.remainder,
      toString (lineFor p.lines 1), toString (lineFor p.lines 2), toString (lineFor p.lines 3),
      toString p.lines.length ]
  "\t".intercalate fields

def edgeVectors : List String :=
  [ makeVector 0 50000 50000 10000 0 10000 0 10000 0 1 1 2,
    makeVector (-500) 50000 50000 10000 0 10000 0 10000 0 1 1 2,
    makeVector 240000 500000 0 20000 0 15000 0 30000 0 1 1 1,
    makeVector 25000 1000000 0 20000 0 20000 0 20000 0 1 1 1,
    makeVector 100000 40000 0 30000 0 30000 0 30000 0 1 1 1,
    makeVector 100000 40000 25000 30000 0 30000 0 30000 0 1 1 2,
    makeVector 100000 100000 100000 20000 15000 20000 20000 20000 25000 1 1 2,
    makeVector 50000 (-1000) 50000 20000 0 20000 0 20000 0 1 0 2,
    makeVector 100000 100000 100000 0 0 (-500) 0 10000 0 1 1 2,
    makeVector (2 ^ 60) (2 ^ 59) (2 ^ 59) (2 ^ 58) 0 (2 ^ 58) 0 (2 ^ 58) 0 1 1 2 ]

def randVectors : List String :=
  (randoms 901 1200).map fun s =>
    let incMag : Int := draw (next s) 28
    let income : Int := if s % 11 = 0 then -incMag else incMag
    let f1Mag : Int := draw (next (s + 1)) 27
    let f1 : Int := if (s / 11) % 7 = 0 then -f1Mag else f1Mag
    let f2Mag : Int := draw (next (s + 2)) 27
    let f2 : Int := if (s / 77) % 7 = 0 then -f2Mag else f2Mag
    let q1 : Int := draw (next (s + 3)) 26
    let af1 : Int := draw (next (s + 4)) 25
    let q2 : Int := draw (next (s + 5)) 26
    let af2 : Int := draw (next (s + 6)) 25
    let q3 : Int := draw (next (s + 7)) 26
    let af3 : Int := draw (next (s + 8)) 25
    let a1 := (s / 3) % 3
    let a2 := (s / 9) % 3
    let a3 := (s / 27) % 3
    makeVector income f1 f2 q1 af1 q2 af2 q3 af3 a1 a2 a3

def main (args : List String) : IO Unit := do
  write args "waterfall.tsv" (edgeVectors ++ randVectors)
