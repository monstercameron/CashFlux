/-
SPDX-License-Identifier: MIT

Writes test vectors for live internal/reports functions linked into cmd/cashflux-web:
EstimateRunway and MonthlyAveragesChecked.
-/
import CashFlux.ReportsCore
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.ReportsCore

/-- Kind 2: EstimateRunway.
Format: 2 \t balance \t burn \t months \t days \t sustainable -/
private def runwayVectors : List String :=
  let mk (bal burn : Int) : String :=
    let r := estimateRunway bal burn
    s!"2\t{bal}\t{burn}\t{r.months}\t{r.days}\t{if r.sustainable then 1 else 0}"
  let edges : List String :=
    [ mk 0 0, mk 1000 0, mk 1000 (-500), mk 0 1000, mk (-500) 1000,
      mk 1000 1000, mk 2999 3000, mk 10000 3000, mk (2 ^ 60) 3000, mk (2 ^ 62) (2 ^ 62 - 1) ]
  let rand : List String := (randoms 1203 100).map fun s =>
    let bMag : Int := (draw (next s) 40 : Nat)
    let bal := if s % 6 == 0 then -bMag else bMag
    let dMag : Int := (draw (next (s + 1)) 36 : Nat)
    let burn := if (s / 6) % 6 == 0 then -dMag else dMag
    mk bal burn
  edges ++ rand

/-- Kind 3: MonthlyAveragesChecked.
Format: 3 \t flows(inc:exp;...) \t avgInc \t avgExp \t active -/
private def monthlyAvgVectors : List String :=
  let mk (fs : List (Int × Int)) : String :=
    let (ai, ae, act) := monthlyAverages fs
    let fStr := ";".intercalate (fs.map fun (i, e) => s!"{i}:{e}")
    s!"3\t{fStr}\t{ai}\t{ae}\t{act}"
  let edges : List String :=
    [ mk [], mk [(0, 0), (0, 0)], mk [(100, 50)], mk [(0, 0), (100, 33), (200, 66)],
      mk [(-100, 50), (0, 0), (-50, 25)] ]
  let rand : List String := (randoms 1204 80).map fun s =>
    let k := s % 8 + 1
    let fs : List (Int × Int) := (List.range k).map fun i =>
      let si := next (s + i * 23 + 1)
      if si % 3 == 0 then (0, 0)
      else
        let im : Int := (draw (next (si + 1)) 20 : Nat)
        let em : Int := (draw (next (si + 2)) 20 : Nat)
        (if si % 7 == 0 then -im else im, if si % 11 == 0 then -em else em)
    mk fs
  edges ++ rand

def main (args : List String) : IO Unit := do
  write args "reports_core.tsv" (runwayVectors ++ monthlyAvgVectors)
