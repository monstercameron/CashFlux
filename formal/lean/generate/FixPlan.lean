/-
SPDX-License-Identifier: MIT

Writes the inputs and proved expected outputs that internal/kernelread/fixstep compares against.
-/
import CashFlux.FixPlan
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.FixPlan

def stateCode : StepState → Int
  | .done => 0
  | .todo => 1
  | .ask => 2
  | .findOut => 3
  | .unknown => 4
  | .noEnd => 5

def kindCode : StepKind → Int
  | .deductibles => 0
  | .matchStep => 1
  | .expensiveDebt => 2
  | .allDebts => 3
  | .cheapDebt => 4
  | .home => 5
  | .starter => 6
  | .reserve => 7
  | .rothAndHealth => 8
  | .limits => 9
  | .quarter => 10
  | .fifteen => 11
  | .ahead => 12
  | .college => 13
  | .give => 14

def decodeAnswer : Nat → StepAnswer
  | 1 => .yes
  | 2 => .no
  | 3 => .unsure
  | 4 => .notMine
  | _ => .openAns

def makeDebt (id : Nat) (amt apr kind : Int) : Option DebtItem :=
  if amt ≤ 0 then none
  else
    let overdrawn := kind == 0
    let mortgage := kind == 2
    let rated := kind != 3
    let base := if rated then amt.toNat else 0
    let aprBps := if overdrawn = true ∨ apr < 0 then none else some apr.toNat
    some ⟨id, base, aprBps, overdrawn, mortgage, rated⟩

def slotId (xs : List DebtItem) (idx : Nat) : Int :=
  match xs[idx]? with
  | some d => (d.id : Int)
  | none => -1

def buildRow (plan orderMode : Nat) (cash : Int) (cashComplete : Bool) (monthCost : Int)
    (d0Amt d0Apr d0Kind d1Amt d1Apr d1Kind d2Amt d2Apr d2Kind : Int)
    (a0 a1 a2 a3 : Nat) : String :=
  let babySteps := plan == 1
  let avalanche := if orderMode == 1 then true else if orderMode == 2 then false else !babySteps
  let ds := [makeDebt 0 d0Amt d0Apr d0Kind, makeDebt 1 d1Amt d1Apr d1Kind, makeDebt 2 d2Amt d2Apr d2Kind].filterMap id
  let resTarget := reserveTarget monthCost
  let resShort := savingsShort resTarget cash
  let resPct := savingsPercent cash resTarget
  let resTenths := reserveTenths cash monthCost
  let resState := judgeSavingsState cash resTarget cashComplete
  let stShort := savingsShort starterDollars cash
  let stPct := savingsPercent cash starterDollars
  let stState := judgeSavingsState cash starterDollars cashComplete
  let primaryStep := if babySteps then DebtStep.allDebts else DebtStep.expensive
  let secondaryStep := if babySteps then DebtStep.home else DebtStep.cheap
  let pDebts := rankDebts avalanche (stepDebts primaryStep ds)
  let sDebts := rankDebts avalanche (stepDebts secondaryStep ds)
  let pState := judgeDebtStep primaryStep ds
  let sState := judgeDebtStep secondaryStep ds
  let steps := buildPlanSteps babySteps cash monthCost cashComplete ds
    (decodeAnswer a0) (decodeAnswer a1) (decodeAnswer a2) (decodeAnswer a3)
  let todoCode : Int := match todoStep steps with
    | some s => kindCode s.kind
    | none => -1
  let cols : List Int :=
    [ (plan : Int), (orderMode : Int), cash, if cashComplete then 1 else 0, monthCost
    , d0Amt, d0Apr, d0Kind, d1Amt, d1Apr, d1Kind, d2Amt, d2Apr, d2Kind
    , (a0 : Int), (a1 : Int), (a2 : Int), (a3 : Int)
    , resTarget, resShort, (resPct : Int), (resTenths : Int), stateCode resState
    , stShort, (stPct : Int), stateCode stState
    , stateCode pState, stateCode sState
    , slotId pDebts 0, slotId pDebts 1, slotId pDebts 2
    , slotId sDebts 0, slotId sDebts 1, slotId sDebts 2
    , (totalOwed pDebts : Int), (totalOwed sDebts : Int)
    , (nowIndex steps : Int), (doneCount steps : Int), (questionsCount steps : Int), todoCode
    ]
  "\t".intercalate (cols.map toString)

