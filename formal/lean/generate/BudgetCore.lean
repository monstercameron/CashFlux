/-
SPDX-License-Identifier: MIT

Writes test vectors for core budgeting arithmetic (internal/budgeting):
- kind 0: PercentSpent, reaches, classify, classifyDirected, Evaluate
- kind 1: SummarizeRollupChecked (3 mixed spend/save/error rows)
- kind 2: PeriodRange and PeriodRangeAnchored (day-grid: weekly, biweekly, anchored)
- kind 3: PeriodRange (calendar: semimonthly, monthly, quarterly, yearly)
- kind 4: ProjectPace and ProjectBudgetPace
- kind 5: Generate5030WithRatesAndOverrides (50/30/20 targets + bucket distribution)
- kind 6: Zero-based ResolveAllocation
- kind 7: Zero-based FundingRead (Adjustable, Unfunded, Shortfall, ReceivedPct, ReduceToFitPct)
- kind 8: Zero-based split income attribution (ZeroBasedIncomeChecked by-source)
-/
import CashFlux.BudgetCore
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetCore

def stateNum : BudgetState → Nat
  | .ok => 0
  | .near => 1
  | .over => 2

def allocStateNum : AllocState → Nat
  | .none => 0
  | .empty => 1
  | .under => 2
  | .exact => 3
  | .over => 4

def dirOf (n : Nat) : Direction := if n % 2 = 0 then .spend else .save
def dirNum : Direction → Nat | .spend => 0 | .save => 1
def boolNum (b : Bool) : Nat := if b then 1 else 0

/-- Pad a list of strings with `"0"` to 18 fields uniformly. -/
def row19 (fields : List String) : String :=
  let padded := fields ++ List.replicate (19 - fields.length) "0"
  "\t".intercalate (padded.take 19)

/-- Kind 0: PercentSpent, reaches, classifyDirected, Evaluate.
Fields: 0, dir, tracking, limit, spent, nearBps, wantRem, wantPct, wantState, wantReaches -/
def evalVectors : List String :=
  let edges : List (Direction × Bool × Int × Int × Nat) :=
    [ (.spend, false, 10000, 7999, 8000),
      (.spend, false, 10000, 8000, 8000),
      (.spend, false, 10000, 10000, 8000),
      (.spend, false, 10000, 10001, 8000),
      (.spend, false, 10000, 0, 8000),
      (.spend, false, 10000, -500, 8000),
      (.spend, false, 0, 0, 8000),
      (.spend, false, 0, 1, 8000),
      (.spend, false, -500, 0, 8000),
      (.spend, false, -500, -500, 8000),
      (.spend, false, -500, -600, 8000),
      -- Float64 would round 7999999999999999 / 10000000000000000 to 0.8000000000000000!
      (.spend, false, 10000000000000000, 7999999999999999, 8000),
      (.spend, false, 10000000000000000, 8000000000000000, 8000),
      (.spend, false, 1, 2 ^ 60, 8000),
      (.spend, false, 1, -(2 ^ 60), 8000),
      (.spend, true, 10000, 15000, 8000),
      (.save, false, 10000, 0, 8000),
      (.save, false, 10000, 7999, 8000),
      (.save, false, 10000, 8000, 8000),
      (.save, false, 10000, 9999, 8000),
      (.save, false, 10000, 10000, 8000),
      (.save, false, 10000, 12000, 8000),
      (.save, false, 0, 0, 8000),
      (.save, true, 10000, 5000, 8000) ]
  let rand := (randoms 801 300).map fun s =>
    let dir := dirOf s
    let track := (s / 2) % 8 == 0
    let limMag : Int := draw (next s) 30
    let lim : Int := if (s / 16) % 7 = 0 then -limMag else limMag
    let spMag : Int := draw (next (s + 1)) 30
    let sp : Int := if (s / 64) % 9 = 0 then -spMag else spMag
    let bps := (s / 256) % 10001
    (dir, track, lim, sp, bps)
  (edges ++ rand).map fun (dir, track, lim, sp, bps) =>
    let r := evalStatus dir track lim sp bps
    let rch := reaches sp lim bps
    row19 ["0", toString (dirNum dir), toString (boolNum track), toString lim, toString sp,
      toString bps, toString r.remaining, toString r.pct, toString (stateNum r.state),
      toString (boolNum rch)]

