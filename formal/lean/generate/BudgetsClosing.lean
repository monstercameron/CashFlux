/-
SPDX-License-Identifier: MIT

Writes test vectors for month-close leftover sweeps (including transfer-paid bills),
earmark room capping & undo, multi-period Closing Over/Left totals (starting from periods),
CopyRaises idempotence & undo, and AdjustPreview totals.
Go: internal/kernel/budgets/closing_model_test.go.
-/
import CashFlux.BudgetsClosing
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetsClosing

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Part 1 (kind=0): Leftover sweep + MoveLeftover + Undo across 2 budgets (b1, b2) and a savings account.
b1 is monthly base-currency spending (limit 100000, spent sp1, transfer-paid bill pbt1).
b2 varies in (saving, rollover, weekly, envelope, missingRate, trackingOnly) with limit 100000 and spent sp2.
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
0, enabled, pooled, sp1, pbt1, sp2, b2Sav, b2Roll, b2Weekly, b2Env, b2Miss, b2Trk, acctBal, existingEarmark,
   hasFound, wantFound, wantAmount, wantEarmarkAfter, wantRoomAfter, cur -/
def sweepEdgeInputs : List (Nat × Bool × Bool × Int × Nat × Int × Bool × Bool × Bool × Bool × Bool × Bool × Int × Int) :=
  [ (0, true,  false, 60000,  0,      90000,  false, false, false, false, false, false, 100000, 0),     -- USD: 40k + 10k = 50k
    (1, true,  false, 60000,  0,      90000,  false, false, false, false, false, false, 100000, 0),     -- JPY (0 decimals): ¥40,000 + ¥10,000 = ¥50,000
    (2, true,  false, 60000,  0,      90000,  false, false, false, false, false, false, 100000, 0),     -- KWD (3 decimals): 40.000 + 10.000 = 50.000 KWD
    (1, true,  false, 20000,  50000,  90000,  false, false, false, false, false, false, 12000,  0),     -- JPY with transfer-paid bill & room cap
    (2, true,  false, 20000,  50000,  90000,  false, false, false, false, false, false, 100000, 90000), -- KWD with transfer-paid bill & earmark cap
    (0, true,  false, 0,      100000, 100000, false, false, false, false, false, false, 100000, 0),     -- R7-squad-2-1: full limit paid by transfer -> 0
    (0, true,  false, 20000,  50000,  90000,  false, false, false, false, false, false, 100000, 0),     -- b1 trulyLeft = 30k + b2 10k = 40k
    (0, true,  false, 60000,  50000,  90000,  false, false, false, false, false, false, 100000, 0),     -- b1 is 10k over, b2 has 10k left: nothing
    (0, true,  false, 60000,  0,      90000,  false, false, false, false, false, false, 12000,  0),     -- room caps at $120
    (0, true,  false, 60000,  0,      90000,  false, false, false, false, false, false, 100000, 90000), -- room caps at $100
    (0, true,  false, 60000,  0,      90000,  false, false, false, false, false, false, 50000,  50000), -- room = 0
    (0, true,  false, 60000,  0,      105000, false, false, false, false, false, false, 100000, 0),     -- b1 has 40k left, b2 is 5k over: 35k
    (0, true,  false, 103000, 0,      102000, false, false, false, false, false, false, 100000, 0),     -- none left
    (0, true,  false, 60000,  0,      90000,  true,  false, false, false, false, false, 100000, 0),     -- b2 saving excluded
    (0, true,  false, 60000,  0,      90000,  false, true,  false, false, false, false, 100000, 0),     -- b2 rollover excluded
    (0, true,  false, 60000,  0,      90000,  false, false, true,  false, false, false, 100000, 0),     -- b2 weekly excluded
    (0, true,  false, 60000,  0,      90000,  false, false, false, true,  false, false, 100000, 0),     -- b2 envelope excluded
    (0, true,  false, 60000,  0,      90000,  false, false, false, false, false, true,  100000, 0),     -- b2 trackingOnly excluded
    (1, true,  false, 60000,  0,      90000,  false, false, false, false, true,  false, 100000, 0),     -- JPY household + PLN missing rate -> error
    (2, true,  false, 60000,  0,      90000,  false, false, false, false, true,  false, 100000, 0),     -- KWD household + PLN missing rate -> error
    (0, true,  false, 60000,  0,      90000,  false, false, false, false, true,  false, 100000, 0),     -- b2 missing rate -> error
    (0, false, false, 60000,  0,      90000,  false, false, false, false, false, false, 100000, 0),     -- rule off
    (0, true,  true,  60000,  0,      90000,  false, false, false, false, false, false, 100000, 0) ]    -- pooled rollover on

