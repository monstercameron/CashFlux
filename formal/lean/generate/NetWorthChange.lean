/-
SPDX-License-Identifier: MIT

Writes test vectors for net-worth change windows and checked arithmetic (internal/nwchange),
calendar period math (internal/dateutil), and dashboard period resolutions (internal/period).
-/
import CashFlux.NetWorthChange
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.CardPayment CashFlux.NetWorthChange

def pad2 (n : Nat) : String :=
  if n < 10 then s!"0{n}" else toString n

def pad4 (n : Nat) : String :=
  if n < 10 then s!"000{n}"
  else if n < 100 then s!"00{n}"
  else if n < 1000 then s!"0{n}"
  else toString n

def fmtDate (d : CalDate) : String :=
  s!"{pad4 d.year}-{pad2 d.month}-{pad2 d.day}"

def signedInt (seed bits : Nat) : Int :=
  let m : Int := draw (next seed) bits
  if seed % 3 == 0 then -m else m

/-- Kind 0: nwchange.DeltaMinorChecked and nwchange.PercentChangeChecked.
Format (16 fields): 0, known, startMinor, endMinor, wantDeltaOK, wantDelta, wantPCErr, wantPCOK, wantPC, 0..0 -/
def changeVectors : List String :=
  let edges : List (Bool × Int × Int) :=
    [ (false, 100, 150), (false, 0, 0), (true, 0, 0), (true, 0, 500), (true, 0, -500),
      (true, 100, 150), (true, 100, 50), (true, 100, 100), (true, -100, -50),
      (true, -100, -150), (true, -100, 50), (true, 100, -50), (true, 3, 4),
      (true, -3, -4), (true, 1000000000000, 1500000000000), (true, -1000000000000, 500000000000) ]
  let rands := (randoms 1001 300).map fun (s : Nat) =>
    let known := s % 11 != 0
    let startM := if (s / 3) % 13 == 0 then 0 else signedInt (s + 1) 40
    let endM := if (s / 5) % 13 == 0 then startM else signedInt (s + 2) 40
    (known, startM, endM)
  (edges ++ rands).map fun (known, startM, endM) =>
    let c : Change := ⟨startM, endM, known⟩
    let (dOK, dVal) := match deltaMinorChecked c with
      | none => (0, 0)
      | some v => (1, v)
    let (pcErr, pcOK, pcVal) := match percentChangeChecked c with
      | none => (1, 0, 0)
      | some none => (0, 0, 0)
      | some (some v) => (0, 1, v)
    let kn := if known then 1 else 0
    s!"0\t{kn}\t{startM}\t{endM}\t{dOK}\t{dVal}\t{pcErr}\t{pcOK}\t{pcVal}\t0\t0\t0\t0\t0\t0\t0"

/-- Kind 1: nwchange.MonthToDate, PriorMonth, Months.
Format (16 fields): 1, nowDate, n, mtdSince, mtdUntil, pmSince, pmUntil, mnSince, mnUntil, 0..0 -/
def nwWindowVectors : List String :=
  let edgeDates : List CalDate :=
    [ ⟨2024, 1, 1⟩, ⟨2024, 2, 28⟩, ⟨2024, 2, 29⟩, ⟨2024, 3, 1⟩, ⟨2024, 12, 31⟩,
      ⟨2025, 2, 28⟩, ⟨2025, 3, 1⟩, ⟨2026, 1, 15⟩, ⟨2000, 2, 29⟩, ⟨2000, 3, 1⟩,
      ⟨2100, 2, 28⟩, ⟨2100, 3, 1⟩ ]
  let edgeNs : List Int := [-2, 0, 1, 2, 3, 12]
  let edges := edgeDates.flatMap fun dt => edgeNs.map fun n => (dt, n)
  let rands := (randoms 1002 250).map fun (s : Nat) =>
    let y := 1995 + (next s) % 120
    let m := 1 + (next (s + 1)) % 12
    let d := 1 + (next (s + 2)) % (daysInMonth y m)
    let n : Int := Int.ofNat ((next (s + 3)) % 26) - 1
    (⟨y, m, d⟩, n)
  (edges ++ rands).map fun (dt, n) =>
    let mtd := monthToDate dt
    let pm := priorMonth dt
    let mn := monthsWindow dt n
    s!"1\t{fmtDate dt}\t{n}\t{fmtDate mtd.since}\t{fmtDate mtd.until_}\t{fmtDate pm.since}\t{fmtDate pm.until_}\t{fmtDate mn.since}\t{fmtDate mn.until_}\t0\t0\t0\t0\t0\t0\t0"