def pickDebt (seed : Nat) : Int × Int × Int :=
  let kindSel := seed / 2 ^ 20 % 5
  if kindSel = 0 then (0, -1, 1)
  else
    let kind : Int := match kindSel with
      | 1 => 0
      | 2 => 1
      | 3 => 2
      | _ => 3
    let amt : Int := match next (seed + 1) / 2 ^ 20 % 5 with
      | 0 => 50000
      | 1 => 100000
      | _ => (draw (next (seed + 2)) 22 : Int) + 1
    let apr : Int := if kind == 0 then -1
      else match next (seed + 3) / 2 ^ 20 % 7 with
        | 0 => -1
        | 1 => 0
        | 2 => 599
        | 3 => 600
        | 4 => 1800
        | 5 => 2499
        | _ => (next (seed + 4) / 2 ^ 20 % 3500 : Int)
    (amt, apr, kind)

def edgeCases : List String :=
  [ buildRow 0 0 0 true 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 1 1 1
  , buildRow 0 0 0 false 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 1 1 1
  , buildRow 0 0 299999 true 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 4 1 1
  , buildRow 0 0 299999 false 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 4 1 1
  , buildRow 0 0 300000 true 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 4 1 1
  , buildRow 0 0 300000 false 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 4 1 1
  , buildRow 1 0 99999 true 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 1 0 0
  , buildRow 1 0 99999 false 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 1 0 0
  , buildRow 1 0 100000 true 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 1 0 0
  , buildRow 1 0 100000 false 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 1 0 0
  , buildRow 1 0 350000 true 100000 0 (-1) 1 0 (-1) 1 0 (-1) 1 1 4 0 0
  , buildRow 0 0 350000 true 100000 50000 599 1 50000 600 1 80000 (-1) 0 1 1 1 1
  , buildRow 0 1 350000 true 100000 50000 (-1) 1 80000 1200 1 40000 900 3 1 1 0 0
  , buildRow 0 2 350000 true 100000 50000 (-1) 1 50000 1200 1 40000 900 3 1 1 0 0
  , buildRow 1 0 350000 true 100000 50000 599 1 200000 350 2 30000 (-1) 0 0 0 0 0
  , buildRow 0 0 10000 true 100000 50000 (-1) 1 0 (-1) 1 0 (-1) 1 3 0 0 0
  , buildRow 0 0 10000 true 100000 50000 (-1) 1 0 (-1) 1 0 (-1) 1 2 2 0 0
  , buildRow 0 0 400000 true 100000 50000 (-1) 2 0 (-1) 1 0 (-1) 1 1 1 1 1
  , buildRow 1 1 400000 true 100000 50000 599 1 50000 1800 1 50000 (-1) 1 1 1 0 0
  , buildRow 1 2 400000 true 100000 50000 599 1 50000 1800 1 50000 (-1) 1 1 1 0 0
  ]

def rows : List String :=
  edgeCases ++ (randoms 91 1080).map fun seed =>
    let plan := seed / 2 ^ 20 % 2
    let orderMode := next (seed + 1) / 2 ^ 20 % 3
    let monthCost : Int := (draw (next (seed + 2)) 20 : Int) + 100
    let cash : Int := match next (seed + 3) / 2 ^ 20 % 6 with
      | 0 => 0
      | 1 => 99999
      | 2 => 100000
      | 3 => 3 * monthCost - 1
      | 4 => 3 * monthCost
      | _ => (draw (next (seed + 4)) 23 : Int)
    let cashComplete := next (seed + 5) / 2 ^ 20 % 4 != 0
    let (d0Amt, d0Apr, d0Kind) := pickDebt (next (seed + 10))
    let (d1Amt, d1Apr, d1Kind) := pickDebt (next (seed + 20))
    let (d2Amt, d2Apr, d2Kind) := pickDebt (next (seed + 30))
    let a0 := next (seed + 40) / 2 ^ 20 % 5
    let a1 := next (seed + 41) / 2 ^ 20 % 5
    let a2 := next (seed + 42) / 2 ^ 20 % 5
    let a3 := next (seed + 43) / 2 ^ 20 % 5
    buildRow plan orderMode cash cashComplete monthCost
      d0Amt d0Apr d0Kind d1Amt d1Apr d1Kind d2Amt d2Apr d2Kind
      a0 a1 a2 a3

def main (args : List String) : IO Unit := do
  write args "fix-plan.tsv" rows