/-- Kind 1: SummarizeRollupChecked over 2 rows (mix of spend, save, error, over, near, ok).
Fields: 1, err1, dir1, sp1, lim1, err2, dir2, sp2, lim2,
        wantExcl, wantOverC, wantNearC, wantSpent, wantLimit, wantOverM, wantSavBud, wantSavMov -/
def rollupVectors : List String :=
  (randoms 802 250).map fun s =>
    let mkRow := fun seed =>
      let err := seed % 5 == 0
      let dir := dirOf (seed / 5)
      let lim : Int := draw (next seed) 26
      let sp : Int := draw (next (seed + 1)) 26
      let st := classifyDirected dir sp lim 8000
      RollupRow.mk err dir sp lim (lim - sp) st
    let r1 := mkRow s
    let r2 := mkRow (next (s + 7))
    let res := summarizeRollup [r1, r2]
    row19 ["1", toString (boolNum r1.hasError), toString (dirNum r1.dir), toString r1.spent, toString r1.limit,
      toString (boolNum r2.hasError), toString (dirNum r2.dir), toString r2.spent, toString r2.limit,
      toString res.excluded, toString res.overCount, toString res.nearCount,
      toString res.spentMinor, toString res.limitMinor, toString res.overMinor,
      toString res.savingsBudgetedMinor, toString res.savingsMovedMinor]

/-- Kind 2: Day-grid PeriodRange & PeriodRangeAnchored (0=weekly, 1=biweekly, 2=biweekly-anchored).
Days are integer offsets from 2006-01-01 (Sunday = day 0, Monday 2006-01-02 = day 1).
Fields: 2, pkind, weekStart, anchorDay, refDay, wantStart, wantEnd -/
def dayPeriodVectors : List String :=
  let weeklyEdges := ([0, 1, 2, 3, 4, 5, 6] : List Nat).flatMap fun ws =>
    ([-15, -7, -1, 0, 1, 6, 7, 13, 14, 7470] : List Int).map fun d => (0, ws, (0 : Int), d)
  let biweeklyEdges : List (Nat × Nat × Int × Int) := ([0, 1, 2, 3, 4, 5, 6] : List Nat).flatMap fun (ws : Nat) =>
    let anc : Int := 1 + (((Int.ofNat ws) - 1 + 7) % 7)
    ([-30, -15, -14, -13, -1, 0, 1, 13, 14, 15, 7470] : List Int).map fun d => (1, ws, anc, d)
  let anchoredEdges : List (Nat × Nat × Int × Int) := ([-50, -1, 0, 100, 7460] : List Int).flatMap fun anc =>
    ([-29, -28, -15, -14, -13, -1, 0, 1, 13, 14, 15] : List Int).map fun off => (2, 1, anc, anc + off)
  let rand : List (Nat × Nat × Int × Int) := (randoms 803 200).map fun s =>
    let pk : Nat := s % 3
    let ws : Nat := (s / 3) % 7
    let ref : Int := Int.ofNat ((s / 21) % 20000) - 10000
    let anc : Int :=
      if pk = 1 then 1 + (((Int.ofNat ws) - 1 + 7) % 7)
      else Int.ofNat ((s / 500000) % 20000) - 10000
    (pk, ws, anc, ref)
  (weeklyEdges ++ biweeklyEdges ++ anchoredEdges ++ rand).map fun (pk, ws, anc, ref) =>
    let (st, en) := if pk = 0 then weeklyRange ws ref else biweeklyRange anc ref
    row19 ["2", toString pk, toString ws, toString anc, toString ref, toString st, toString en]

