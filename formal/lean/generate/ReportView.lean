/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/reportview/model_test.go compares against.
Run with `lake env lean --run generate/ReportView.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.ReportView
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.ReportView

def signed (l : List Int) : String := ",".intercalate (l.map toString)

def bit (b : Bool) : Nat := if b then 1 else 0

def adherenceName : Adherence → String
  | .quiet => "quiet"
  | .within => "within"
  | .near => "near"
  | .over => "over"

/-- flow: incomes, expenses, totalIncome, totalExpense, netFlow, bucketSavingsRates,
wholeSavingsRate, clampedHeroRate -/
def flowRows : List String :=
  let edge : List (List (Int × Int)) :=
    [ [(0, 0)]
    , [(0, 50000)]
    , [(100000, 0)]
    , [(100000, 100000)]
    , [(100000, 150000)]
    , [(300000, 100000)]
    , [(200, 1), (200, 199)]
    , [(200, 201), (200, 401)]
    , [(500000, 200000), (0, 100000), (300000, 300000), (100000, 250000)]
    , [(100000000000, 33333333333), (200000000000, 66666666667)]
    ]
  let random : List (List (Int × Int)) :=
    (randoms 701 350).map fun seed =>
      let count : Nat := seed / 16 % 6 + 1
      let incomes : List Int :=
        (randoms (next seed) count).map fun s =>
          if s % 7 == 0 then 0 else (draw s 38 : Int)
      let expenses : List Int :=
        (randoms (next (next seed)) count).map fun s =>
          if s % 9 == 0 then 0 else (draw s 38 : Int)
      incomes.zip expenses
  (edge ++ random).filterMap fun buckets =>
    let inc := totalIncome buckets
    let exp := totalExpense buckets
    let net := netFlow inc exp
    let rates := buckets.map fun b => savingsRate b.1 b.2
    let wholeRate := savingsRate inc exp
    let clamped := clampPct wholeRate
    if fits inc && fits exp && fits net && fits wholeRate && rates.all fits then
      some s!"flow\t{signed (buckets.map Prod.fst)}\t{signed (buckets.map Prod.snd)}\t{inc}\t{exp}\t{net}\t{signed rates}\t{wholeRate}\t{clamped}"
    else
      none

/-- category: amounts, totalExpense, maxMinor, topCount, restMinor, restShare, restWidth,
sharePercents, histogramWidths -/
def categoryRows : List String :=
  let edge : List (List Int × Int) :=
    [ ([1000], 1000)
    , ([1000], 0)
    , ([500, 300, 200], 1000)
    , ([1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1], 12)
    , ([1000, 900, 800, 700, 600, 500, 400, 300, 200, 100, 90, 80, 70, 60, 50], 6050)
    , ([500000000000, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1], 500000000014)
    ]
  let random : List (List Int × Int) :=
    (randoms 702 250).map fun seed =>
      let count : Nat := seed / 16 % 16 + 1
      let xs : List Int := (randoms (next seed) count).map fun s => (draw s 34 : Int) + 1
      let sumXs : Int := xs.sum
      let totalExp : Int :=
        if seed % 11 == 0 then 0
        else if seed % 3 == 0 then sumXs
        else sumXs + (draw (next (next seed)) 34 : Int)
      (xs, totalExp)
  (edge ++ random).filterMap fun (xs, totalExp) =>
    let mx := maxList xs
    let top := histogramTop xs
    let rest := histogramRest xs
    let restShare := reportRatio rest totalExp
    let restWidth := histogramWidth rest mx
    let shares := xs.map fun a => reportRatio a totalExp
    let widths := xs.map fun a => histogramWidth a mx
    if fits totalExp && fits mx && fits rest && fits restShare && fits restWidth
        && shares.all fits && widths.all fits then
      some s!"category\t{signed xs}\t{totalExp}\t{mx}\t{top.length}\t{rest}\t{restShare}\t{restWidth}\t{signed shares}\t{signed widths}"
    else
      none

/-- tag: amount, prior, maxCategory, deltaPercent, widthPercent -/
def tagRows : List String :=
  let edge : List (Int × Int × Int) :=
    [ (0, 0, 1000)
    , (100, 0, 1000)
    , (0, 100, 1000)
    , (100, 100, 100)
    , (200, 100, 100)
    , (50, 100, 1000)
    , (1500, 1000, 500)
    , (999, 1000, 0)
    ]
  let random : List (Int × Int × Int) :=
    (randoms 703 200).map fun seed =>
      let amt : Int := if seed % 9 == 0 then 0 else (draw (next seed) 36 : Int)
      let prior : Int := if seed % 7 == 0 then 0 else (draw (next (next seed)) 36 : Int)
      let maxCat : Int := if seed % 11 == 0 then 0 else (draw (next (next (next seed))) 36 : Int) + 1
      (amt, prior, maxCat)
  (edge ++ random).filterMap fun (amt, prior, maxCat) =>
    let delta := tagDeltaPercent amt prior
    let width := histogramWidth amt maxCat
    if fits amt && fits prior && fits maxCat && fits delta && fits width then
      some s!"tag\t{amt}\t{prior}\t{maxCat}\t{delta}\t{width}"
    else
      none

/-- adherence: spent, limit, state, annualOver, annualPercent -/
def adherenceRows : List String :=
  let edge : List (Int × Int) :=
    [ (0, 10000)
    , (1, 10000)
    , (10000, 10000)
    , (11000, 10000)
    , (11001, 10000)
    , (16, 15)
    , (17, 15)
    , (10, 9)
    , (-500, 10000)
    , (-9223372036854775807, 10000)
    , (9223372036854775807, 1)
    , (9999, 10000)
    ]
  let random : List (Int × Int) :=
    (randoms 704 200).map fun seed =>
      let limit : Int := (draw (next seed) 38 : Int) + 1
      let spent : Int :=
        if seed % 13 == 0 then 0
        else if seed % 17 == 0 then -((draw (next (next seed)) 30 : Int) + 1)
        else if seed % 4 == 0 then limit + limit / 10
        else if seed % 4 == 1 then limit + limit / 10 + 1
        else (draw (next (next seed)) 39 : Int)
      (spent, limit)
  (edge ++ random).filterMap fun (spent, limit) =>
    let st := adherenceName (adherence spent limit)
    let ov := annualOver spent limit
    let pct := annualPercent spent limit
    if fits spent && fits limit && fits ov && fits pct then
      some s!"adherence\t{spent}\t{limit}\t{st}\t{ov}\t{pct}"
    else
      none

/-- customfield: encoded rows (unvalued:amount), totalMinor, noValueMinor, noValuePercent, dominant -/
def customFieldRows : List String :=
  let edge : List (List (Bool × Int)) :=
    [ []
    , [(true, 1000)]
    , [(false, 1000)]
    , [(true, 69), (false, 31)]
    , [(true, 70), (false, 30)]
    , [(true, 80), (false, 14), (false, 6)]
    , [(true, 0), (false, 0)]
    ]
  let random : List (List (Bool × Int)) :=
    (randoms 705 200).map fun seed =>
      let count : Nat := seed / 16 % 7 + 1
      (randoms (next seed) count).map fun s => (s % 3 == 0, (draw s 34 : Int))
  (edge ++ random).filterMap fun rows =>
    let tot := cfTotal rows
    let noVal := cfNoValue rows
    let pct := reportRatio noVal tot
    let dom := bit (cfDominant rows)
    let encoded := ",".intercalate (rows.map fun r => s!"{bit r.1}:{r.2}")
    if fits tot && fits noVal && fits pct then
      some s!"customfield\t{encoded}\t{tot}\t{noVal}\t{pct}\t{dom}"
    else
      none

/-- invest: gain, invested, totalReturnTenthsPct -/
def investRows : List String :=
  let edge : List (Int × Int) :=
    [ (0, 0)
    , (500, 0)
    , (500, -1000)
    , (0, 1000)
    , (1000, 1000)
    , (-1000, 1000)
    , (1, 16)
    , (3, 16)
    , (-1, 16)
    , (-3, 16)
    , (1, 8)
    , (5, 16)
    ]
  let random : List (Int × Int) :=
    (randoms 706 200).map fun seed =>
      let investedMag : Int := (draw (next seed) 38 : Int)
      let invested : Int :=
        if seed % 11 == 0 then 0
        else if seed % 13 == 0 then -(investedMag + 1)
        else investedMag + 1
      let gainMag : Int := (draw (next (next seed)) 38 : Int)
      let gain : Int := if seed % 2 == 0 then gainMag else -gainMag
      (gain, invested)
  (edge ++ random).filterMap fun (gain, invested) =>
    let ret := investReturnTenths gain invested
    if fits gain && fits invested && fits ret then
      some s!"invest\t{gain}\t{invested}\t{ret}"
    else
      none

def allRows : List String :=
  flowRows ++ categoryRows ++ tagRows ++ adherenceRows ++ customFieldRows ++ investRows

def main (args : List String) : IO Unit :=
  write args "report-view.tsv" allRows
