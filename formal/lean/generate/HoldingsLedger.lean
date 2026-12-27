/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.HoldingsLedger to formal/lean/vectors/holdings-ledger.tsv:
  kind 0: holdings.Position.With (allocated open lots + undated shares, refusals, JPY/KWD/USD)
  kind 1: holdings.dearer exact cross-multiplication ordering (including unknown costs & large shares)
  kind 2: holdings.Position.FeeByYear exact half-away-from-zero annual fee
  kind 3: kernel/investments history + result accounting identity (Start/In/Out/Income/Prices/Fees/Now)

Go tests:
  - internal/holdings/ledger_model_test.go (TestHoldingsLedgerMatchesTheProvedModel)
  - internal/kernel/investments/history_model_test.go (TestPortfolioHistoryMatchesTheProvedModel)
-/
import CashFlux.HoldingsLedger
import CashFlux.Testing

open CashFlux.Testing CashFlux.HoldingsLedger

private def boolNum (b : Bool) : String := if b then "1" else "0"

/-- Kind 0: Position.With.
Format (8 cols):
0, lots(csv shares:cost:known), newShares, hasTarget(0/1), targetCost,
   wantOk(0/1), wantUndatedShares, wantUndatedCost, wantTotalCost(-1 if unknown) -/
private def withVectors : List String :=
  let row (lots : List Lot) (newShares : Nat) (tc : Option Nat) : String :=
    let ls := ",".intercalate (lots.map fun l => s!"{l.shares}:{l.cost}:{boolNum l.known}")
    let (ht, tval) := match tc with | none => (false, 0) | some c => (true, c)
    match positionWith lots newShares tc with
    | none => s!"0\t{ls}\t{newShares}\t{boolNum ht}\t{tval}\t0\t0\t0\t-1"
    | some (_, und, rc) =>
      let tot : Int := match rc with | none => -1 | some c => (c : Int)
      s!"0\t{ls}\t{newShares}\t{boolNum ht}\t{tval}\t1\t{und.shares}\t{und.cost}\t{tot}"
  let one := 100000000
  [
    -- Known lot (5 shares, $500) + 5 undated shares, total $1200 -> undated gets $700
    row [⟨5 * one, 50000, true⟩] (10 * one) (some 120000),
    -- Two unknown lots (1 share, 2 shares) + 0 undated, total $100 -> 3333 + 6667 = 10000
    row [⟨1 * one, 0, false⟩, ⟨2 * one, 0, false⟩] (3 * one) (some 10000),
    -- Unknown lot (1 share) + undated (2 shares), total $100 -> undated gets 6667
    row [⟨1 * one, 0, false⟩] (3 * one) (some 10000),
    -- Target cost LESS than known lot -> ErrLess (refused)
    row [⟨5 * one, 50000, true⟩] (10 * one) (some 40000),
    -- Target cost MORE than known lot with 0 open shares -> ErrLess (refused)
    row [⟨5 * one, 50000, true⟩] (5 * one) (some 60000),
    -- New shares < bought -> ErrFewer (refused)
    row [⟨5 * one, 50000, true⟩] (4 * one) (some 50000),
    -- New shares = 0 -> ErrNothing (refused)
    row [⟨5 * one, 50000, true⟩] 0 (some 0),
    -- Unknown target cost (nil) with all lots known and exact shares -> cost = sum of lots
    row [⟨5 * one, 50000, true⟩, ⟨3 * one, 30000, true⟩] (8 * one) none,
    -- Unknown target cost (nil) with undated shares -> total cost unknown (-1)
    row [⟨5 * one, 50000, true⟩] (10 * one) none,
    -- Large 0-decimal JPY / 3-decimal KWD cost
    row [⟨10 * one, 10000000, true⟩] (25 * one) (some 25000000)
  ]

/-- Kind 1: dearer ordering.
Format (7 cols):
1, aShares, aCost, aKnown, bShares, bCost, bKnown, wantCmp(-1/0/1) -/
private def dearerVectors : List String :=
  let row (a b : Lot) : String :=
    s!"1\t{a.shares}\t{a.cost}\t{boolNum a.known}\t{b.shares}\t{b.cost}\t{boolNum b.known}\t{dearerCmp a b}"
  let one := 100000000
  [
    row ⟨3 * one, 10000, true⟩ ⟨6 * one, 20000, true⟩, -- exact tie: 100/3 == 200/6
    row ⟨3 * one, 10001, true⟩ ⟨6 * one, 20000, true⟩, -- 100.01/3 > 200/6
    row ⟨3 * one, 9999, true⟩ ⟨6 * one, 20000, true⟩,  -- 99.99/3 < 200/6
    row ⟨1 * one, 100, true⟩ ⟨1 * one, 999999, false⟩, -- known > unknown
    row ⟨1 * one, 999999, false⟩ ⟨1 * one, 100, true⟩, -- unknown < known
    row ⟨1000000000, 99999999999, true⟩ ⟨1000000001, 100000000000, true⟩ -- large cross product
  ]

