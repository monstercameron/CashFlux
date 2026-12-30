/-
SPDX-License-Identifier: MIT

Writes test vectors for zero-based monthly proposals (`Proposal`: StartNow, StartSplit,
Max ceiling, RestID, fixed/running/kept rows, missing rates, deleted income categories).
Go: internal/kernel/budgets/proposal_model_test.go.
-/
import CashFlux.BudgetsProposal
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetsProposal

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Part 1 (kind=0): `propose` with 3 budgets (b0=Needs, b1=Wants, b2=Saving/Rest) + savings account.
b0 is fixed (Kept) when b0Kept=1; b2 is RestID when restB2=1.
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
0, income, incMiss, incGone, acct, hasMax, maxLim,
   b0Amt, b0Kept, b0Miss, b1Amt, b2Amt, restB2,
   wantFixed, wantTotal, wantNoRoom, wantTakesRest, wantB2 (0 unless restB2=1), hasUnassigned, wantUnassigned, cur -/
def proposeEdgeInputs : List (Nat × Int × Bool × Bool × Nat × Option Nat × Nat × Bool × Bool × Nat × Nat × Bool) :=
  [ (0, 300000, false, false, 5000,  none,        100000, false, false, 50000, 20000, false),
    (1, 300000, false, false, 5000,  none,        100000, false, false, 50000, 20000, true),  -- JPY (0 decimals) with RestID
    (2, 300000, false, false, 5000,  some 200000, 100000, false, false, 50000, 20000, true),  -- KWD (3 decimals) with Max & RestID
    (1, 300000, true,  false, 5000,  none,        100000, false, false, 50000, 20000, true),  -- JPY + missing PLN income rate
    (2, 300000, false, false, 5000,  none,        100000, false, true,  50000, 20000, true),  -- KWD + missing PLN budget rate
    (0, 300000, false, false, 5000,  none,        100000, false, false, 50000, 20000, true),
    (0, 300000, false, false, 5000,  some 100000, 40000,  true,  false, 50000, 20000, false),
    (0, 300000, false, false, 5000,  some 40000,  40000,  true,  false, 50000, 20000, false), -- noRoom
    (0, 300000, false, false, 5000,  some 200000, 100000, false, false, 50000, 20000, true),  -- rest capped by Max
    (0, 300000, false, false, 5000,  some 100000, 100000, false, false, 50000, 20000, true),  -- shrink leaves 0 for rest
    (0, 300000, false, false, 5000,  none,        400000, true,  false, 50000, 20000, true),  -- over income -> rest = 0
    (0, 0,      false, false, 5000,  none,        100000, false, false, 50000, 20000, true),  -- no income -> unassigned=none
    (0, 50000,  false, true,  5000,  none,        10000,  false, false, 10000, 10000, true),  -- carriedIn>0, gone cats & inc=0 -> unassigned=none!
    (0, 300000, true,  false, 5000,  none,        100000, false, false, 50000, 20000, true),  -- income missing rate
    (0, 300000, false, false, 5000,  none,        100000, false, true,  50000, 20000, true),  -- b0 missing rate
    (0, 0,      false, false, 0,     some 60000,  40000,  true,  false, 10000, 50000, true),  -- no income: the row for the rest shrinks
    (0, 0,      false, false, 5000,  some 60000,  50000,  false, false, 50000, 50000, true),  -- no income: all of them shrink
    (1, 300000, true,  false, 5000,  some 60000,  50000,  false, false, 50000, 50000, true),  -- income missing a rate, with Max & RestID
    (2, 300000, false, false, 5000,  some 60000,  50000,  false, true,  50000, 50000, true),  -- b0 missing a rate, with Max & RestID
    (0, 100000, false, false, 0,     some 100000, 50000,  false, false, 50000, 0,     false) ]

