/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/emergencyfund compares its figures with.
-/
import CashFlux.EmergencyFund
import CashFlux.Testing

open CashFlux.Testing CashFlux.EmergencyFund

/-- Formats one input tuple and its proved model outputs as a TSV row:
fixed, essentialSpend, targetMonths, reserves, prior, pct,
essential, threeMonth, sixMonth, targetAmt, shortfallAmt,
runwayMonths (-1 when essential = 0), runwayTenths (-1 when essential = 0),
coveragePct (-1 when targetAmt = 0), drifted (1 or 0). -/
def formatRow (fixed essentialSpend : Int) (targetMonths : Nat) (reserves prior pct : Int) : String :=
  let em := essentialMonthly fixed essentialSpend
  let t3 := target em 3
  let t6 := target em 6
  let tgt := target em targetMonths
  let sf := shortfall tgt reserves
  let rMo : Int := if em ≤ 0 then -1 else (runwayMonths reserves em : Int)
  let rTe : Int := if em ≤ 0 then -1 else (runwayTenths reserves em : Int)
  let cov : Int := if tgt ≤ 0 then -1 else (coveragePct reserves tgt : Int)
  let dr : Int := if driftExceeds prior em pct then 1 else 0
  let cols : List Int :=
    [fixed, essentialSpend, (targetMonths : Int), reserves, prior, pct,
      em, t3, t6, tgt, sf, rMo, rTe, cov, dr]
  "\t".intercalate (cols.map toString)

def edgeCases : List String :=
  let cases : List (Int × Int × Nat × Int × Int × Int) :=
    [ (0, 0, 6, 0, 0, 10)
    , (0, 0, 6, 50000, 100000, 10)
    , (0, 0, 6, -50000, 100000, 10)
    , (190000, 100000, 3, 870000, 290000, 10)
    , (190000, 100000, 6, 870000, 290000, 10)
    , (190000, 100000, 0, 500000, 290000, 10)
    , (-5000, 100000, 3, 299999, 100000, 10)
    , (-5000, -10000, 6, 50000, 0, 10)
    , (100000, 0, 3, 0, 100000, 10)
    , (100000, 0, 3, -25000, 100000, 10)
    , (100000, 0, 3, 299999, 100000, 10)
    , (100000, 0, 3, 300000, 100000, 10)
    , (100000, 0, 3, 300001, 100000, 10)
    , (110000, 0, 6, 660000, 100000, 10)
    , (110001, 0, 6, 660000, 100000, 10)
    , (90000, 0, 6, 540000, 100000, 10)
    , (89999, 0, 6, 540000, 100000, 10)
    , (100000, 0, 6, 600000, 100000, 0)
    , (100001, 0, 6, 600000, 100000, 0)
    , (200000, 0, 6, 600000, 100000, -1)
    , (200000, 0, 6, 600000, -100000, 10)
    , (200000000000000000, 0, 3, 600000000000000000, 100000000000000000, 10)
    , (1000000000000000000, 0, 6, 1000000000000000000, 1000000000000000000, 10)
    ]
  cases.map fun (f, e, m, r, p, pct) => formatRow f e m r p pct

def randomCases : List String :=
  (randoms 97 1500).map fun s =>
    let fMag : Int := draw (next s) 36
    let eMag : Int := draw (next (s + 1)) 36
    let fixed : Int := if next (s + 2) / 2 ^ 20 % 10 = 0 then -fMag else fMag
    let essentialSpend : Int := if next (s + 3) / 2 ^ 20 % 10 = 0 then -eMag else eMag
    let targetMonths : Nat := match next (s + 4) / 2 ^ 20 % 9 with
      | 0 => 0 | 1 => 1 | 2 => 2 | 3 => 3 | 4 => 6 | 5 => 9 | 6 => 12 | 7 => 18 | _ => 24
    let em := essentialMonthly fixed essentialSpend
    let tgt := target em targetMonths
    let rMag : Int := draw (next (s + 5)) 40
    let reserves : Int := match next (s + 6) / 2 ^ 20 % 12 with
      | 0 => 0
      | 1 => -rMag
      | 2 => tgt
      | 3 => tgt - 1
      | _ => rMag
    let pMag : Int := draw (next (s + 7)) 36
    let prior : Int := match next (s + 8) / 2 ^ 20 % 6 with
      | 0 => 0
      | 1 => -pMag
      | 2 => em
      | _ => pMag
    let pct : Int := match next (s + 9) / 2 ^ 20 % 7 with
      | 0 => -1 | 1 => 0 | 2 => 5 | 3 => 10 | 4 => 15 | 5 => 25 | _ => 100
    formatRow fixed essentialSpend targetMonths reserves prior pct

def main (args : List String) : IO Unit :=
  write args "emergency-fund.tsv" (edgeCases ++ randomCases)