/-- Kind 2: FeeByYear.
Format (5 cols):
2, curIdx(0=USD,1=JPY,2=KWD), shares, priceUnits, feeUnits, wantFee -/
private def feeVectors : List String :=
  let row (cur : Nat) (shares priceUnits feeUnits : Nat) : String :=
    -- scale = 10^dec: USD=100, JPY=1, KWD=1000
    let scale : Nat := if cur == 0 then 100 else if cur == 1 then 1 else 1000
    let val : Int := (CashFlux.roundNat (shares * priceUnits * scale) (100000000 * 100000000) : Int)
    let fee := feeByYear val feeUnits
    s!"2\t{cur}\t{shares}\t{priceUnits}\t{feeUnits}\t{fee}"
  let one := 100000000
  [
    -- $10,000 worth (100 shares @ $100), 0.03% ER (3 bps = 3000000 units) -> $3.00 = 300 cents
    row 0 (100 * one) (100 * one) 3000000,
    -- Half-cent tie: $1,000 worth, 0.005% ER (500000 units) -> 5 cents exact
    row 0 (10 * one) (100 * one) 500000,
    -- Half-cent tie rounding up: $500 worth, 0.001% ER (100000 units) -> 0.5 cents -> 1 cent!
    row 0 (5 * one) (100 * one) 100000,
    -- Zero fee
    row 0 (100 * one) (100 * one) 0,
    -- Zero-decimal JPY: 100 shares @ ¥1000 = ¥100,000, 0.15% ER -> ¥150
    row 1 (100 * one) (1000 * one) 15000000,
    -- Three-decimal KWD: 10 shares @ 50 KWD = 500.000 KWD, 0.25% ER -> 1.250 KWD = 1250
    row 2 (10 * one) (50 * one) 25000000
  ]

/-- Kind 3: Portfolio history & result accounting via investments.API.Page.
Format (12 cols):
3, curIdx(0=USD,1=JPY,2=KWD), openingBal, depositAmt(>=0), withdrawAmt(>=0), dividendAmt(>=0),
   feeAmt(>=0), gainAmt(Int),
   wantStart, wantIn, wantOut, wantIncome, wantFees, wantPrices, wantEarned, wantNow -/
private def historyVectors : List String :=
  let row (cur : Nat) (openBal dep wit div fee gain : Int) : String :=
    let entries : List HistEntry := [
      ⟨0, openBal, .other⟩,
      ⟨5, dep, .paid⟩,
      ⟨8, -wit, .paid⟩,
      ⟨10, div, .income⟩,
      ⟨12, -fee, .spent⟩,
      ⟨15, gain, .other⟩
    ]
    let st := runEntries 0 entries
    let (_, earned, prices) := resultFrom openBal st
    s!"3\t{cur}\t{openBal}\t{dep}\t{wit}\t{div}\t{fee}\t{gain}\t{openBal}\t{st.inAmt}\t{st.outAmt}\t{st.income}\t{st.fees}\t{prices}\t{earned}\t{st.worth}"
  let edges : List String := [
    -- Standard growth: $10,000 start + $2,000 in - $500 out + $150 div - $25 fee + $800 market gain
    row 0 1000000 200000 50000 15000 2500 80000,
    -- Pure deposits & withdrawals (zero market gain, zero div, zero fee -> earned = 0!)
    row 0 500000 300000 100000 0 0 0,
    -- Market loss exceeding dividends
    row 0 1000000 0 0 5000 1000 (-150000),
    -- Zero-decimal JPY large portfolio
    row 1 50000000 10000000 2000000 500000 50000 3000000,
    -- Three-decimal KWD
    row 2 10000000 2500000 1000000 125000 15000 (-500000)
  ]
  let rand := (randoms 1641 15).map fun s =>
    let step (k : Nat) : Nat := next (s + 43 * k) / 2 ^ 16
    let cur := step 1 % 3
    let ob : Int := ((step 2 % 500000 : Nat) : Int) + 50000
    let dep : Int := (step 3 % 100000 : Nat)
    let wit : Int := (step 4 % 40000 : Nat)
    let div : Int := (step 5 % 10000 : Nat)
    let fee : Int := (step 6 % 5000 : Nat)
    let gain : Int := ((step 7 % 200000 : Nat) : Int) - 100000
    row cur ob dep wit div fee gain
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "holdings-ledger.tsv" (withVectors ++ dearerVectors ++ feeVectors ++ historyVectors)