/-- Kind 2: dateutil.AddMonthsClamped, WeekStart, FiscalMonthRange, DaysBetween, NextMonthlyDue.
Format (16 fields):
2, dateA, offset, ws, startDay, dateB, wantClamped, wantWeekStart, wantFiscS, wantFiscE, wantDays, wantNextDue, 0..0 -/
def dateutilVectors : List String :=
  let edges : List (CalDate × Int × Nat × Int × CalDate) :=
    [ (⟨2024, 1, 31⟩, 1, 1, 15, ⟨2024, 3, 1⟩),
      (⟨2024, 1, 31⟩, 2, 0, 31, ⟨2024, 1, 31⟩),
      (⟨2023, 1, 31⟩, 1, 6, 0, ⟨2024, 2, 29⟩),
      (⟨2024, 12, 31⟩, 2, 3, 28, ⟨2023, 12, 31⟩),
      (⟨2024, 3, 31⟩, -1, 4, 29, ⟨2024, 2, 28⟩),
      (⟨2024, 3, 31⟩, -2, 5, -5, ⟨2025, 3, 31⟩),
      (⟨2026, 6, 15⟩, 0, 1, 15, ⟨2026, 6, 1⟩),
      (⟨2026, 1, 1⟩, -1, 0, 1, ⟨2025, 12, 31⟩),
      (⟨2000, 2, 29⟩, 12, 2, 28, ⟨2001, 2, 28⟩),
      (⟨2100, 2, 28⟩, -12, 0, 40, ⟨2099, 2, 28⟩) ]
  let rands := (randoms 1003 400).map fun (s : Nat) =>
    let y1 := 1990 + (next s) % 120
    let m1 := 1 + (next (s + 1)) % 12
    let d1 := 1 + (next (s + 2)) % (daysInMonth y1 m1)
    let offset : Int := Int.ofNat ((next (s + 3)) % 49) - 24
    let ws := (next (s + 4)) % 7
    let startDay : Int := Int.ofNat ((next (s + 5)) % 35) - 2
    let y2 := 1990 + (next (s + 6)) % 120
    let m2 := 1 + (next (s + 7)) % 12
    let d2 := 1 + (next (s + 8)) % (daysInMonth y2 m2)
    (⟨y1, m1, d1⟩, offset, ws, startDay, ⟨y2, m2, d2⟩)
  (edges ++ rands).map fun (a, offset, ws, startDay, b) =>
    let clamped := addMonthsClamped a offset
    let wstart := weekStart a ws
    let (fs, fe) := fiscalMonthRange a startDay
    let db := daysBetween a b
    let due := nextMonthlyDue a startDay
    s!"2\t{fmtDate a}\t{offset}\t{ws}\t{startDay}\t{fmtDate b}\t{fmtDate clamped}\t{fmtDate wstart}\t{fmtDate fs}\t{fmtDate fe}\t{db}\t{fmtDate due}\t0\t0\t0\t0"

/-- Kind 3: period.Truncate, Step, Range across all 4 resolutions (0=week, 1=month, 2=quarter, 3=year).
Format (16 fields):
3, resCode, ws, fromDate, toDate, stepDelta, wantTrunc, wantStepped, wantRangeS, wantRangeE, 0..0 -/
def periodVectors : List String :=
  let toRes : Nat → Resolution
    | 0 => .week
    | 1 => .month
    | 2 => .quarter
    | _ => .year
  let edgeDates : List CalDate :=
    [ ⟨2026, 1, 1⟩, ⟨2026, 3, 31⟩, ⟨2026, 4, 1⟩, ⟨2026, 6, 17⟩,
      ⟨2026, 12, 31⟩, ⟨2024, 2, 29⟩, ⟨2024, 10, 1⟩ ]
  let edges := ([0, 1, 2, 3] : List Nat).flatMap fun rc =>
    edgeDates.map fun dt => (rc, 1, dt, ⟨2026, 7, 15⟩, (1 : Int))
  let rands := (randoms 1004 400).map fun (s : Nat) =>
    let rc := (next s) % 4
    let ws := (next (s + 1)) % 7
    let y1 := 2005 + (next (s + 2)) % 40
    let m1 := 1 + (next (s + 3)) % 12
    let d1 := 1 + (next (s + 4)) % (daysInMonth y1 m1)
    let y2 := 2005 + (next (s + 5)) % 40
    let m2 := 1 + (next (s + 6)) % 12
    let d2 := 1 + (next (s + 7)) % (daysInMonth y2 m2)
    let delta : Int := Int.ofNat ((next (s + 8)) % 9) - 4
    (rc, ws, ⟨y1, m1, d1⟩, ⟨y2, m2, d2⟩, delta)
  (edges ++ rands).map fun (rc, ws, fd, td, delta) =>
    let r := toRes rc
    let tr := periodTruncate r fd ws
    let st := periodStep r tr delta
    let (rs, re) := periodRange r fd td ws
    s!"3\t{rc}\t{ws}\t{fmtDate fd}\t{fmtDate td}\t{delta}\t{fmtDate tr}\t{fmtDate st}\t{fmtDate rs}\t{fmtDate re}\t0\t0\t0\t0\t0\t0"

def main (args : List String) : IO Unit := do
  write args "net-worth-change.tsv"
    (changeVectors ++ nwWindowVectors ++ dateutilVectors ++ periodVectors)
