/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/pricecreep/model_test.go compares against.
Run with `lake env lean --run generate/PriceCreep.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.PriceCreep
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.PriceCreep

structure Case where
  previous : Int
  current : Int
  thresholdBps : Int
  fromPeriods : Nat
  toPeriods : Nat
  limit : Int
  spent : Int
  deltaMonthly : Int

def validPeriods : List Nat := [52, 26, 24, 12, 4, 1]

def edgeCases : List Case :=
  [ ⟨10000, 10101, 100, 12, 12, 20000, 19600, 1000⟩
  , ⟨10000, 10100, 100, 12, 12, 20000, 19600, 1000⟩
  , ⟨10000, 10050, 100, 12, 12, 20000, 0, 50⟩
  , ⟨10000, 10000, 0, 12, 12, 20000, 10000, 0⟩
  , ⟨10000, 9000, 0, 12, 12, 20000, 10000, -1000⟩
  , ⟨0, 1000, 0, 12, 12, 20000, 0, 1000⟩
  , ⟨-1000, 1000, 0, 12, 12, 20000, 0, 1000⟩
  , ⟨1000, 2000, -1, 12, 12, 20000, 0, 1000⟩
  , ⟨1000, 1001, 0, 12, 12, 20000, 0, 1⟩
  , ⟨50, 51, 100, 12, 12, 100, -100, 50⟩
  , ⟨50, 51, 200, 12, 12, 200, -1, 2⟩
  , ⟨1000, 2300, 100, 12, 52, 20000, -5000, 1000⟩
  , ⟨1000, 1005, 10, 1, 12, 0, 500, 100⟩
  , ⟨1000, 1006, 10, 1, 12, -1000, 500, 100⟩
  , ⟨1006, 1000, 10, 1, 12, 30000, 25000, 1000⟩
  , ⟨1000, 1500, 5000, 52, 12, 10000, 9999, 1⟩
  , ⟨1000, 1501, 5000, 52, 1, 10000, 5000, -5000⟩
  , ⟨500000000000000000, 505000000000000000, 100, 1, 1, 100000000000000000, 100000000000000000, 10000000000000000⟩
  , ⟨500000000000000000, 505000000000000001, 100, 1, 1, 100000000000000000, -100000000000000000, 10000000000000000⟩
  , ⟨9223372036854775806, 9223372036854775807, 0, 1, 1, 200, 1, 0⟩
  , ⟨9223372036854775806, 9223372036854775807, 1, 1, 1, 200, -1, 0⟩
  ]

def randomCases : List Case :=
  (randoms 2901 1200).map fun s =>
    let s1 := next s
    let s2 := next s1
    let s3 := next s2
    let s4 := next s3
    let s5 := next s4
    let s6 := next s5
    let bits : Nat := if s % 5 = 0 then 52 else if s % 3 = 0 then 12 else 36
    let prevNat := draw s1 bits
    let previous : Int := if s % 17 = 0 then -(prevNat : Int) else (prevNat : Int)
    let bpsNat := draw s2 15 % 25000
    let bps : Int :=
      if s % 19 = 0 then -((s2 % 500 + 1 : Nat) : Int)
      else (bpsNat : Int)
    let current : Int :=
      if s % 4 = 0 ∧ s % 17 ≠ 0 ∧ s % 19 ≠ 0 ∧ prevNat > 0 then
        let step : Int := ((prevNat * bpsNat) / 10000 : Nat)
        let tweak : Int := ((s3 % 5 : Nat) : Int) - 2
        (prevNat : Int) + step + tweak
      else
        let curNat := draw s3 bits
        if s % 13 = 0 then -(curNat : Int) else (curNat : Int)
    let fromP := validPeriods.getD (s / 16 % 6) 12
    let toP := validPeriods.getD (s / 128 % 6) 12
    let limNat := draw s4 bits
    let limit : Int := if s % 23 = 0 then -(limNat : Int) else (limNat : Int)
    let spNat := draw s5 bits
    let spent : Int := if s % 4 = 1 then -(spNat : Int) else (spNat : Int)
    let dmNat := draw s6 (if bits > 10 then bits - 4 else bits)
    let deltaMonthly : Int := if s % 3 = 2 then -(dmNat : Int) else (dmNat : Int)
    { previous := previous
      current := current
      thresholdBps := bps
      fromPeriods := fromP
      toPeriods := toP
      limit := limit
      spent := spent
      deltaMonthly := deltaMonthly }

def formatCase (c : Case) : Option String :=
  let d := delta c.previous c.current
  let alert : Nat := if exceedsThreshold c.previous c.current c.thresholdBps then 1 else 0
  let yr := annualImpact c.previous c.current c.fromPeriods
  let pr := periodRaise c.previous c.current c.fromPeriods c.toPeriods
  let bp := beforePct c.spent c.limit
  let ap := afterPct c.spent c.deltaMonthly c.limit
  let sl := previewSuggestedLimit c.limit c.deltaMonthly
  let spentAfter := c.spent + c.deltaMonthly
  if fits c.previous && fits c.current && fits c.thresholdBps
      && fits c.limit && fits c.spent && fits c.deltaMonthly
      && fits d && fits yr && fits pr && fits bp && fits ap && fits sl && fits spentAfter then
    some s!"{c.previous}\t{c.current}\t{c.thresholdBps}\t{c.fromPeriods}\t{c.toPeriods}\t{c.limit}\t{c.spent}\t{c.deltaMonthly}\t{d}\t{alert}\t{yr}\t{pr}\t{bp}\t{ap}\t{sl}"
  else
    none

/-- previous, current, thresholdBps, fromPeriods, toPeriods, limit, spent, deltaMonthly,
delta, alert (0/1), annualImpact, periodRaise, beforePct, afterPct, suggestedLimit -/
def rows : List String :=
  (edgeCases ++ randomCases).filterMap formatCase

def main (args : List String) : IO Unit :=
  write args "price-creep.tsv" rows
