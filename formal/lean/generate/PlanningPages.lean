/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.PlanningPages to formal/lean/vectors/planning-pages.tsv:
  kind 0: Purchase 60-day Ahead & Touched priority (cash < bill < goal < keep, JPY/KWD/USD)
  kind 1: Cash forecast withEveryday (30/60/90 days, day 0 unchanged, exact end balance)
  kind 2: Year ahead pacing & trying less spending (cap at spending, exact +12*effLess)
  kind 3: Plan depletion & MonthlyNetChecked (`internal/planning`)

Go tests:
  - internal/kernel/planning/pages_model_test.go (TestPlanningPagesMatchTheProvedModel)
  - internal/planning/evaluate_model_test.go (TestEvaluatePlanMatchesTheProvedModel)
-/
import CashFlux.PlanningPages
import CashFlux.Testing

open CashFlux.Testing CashFlux.PlanningPages

private def boolNum (b : Bool) : String := if b then "1" else "0"

private def touchedStr : Option Touched → String
  | none => "none"
  | some t =>
    match t.kind with
    | .cash => "cash"
    | .bill => "bill"
    | .goal => "goal"
    | .keep => "keep"

/-- Kind 0: Purchase Ahead & Touched via planning.API.Purchase.
Format (12 cols):
0, curIdx(0=USD,1=JPY,2=KWD), startCash, billDay(1..59 or 0), billAmt(>=0),
   asideAmt, keepAmt, price,
   wantTouchedKind, wantDayIdx, wantShort, wantAlready(0/1) -/
private def purchaseAheadVectors : List String :=
  let row (cur : Nat) (start : Int) (billDay : Nat) (billAmt aside keep price : Int) : String :=
    let days := (List.range 61).map fun d =>
      if billDay > 0 && d ≥ billDay then start - billAmt else start
    let res := evalTouched start price aside keep days
    let (dIdx, sh, alr) := match res with
      | none => (0, 0, false)
      | some t => (t.dayIdx, t.short, t.already)
    s!"0\t{cur}\t{start}\t{billDay}\t{billAmt}\t{aside}\t{keep}\t{price}\t{touchedStr res}\t{dIdx}\t{sh}\t{boolNum alr}"
  let edges : List String := [
    -- Cash insufficient today -> cash, day 0
    row 0 50000 10 10000 0 0 60000,
    -- Cash covers today, bill on day 10 pushes below 0 -> bill, day 10
    row 0 100000 10 60000 10000 10000 50000,
    -- Bill stays >= 0, dips below aside (goal) on day 15 -> goal, day 15
    row 0 100000 15 30000 40000 20000 40000,
    -- Goal ok, dips below aside+keep on day 20 -> keep, day 20
    row 0 100000 20 20000 30000 30000 30000,
    -- Exact boundary: leaves exactly aside+keep -> none!
    row 0 100000 20 20000 30000 30000 20000,
    -- Already below keep without purchase -> keep, already=1
    row 0 50000 10 10000 20000 30000 5000,
    -- Zero-decimal JPY
    row 1 1000000 12 400000 200000 100000 450000,
    -- Three-decimal KWD
    row 2 500000 5 100000 150000 50000 250000
  ]
  let rand := (randoms 1631 20).map fun s =>
    let step (k : Nat) : Nat := next (s + 41 * k) / 2 ^ 16
    let cur := step 1 % 3
    let start : Int := ((step 2 % 200000 : Nat) : Int) + 10000
    let billDay := (step 3 % 25) + 5
    let billAmt : Int := (step 4 % 100000 : Nat)
    let aside : Int := if step 5 % 3 == 0 then 0 else (step 6 % 50000 : Nat)
    let keep : Int := if step 7 % 3 == 0 then 0 else (step 8 % 50000 : Nat)
    let price : Int := ((step 9 % 150000 : Nat) : Int) + 100
    row cur start billDay billAmt aside keep price
  edges ++ rand