def proposeRow (t : Nat × Int × Bool × Bool × Nat × Option Nat × Nat × Bool × Bool × Nat × Nat × Bool) : String :=
  let (cur, inc, incM, incGone, acct, maxO, b0, b0K, b0M, b1, b2, rB2) := t
  let rows : List Row :=
    [ ⟨true, b0M, !b0K, false, true, b0⟩,
      ⟨true, false, true, false, true, b1⟩,
      ⟨true, false, true, rB2, true, b2⟩ ]
  let out := propose inc (!incM) (!incGone) acct false maxO rows
  let (hasM, mVal) := match maxO with | none => (0, 0) | some m => (1, m)
  let (hasU, uVal) := match out.unassigned with | none => (0, (0 : Int)) | some u => (1, u)
  -- The row for the rest is the last flexible one when nobody can say what the rest is.
  let b2Gets := if !rB2 then 0 else if out.takesRest then out.restAmount else out.freeAmounts.getLastD 0
  s!"0\t{inc}\t{bool01 incM}\t{bool01 incGone}\t{acct}\t{hasM}\t{mVal}\t{b0}\t{bool01 b0K}\t{bool01 b0M}\t{b1}\t{b2}\t{bool01 rB2}\t{out.fixed}\t{out.total}\t{bool01 out.noRoom}\t{bool01 out.takesRest}\t{b2Gets}\t{hasU}\t{uVal}\t{cur}"

def proposeRandoms : List String :=
  (randoms 731 80).map fun s =>
    let cur := s % 3
    let inc : Int := if s % 10 == 0 then 0 else Int.ofNat (draw (next s) 19 + 1000)
    let incM := (s / 3) % 13 == 0
    let incGone := (s / 5) % 13 == 0
    let acct := draw (next (s + 1)) 14
    let b0 := draw (next (s + 2)) 17 + 100
    let b0K := (s / 7) % 3 == 0
    let b0M := (s / 11) % 13 == 0
    let b1 := draw (next (s + 3)) 17 + 100
    let b2 := draw (next (s + 4)) 17 + 100
    let rB2 := (s / 17) % 2 == 0
    let maxO : Option Nat := if (s / 19) % 2 == 0 then some (draw (next (s + 5)) 19 + 500) else none
    proposeRow (cur, inc, incM, incGone, acct, maxO, b0, b0K, b0M, b1, b2, rB2)

/-- Part 2 (kind=1): `StartSplit` 50/30/20 with 1 Needs budget, 1 Wants budget, 1 Saving budget + savings account.
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
1, income, acct, bN, bW, bS, wantN, wantW, wantS, wantTotal, wantUnassigned, cur -/
def splitVectors : List String :=
  let edges : List (Nat × Nat × Nat × Nat × Nat × Nat) :=
    [ (0, 300000, 5000,  100000, 50000, 20000),
      (1, 300001, 5000,  100000, 50000, 20000), -- JPY (0 decimals), odd yen
      (2, 300001, 5000,  100000, 50000, 20000), -- KWD (3 decimals), odd fils
      (1, 100000, 30000, 10000,  10000, 10000), -- JPY accounts > 20%
      (2, 99999,  1000,  1000,   1000,  1000),  -- KWD 99.999 dinars
      (0, 100000, 0,     30000,  20000, 10000),
      (0, 100000, 30000, 10000,  10000, 10000), -- accounts > 20% -> over-proposes by $100
      (0, 100001, 0,     100,    100,   100),   -- odd cent
      (0, 99999,  1000,  1000,   1000,  1000) ]
  let rands := (randoms 732 40).map fun s =>
    let cur := s % 3
    let inc := draw (next s) 19 + 1000
    let acct := draw (next (s + 1)) 15
    let bN := draw (next (s + 2)) 16 + 100
    let bW := draw (next (s + 3)) 16 + 100
    let bS := draw (next (s + 4)) 16 + 100
    (cur, inc, acct, bN, bW, bS)
  (edges ++ rands).map fun (cur, inc, acct, bN, bW, bS) =>
    let ts := splitTargets inc
    let wN := ts.getD 0 0
    let wW := ts.getD 1 0
    let wS := ts.getD 2 0 - acct
    let tot := splitTotal inc 0 0 acct [bN] [bW] [bS]
    let unass : Int := (inc : Int) - (tot : Int)
    s!"1\t{inc}\t{acct}\t{bN}\t{bW}\t{bS}\t{wN}\t{wW}\t{wS}\t{tot}\t{unass}\t{cur}"

def main (args : List String) : IO Unit := do
  write args "budgets-proposal.tsv" (proposeEdgeInputs.map proposeRow ++ proposeRandoms ++ splitVectors)
