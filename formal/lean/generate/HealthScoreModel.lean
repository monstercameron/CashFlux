/-
SPDX-License-Identifier: MIT

Writes test vectors for health and credit scores:
  kind 0: internal/healthscore (Evaluate, Points, BandFor)
  kind 1: internal/credithealth (UtilScore, BandFor, PaymentRecord.Score, Cross)
-/
import CashFlux.HealthScoreModel
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.HealthScoreModel

def scoreBandCode : ScoreBand → Nat
  | .critical => 0
  | .needsWork => 1
  | .fair => 2
  | .good => 3
  | .excellent => 4
  | .noData => 5

def utilBandCode : UtilBand → Nat
  | .noData => 0
  | .best => 1
  | .good => 2
  | .fair => 3
  | .poor => 4
  | .worst => 5

def boolCode (b : Bool) : Nat := if b then 1 else 0

/-- Kind 0: healthscore.Evaluate, Points, BandFor.
33 cols:
  0, tooSoon, hasIncome, spentOnly, overspent, savPct, hasLiquid, emergTenths,
  hasLiab, oblPct, hasBud, budPct, hasCred, utilPct, hasNW, nwTenths,
  wantScore, wantBand, wantNegCF, wantAppl, wantDeducted,
  of0, pts0, of1, pts1, of2, pts2, of3, pts3, of4, pts4, of5, pts5 -/
def healthVectors : List String :=
  let fmt (inp : HSInputs) : String :=
    let r := evaluateHS inp
    let (shares, deducted) := pointsOf r
    let sh (i : Nat) : PointShare := shares.getD i ⟨0, 0⟩
    let cols : List String :=
      [ "0",
        toString (boolCode inp.tooSoon), toString (boolCode inp.hasIncome),
        toString (boolCode inp.spentOnly), toString (boolCode inp.overspent),
        toString inp.savingsRatePct, toString (boolCode inp.hasLiquid),
        toString inp.emergencyTenths, toString (boolCode inp.hasLiabilities),
        toString inp.obligationPct, toString (boolCode inp.hasBudgets),
        toString inp.budgetPct, toString (boolCode inp.hasCredit),
        toString inp.utilPct, toString (boolCode inp.hasNWTrend),
        toString inp.nwTrendTenths,
        toString r.score, toString (scoreBandCode r.band),
        toString (boolCode r.negativeCashFlow), toString r.applicableCount,
        toString deducted,
        toString (sh 0).ofPts, toString (sh 0).pts,
        toString (sh 1).ofPts, toString (sh 1).pts,
        toString (sh 2).ofPts, toString (sh 2).pts,
        toString (sh 3).ofPts, toString (sh 3).pts,
        toString (sh 4).ofPts, toString (sh 4).pts,
        toString (sh 5).ofPts, toString (sh 5).pts ]
    "\t".intercalate cols
  let edges : List String :=
    [ -- TooSoon yields BandNoData
      fmt ⟨true, true, false, false, 20, true, 60, false, 0, true, 100, true, 5, true, 100⟩,
      -- Only 1 applicable factor -> BandNoData
      fmt ⟨false, false, false, false, 0, true, 30, false, 0, false, 0, false, 0, false, 0⟩,
      -- All 6 factors perfect -> 100, Excellent, no deduction
      fmt ⟨false, true, false, false, 25, true, 65, false, 0, true, 100, true, 5, true, 120⟩,
      -- SpentOnly with overspent penalty and liabilities
      fmt ⟨false, false, true, true, 0, true, 20, true, 50, true, 100, false, 0, false, 0⟩,
      -- Negative cash flow clamping score to 0 (deducted < 15)
      fmt ⟨false, true, false, true, -10, true, 0, true, 50, true, 100, false, 0, false, 0⟩,
      -- Boundary subset [20, 10, 10]: no liquid, no savings? (hasFlow turns on 25+20; try budget+credit+nw=[10,10,10])
      fmt ⟨false, false, false, false, 0, false, 0, false, 0, true, 0, true, 85, true, -120⟩,
      -- Subset [25, 25, 10, 10, 10] with tight remainder ties
      fmt ⟨false, true, false, false, 12, true, 25, true, 22, true, 83, true, 37, true, 15⟩ ]
  let rand := (randoms 921 400).map fun s =>
    let step (k : Nat) : Nat := next (s + 31 * k) / 2 ^ 16
    let tooSoon := step 1 % 20 = 0
    let hasIncome := step 2 % 4 ≠ 0
    let spentOnly := !hasIncome && (step 3 % 3 = 0)
    let overspent := step 4 % 5 = 0
    let savPct : Int := ((step 5 % 60 : Nat) : Int) - 20
    let hasLiquid := step 6 % 3 ≠ 0
    let emergTenths : Int := ((step 7 % 80 : Nat) : Int) - 5
    let hasLiab := step 8 % 2 = 0
    let oblPct : Int := ((step 9 % 60 : Nat) : Int) - 5
    let hasBud := step 10 % 3 ≠ 0
    let budPct : Int := ((step 11 % 120 : Nat) : Int) - 10
    let hasCred := step 12 % 3 ≠ 0
    let utilPct : Int := ((step 13 % 110 : Nat) : Int) - 5
    let hasNW := step 14 % 3 ≠ 0
    let nwTenths : Int := ((step 15 % 260 : Nat) : Int) - 130
    fmt ⟨tooSoon, hasIncome, spentOnly, overspent, savPct, hasLiquid, emergTenths,
         hasLiab, oblPct, hasBud, budPct, hasCred, utilPct, hasNW, nwTenths⟩
  edges ++ rand