/-- Kind 3: Calendar PeriodRange (0=semimonthly, 1=monthly, 2=quarterly, 3=yearly).
Fields: 3, pkind, y, m, d, sy, sm, sd, ey, em, ed -/
def calPeriodVectors : List String :=
  let edges : List CalDate :=
    [ ⟨2024, 1, 1⟩, ⟨2024, 2, 15⟩, ⟨2024, 2, 16⟩, ⟨2024, 2, 29⟩,
      ⟨2025, 2, 28⟩, ⟨2026, 3, 31⟩, ⟨2026, 4, 1⟩, ⟨2026, 6, 15⟩,
      ⟨2026, 6, 16⟩, ⟨2026, 9, 30⟩, ⟨2026, 10, 1⟩, ⟨2026, 12, 15⟩,
      ⟨2026, 12, 16⟩, ⟨2026, 12, 31⟩ ]
  let edgeRows := ([0, 1, 2, 3] : List Nat).flatMap fun pk => edges.map fun dt => (pk, dt)
  let rand := (randoms 804 200).map fun s =>
    let pk := s % 4
    let y := 2000 + (s / 4) % 40
    let m := 1 + (s / 256) % 12
    let d := 1 + (s / 4096) % (daysInMonth y m)
    (pk, CalDate.mk y m d)
  (edgeRows ++ rand).map fun (pk, dt) =>
    let (s, e) :=
      match pk with
      | 0 => semimonthlyRange dt
      | 1 => monthlyRange dt
      | 2 => quarterlyRange dt
      | _ => yearlyRange dt
    row19 ["3", toString pk, toString dt.year, toString dt.month, toString dt.day,
      toString s.year, toString s.month, toString s.day,
      toString e.year, toString e.month, toString e.day]

/-- Kind 4: ProjectPace and ProjectBudgetPace (whole-day offsets from a base date).
Fields: 4, dir, spent, limit, posted, sched, spanDays, nowOff,
        lpProj, lpOver, lpOnTrack,
        bpProj, bpOver, bpOnTrack, bpCom, bpDom, bpEnded, bpEndedOver, days -/
def paceVectors : List String :=
  let edges : List (Direction × Int × Int × Int × Int × Int × Int × Nat) :=
    [ (.spend, 30000, 100000, 0, 0, 30, 15, 2),
      (.spend, 70000, 100000, 0, 0, 30, 15, 2),
      (.spend, 5000, 100000, 0, 0, 30, 0, 2),
      (.spend, 5000, 100000, 2000, 10000, 30, -3, 2),
      (.spend, 120000, 100000, 40000, 10000, 30, 30, 2),
      (.spend, 120000, 100000, 40000, 10000, 30, 35, 2),
      (.spend, 50000, 100000, 40000, 10000, 30, 15, 2),
      (.spend, 30000, 100000, 40000, 10000, 30, 15, 2), -- posted > spent clamps disc to 0
      (.spend, 101, 200, 50, 1, 30, 15, 2),             -- dominates boundary (odd)
      (.spend, 100, 200, 50, 0, 30, 15, 2),             -- dominates boundary (even)
      (.save, 40000, 100000, 0, 0, 30, 15, 2),
      (.save, 60000, 100000, 0, 0, 30, 15, 2),
      (.save, 80000, 100000, 0, 0, 30, 30, 2),
      (.save, 60000, 100000, 0, 0, 30, 15, 1),        -- what is put aside goes on after one day
      (.spend, 150000, 150000, 0, 0, 31, 26, 1),      -- rent that was paid once is not over
      (.spend, 150000, 150000, 0, 0, 31, 26, 2),
      (.spend, 150000, 160000, 0, 20000, 31, 26, 1),  -- a bill still due takes it over
      (.spend, 150001, 150000, 0, 0, 31, 26, 1),      -- over is over
      (.spend, 90000, 150000, 30000, 0, 31, 26, 0) ]
  let rand := (randoms 805 250).map fun s =>
    let dir := dirOf s
    let span : Int := 1 + (s / 2) % 365
    let nowOff : Int := ((s / 1024) % 400 : Nat) - 10
    let limit : Int := draw (next s) 22 + 1
    let spent : Int := draw (next (s + 1)) 22
    let posted : Int := draw (next (s + 2)) 20
    let sched : Int := draw (next (s + 3)) 20
    let days : Nat := draw (next (s + 4)) 2
    (dir, spent, limit, posted, sched, span, nowOff, days)
  (edges ++ rand).map fun (dir, spent, limit, posted, sched, span, nowOff, days) =>
    let lp := projectPace dir spent limit 0 span nowOff
    let bp := projectBudgetPace dir spent limit posted sched days 0 span nowOff
    row19 ["4", toString (dirNum dir), toString spent, toString limit,
      toString posted, toString sched, toString span, toString nowOff,
      toString lp.projected, toString lp.overBy, toString (boolNum lp.onTrack),
      toString bp.projected, toString bp.overBy, toString (boolNum bp.onTrack),
      toString bp.committed, toString (boolNum bp.committedDominates),
      toString (boolNum bp.periodEnded), toString bp.endedOverBy, toString days]

