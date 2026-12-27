/-
SPDX-License-Identifier: MIT

Writes test vectors for yield checks:
  kind 0: internal/realizedrate (Measure, Shortfall)
  kind 1: internal/idlecash (Evaluate)
-/
import CashFlux.YieldChecks
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.YieldChecks

/-- Kind 0: realizedrate.Measure and realizedrate.Shortfall.
23 cols:
  0, opening, today, statedBps,
  p0d, p0a, p1d, p1a, p2d, p2a, p3d, p3a,
  c0d, c0a, c1d, c1a,
  wantKnown, wantRateNum, wantRateDen, wantTotal, wantPostings, wantDays, wantShortfall -/
def realizedVectors : List String :=
  let fmt (opening today : Int) (statedBps : Nat) (ps : List Posting) (cs : List Change) : String :=
    let res := measure ps opening cs today
    let sf := if isShortfall res statedBps 100 then 1 else 0
    let p0 := ps.getD 0 ⟨0, 0⟩
    let p1 := ps.getD 1 ⟨0, 0⟩
    let p2 := ps.getD 2 ⟨0, 0⟩
    let p3 := ps.getD 3 ⟨0, 0⟩
    let c0 := cs.getD 0 ⟨0, 0⟩
    let c1 := cs.getD 1 ⟨0, 0⟩
    let cols : List String :=
      [ "0", toString opening, toString today, toString statedBps,
        toString p0.day, toString p0.amount,
        toString p1.day, toString p1.amount,
        toString p2.day, toString p2.amount,
        toString p3.day, toString p3.amount,
        toString c0.day, toString c0.delta,
        toString c1.day, toString c1.delta,
        toString (if res.known then 1 else 0),
        toString res.rateNum, toString res.rateDen,
        toString res.totalMinor, toString res.postings, toString res.days,
        toString sf ]
    "\t".intercalate cols
  let edges : List String :=
    [ -- Standard 4 monthly postings (120 days), steady balance, shortfall vs 5.00%
      fmt 1000000 120 500 [⟨30, 1000⟩, ⟨60, 1000⟩, ⟨90, 1000⟩, ⟨120, 1000⟩] [⟨0, 0⟩, ⟨120, 500000⟩],
      -- Exact 30-day gap, today = last + 45 (NOT late yet) vs last + 46 (late!)
      fmt 1000000 165 500 [⟨30, 1000⟩, ⟨60, 1000⟩, ⟨90, 1000⟩, ⟨120, 1000⟩] [⟨0, 0⟩, ⟨0, 0⟩],
      fmt 1000000 166 500 [⟨30, 1000⟩, ⟨60, 1000⟩, ⟨90, 1000⟩, ⟨120, 1000⟩] [⟨0, 0⟩, ⟨0, 0⟩],
      -- Negative balance period then deposit (Reg DD zero floor)
      fmt (-100000) 120 400 [⟨30, 1000⟩, ⟨60, 1000⟩, ⟨90, 1000⟩, ⟨120, 1000⟩] [⟨60, 1100000⟩, ⟨90, -200000⟩],
      -- Overdrawn entire period -> unknown
      fmt (-50000) 120 400 [⟨30, 1000⟩, ⟨60, 1000⟩, ⟨90, 1000⟩, ⟨120, 1000⟩] [⟨10, -10000⟩, ⟨150, 5000000⟩],
      -- Only 2 postings on/before today -> unknown
      fmt 1000000 70 400 [⟨30, 1000⟩, ⟨60, 1000⟩, ⟨90, 1000⟩, ⟨120, 1000⟩] [⟨0, 0⟩, ⟨0, 0⟩],
      -- Short span (< 90 days) -> unknown
      fmt 1000000 60 400 [⟨15, 500⟩, ⟨30, 500⟩, ⟨45, 500⟩, ⟨60, 500⟩] [⟨0, 0⟩, ⟨0, 0⟩],
      -- Negative-signed posting magnitudes counted as abs; stated = 0 -> no shortfall
      fmt 1000000 120 0 [⟨30, -1000⟩, ⟨60, 1000⟩, ⟨90, -1000⟩, ⟨120, 1000⟩] [⟨0, 0⟩, ⟨0, 0⟩],
      -- Beating stated rate -> no shortfall
      fmt 1000000 120 400 [⟨30, 4000⟩, ⟨60, 4000⟩, ⟨90, 4000⟩, ⟨120, 4000⟩] [⟨0, 0⟩, ⟨0, 0⟩]
    ]
  let rand := (randoms 911 350).map fun s =>
    let step (k : Nat) : Nat := next (s + 17 * k) / 2 ^ 16
    let opening : Int := if step 1 % 8 = 0 then -((step 2 % 200000 : Nat) : Int)
                         else ((step 2 % 5000000 + 10000 : Nat) : Int)
    let gapStep : Nat := (step 3 % 35) + 15
    let d0 : Int := (step 4 % 40 : Nat)
    let d1 : Int := d0 + (gapStep : Int)
    let d2 : Int := d1 + (gapStep : Int) + ((step 5 % 5 : Nat) : Int)
    let d3 : Int := d2 + (gapStep : Int) + ((step 6 % 5 : Nat) : Int)
    let today : Int :=
      match step 7 % 5 with
      | 0 => d1 + 1 -- only 2 postings eligible
      | 1 => d3 -- right on last posting
      | 2 => d3 + (gapStep : Int) -- within 1.5 * gap
      | _ => d3 + 2 * (gapStep : Int) + ((step 8 % 60 : Nat) : Int) -- late
    let amt (k : Nat) : Int :=
      let m : Int := ((step k % 15000) + 10 : Nat)
      if step (k + 30) % 6 = 0 then -m else m
    let c0d : Int := d0 - 20 + ((step 13 % 180 : Nat) : Int)
    let c1d : Int := d0 - 10 + ((step 14 % 180 : Nat) : Int)
    let c0a : Int :=
      let m : Int := (step 15 % 1000000 : Nat)
      if step 16 % 2 = 0 then m else -m
    let c1a : Int :=
      let m : Int := (step 17 % 1000000 : Nat)
      if step 18 % 2 = 0 then m else -m
    let statedBps : Nat := if step 19 % 10 = 0 then 0 else (step 20 % 800) + 25
    fmt opening today statedBps
      [⟨d0, amt 9⟩, ⟨d1, amt 10⟩, ⟨d2, amt 11⟩, ⟨d3, amt 12⟩]
      [⟨c0d, c0a⟩, ⟨c1d, c1a⟩]
  edges ++ rand