def sweepRow (t : Nat × Bool × Bool × Int × Nat × Int × Bool × Bool × Bool × Bool × Bool × Bool × Int × Int) : String :=
  let (cur, en, pl, sp1, pbt1, sp2, b2S, b2R, b2W, b2E, b2M, b2T, bal, ear) := t
  let i1 : SweepItem := ⟨true, false, false, false, false, true, false, false, 100000, sp1, pbt1⟩
  let i2 : SweepItem := ⟨true, false, b2S, b2T, b2R, !b2W, b2E, b2M, if b2W then 400000 else 100000, sp2, 0⟩ -- four weeks ended in February
  let room := max 0 (bal - ear)
  match sweepFound en pl [i1, i2] with
  | none =>
    s!"0\t{bool01 en}\t{bool01 pl}\t{sp1}\t{pbt1}\t{sp2}\t{bool01 b2S}\t{bool01 b2R}\t{bool01 b2W}\t{bool01 b2E}\t{bool01 b2M}\t{bool01 b2T}\t{bal}\t{ear}\t0\t0\t0\t{ear}\t{room}\t{cur}"
  | some found =>
    let (moved, _, st') := moveLeftover found ⟨ear, room⟩
    s!"0\t{bool01 en}\t{bool01 pl}\t{sp1}\t{pbt1}\t{sp2}\t{bool01 b2S}\t{bool01 b2R}\t{bool01 b2W}\t{bool01 b2E}\t{bool01 b2M}\t{bool01 b2T}\t{bal}\t{ear}\t1\t{found}\t{moved}\t{st'.earmarked}\t{st'.room}\t{cur}"

def sweepRandoms : List String :=
  (randoms 741 60).map fun s =>
    let cur := s % 3
    let en := s % 10 != 0
    let pl := (s / 3) % 12 == 0
    let sp1 : Int := Int.ofNat (draw (next s) 17)
    let pbt1 : Nat := if (s / 2) % 3 == 0 then draw (next (s + 4)) 15 else 0
    let sp2 : Int := Int.ofNat (draw (next (s + 1)) 17)
    let b2S := (s / 5) % 8 == 0
    let b2R := (s / 7) % 8 == 0
    let b2W := (s / 11) % 8 == 0
    let b2E := (s / 13) % 8 == 0
    let b2M := (s / 17) % 10 == 0
    let b2T := (s / 19) % 10 == 0
    let bal : Int := Int.ofNat (draw (next (s + 2)) 17)
    let ear : Int := Int.ofNat (draw (next (s + 3)) 16)
    sweepRow (cur, en, pl, sp1, pbt1, sp2, b2S, b2R, b2W, b2E, b2M, b2T, bal, ear)

/-- Part 2 (kind=1): Multi-period Closing partition in February 2026:
- b1: monthly base-currency spending (base 50000 + lastTop, spent b1Sp, transfer-paid bill b1Pbt) + CopyRaises
- b2: weekly base-currency/PLN spending (base 10000 per week across 4 weeks ending in Feb 2026: w1Sp, w2Sp, w3Sp, w4Sp; b2Valid)
- b3: monthly base-currency saving (base 50000, spent b3Sp) — isolated
cur: 0 = USD (2 decimals), 1 = JPY (0 decimals), 2 = KWD (3 decimals).
Format:
1, b1Sp, b1Pbt, w1Sp, w2Sp, w3Sp, w4Sp, b2Valid, b3Sp, lastTop, nextBoost, nextTop,
   wantOver, wantLeft, wantMiss, wantCopied, wantNextBoostAfter, cur -/
def closingVectors : List String :=
  let edges : List (Nat × Int × Nat × Int × Int × Int × Int × Bool × Int × Int × Int × Int) :=
    [ -- R7-specialist-15-4: weekly $100 budget with $300 spent in Week 2 -> $200 over, $100 left (plus $500 of b1)
      (0, 0,     0,     0,     30000, 0,     0,     true,  50000, 0,   0,   0),
      -- JPY (0 decimals): weekly ¥10,000 budget with ¥30,000 spent in Week 2 -> ¥20,000 over, ¥60,000 left
      (1, 0,     0,     0,     30000, 0,     0,     true,  50000, 0,   0,   0),
      -- KWD (3 decimals): weekly 10.000 KWD budget with 30.000 KWD spent in Week 2 -> 20.000 KWD over, 60.000 KWD left
      (2, 0,     0,     0,     30000, 0,     0,     true,  50000, 0,   0,   0),
      -- JPY with transfer-paid bill & CopyRaises
      (1, 20000, 40000, 10000, 10000, 10000, 10000, true,  0,     100, 50,  0),
      -- KWD with invalid PLN budget & CopyRaises
      (2, 50500, 0,     0,     0,     0,     0,     false, 20000, 250, 0,   0),
      -- R7-specialist-15-4: weekly $100 budget with $300 spent in Week 4 -> $200 over, $100 left (plus $500 of b1)
      (0, 0,     0,     0,     0,     0,     30000, true,  50000, 0,   0,   0),
      -- R7-specialist-15-4: weekly overspent in two weeks ($150 W1, $300 W2) -> $250 over, nothing left
      (0, 50000, 0,     15000, 30000, 0,     0,     true,  50000, 100, 0,   0),
      -- R7-squad-2-1: monthly b1 $500 limit, $100 spent, $400 paid by transfer -> $0 left
      (0, 10000, 40000, 10000, 10000, 10000, 10000, true,  0,     0,   0,   0),
      -- R7-squad-2-1: monthly b1 $500 limit, $200 spent, $400 paid by transfer -> $100 over, taken off what is left
      (0, 20000, 40000, 10000, 10000, 10000, 10000, true,  0,     100, 50,  0),
      -- b2 invalid marks both totals missing
      (0, 50500, 0,     0,     0,     0,     0,     false, 20000, 250, 0,   0) ]
  let rands := (randoms 742 60).map fun s =>
    let cur := s % 3
    let b1Sp : Int := Int.ofNat (draw (next s) 16)
    let b1Pbt : Nat := if (s / 2) % 3 == 0 then draw (next (s + 6)) 14 else 0
    let w1Sp : Int := Int.ofNat (draw (next (s + 1)) 14)
    let w2Sp : Int := Int.ofNat (draw (next (s + 7)) 14)
    let w3Sp : Int := Int.ofNat (draw (next (s + 8)) 14)
    let w4Sp : Int := Int.ofNat (draw (next (s + 9)) 14)
    let b2V := (s / 3) % 7 != 0
    let b3Sp : Int := Int.ofNat (draw (next (s + 2)) 16)
    let lt : Int := if (s / 5) % 2 == 0 then Int.ofNat (draw (next (s + 3)) 12) else 0
    let nb : Int := if (s / 7) % 4 == 0 then Int.ofNat (draw (next (s + 4)) 10) else 0
    let nt : Int := if (s / 11) % 5 == 0 then Int.ofNat (draw (next (s + 5)) 10) else 0
    (cur, b1Sp, b1Pbt, w1Sp, w2Sp, w3Sp, w4Sp, b2V, b3Sp, lt, nb, nt)
  (edges ++ rands).map fun (cur, b1Sp, b1Pbt, w1Sp, w2Sp, w3Sp, w4Sp, b2V, b3Sp, lt, nb, nt) =>
    let b1 : ClosingBudget := ⟨false, false, [⟨true, 50000 + lt, b1Sp, b1Pbt⟩]⟩
    let b2 : ClosingBudget := ⟨false, false, [
      ⟨b2V, 10000, w1Sp, 0⟩,
      ⟨b2V, 10000, w2Sp, 0⟩,
      ⟨b2V, 10000, w3Sp, 0⟩,
      ⟨b2V, 10000, w4Sp, 0⟩
    ]⟩
    let b3 : ClosingBudget := ⟨true, false, [⟨true, 50000, b3Sp, 0⟩]⟩
    let c := closingTotals [b1, b2, b3]
    let (copied, st') := applyCopyRaise ⟨lt, nb, nt⟩
    s!"1\t{b1Sp}\t{b1Pbt}\t{w1Sp}\t{w2Sp}\t{w3Sp}\t{w4Sp}\t{bool01 b2V}\t{b3Sp}\t{lt}\t{nb}\t{nt}\t{c.overTotal}\t{closingLeft [b1, b2, b3]}\t{bool01 c.missing}\t{copied}\t{st'.nextBoost}\t{cur}"

def main (args : List String) : IO Unit := do
  write args "budgets-closing.tsv" (sweepEdgeInputs.map sweepRow ++ sweepRandoms ++ closingVectors)
