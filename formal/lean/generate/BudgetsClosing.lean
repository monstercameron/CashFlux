/-
SPDX-License-Identifier: MIT

Writes test vectors for month-close leftover sweeps, earmark room capping & undo,
Closing Over/Left totals, CopyRaises idempotence & undo, and AdjustPreview totals.
Go: internal/kernel/budgets/closing_model_test.go.
-/
import CashFlux.BudgetsClosing
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetsClosing

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Part 1 (kind=0): Leftover sweep + MoveLeftover + Undo across 2 budgets (b1, b2) and a savings account.
b1 is always monthly USD spending; b2 varies in (saving, rollover, weekly, envelope, missingRate).
Format:
0, enabled, pooled, b1Rem, b2Rem, b2Sav, b2Roll, b2Weekly, b2Env, b2Miss, acctBal, existingEarmark,
   hasFound, wantFound, wantAmount, wantEarmarkAfter, wantRoomAfter -/
def sweepEdgeInputs : List (Bool × Bool × Int × Int × Bool × Bool × Bool × Bool × Bool × Int × Int) :=
  [ (true,  false, 40000, 10000, false, false, false, false, false, 100000, 0),
    (true,  false, 40000, 10000, false, false, false, false, false, 12000,  0),     -- room caps at $120
    (true,  false, 40000, 10000, false, false, false, false, false, 100000, 90000), -- room caps at $100
    (true,  false, 40000, 10000, false, false, false, false, false, 50000,  50000), -- room = 0
    (true,  false, 40000, -5000, false, false, false, false, false, 100000, 0),     -- overspent b2 gives 0
    (true,  false, -3000, -2000, false, false, false, false, false, 100000, 0),     -- none left
    (true,  false, 40000, 10000, true,  false, false, false, false, 100000, 0),     -- b2 saving excluded
    (true,  false, 40000, 10000, false, true,  false, false, false, 100000, 0),     -- b2 rollover excluded
    (true,  false, 40000, 10000, false, false, true,  false, false, 100000, 0),     -- b2 weekly excluded
    (true,  false, 40000, 10000, false, false, false, true,  false, 100000, 0),     -- b2 envelope excluded
    (true,  false, 40000, 10000, false, false, false, false, true,  100000, 0),     -- b2 missing rate -> error
    (false, false, 40000, 10000, false, false, false, false, false, 100000, 0),     -- rule off
    (true,  true,  40000, 10000, false, false, false, false, false, 100000, 0) ]    -- pooled rollover on

def sweepRow (t : Bool × Bool × Int × Int × Bool × Bool × Bool × Bool × Bool × Int × Int) : String :=
  let (en, pl, r1, r2, b2S, b2R, b2W, b2E, b2M, bal, ear) := t
  let i1 : SweepItem := ⟨true, false, false, false, true, false, false, r1⟩
  let i2 : SweepItem := ⟨true, false, b2S, b2R, !b2W, b2E, b2M, r2⟩
  let room := max 0 (bal - ear)
  match sweepFound en pl [i1, i2] with
  | none =>
    s!"0\t{bool01 en}\t{bool01 pl}\t{r1}\t{r2}\t{bool01 b2S}\t{bool01 b2R}\t{bool01 b2W}\t{bool01 b2E}\t{bool01 b2M}\t{bal}\t{ear}\t0\t0\t0\t{ear}\t{room}"
  | some found =>
    let (moved, _, st') := moveLeftover found ⟨ear, room⟩
    s!"0\t{bool01 en}\t{bool01 pl}\t{r1}\t{r2}\t{bool01 b2S}\t{bool01 b2R}\t{bool01 b2W}\t{bool01 b2E}\t{bool01 b2M}\t{bal}\t{ear}\t1\t{found}\t{moved}\t{st'.earmarked}\t{st'.room}"

def sweepRandoms : List String :=
  (randoms 741 60).map fun s =>
    let en := s % 10 != 0
    let pl := (s / 3) % 12 == 0
    let r1 : Int := Int.ofNat (draw (next s) 16) - 5000
    let r2 : Int := Int.ofNat (draw (next (s + 1)) 16) - 5000
    let b2S := (s / 5) % 8 == 0
    let b2R := (s / 7) % 8 == 0
    let b2W := (s / 11) % 8 == 0
    let b2E := (s / 13) % 8 == 0
    let b2M := (s / 17) % 10 == 0
    let bal : Int := Int.ofNat (draw (next (s + 2)) 17)
    let ear : Int := Int.ofNat (draw (next (s + 3)) 16)
    sweepRow (en, pl, r1, r2, b2S, b2R, b2W, b2E, b2M, bal, ear)

/-- Part 2 (kind=1): Closing partition (3 budgets: spending b1, spending/invalid b2, saving b3)
+ CopyRaises on b1 (lastTopup, nextBoost, nextTopup).
Format:
1, r1, r2, b2Valid, r3Sav, lastTop, nextBoost, nextTop,
   wantOver, wantLeft, wantMiss, wantCopied, wantNextBoostAfter -/
def closingVectors : List String :=
  let edges : List (Int × Int × Bool × Int × Int × Int × Int) :=
    [ (-700, 5000,  true,  9000, 100,  0,   0),
      (-700, -200,  true,  9000, 100,  50,  0),  -- existing boost blocks copy
      (0,    0,     true,  5000, 0,    0,   0),
      (-500, 1000,  false, 2000, 250,  0,   0),  -- b2 invalid marks both missing
      (3000, 2000,  true,  -100, 500,  0,   0) ]
  let rands := (randoms 742 60).map fun s =>
    let r1 : Int := Int.ofNat (draw (next s) 15) - 10000
    let r2 : Int := Int.ofNat (draw (next (s + 1)) 15) - 10000
    let b2V := (s / 3) % 7 != 0
    let r3 : Int := Int.ofNat (draw (next (s + 2)) 14) - 2000
    let lt : Int := if (s / 5) % 2 == 0 then Int.ofNat (draw (next (s + 3)) 12) else 0
    let nb : Int := if (s / 7) % 4 == 0 then Int.ofNat (draw (next (s + 4)) 10) else 0
    let nt : Int := if (s / 11) % 5 == 0 then Int.ofNat (draw (next (s + 5)) 10) else 0
    (r1, r2, b2V, r3, lt, nb, nt)
  (edges ++ rands).map fun (r1, r2, b2V, r3, lt, nb, nt) =>
    let items : List ClosingItem :=
      [ ⟨false, true, r1⟩, ⟨false, b2V, r2⟩, ⟨true, true, r3⟩ ]
    let c := closingTotals items
    let (copied, st') := applyCopyRaise ⟨lt, nb, nt⟩
    s!"1\t{r1}\t{r2}\t{bool01 b2V}\t{r3}\t{lt}\t{nb}\t{nt}\t{c.overTotal}\t{c.leftTotal}\t{bool01 c.missing}\t{copied}\t{st'.nextBoost}"

def main (args : List String) : IO Unit := do
  write args "budgets-closing.tsv" (sweepEdgeInputs.map sweepRow ++ sweepRandoms ++ closingVectors)