/-- Kind 1: credithealth.UtilScore, BandFor, PaymentRecord.Score, Cross.
33 cols (padded with zeros to match kind 0):
  1, utilPct, scoreForBand, paid, judged, fromPct, toPct,
  wantUtilScore, wantBand, wantPayScore,
  wantCrossed, wantFromBand, wantToBand, wantWorsened, wantImproved, 0..0 -/
def creditVectors : List String :=
  let fmt (utilPct scoreForBand : Int) (paid judged : Nat) (fromPct toPct : Int) : String :=
    let us := creditUtilScore utilPct
    let sb := scoreBandCode (bandFor scoreForBand)
    let ps := paymentRecordScore paid judged
    let (cr, fb, tb, wors, impr) := match cross fromPct toPct with
      | none => (0, 0, 0, 0, 0)
      | some c => (1, utilBandCode c.fromBand, utilBandCode c.toBand,
                   boolCode c.worsened, boolCode c.improved)
    let cols : List String :=
      [ "1", toString utilPct, toString scoreForBand, toString paid, toString judged,
        toString fromPct, toString toPct,
        toString us, toString sb, toString ps,
        toString cr, toString fb, toString tb, toString wors, toString impr ] ++
      List.replicate 18 "0"
    "\t".intercalate cols
  let edges : List String :=
    [ fmt (-1) 0 0 0 (-1) 25,
      fmt 0 24 0 3 10 11,
      fmt 10 25 1 3 11 10,
      fmt 11 39 2 3 30 31,
      fmt 29 40 3 3 50 51,
      fmt 30 59 5 7 80 81,
      fmt 31 60 6 7 81 5,
      fmt 79 79 0 1 25 25,
      fmt 80 80 1 1 50 (-1),
      fmt 105 100 12 12 0 100 ]
  let rand := (randoms 922 400).map fun s =>
    let step (k : Nat) : Nat := next (s + 37 * k) / 2 ^ 16
    let utilPct : Int := if step 1 % 10 = 0 then -1 else (step 2 % 115 : Nat)
    let scoreForBand : Int := ((step 3 % 110 : Nat) : Int) - 5
    let judged : Nat := if step 4 % 10 = 0 then 0 else (step 5 % 36) + 1
    let paid : Nat := if judged = 0 then step 6 % 5 else step 6 % (judged + 1)
    let fromPct : Int := if step 7 % 10 = 0 then -1 else (step 8 % 110 : Nat)
    let toPct : Int := if step 9 % 10 = 0 then -1 else (step 10 % 110 : Nat)
    fmt utilPct scoreForBand paid judged fromPct toPct
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "health-score.tsv" (healthVectors ++ creditVectors)
