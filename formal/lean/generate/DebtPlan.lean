/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/debtplan compares its debt extraction and payoff
ladder against.
-/
import CashFlux.DebtPlan
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.PayoffPlan CashFlux.DebtPlan

structure Case where
  counts0 : Bool
  posOwed0 : Bool
  open0 : Int
  delta0 : Int
  minRaw0 : Int
  fxNum0 : Nat
  fxDen0 : Nat
  rate0 : Nat
  counts1 : Bool
  posOwed1 : Bool
  open1 : Int
  delta1 : Int
  minRaw1 : Int
  fxNum1 : Nat
  fxDen1 : Nat
  rate1 : Nat
  extra1 : Nat
  extra2 : Nat

def bit (b : Bool) : Nat := if b then 1 else 0

/-- 18 inputs (two accounts + extra1, extra2), 4 extracted base amounts (bal0, min0, bal1, min1),
and 8 payoff ladder outputs (clears1, months1, interest1, paid1, clears2, months2, interest2, paid2). -/
def formatCase (c : Case) : String :=
  let bal0 := debtInBase c.counts0 c.posOwed0 (c.open0 + c.delta0) c.fxNum0 c.fxDen0
  let min0 := if bal0 = 0 then 0 else minInBase c.minRaw0 c.fxNum0 c.fxDen0
  let bal1 := debtInBase c.counts1 c.posOwed1 (c.open1 + c.delta1) c.fxNum1 c.fxDen1
  let min1 := if bal1 = 0 then 0 else minInBase c.minRaw1 c.fxNum1 c.fxDen1
  let debts := activeDebts bal0 c.rate0 min0 bal1 c.rate1 min1
  let b1 := monthlyBudget c.extra1 debts
  let b2 := monthlyBudget c.extra2 debts
  let out1 := runLadder 120000 b1 1200 debts
  let out2 := runLadder 120000 b2 1200 debts
  let ends1 : Bool := owed out1.debts == 0
  let ends2 : Bool := owed out2.debts == 0
  let c1 := bit ends1
  let m1 := if ends1 then out1.months else 0
  let i1 := if ends1 then out1.interest else 0
  let p1 := if ends1 then out1.paid else 0
  let c2 := bit ends2
  let m2 := if ends2 then out2.months else 0
  let i2 := if ends2 then out2.interest else 0
  let p2 := if ends2 then out2.paid else 0
  s!"{bit c.counts0}\t{bit c.posOwed0}\t{c.open0}\t{c.delta0}\t{c.minRaw0}\t{c.fxNum0}\t{c.fxDen0}\t{c.rate0}\t{bit c.counts1}\t{bit c.posOwed1}\t{c.open1}\t{c.delta1}\t{c.minRaw1}\t{c.fxNum1}\t{c.fxDen1}\t{c.rate1}\t{c.extra1}\t{c.extra2}\t{bal0}\t{min0}\t{bal1}\t{min1}\t{c1}\t{m1}\t{i1}\t{p1}\t{c2}\t{m2}\t{i2}\t{p2}"

def fixedCases : List Case :=
  [ -- Tiny foreign debt and minimum payment that round to 0 under FX must floor to 1.
    ⟨true, false, -10, 0, 5, 1, 10000, 1800, true, false, -200000, 0, 10000, 1, 1, 600, 0, 5000⟩
  , -- Exact half-cent FX rounding (half away from zero) with both sign conventions.
    ⟨true, false, -1, 0, 3, 1, 2, 2400, true, true, 3, 0, 1, 1, 2, 1200, 0, 10⟩
  , -- Negative-owed vs legacy positive-owed producing identical owed balances.
    ⟨true, false, -500000, 100000, 15000, 1, 1, 2199, true, true, 300000, -50000, 8000, 1, 1, 740, 5000, 20000⟩
  , -- Overpaid negative-owed and overpaid positive-owed both omitted.
    ⟨true, false, -10000, 15000, 2500, 1, 1, 2400, true, true, 10000, -15000, 2500, 1, 1, 1200, 1000, 5000⟩
  , -- Paid-off debt and excluded debt both omitted.
    ⟨true, false, -10000, 10000, 2500, 1, 1, 2400, false, false, -500000, 0, 10000, 1, 1, 1200, 0, 1000⟩
  , -- Non-amortizing at extra1 = 0, becomes amortizing at extra2 = 10000.
    ⟨true, false, -500000, 0, 5000, 1, 1, 2400, true, false, -200000, 0, 2000, 1, 1, 1800, 0, 10000⟩
  , -- Zero-APR second debt alongside high-APR first debt with rollover.
    ⟨true, false, -120000, 0, 10000, 1, 1, 2200, true, false, -240000, 0, 10000, 1, 1, 0, 5000, 25000⟩
  , -- Single-month payoff where extra exceeds total owed (no overpayment past zero).
    ⟨true, false, -5000, 0, 1000, 1, 1, 2400, true, false, -3000, 0, 500, 1, 1, 1200, 50000, 100000⟩
  , -- Foreign EUR + CAD accounts with non-trivial FX ratios.
    ⟨true, false, -100000, -25000, 5000, 1085, 1000, 1999, true, true, 250000, -50000, 6000, 74, 100, 850, 2500, 15000⟩
  , -- Unknown minimums (0) with extra1 = 0 (non-amortizing) vs extra2 = 20000 (clears).
    ⟨true, false, -80000, 0, 0, 1, 1, 1800, true, false, -40000, 0, 0, 1, 1, 900, 0, 20000⟩
  ]

