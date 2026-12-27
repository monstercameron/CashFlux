/-
SPDX-License-Identifier: MIT

Writes test vectors for forward projections:
  kind 0: internal/acctproject (Project, Series, FirstNegative)
  kind 1: internal/forecast (MonthlyNetChecked, ProjectChecked)
  kind 2: internal/budgetplan (ScaleMonthlyIncome)
  kind 3: internal/budgetplan (Project, PerBudget, TotalUnique)
-/
import CashFlux.Projections
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Projections

/-- Kind 0: acctproject.Project, Series, FirstNegative.
16 cols: 0, start, horizon, d0, a0, d1, a1, d2, a2, d3, a3, low, lowDay, endBal, firstNeg, sumIn -/
def acctVectors : List String :=
  let fmt (start : Int) (horizon : Nat) (ds : List Driver) : String :=
    let res := acctProject start horizon ds
    let ser := acctSeries start horizon ds
    let sumIn := (ser.map SeriesPoint.inAmt).sum
    let fn : Int := match res.firstNeg with | some d => (d : Int) | none => -1
    let d0 := ds.getD 0 ⟨0, 0⟩
    let d1 := ds.getD 1 ⟨0, 0⟩
    let d2 := ds.getD 2 ⟨0, 0⟩
    let d3 := ds.getD 3 ⟨0, 0⟩
    s!"0\t{start}\t{horizon}\t{d0.day}\t{d0.amount}\t{d1.day}\t{d1.amount}\t{d2.day}\t{d2.amount}\t{d3.day}\t{d3.amount}\t{res.low}\t{res.lowDay}\t{res.endBal}\t{fn}\t{sumIn}"
  let edges : List String :=
    [ -- Zero horizon ignores drivers; negative start still reports firstNeg = 0
      fmt (-500) 0 [⟨0, 1000⟩, ⟨1, -200⟩, ⟨2, 300⟩, ⟨3, 400⟩],
      fmt 500 0 [⟨0, -1000⟩, ⟨1, -200⟩, ⟨2, 300⟩, ⟨3, 400⟩],
      -- Negative start recovers on day 0, firstNeg is still day 0
      fmt (-100) 5 [⟨0, 5000⟩, ⟨2, -200⟩, ⟨3, 100⟩, ⟨5, 0⟩],
      -- Same-day outflow + larger inflow does NOT dip below zero
      fmt 1000 5 [⟨2, -5000⟩, ⟨2, 6000⟩, ⟨4, -1500⟩, ⟨6, -99999⟩],
      -- Overdue driver (day < 0) lands on day 0
      fmt 2000 4 [⟨-3, -2500⟩, ⟨1, 4000⟩, ⟨2, -500⟩, ⟨4, 100⟩],
      -- Exact zero closing balance is NOT negative
      fmt 1000 3 [⟨1, -1000⟩, ⟨2, 500⟩, ⟨3, -500⟩, ⟨4, -100⟩]
    ]
  let rand := (randoms 901 300).map fun s =>
    let step (k : Nat) : Nat := next (s + 13 * k) / 2 ^ 16
    let signed (k : Nat) (bound : Nat) : Int :=
      let m : Int := (step k % bound : Nat)
      if step (k + 50) % 2 = 0 then m else -m
    let start : Int := signed 1 200000
    let horizon : Nat := if step 2 % 15 = 0 then 0 else (step 2 % 14) + 1
    let mkD (i : Nat) : Driver :=
      let day : Int := ((step (3 + 2 * i) % 18 : Nat) : Int) - 2
      let amt : Int := signed (4 + 2 * i) 100000
      ⟨day, amt⟩
    fmt start horizon [mkD 0, mkD 1, mkD 2, mkD 3]
  edges ++ rand

