/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.BillOptimize to formal/lean/vectors/bill-optimize.tsv:
  kind 0: billsched.OptimizeChecked & Suggest (raw/smart lows, floor, moves, suggestions)
  kind 1: recurring.Move window bounds (normal, overdue, short-month/leap-day)
  kind 2: recurring.lowWithout (moving a bill past an income day, JPY/KWD/USD)

Go tests:
  - internal/billsched/optimize_model_test.go (TestOptimizeAndSuggestMatchTheProvedModel)
  - internal/kernel/recurring/move_window_model_test.go (TestMoveWindowAndLaterMatchTheProvedModel)
-/
import CashFlux.BillOptimize
import CashFlux.Coming
import CashFlux.Testing

open CashFlux.Testing CashFlux.BillOptimize
open CashFlux.Coming (CalDate Cadence Schedule)

private def boolNum (b : Bool) : String := if b then "1" else "0"

private def fmtNats (xs : List Nat) : String :=
  ",".intercalate (xs.map toString)

/-- Sort indices of movable items descending by `(amount, -id)`, matching `billsched.Optimize`. -/
private def movableOrder (items : List BillItem) : List Nat :=
  let indexed := (List.range items.length).filterMap fun i =>
    match items[i]? with
    | some it => if it.movable then some (i, it.amount, it.id) else none
    | none => none
  let sorted := indexed.mergeSort fun a b =>
    if a.2.1 != b.2.1 then b.2.1 ≤ a.2.1
    else a.2.2 ≤ b.2.2
  sorted.map Prod.fst

/-- Kind 0: billsched.OptimizeChecked + Suggest.
Format (12 cols):
0, start, incomePerPayday, horizon, minKeep, paydays(csv), items(csv id:amt:due:mov),
   wantRawLow, wantSmartLow, wantFloor, wantSmartAssign(csv), wantBestSug(csv idx:newDay:gain) -/
private def optimizeVectors : List String :=
  let row (start : Int) (inc horizon : Nat) (minKeep : Int) (paydays : List Nat) (items : List BillItem) : String :=
    let rawAssign := items.map fun it => clampDay horizon it.due
    let rawLow := curveLow start (walkDays start inc paydays items rawAssign horizon)
    let floor := optFloor rawLow minKeep
    let order := movableOrder items
    let smartAssign := optimizeAssign start inc paydays items order horizon minKeep
    let smartLow := curveLow start (walkDays start inc paydays items smartAssign horizon)
    let itemsStr := ",".intercalate (items.map fun it => s!"{it.id}:{it.amount}:{it.due}:{boolNum it.movable}")
    let sugs := (List.range items.length).filterMap fun i =>
      match bestSuggestFor start inc paydays items rawAssign rawLow horizon i with
      | none => none
      | some (nd, gn) => some (i, nd, gn)
    let sugStr := ",".intercalate (sugs.map fun s => s!"{s.1}:{s.2.1}:{s.2.2}")
    s!"0\t{start}\t{inc}\t{horizon}\t{minKeep}\t{fmtNats paydays}\t{itemsStr}\t{rawLow}\t{smartLow}\t{floor}\t{fmtNats smartAssign}\t{sugStr}"
  let edges : List String := [
    -- Classic crunch: bills due day before payday -> raw low negative, smart never worsens, Suggest finds gain
    row 10000 100000 30 0 [0, 14, 28] [⟨0, 120000, 13, true⟩, ⟨1, 40000, 13, false⟩],
    -- Two bills stacked on second paycheck, ample cash -> balances across paychecks
    row 1000000 100000 30 0 [0, 14] [⟨0, 50000, 27, true⟩, ⟨1, 50000, 27, true⟩],
    -- minKeep > 0 below rawLow: fronting 80000 dips below rawLow (100000 -> 80000) while staying >= minKeep (50000)
    row 100000 60000 30 50000 [0, 14] [⟨0, 80000, 20, true⟩, ⟨1, 20000, 20, true⟩],
    -- minKeep > 0 ABOVE rawLow: floor = rawLow, never worsens shortfall
    row 10000 50000 30 80000 [0, 14] [⟨0, 45000, 13, true⟩, ⟨1, 40000, 20, true⟩],
    -- Overdue bill (due = -5) clamped to day 0, immovable stays on due day
    row 50000 100000 30 0 [5, 19] [⟨0, 20000, -5, true⟩, ⟨1, 30000, 10, false⟩],
    -- Large amounts (JPY/KWD scale ~10^11)
    row 50000000000 100000000000 30 10000000000 [0, 14] [⟨0, 40000000000, 25, true⟩, ⟨1, 35000000000, 25, true⟩],
    -- Zero income, negative start (overdrawn)
    row (-20000) 0 20 0 [0, 10] [⟨0, 15000, 15, true⟩]
  ]
  let rand := (randoms 1621 25).map fun s =>
    let step (k : Nat) : Nat := next (s + 37 * k) / 2 ^ 16
    let start : Int := ((step 1 % 300000 : Nat) : Int) - 30000
    let inc : Nat := (step 2 % 150000) + 10000
    let horizon : Nat := 30
    let minKeep : Int := if step 3 % 3 == 0 then 0 else ((step 4 % 100000 : Nat) : Int)
    let p0 := step 5 % 7
    let paydays := [p0, p0 + 14].filter fun p => p ≤ horizon
    let n := (step 6 % 3) + 1
    let items := (List.range n).map fun i =>
      let amt := (step (10 + i) % 80000) + 1000
      let due : Int := ((step (20 + i) % 34 : Nat) : Int) - 3
      let mov := step (30 + i) % 3 != 0
      ⟨i, amt, due, mov⟩
    row start inc horizon minKeep paydays items
  edges ++ rand