def randomCase (seed : Nat) : Case :=
  let s1 := next seed
  let s2 := next s1
  let s3 := next s2
  let s4 := next s3
  let s5 := next s4
  let s6 := next s5
  let s7 := next s6
  let s8 := next s7
  let s9 := next s8
  let s10 := next s9
  let s11 := next s10
  let s12 := next s11
  let counts0 : Bool := s1 % 11 != 0
  let posOwed0 : Bool := s1 / 11 % 2 == 0
  let mag0 : Nat := draw s2 20 + 1
  let deltaMag0 : Nat := if s2 % 5 == 0 then mag0 else if s2 % 5 == 1 then mag0 + draw s3 14 + 1 else draw s3 16
  let open0 : Int := if posOwed0 then (mag0 : Int) else -(mag0 : Int)
  let delta0 : Int := if posOwed0 then -(deltaMag0 : Int) else (deltaMag0 : Int)
  let minRaw0 : Int := if s4 % 7 == 0 then 0 else ((mag0 / (s4 / 2 ^ 20 % 48 + 12) + s4 % 250 + 1 : Nat) : Int)
  let fxKind0 := s5 % 5
  let fxNum0 : Nat := if fxKind0 == 0 then 1 else if fxKind0 == 1 then 1 else s5 / 2 ^ 20 % 180 + 20
  let fxDen0 : Nat := if fxKind0 == 0 then 1 else if fxKind0 == 1 then 100000 else 100
  let rate1 : Nat := if s6 % 6 == 0 then 0 else s6 / 2 ^ 20 % 1800 + 1
  let rate0 : Nat := rate1 + s7 / 2 ^ 20 % 1500 + 1
  let counts1 : Bool := s8 % 13 != 0
  let posOwed1 : Bool := s8 / 13 % 2 == 0
  let mag1 : Nat := draw s9 20 + 1
  let deltaMag1 : Nat := if s9 % 6 == 0 then mag1 else if s9 % 6 == 1 then mag1 + draw s10 14 + 1 else draw s10 16
  let open1 : Int := if posOwed1 then (mag1 : Int) else -(mag1 : Int)
  let delta1 : Int := if posOwed1 then -(deltaMag1 : Int) else (deltaMag1 : Int)
  let minRaw1 : Int := if s11 % 7 == 0 then 0 else ((mag1 / (s11 / 2 ^ 20 % 48 + 12) + s11 % 250 + 1 : Nat) : Int)
  let fxKind1 := s12 % 5
  let fxNum1 : Nat := if fxKind1 == 0 then 1 else if fxKind1 == 1 then 1 else s12 / 2 ^ 20 % 180 + 20
  let fxDen1 : Nat := if fxKind1 == 0 then 1 else if fxKind1 == 1 then 100000 else 100
  let extra1 : Nat := if seed % 4 == 0 then 0 else draw (next s12) 15
  let extra2 : Nat := extra1 + draw (next (next s12)) 15
  ⟨counts0, posOwed0, open0, delta0, minRaw0, fxNum0, fxDen0, rate0,
   counts1, posOwed1, open1, delta1, minRaw1, fxNum1, fxDen1, rate1,
   extra1, extra2⟩

def rows : List String :=
  (fixedCases ++ (randoms 97 1000).map randomCase).map formatCase

def main (args : List String) : IO Unit := do
  write args "debt-plan.tsv" rows