/-- Kind 5: Generate5030WithRatesAndOverrides (2 needs, 2 wants, 1 savings category).
Fields: 5, income, nw1, nw2, ww1, ww2, sw1,
        wantNT, wantWT, wantST, n1, n2, w1, w2, s1 -/
def split5030Vectors : List String :=
  let edges : List (Int × Int × Int × Int × Int × Int) :=
    [ (0, 100, 200, 50, 50, 100),
      (-5000, 100, 200, 50, 50, 100),
      (1, 0, 0, 0, 0, 0),
      (3, 1, 2, 0, 0, 0),
      (99, 0, 5, 3, 7, 10),
      (100001, 12000, 8000, 4000, 0, 3000),
      (333333, 0, 0, 1, 2, 0),
      (500000, 30000, 20000, 10000, 5000, 15000) ]
  let rand := (randoms 806 200).map fun s =>
    let inc : Int := draw (next s) 30
    let nw1 : Int := draw (next (s + 1)) 20
    let nw2 : Int := draw (next (s + 2)) 20
    let ww1 : Int := draw (next (s + 3)) 20
    let ww2 : Int := draw (next (s + 4)) 20
    let sw1 : Int := draw (next (s + 5)) 20
    (inc, nw1, nw2, ww1, ww2, sw1)
  (edges ++ rand).map fun (inc, nw1, nw2, ww1, ww2, sw1) =>
    let (nt, wt, st) := split5030Targets inc
    let ns := if inc ≤ 0 then [0, 0] else distributeChecked nt.toNat [nw1, nw2]
    let ws := if inc ≤ 0 then [0, 0] else distributeChecked wt.toNat [ww1, ww2]
    let ss := if inc ≤ 0 then [0] else distributeChecked st.toNat [sw1]
    row19 ["5", toString inc, toString nw1, toString nw2, toString ww1, toString ww2, toString sw1,
      toString nt, toString wt, toString st,
      toString (ns.getD 0 0), toString (ns.getD 1 0),
      toString (ws.getD 0 0), toString (ws.getD 1 0),
      toString (ss.getD 0 0)]

/-- Kind 6: Zero-based ResolveAllocation.
Fields: 6, income, rollover, budgeted, savings, spent,
        pool, unassigned, planPct, state, budPct, overPct, savPct, gapPct, markerPct, spentPct, axisMax -/
