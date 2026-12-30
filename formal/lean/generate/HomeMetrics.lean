/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.HomeMetrics to formal/lean/vectors/home-metrics.tsv:
  kind 0: Month-to-date comparison, clamping, missing-rate guard, and biggest mover
  kind 1: Spending breakdown collapse and percentage shares
  kind 2: Coming-after 7-day bill warning (including incomplete Left/total, JPY/KWD, no income)

Go test: internal/kernel/dashboard/home_metrics_model_test.go (TestHomeMetricsMatchTheProvedModel)
-/
import CashFlux.HomeMetrics
import CashFlux.Testing

open CashFlux.Testing CashFlux.HomeMetrics

private def compStr : Comp → String
  | .notCompared => ""
  | .less => "less"
  | .more => "more"
  | .same => "same"

private def fmtInts (xs : List Int) : String :=
  ",".intercalate (xs.map toString)

private def fmtNats (xs : List Nat) : String :=
  ",".intercalate (xs.map toString)

private def boolNum (b : Bool) : String := if b then "1" else "0"

/-- Kind 0: Month comparison + mover.
Format:
0, curIdx (0=USD,1=JPY,2=KWD), y, m, d, beganOnOrBefore(0/1), prevMissing(0/1), nowMissing(0/1),
   prevCat1, prevCat2, nowCat1, nowCat2,
   wantPrevEndY, wantPrevEndM, wantPrevEndD, wantComp, wantDiff, wantMoverIdx(0=none,1,2), wantMoverUp(0/1), wantMoverDiff -/
private def monthVectors : List String :=
  let row (cur y m d : Nat) (began prevMiss nowMiss : Bool) (p1 p2 n1 n2 : Int) : String :=
    let pe := prevWindowEnd ⟨y, m, d⟩
    let prevCount : Nat := (if p1 != 0 then 1 else 0) + (if p2 != 0 then 1 else 0)
    let (cmp, diff) := monthCompare began prevCount (!prevMiss) (!nowMiss) (p1 + p2) (n1 + n2)
    let changes : List CatChange :=
      -- Order mirrors lookback.Changes: now rows descending by amount (tie by id 1 then 2), then before-only rows
      let nowList : List (Nat × Int) :=
        ([(1, n1), (2, n2)].filter fun x => x.2 != 0)
      let nowSorted :=
        match nowList with
        | [a, b] => if b.2 > a.2 then [b, a] else [a, b]
        | xs => xs
      let beforeOf (id : Nat) : Int := if id == 1 then p1 else p2
      let first := nowSorted.map fun x => ⟨x.1, beforeOf x.1, x.2⟩
      let nowIds := nowSorted.map Prod.fst
      let beforeOnly := ([(1, p1), (2, p2)].filter fun x => x.2 != 0 && !nowIds.contains x.1)
      let beforeSorted :=
        match beforeOnly with
        | [a, b] => if b.2 > a.2 then [b, a] else [a, b]
        | xs => xs
      first ++ beforeSorted.map fun x => ⟨x.1, x.2, 0⟩
    let mover :=
      if cmp == .notCompared then none
      else biggestMover changes
    let (mId, mUp, mDiff) :=
      match mover with
      | none => (0, false, 0)
      | some (id, up, df) => (id, up, df)
    s!"0\t{cur}\t{y}\t{m}\t{d}\t{boolNum began}\t{boolNum prevMiss}\t{boolNum nowMiss}\t{p1}\t{p2}\t{n1}\t{n2}\t{pe.year}\t{pe.month}\t{pe.day}\t{compStr cmp}\t{diff}\t{mId}\t{boolNum mUp}\t{mDiff}"
  let edges : List String := [
    -- March 31 non-leap year -> Feb 28 whole month
    row 0 2026 3 31 true false false 30000 10000 45000 10000,
    -- March 31 leap year -> Feb 29 whole month
    row 0 2024 3 31 true false false 50000 20000 40000 25000,
    -- Leap day Feb 29 -> Jan 29
    row 0 2024 2 29 true false false 10000 0 10000 0,
    -- Jan 1 -> Dec 1 previous year
    row 0 2026 1 1 true false false 25000 5000 10000 0,
    -- Records began after prior month start -> NotCompared
    row 0 2026 3 18 false false false 30000 0 40000 0,
    -- Missing rate in previous month -> NotCompared
    row 0 2026 3 18 true true false 30000 0 40000 0,
    -- Missing rate in current month -> NotCompared
    row 0 2026 3 18 true false true 30000 0 40000 0,
    -- Zero spending in previous month (no tx) -> NotCompared
    row 0 2026 3 18 true false false 0 0 50000 0,
    -- Zero-decimal JPY, large amounts
    row 1 2026 5 31 true false false 10000000 2500000 8000000 6000000,
    -- Three-decimal KWD
    row 2 2026 7 31 true false false 125000 50000 100000 75000
  ]
  let rand := (randoms 1601 25).map fun s =>
    let step (k : Nat) : Nat := next (s + 31 * k) / 2 ^ 16
    let cur := step 1 % 3
    let y := if step 2 % 3 == 0 then 2024 else 2026
    let m := (step 3 % 12) + 1
    let maxD := daysInMonth y m
    let d := if step 4 % 3 == 0 then maxD else (step 5 % maxD) + 1
    let began := step 6 % 5 != 0
    let pMiss := step 7 % 7 == 0
    let nMiss := step 8 % 7 == 0
    let p1 : Int := (step 9 % 200000 : Nat)
    let p2 : Int := (step 10 % 200000 : Nat)
    let n1 : Int := (step 11 % 200000 : Nat)
    let n2 : Int := (step 12 % 200000 : Nat)
    row cur y m d began pMiss nMiss p1 p2 n1 n2
  edges ++ rand