/-- Kind 1: idlecash.Evaluate.
23 cols:
  1, liquid, committed, benchNum, benchDen, threshold,
  wantCommitted, wantIdle, wantAnnual, wantMonthly, wantFlag, 0..0 -/
def idleVectors : List String :=
  let fmt (inp : IdleInputs) : String :=
    let r := evaluateIdle inp
    let cols : List String :=
      [ "1", toString inp.liquid, toString inp.committed,
        toString inp.benchNum, toString inp.benchDen, toString inp.threshold,
        toString r.committedOut, toString r.idle,
        toString r.forgoneAnnual, toString r.forgoneMonthly,
        toString (if r.flag then 1 else 0),
        "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0" ]
    "\t".intercalate cols
  let edges : List String :=
    [ fmt ⟨1200000, 400000, 4375, 1000, 0⟩,
      fmt ⟨300000, 400000, 5, 1, 0⟩,
      fmt ⟨1000000, 100000, 0, 1, 0⟩,
      fmt ⟨440000, 400000, 4, 1, 0⟩,
      fmt ⟨450000, 400000, 4, 1, 0⟩,
      fmt ⟨100000, -999, 41, 10, -1⟩,
      fmt ⟨100, 100, 45, 10, -1⟩,
      fmt ⟨-50000, -100, 5, 1, -1⟩,
      fmt ⟨999, 0, 45, 10, 1000⟩,
      fmt ⟨1000, 0, 45, 10, 1000⟩,
      fmt ⟨(2 ^ 63 - 1 : Nat), 0, 1000, 1, -1⟩ ]
  let rand := (randoms 912 350).map fun s =>
    let step (k : Nat) : Nat := next (s + 23 * k) / 2 ^ 16
    let liquid : Int :=
      if step 1 % 8 = 0 then -((step 2 % 100000 : Nat) : Int)
      else ((draw (next (s + 3)) 34 : Nat) : Int)
    let committed : Int :=
      if step 4 % 7 = 0 then -((step 5 % 50000 : Nat) : Int)
      else ((draw (next (s + 6)) 32 : Nat) : Int)
    let benchDen : Nat :=
      match step 7 % 4 with
      | 0 => 1
      | 1 => 10
      | 2 => 100
      | _ => 1000
    let benchNum : Nat := if step 8 % 6 = 0 then 0 else (step 9 % (15 * benchDen)) + 1
    let threshold : Int :=
      match step 10 % 4 with
      | 0 => 0
      | 1 => -1
      | 2 => (step 11 % 200000 : Nat) + 1
      | _ => 50000
    fmt ⟨liquid, committed, benchNum, benchDen, threshold⟩
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "yield-checks.tsv" (realizedVectors ++ idleVectors)