/-- Kind 1: forecast.MonthlyNetChecked, ProjectChecked.
16 cols: 1, start, months, r0, r1, r2, m0, o0, m1, o1, m2, o2, net, first, mid, end -/
def forecastVectors : List String :=
  let fmt (start : Int) (months : Nat) (rs : List Int) (os : List (Nat × Int)) : String :=
    let net := monthlyNet rs
    let curve := forecastProject start rs os months
    let first := curve.head?.getD start
    let mid := curve.getD (months / 2) start
    let last := curve.getLast?.getD start
    let r0 := rs.getD 0 0
    let r1 := rs.getD 1 0
    let r2 := rs.getD 2 0
    let o0 := os.getD 0 (0, 0)
    let o1 := os.getD 1 (0, 0)
    let o2 := os.getD 2 (0, 0)
    s!"1\t{start}\t{months}\t{r0}\t{r1}\t{r2}\t{o0.1}\t{o0.2}\t{o1.1}\t{o1.2}\t{o2.1}\t{o2.2}\t{net}\t{first}\t{mid}\t{last}"
  let edges : List String :=
    [ fmt 100000 0 [50000, -30000, 0] [(1, 10000), (2, -5000), (3, 0)],
      fmt 0 6 [10000, -10000, 0] [(0, 99999), (3, -25000), (7, 88888)],
      fmt (-50000) 12 [25000, -10000, -5000] [(1, -10000), (1, 15000), (12, 30000)] ]
  let rand := (randoms 902 300).map fun s =>
    let step (k : Nat) : Nat := next (s + 19 * k) / 2 ^ 16
    let signed (k : Nat) (bound : Nat) : Int :=
      let m : Int := (step k % bound : Nat)
      if step (k + 40) % 2 = 0 then m else -m
    let start := signed 1 500000
    let months := step 2 % 16
    let rs := [signed 3 100000, signed 4 100000, signed 5 100000]
    let os := [(step 6 % 16, signed 7 150000), (step 8 % 16, signed 9 150000), (step 10 % 16, signed 11 150000)]
    fmt start months rs os
  edges ++ rand

/-- Calendar days in month `m` (1..12) of `year`. -/
def daysInMonth (year m : Nat) : Nat :=
  match m with
  | 1 | 3 | 5 | 7 | 8 | 10 | 12 => 31
  | 4 | 6 | 9 | 11 => 30
  | 2 => if (year % 4 = 0 && year % 100 ≠ 0) || year % 400 = 0 then 29 else 28
  | _ => 30

/-- Build `(days, monthDays)` segments for `[ (year, sm, sd), (year, em, ed) )` within one calendar year. -/
def segmentsWithinYear (year sm sd em ed : Nat) : List (Nat × Nat) :=
  if em < sm || (em = sm && ed ≤ sd) then []
  else if sm = em then [(ed - sd, daysInMonth year sm)]
  else
    let firstDays := daysInMonth year sm - sd + 1
    let firstSeg := (firstDays, daysInMonth year sm)
    let mids := (List.range (em - sm - 1)).map fun i =>
      let m := sm + 1 + i
      let md := daysInMonth year m
      (md, md)
    let lastSeg := if ed > 1 then [(ed - 1, daysInMonth year em)] else []
    firstSeg :: (mids ++ lastSeg)

/-- Kind 2: budgetplan.ScaleMonthlyIncome within a calendar year (including leap years).
16 cols: 2, monthly, year, sm, sd, em, ed, wantScaled, 0..0 -/
def scaleVectors : List String :=
  let fmt (monthly : Int) (year sm sd em ed : Nat) : String :=
    let segs := segmentsWithinYear year sm sd em ed
    let want := scaleMonthlyIncome monthly segs
    s!"2\t{monthly}\t{year}\t{sm}\t{sd}\t{em}\t{ed}\t{want}\t0\t0\t0\t0\t0\t0\t0\t0"
  let edges : List String :=
    [ -- Exact full months
      fmt 500000 2026 1 1 4 1,
      -- Leap year February exact full month vs half month
      fmt 300001 2024 2 1 3 1,
      fmt 300001 2024 2 1 2 15,
      fmt 300001 2024 2 15 3 1,
      -- Empty / reversed window
      fmt 500000 2026 5 10 5 10,
      fmt 500000 2026 6 1 5 1,
      -- Negative monthly income symmetry
      fmt (-100003) 2026 1 16 3 16,
      fmt 100003 2026 1 16 3 16 ]
  let rand := (randoms 903 250).map fun s =>
    let step (k : Nat) : Nat := next (s + 23 * k) / 2 ^ 16
    let mag : Int := (step 1 % 1000000 : Nat)
    let monthly : Int := if step 2 % 4 = 0 then -mag else mag
    let year : Nat := if step 3 % 2 = 0 then 2024 else 2026
    let sm : Nat := (step 4 % 11) + 1
    let em : Nat := sm + (step 5 % (12 - sm + 1))
    let sd : Nat := (step 6 % daysInMonth year sm) + 1
    let ed : Nat := (step 7 % daysInMonth year em) + 1
    fmt monthly year sm sd em ed
  edges ++ rand