/-- Kind 1: the days a payment can be put on, for real rhythms and dates.
Format (7 cols):
1, cadence, nextDue, today, wantHasWindow(0/1), wantFrom, wantTo -/
private def moveWindowVectors : List String :=
  let base : CalDate := ⟨2024, 1, 1⟩
  let two (n : Nat) : String := if n < 10 then s!"0{n}" else toString n
  let date (d : CalDate) : String := s!"{d.year}-{two d.month}-{two d.day}"
  -- days since the first of March of the year 0, and back
  let number (d : CalDate) : Int :=
    let y := if d.month ≤ 2 then d.year - 1 else d.year
    let m : Int := if d.month ≤ 2 then d.month + 9 else d.month - 3
    365 * y + y / 4 - y / 100 + y / 400 + (153 * m + 2) / 5 + d.day
  let dayOf (n : Int) : CalDate := CashFlux.Coming.addDaysNat base (n - number base).toNat
  let row (c : Cadence × String) (next today : CalDate) : String :=
    let r : Schedule := ⟨c.1, next, 0, (0, 0)⟩
    match moveWindow (number today) (number (r.dueBefore next)) (number (r.dueAfter next)) with
    | none => s!"1\t{c.2}\t{date next}\t{date today}\t0\t-\t-"
    | some (fr, to) => s!"1\t{c.2}\t{date next}\t{date today}\t1\t{date (dayOf fr)}\t{date (dayOf to)}"
  let monthly := (Cadence.monthly, "monthly")
  let cadences := [(Cadence.daily, "daily"), (.weekly, "weekly"), (.biweekly, "biweekly"), (.fourWeeks, "every-4-weeks"),
    (.semimonthly, "semimonthly"), monthly, (.quarterly, "quarterly"), (.twiceAYear, "twice-a-year"), (.yearly, "yearly")]
  [ row monthly ⟨2026, 3, 25⟩ ⟨2026, 3, 18⟩,                 -- not before today
    row monthly ⟨2026, 5, 25⟩ ⟨2026, 3, 18⟩,                 -- the payment before it is still to come
    row monthly ⟨2026, 3, 1⟩ ⟨2026, 3, 31⟩,                  -- only today is left
    row monthly ⟨2026, 3, 1⟩ ⟨2026, 4, 1⟩,                   -- the next one is due already
    row monthly ⟨2026, 3, 31⟩ ⟨2026, 3, 1⟩,                  -- between two short months
    row monthly ⟨2028, 1, 31⟩ ⟨2028, 1, 2⟩,                  -- up to the leap day
    row (.daily, "daily") ⟨2026, 3, 18⟩ ⟨2026, 3, 18⟩ ]
    ++ (randoms 1634 40).map fun s =>
      let step (k : Nat) : Nat := next (s + 41 * k) / 2 ^ 16
      let today := CashFlux.Coming.addDaysNat ⟨2026, 1, 1⟩ (step 1 % 800)
      let next := CashFlux.Coming.subDaysNat (CashFlux.Coming.addDaysNat today (step 2 % 60)) (step 3 % 40)
      row (cadences.getD (step 4 % 9) monthly) next today

/-- Kind 2: recurring lowWithout (moving a bill past an income day).
Format (7 cols):
2, curIdx(0=USD,1=JPY,2=KWD), startBal, billDay, billAmt(<0), incDay, incAmt(>0), wantOrigLow, wantNewLow, wantGain -/
private def lowWithoutVectors : List String :=
  let row (cur : Nat) (start : Int) (billDay : Nat) (billAmt : Int) (incDay : Nat) (incAmt : Int) : String :=
    -- 15-day horizon 0..14
    let days := (List.range 15).foldl (fun (acc : List (Int × Int) × Int) d =>
      let b' := acc.2 + (if d == billDay then billAmt else 0) + (if d == incDay then incAmt else 0)
      (acc.1 ++ [((d : Int), b')], b')) ([], start) |>.1
    let origLo := (lowWithoutDays days billDay billDay billAmt).getD start
    let newLo := (lowWithoutDays days billDay (incDay + 1) billAmt).getD start
    let gain := newLo - origLo
    s!"2\t{cur}\t{start}\t{billDay}\t{billAmt}\t{incDay}\t{incAmt}\t{origLo}\t{newLo}\t{gain}"
  [
    row 0 50000 3 (-80000) 6 100000,      -- bill before payday dips to -300, moving to day 7 lifts low to 500 (gain +800)
    row 0 200000 3 (-80000) 6 100000,     -- ample cash: still lifts low from 1200 to 2000 (gain +800)
    row 0 50000 3 (-80000) 6 30000,       -- small income: low lifts from -300 to 0 (gain +300)
    row 1 1000000 2 (-1500000) 5 2000000, -- JPY 0-decimal
    row 2 500000 4 (-750000) 8 900000     -- KWD 3-decimal
  ]

def main (args : List String) : IO Unit :=
  write args "bill-optimize.tsv" (optimizeVectors ++ moveWindowVectors ++ lowWithoutVectors)