/-- Kind 1: Breakdown collapse + percents.
Format:
1, curIdx(0=USD,1=JPY,2=KWD), largest, amounts(csv, sorted desc, non-zero), wantTotal, wantSlices(csv), wantPercents(csv) -/
private def breakdownVectors : List String :=
  let row (cur largest : Nat) (amts : List Int) : String :=
    let slices := collapseBreakdown largest amts
    let pcts := breakdownPercents slices
    s!"1\t{cur}\t{largest}\t{fmtInts amts}\t{amts.sum}\t{fmtInts slices}\t{fmtNats pcts}"
  let edges : List String := [
    -- Equal thirds: 100% largest remainder
    row 0 5 [1000, 1000, 1000],
    -- More than breakdownParts=5 (7 rows -> 5 named + 1 Rest)
    row 0 5 [50000, 30000, 20000, 15000, 10000, 7000, 3000],
    -- Exact breakdownParts=5 (5 rows -> no Rest)
    row 0 5 [50000, 30000, 20000, 10000, 5000],
    -- 6 rows -> 5 named + 1 Rest (single category collapsed into Rest)
    row 0 5 [50000, 30000, 20000, 10000, 5000, 2000],
    -- Negative MoneyBack category absorbed into Rest while Rest stays positive
    row 0 5 [50000, 30000, 20000, 15000, 10000, 8000, -5000],
    -- Negative MoneyBack category makes Rest negative -> percents all 0, sum still exact!
    row 0 5 [50000, 30000, 20000, 15000, 10000, 5000, -20000],
    -- Negative category within top-5 -> percents all 0, sum still exact!
    row 0 5 [50000, -10000],
    -- Zero-decimal JPY with large amounts (>5 categories)
    row 1 5 [500000000, 300000000, 150000000, 100000000, 75000000, 50000000, 25000000],
    -- Three-decimal KWD (>5 categories)
    row 2 5 [123456, 76544, 50000, 40000, 30000, 25000, 15000]
  ]
  let rand := (randoms 1602 25).map fun s =>
    let step (k : Nat) : Nat := next (s + 43 * k) / 2 ^ 16
    let cur := step 1 % 3
    let n := (step 3 % 8) + 1
    let raw : List Int := (List.range n).map fun i =>
      let mag : Int := ((step (10 + i) % 100000 : Nat) : Int) + 1
      if i == n - 1 && step 4 % 5 == 0 then -mag else mag
    -- Sort descending
    let sorted := raw.mergeSort (fun a b => b ≤ a)
    row cur 5 sorted
  edges ++ rand

/-- Kind 2: Coming-after 7-day bill warning.
Format:
2, curIdx(0=USD,1=JPY,2=KWD), cashAmt, thisMonthBillAmt, thisMonthUnrated(0/1),
   nextBillAmt, nextBillUnrated(0/1), hasIncomeBefore(0/1), wantWarn(0/1) -/
private def comingAfterVectors : List String :=
  let row (cur : Nat) (cash thisBill : Int) (thisMiss : Bool) (nextBill : Int) (nextMiss incBefore : Bool) : String :=
    let left := cash - thisBill
    let leftComplete := !thisMiss
    let upCount : Nat := if nextBill > 0 || nextMiss then 1 else 0
    let upTotal := if nextMiss then 0 else nextBill
    let upComplete := !nextMiss
    let warn := comingAfterWarns upCount upTotal upComplete left leftComplete incBefore
    s!"2\t{cur}\t{cash}\t{thisBill}\t{boolNum thisMiss}\t{nextBill}\t{boolNum nextMiss}\t{boolNum incBefore}\t{boolNum warn}"
  let edges : List String := [
    -- Covered + income before -> silent
    row 0 185000 0 false 90000 false true,
    -- Covered + NO income before -> warn
    row 0 185000 0 false 90000 false false,
    -- Uncovered + income before -> warn
    row 0 40000 0 false 90000 false true,
    -- Missing rate in Left (unrated bill this month) + income before -> MUST warn!
    row 0 185000 0 true 90000 false true,
    -- Missing rate in next-week bill + income before -> MUST warn!
    row 0 185000 0 false 90000 true true,
    -- Exact boundary: Left == nextBill + income before -> silent
    row 0 150000 60000 false 90000 false true,
    -- Exact boundary: Left == nextBill - 1 + income before -> warn
    row 0 149999 60000 false 90000 false true,
    -- Zero next-week bills -> silent
    row 0 10000 50000 true 0 false false,
    -- Zero-decimal JPY
    row 1 200000 50000 false 150000 false true,
    -- Three-decimal KWD
    row 2 1000000 250000 false 750001 false true
  ]
  let rand := (randoms 1603 25).map fun s =>
    let step (k : Nat) : Nat := next (s + 59 * k) / 2 ^ 16
    let cur := step 1 % 3
    let cash : Int := (step 2 % 300000 : Nat)
    let thisBill : Int := if step 3 % 3 == 0 then 0 else (step 4 % 150000 : Nat)
    let thisMiss := step 5 % 5 == 0
    let nextBill : Int := if step 6 % 8 == 0 then 0 else ((step 7 % 200000 : Nat) : Int) + 1
    let nextMiss := nextBill > 0 && step 8 % 6 == 0
    let incBefore := step 9 % 2 == 0
    row cur cash thisBill thisMiss nextBill nextMiss incBefore
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "home-metrics.tsv" (monthVectors ++ breakdownVectors ++ comingAfterVectors)