def allocVectors : List String :=
  let edges : List (Int × Int × Int × Int × Int) :=
    [ (0, 0, 500000, 0, 0),
      (-1000, 500, 100, 0, 0),
      (590000, 0, 0, 0, 0),
      (590000, 0, 300000, 0, 150000),
      (590000, 0, 590000, 0, 590000),
      (590000, 0, 300000, 290000, 200000),
      (590000, 0, 958250, 0, 400000),
      (500000, 90000, 300000, 400000, 700000),
      (500000, -100000, 400000, 0, 100000),
      (333333, 0, 111111, 77777, 500000),
      (100000, 0, 1, 0, 1) ]
  let rand := (randoms 807 250).map fun s =>
    let inc : Int := draw (next s) 26
    let rMag : Int := draw (next (s + 1)) 22
    let roll : Int := if (s / 4) % 5 = 0 then -rMag else rMag
    let bud : Int := draw (next (s + 2)) 26
    let sav : Int := draw (next (s + 3)) 25
    let sp : Int := draw (next (s + 4)) 26
    (inc, roll, bud, sav, sp)
  (edges ++ rand).map fun (inc, roll, bud, sav, sp) =>
    let r := resolveAllocation inc roll bud sav sp
    row19 ["6", toString inc, toString roll, toString bud, toString sav, toString sp,
      toString r.pool, toString r.unassigned, toString r.planPct, toString (allocStateNum r.state),
      toString r.budgetedPct, toString r.overPct, toString r.savingsPct, toString r.gapPct,
      toString r.markerPct, toString r.spentPct, toString r.axisMax]

/-- Kind 7: Zero-based FundingRead.
Fields: 7, expected, received, assigned, fixed,
        wantAdj, wantUnf, wantShort, wantRecPct, wantRedTenths -/
def fundingVectors : List String :=
  let edges : List (Int × Int × Int × Int) :=
    [ (1070916, 696100, 1070916, 0),
      (500000, 300000, 250000, 0),
      (200000, 100000, 150000, 50000),
      (200000, 40000, 150000, 50000),
      (100000, 1, 100000, 0),
      (100000, 10000, 100000, 0),    -- exact -90.0% boundary
      (100000, 9999, 100000, 0),     -- just past -90.0% -> declined (0)
      (0, 0, 0, 0),
      (100000, -5000, 100000, 0),
      (200000000000000000, 100000000000000000, 200000000000000000, 0) ]
  let rand := (randoms 808 250).map fun s =>
    let exp : Int := draw (next s) 26
    let rMag : Int := draw (next (s + 1)) 26
    let rcvd : Int := if (s / 8) % 9 = 0 then -rMag else rMag
    let asgn : Int := draw (next (s + 2)) 26
    let fix : Int := draw (next (s + 3)) 25
    (exp, rcvd, asgn, fix)
  (edges ++ rand).map fun (exp, rcvd, asgn, fix) =>
    row19 ["7", toString exp, toString rcvd, toString asgn, toString fix,
      toString (fundingAdjustable asgn fix), toString (fundingUnfunded asgn rcvd),
      toString (fundingShortfall exp rcvd), toString (fundingReceivedPct exp rcvd asgn),
      toString (reduceToFitTenths asgn fix rcvd)]

/-- Kind 8: Zero-based split income attribution (2 split lines + parent category).
Fields: 8, whole, s1Sel, s1Amt, s2Sel, s2Amt, parentSel, wantTotal -/
def splitIncomeVectors : List String :=
  (randoms 809 200).map fun s =>
    let a1 : Int := draw (next s) 22 + 1
    let a2 : Int := draw (next (s + 1)) 22 + 1
    let extra : Int := draw (next (s + 2)) 20
    let whole : Int := a1 + a2 + extra
    let sel1 := (s / 2) % 2 == 1
    let sel2 := (s / 4) % 2 == 1
    let selP := (s / 8) % 2 == 1
    let want := splitIncomeAttributed whole [(sel1, a1), (sel2, a2)] selP
    row19 ["8", toString whole, toString (boolNum sel1), toString a1,
      toString (boolNum sel2), toString a2, toString (boolNum selP), toString want]

def main (args : List String) : IO Unit := do
  write args "budget-core.tsv"
    (evalVectors ++ rollupVectors ++ dayPeriodVectors ++ calPeriodVectors ++
     paceVectors ++ split5030Vectors ++ allocVectors ++ fundingVectors ++ splitIncomeVectors)