/-- Kind 3: budgetplan.Project + goalMonthsSchedule + splitGoal + PerBudget + TotalUnique.
16 cols: 3, fromMonth, recCat0, recCat1, goalPart, goalLacks, sharedGoalPart, overlap,
         wantB1Year, wantB2Year, wantUniqueYear, wantB1First, wantB2First, wantUniqueFirst, wantGoalSum, 0 -/
def budgetPlanVectors : List String :=
  let fmt (fromMonth rec0 rec1 goalPart goalLacks sharedPart overlap : Nat) : String :=
    let remMonths := 12 - fromMonth
    let gSched := goalMonthsSchedule goalPart remMonths goalLacks
    let gSum := gSched.sum
    let shares := splitGoal sharedPart 2
    let sh0 := shares.getD 0 0
    let sh1 := shares.getD 1 0
    let covers1 : List Nat := if overlap = 1 then [0, 1] else [0]
    let covers2 : List Nat := [1]
    let monthRes (idx : Nat) : Int × Int × Int :=
      let gAmt := gSched.getD idx 0
      let catProj (c : Nat) : Int :=
        if c = 0 then (rec0 + gAmt : Nat)
        else if c = 1 then (rec1 : Nat)
        else 0
      let budGoal (b : Nat) : Int :=
        if b = 0 then (sh0 : Nat) else if b = 1 then (sh1 : Nat) else 0
      (perBudgetMonth catProj budGoal 0 covers1,
       perBudgetMonth catProj budGoal 1 covers2,
       totalUniqueMonth catProj budGoal [(0, covers1), (1, covers2)])
    let allMonths := (List.range remMonths).map monthRes
    let b1Year := (allMonths.map fun t => t.1).sum
    let b2Year := (allMonths.map fun t => t.2.1).sum
    let uYear := (allMonths.map fun t => t.2.2).sum
    let first := allMonths.head?.getD (0, 0, 0)
    s!"3\t{fromMonth}\t{rec0}\t{rec1}\t{goalPart}\t{goalLacks}\t{sharedPart}\t{overlap}\t{b1Year}\t{b2Year}\t{uYear}\t{first.1}\t{first.2.1}\t{first.2.2}\t{gSum}\t0"
  let edges : List String :=
    [ fmt 0 12000 5000 3000 10000 1001 0,
      fmt 0 12000 5000 3000 10000 1001 1,
      fmt 11 10000 2000 5000 3000 777 1,
      fmt 6 0 0 2500 0 1 0 ]
  let rand := (randoms 904 250).map fun s =>
    let step (k : Nat) : Nat := next (s + 29 * k) / 2 ^ 16
    let fromMonth := step 1 % 12
    let rec0 := step 2 % 50000
    let rec1 := step 3 % 50000
    let goalPart := (step 4 % 20000) + 1
    let goalLacks := step 5 % 150000
    let sharedPart := step 6 % 20000
    let overlap := step 7 % 2
    fmt fromMonth rec0 rec1 goalPart goalLacks sharedPart overlap
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "projections.tsv" (acctVectors ++ forecastVectors ++ scaleVectors ++ budgetPlanVectors)