/-- Kind 1: Cash forecast withEveryday via planning.API.Cash.
Format (7 cols):
1, curIdx(0=USD,1=JPY,2=KWD), spanDays(30/60/90), startCash, billAmt, monthEveryday, wantEndWithEveryday -/
private def cashEverydayVectors : List String :=
  let row (cur span : Nat) (start billAmt monthEv : Int) : String :=
    let endRaw := start - billAmt
    let endEv := endRaw - everydayShare monthEv span
    s!"1\t{cur}\t{span}\t{start}\t{billAmt}\t{monthEv}\t{endEv}"
  [
    row 0 30 500000 100000 120000,
    row 0 60 500000 100000 120000,
    row 0 90 500000 100000 120000,
    row 1 60 5000000 1000000 1500000,
    row 2 30 1000000 250000 365000
  ]

/-- Kind 2: Year ahead pacing & trying less spending via planning.API.Year.
Format (9 cols):
2, curIdx(0=USD,1=JPY,2=KWD), startNet, monthIncome, monthSpend, tryLess,
   wantUsualEnd, wantEffLess, wantTriedEnd, wantMore -/
private def yearVectors : List String :=
  let row (cur : Nat) (start inc spend less : Int) : String :=
    let kept := inc - spend
    let usualEnd := yearEnd start kept
    let (eff, triedEnd, more) := yearTrying start kept spend less
    s!"2\t{cur}\t{start}\t{inc}\t{spend}\t{less}\t{usualEnd}\t{eff}\t{triedEnd}\t{more}"
  let edges : List String := [
    row 0 100000 500000 350000 50000,
    -- Trying to cut MORE than total spending -> capped at monthSpend!
    row 0 100000 500000 350000 500000,
    -- Negative kept (spending > income), cutting spending turns positive
    row 0 200000 300000 400000 150000,
    -- Zero-decimal JPY
    row 1 5000000 800000 600000 100000,
    -- Three-decimal KWD
    row 2 1000000 400000 250000 300000
  ]
  let rand := (randoms 1632 15).map fun s =>
    let step (k : Nat) : Nat := next (s + 53 * k) / 2 ^ 16
    let cur := step 1 % 3
    let start : Int := ((step 2 % 400000 : Nat) : Int) - 50000
    let inc : Int := ((step 3 % 500000 : Nat) : Int) + 50000
    let spend : Int := ((step 4 % 450000 : Nat) : Int) + 10000
    let less : Int := ((step 5 % 500000 : Nat) : Int) + 100
    row cur start inc spend less
  edges ++ rand

/-- Kind 3: Plan MonthlyNetChecked & depletion (`internal/planning`).
Format (6 cols):
3, startBal, m1, m2, horizon, wantMonthlyNet, wantEndBal, wantDepletes(0/1) -/
private def planEvalVectors : List String :=
  let row (start m1 m2 : Int) (horizon : Nat) : String :=
    let monthly := m1 + m2
    let curve := (List.range horizon).map fun i => start + ((i + 1 : Nat) : Int) * monthly
    let endBal := curve.getLastD start
    let dep := planDepletes curve
    s!"3\t{start}\t{m1}\t{m2}\t{horizon}\t{monthly}\t{endBal}\t{boolNum dep}"
  [
    -- Ends at exact 0 -> does NOT deplete!
    row 120000 10000 (-20000) 12,
    -- Ends at -1 -> depletes!
    row 119999 10000 (-20000) 12,
    -- Starts negative, stays negative -> depletes!
    row (-100) 0 0 6,
    -- Starts negative, first month brings back to 0 -> does NOT deplete!
    row (-10000) 10000 0 6,
    -- Positive net -> never depletes
    row 0 50000 (-30000) 24
  ]

def main (args : List String) : IO Unit :=
  write args "planning-pages.tsv" (purchaseAheadVectors ++ cashEverydayVectors ++ yearVectors ++ planEvalVectors)
