/-
SPDX-License-Identifier: MIT

Writes test vectors for internal/capgains Gather across USD (2 dec), EUR (2 dec), GBP (2 dec),
JPY (0 dec), KWD (3 dec), missing-rate CHF/CAD, unknown cost, and unclear currency.
-/
import CashFlux.CapGainsGather
import CashFlux.Testing

open CashFlux CashFlux.MainCurrency CashFlux.Testing CashFlux.CapGainsGather

private def rateOf (cur : String) : RateInfo :=
  match cur with
  | "USD" => some (one, 100)
  | "EUR" => some (⟨15, 10⟩, 100)
  | "GBP" => some (⟨127, 100⟩, 100)
  | "JPY" => some (⟨7, 1000⟩, 1)
  | "KWD" => some (⟨325, 100⟩, 1000)
  | _ => none

private def fmtWhy : Why → String
  | .included => ""
  | .costUnknown => "costUnknown"
  | .currencyUnclear => "currencyUnclear"
  | .noRate => "noRate"

private def fmtRaw (r : RawSale) : String :=
  s!"{if r.knownCurrency then 1 else 0}:{r.currency}:{if r.costUnknown then 1 else 0}:{r.proceeds}:{r.gain}:{r.longGain}"

private def fmtSale (s : Sale) : String :=
  s!"{fmtWhy s.left}:{s.currency}:{s.received}:{s.cost}:{s.gain}:{s.short}:{s.long}"

/-- Format:
raws(known:cur:costUnk:proc:gain:long;...) \t short \t long \t net \t proc \t basis \t noCost \t unclear \t missing \t sales(left:cur:rec:cost:gain:short:long;...) -/
private def mkVector (raws : List RawSale) : String :=
  let s := gather "USD" 100 raws
  let inStr := ";".intercalate (raws.map fmtRaw)
  let outStr := ";".intercalate (s.sales.map fmtSale)
  s!"{inStr}\t{s.shortTerm}\t{s.longTerm}\t{s.net}\t{s.proceeds}\t{s.basis}\t{s.noCost}\t{s.unclear}\t{",".intercalate s.missing}\t{outStr}"

private def mkRaw (known : Bool) (cur : String) (costUnk : Bool) (proc gain longG : Int) : RawSale :=
  ⟨known, cur, costUnk, proc, gain, longG, rateOf cur⟩

private def gatherVectors : List String :=
  let curs := #["USD", "EUR", "GBP", "JPY", "KWD", "CHF", "CAD"]
  let edges : List (List RawSale) :=
    [ [],
      -- Classic rounding split: 2 EUR cents gain at 1.5 -> 3 USD cents, 1 EUR cent long -> 2 USD cents, so short = 1 USD cent.
      [ mkRaw true "USD" false 1000 300 200,
        mkRaw true "EUR" false 100 2 1,
        mkRaw true "GBP" false 10001 333 111,
        mkRaw true "JPY" false 150000 12345 6789,
        mkRaw true "KWD" false 50000 4321 (-1111),
        mkRaw true "CHF" false 9999 500 250,
        mkRaw true "USD" true 5000 0 0,
        mkRaw false "EUR" false 7000 1000 500 ],
      -- All losses across multiple currencies
      [ mkRaw true "EUR" false 10000 (-5000) (-2000),
        mkRaw true "JPY" false 50000 (-15000) (-15000),
        mkRaw true "KWD" false 10000 (-3333) 1000 ],
      -- Only missing rates and unknown cost
      [ mkRaw true "CHF" false 1000 200 100,
        mkRaw true "CAD" false 2000 (-300) (-100),
        mkRaw true "EUR" true 4000 0 0,
        mkRaw false "EUR" false 800 50 25 ] ]
  let rand : List (List RawSale) := (randoms 1301 520).map fun s =>
    let n := s % 7 + 1
    (List.range n).map fun i =>
      let si := next (s + i * 29 + 7)
      let known := si % 13 ≠ 0
      let cur := if !known then "EUR" else curs[(si / 3) % 7]!
      let costUnk := known && (si / 17) % 11 == 0
      let proc : Int := (draw (next (si + 1)) 24 : Nat)
      let gMag : Int := (draw (next (si + 2)) 22 : Nat)
      let gain := if (si / 5) % 3 == 0 then -gMag else gMag
      let lMag : Int := (draw (next (si + 3)) 22 : Nat)
      let longG := if (si / 11) % 3 == 0 then -lMag else lMag
      mkRaw known cur costUnk proc gain longG
  (edges ++ rand).map mkVector

def main (args : List String) : IO Unit := do
  write args "capgains_gather.tsv" gatherVectors
