/-
SPDX-License-Identifier: MIT

Writes proved test vectors for CashFlux.DebtPages:
- debt-pages-ahead.tsv: paid-ahead with taxes/insurance, finding 1 examples, FX conversion floor,
  missing FX rate classification, and month-1 money for another debt before/after +1 cent.
- debt-pages-own.tsv: debt payoff plans in another currency (EUR, JPY, KWD, COP, CLP) with
  ending-zero conservation and calendar-year rollups.
- debt-pages-misc.tsv: multi-currency totals with missing FX rates (kind 0), needed monthly
  payment bisection (kind 1), road sampling (kind 2), consolidation budget partition and way
  (kind 3), truncated payoff.Months prefix conservation (kind 4), and carduse.Excess (kind 5).
-/
import CashFlux.DebtPages
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MainCurrency CashFlux.Amortize CashFlux.PayoffPlan CashFlux.Debt CashFlux.DebtPages

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Currency table ordered alphabetically so `Nat` `<` matches Go lexicographic code sorting:
0=BHD (3 dec, missing FX), 1=CLP (0 dec, 0.001), 2=COP (2 dec, 0.00001), 3=EUR (2 dec, 1.13),
4=GBP (2 dec, missing FX), 5=JPY (0 dec, 0.0067), 6=KWD (3 dec, 3.25), 7=USD (2 dec, 1),
8=ZZZ (2 dec, missing FX). -/
structure CurSpec where
  id : Nat
  scale : Nat
  hasFX : Bool
  rate : Worth

def curSpec (id : Nat) : CurSpec :=
  match id with
  | 0 => ⟨0, 1000, false, one⟩           -- BHD (3 decimals, missing rate)
  | 1 => ⟨1, 1,    true,  ⟨1, 1000⟩⟩     -- CLP (0 decimals, weak: 0.001 USD)
  | 2 => ⟨2, 100,  true,  ⟨1, 100000⟩⟩   -- COP (2 decimals, very weak: 0.00001 USD)
  | 3 => ⟨3, 100,  true,  ⟨113, 100⟩⟩    -- EUR (2 decimals, 1.13 USD)
  | 4 => ⟨4, 100,  false, one⟩           -- GBP (2 decimals, missing rate)
  | 5 => ⟨5, 1,    true,  ⟨67, 10000⟩⟩   -- JPY (0 decimals, 0.0067 USD)
  | 6 => ⟨6, 1000, true,  ⟨325, 100⟩⟩    -- KWD (3 decimals, 3.25 USD)
  | 7 => ⟨7, 100,  true,  one⟩           -- USD (2 decimals, base)
  | _ => ⟨8, 100,  false, one⟩           -- ZZZ (2 decimals, missing rate)

def outsideCode : Outside → Nat
  | .inPlan => 0
  | .leftOut => 1
  | .overdrawn => 2
  | .damaged => 3
  | .chosen => 4
  | .mortgage => 5
  | .noRateNorLeast => 6
  | .noRate => 7
  | .noLeast => 8
  | .noExchange => 9

/-! ### 1. `debt-pages-ahead.tsv` -/

/-- One row of `debt-pages-ahead.tsv` (18 fields):
curId, dueDay, owed, aprBps, payment, includes, found, done, extra,
otherOwed, otherAprBps, otherMin,
wantOutside, wantAhead, wantInBaseBal, wantInBaseMin, wantInBaseAhead, wantOtherPay -/
def aheadRow (curId dueDay owed aprBps payment includes found : Nat) (done : Bool)
    (extra otherOwed otherAprBps otherMin : Nat) : String :=
  let c := curSpec curId
  let out := classifyDebt false true true true true true true payment c.hasFX
  let ah := aheadOf payment includes found done
  let (bBal, bMin, bAh, otherPay) :=
    if out = .inPlan then
      let bb := toBaseFloor c.rate c.scale 100 owed
      let bm := toBaseFloor c.rate c.scale 100 payment
      let size := toBaseNat c.rate c.scale 100 ah.natAbs
      -- Below zero the debt takes that much more than its minimum.
      let up := if ah < 0 then size else 0
      let op := otherDebtMonth1Pay extra (bm + up) (size - up) bb aprBps otherMin 0 otherOwed otherAprBps 120000
      (bb, bm, ((size - up : Nat) : Int) - up, op)
    else
      (0, 0, 0, 0)
  let cols : List Int :=
    [curId, dueDay, owed, aprBps, payment, includes, found, bool01 done, extra,
     otherOwed, otherAprBps, otherMin,
     outsideCode out, ah, bBal, bMin, bAh, otherPay]
  "\t".intercalate (cols.map toString)

def aheadVectors : List String :=
  -- Fixed cases: Finding 1's two exact examples, escrow boundaries, currencies (JPY, KWD, COP, CLP),
  -- missing FX rate (BHD), day 31, large amounts, small balance clearing in month 1, zero APR,
  -- manual settled, autopost, and overpayment.
  let fixed : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Bool × Nat × Nat × Nat × Nat) := [
    -- Finding 1, example 1: $180,000 mortgage, 6%, $1,500/mo ($1,100 P&I + $400 taxes & insurance),
    -- due 1st; Visa $6,000 at 22%, min $150; $500 extra. Paid $1,499.99 vs $1,500.00 -> Visa gets $650.00.
    (7, 1,  18000000 - 149999, 600,  110000, 40000, 149999, false, 50000, 600000, 2200, 15000),
    (7, 1,  18000000 - 150000, 600,  110000, 40000, 150000, true,  50000, 600000, 2200, 15000),
    -- Escrow-only & overpayment around Finding 1 example 1:
    (7, 1,  18000000,          600,  110000, 40000, 0,      false, 50000, 600000, 2200, 15000),
    (7, 1,  18000000 - 39999,  600,  110000, 40000, 39999,  false, 50000, 600000, 2200, 15000),
    (7, 1,  18000000 - 40000,  600,  110000, 40000, 40000,  false, 50000, 600000, 2200, 15000),
    (7, 1,  18000000 - 40001,  600,  110000, 40000, 40001,  false, 50000, 600000, 2200, 15000),
    (7, 1,  18000000 - 160000, 600,  110000, 40000, 160000, true,  50000, 600000, 2200, 15000),
    (7, 1,  18000000 - 250000, 600,  110000, 40000, 250000, true,  50000, 600000, 2200, 15000),
    -- Finding 1, example 2: $5,000 loan, 6%, $150/mo ($100 P&I + $50 escrow), due 5th;
    -- Visa $1,000 at 24%, min $50; $75 extra. Paid $149.99 vs $150.00 -> Visa gets $125.00.
    (7, 5,  500000 - 14999,    600,  10000,  5000,  14999,  false, 7500,  100000, 2400, 5000),
    (7, 5,  500000 - 15000,    600,  10000,  5000,  15000,  true,  7500,  100000, 2400, 5000),
    -- Small balance clearing in month 1 (< remaining minimum), before & after +1 cent:
    (7, 25, 4000,              0,    10000,  2000,  2000,   false, 5000,  100000, 2400, 5000),
    (7, 25, 3999,              0,    10000,  2000,  2001,   false, 5000,  100000, 2400, 5000),
    -- Day 31 due date with escrow & 0% APR:
    (7, 31, 800000,            0,    50000,  15000, 64999,  false, 25000, 200000, 1800, 10000),
    (7, 31, 799999,            0,    50000,  15000, 65000,  true,  25000, 200000, 1800, 10000),
    -- Manual settled (done=true with found < least) and autopost (done=false with found >= least):
    (7, 25, 900000,            500,  100000, 25000, 0,      true,  30000, 400000, 2000, 10000),
    (7, 25, 860000,            500,  100000, 25000, 40000,  true,  30000, 400000, 2000, 10000),
    (7, 25, 775000,            500,  100000, 25000, 125000, false, 30000, 400000, 2000, 10000),
    -- JPY (0 decimals, 0.0067 USD/JPY) across full-payment boundary & day 31:
    (5, 31, 2000000,           300,  50000,  10000, 59999,  false, 20000, 300000, 1800, 10000),
    (5, 31, 1999999,           300,  50000,  10000, 60000,  true,  20000, 300000, 1800, 10000),
    -- KWD (3 decimals, 3.25 USD/KWD) across full-payment boundary:
    (6, 25, 5000000,           450,  100000, 25000, 124999, false, 15000, 200000, 2200, 10000),
    (6, 25, 4999999,           450,  100000, 25000, 125000, true,  15000, 200000, 2200, 10000),
    -- Weak currency COP (0.00001 USD/COP) where balance & minimum round to 0 -> floored to 1 base cent:
    (2, 25, 10000,             600,  2000,   500,   2499,   false, 10000, 200000, 2400, 5000),
    (2, 25, 9999,              600,  2000,   500,   2500,   true,  10000, 200000, 2400, 5000),
    -- Missing exchange rate BHD (3 decimals): classified as NoExchange, never InPlan:
    (0, 25, 2500000,           600,  50000,  10000, 30000,  false, 10000, 200000, 2400, 5000),
    (0, 25, 2440000,           600,  50000,  10000, 60000,  true,  10000, 200000, 2400, 5000),
    -- Large USD amounts ($100,000,000.00):
    (7, 25, 10000000000,       500,  60000000, 15000000, 74999999, false, 5000000, 50000000, 1500, 1000000),
    (7, 25, 9999999999,        500,  60000000, 15000000, 75000000, true,  5000000, 50000000, 1500, 1000000)
  ]
  -- Paired randoms testing found vs found+1 across USD, EUR, JPY, KWD, COP, CLP, and missing BHD/GBP:
  let rands := (randoms 20261 90).flatMap fun seed =>
    let part (k : Nat) := next (seed + 11 * k) / 2 ^ 20
    let curPool : List Nat := [7, 3, 5, 6, 2, 1, 0, 4]
    let curId := curPool[part 1 % curPool.length]!
    let duePool : List Nat := [1, 5, 25, 31]
    let dueDay := duePool[part 2 % duePool.length]!
    let payment := (part 3 % 180000) + 500
    let includes := if part 4 % 4 = 0 then 0 else (part 5 % 60000) + 1
    let least := payment + includes
    let found := match part 6 % 5 with
      | 0 => least - 1
      | 1 => if includes = 0 then 0 else includes - 1
      | 2 => includes
      | 3 => part 7 % least
      | _ => least
    let owed := least * 15 + (part 8 % 200000) + 10000
    let aprBps := if part 9 % 5 = 0 then 0 else (part 9 % 900) + 100
    let extra := (part 10 % 80000) + 1000
    let otherMin := (part 11 % 20000) + 2000
    let otherOwed := otherMin * 12 + extra * 2 + 50000
    let otherAprBps := aprBps + 500 + (part 12 % 1000)
    if found < least then
      [ (curId, dueDay, owed,     aprBps, payment, includes, found,     false,                      extra, otherOwed, otherAprBps, otherMin),
        (curId, dueDay, owed - 1, aprBps, payment, includes, found + 1, decide (found + 1 ≥ least), extra, otherOwed, otherAprBps, otherMin) ]
    else
      [ (curId, dueDay, owed,     aprBps, payment, includes, found,     true,                       extra, otherOwed, otherAprBps, otherMin) ]
  (fixed ++ rands).map fun (c, dd, ow, apr, pay, inc, fnd, dn, ex, oOw, oApr, oMin) =>
    aheadRow c dd ow apr pay inc fnd dn ex oOw oApr oMin

/-! ### 2. `debt-pages-own.tsv` -/

/-- Starting calendar month index `year * 12 + (month - 1)` for `today = 2026-06-20`:
dueDay > 20 starts in June 2026 (2026*12 + 5); dueDay <= 20 starts in July 2026 (2026*12 + 6). -/
def firstMonthIndex (dueDay : Nat) : Nat :=
  if dueDay > 20 then 2026 * 12 + 5 else 2026 * 12 + 6

/-- One row of `debt-pages-own.tsv` (17 fields):
curId, dueDay, owed, aprBps, minPay, extra, usdOwed, usdAprBps, usdMin,
months, ownTotalPaid, ownTotalInterest, ownLastLeft, firstOwnPaid, firstOwnInterest,
yearCount, lastYearLeft -/
def ownRow? (curId dueDay owed aprBps minPay extra usdOwed usdAprBps usdMin : Nat) : Option String :=
  let c := curSpec curId
  let foreignDebt : OwnDebt := ⟨0, owed, aprBps, minPay, c.rate, c.scale⟩
  let debts : List OwnDebt :=
    if usdOwed = 0 then [foreignDebt]
    else [foreignDebt, ⟨1, usdOwed, usdAprBps, usdMin, one, 100⟩]
  let budget := extra + (debts.map fun d => d.cost 100 d.minimum).sum
  -- The plan has to pay off all of them, so the last month of each is one with nothing left.
  let ends := debts.all fun d =>
    ((traceOwn true 120000 100 budget d.id 1200 debts).getLast?.map OwnRow.left) == some 0
  if !ends then none
  else
    let ownRows := traceOwn true 120000 100 budget 0 1200 debts
    let m0 := firstMonthIndex dueDay
    let dated := ownRows.zipIdx.map fun (row, idx) => ((m0 + idx) / 12, row)
    let yrs := groupYears dated
    let totalPaid := (ownRows.map OwnRow.paid).sum
    let totalInt := (ownRows.map OwnRow.interest).sum
    let lastLeft := ownLastLeft ownRows owed
    let (firstPaid, firstInt) := match ownRows.head? with
      | some r => (r.paid, r.interest)
      | none => (0, 0)
    let lastYrLeft := (yrs.getLast?.map YearSummary.left).getD owed
    let cols : List Nat :=
      [curId, dueDay, owed, aprBps, minPay, extra, usdOwed, usdAprBps, usdMin,
       ownRows.length, totalPaid, totalInt, lastLeft, firstPaid, firstInt,
       yrs.length, lastYrLeft]
    some ("\t".intercalate (cols.map toString))

def ownVectors : List String :=
  let fixed : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- EUR single debt & two-debt with USD card:
    (3, 15, 500000,   1200, 25000,  10000, 0,      0,    0),
    (3, 31, 800000,   1850, 30000,  20000, 200000, 2400, 8000),
    -- JPY (0 decimals, 0.0067 USD/JPY): single & multi-debt, day 31, 0% APR:
    (5, 25, 150000,   1800, 5000,   5000,  0,      0,    0),
    (5, 31, 500000,   1500, 15000,  10000, 150000, 2200, 5000),
    (5, 1,  80000,    0,    4000,   0,     0,      0,    0),
    -- KWD (3 decimals, 3.25 USD/KWD): single & multi-debt, day 31:
    (6, 25, 2000000,  900,  100000, 15000, 0,      0,    0),
    (6, 31, 1500000,  1400, 80000,  10000, 300000, 2000, 10000),
    -- Weak currency COP (0.00001 USD/COP): tiny debt & minimum that rounds to 0 -> floored to 1 base cent!
    (2, 25, 10000,    2400, 500,    0,     0,      0,    0),
    (2, 5,  50000000, 1800, 3000,   2000,  0,      0,    0),
    (2, 31, 80000000, 1200, 4000000, 5000, 100000, 1999, 5000),
    -- Weak 0-decimal currency CLP (0.001 USD/CLP):
    (1, 25, 500000,   1600, 25000,  5000,  0,      0,    0),
    (1, 31, 100,      1200, 1,      0,     0,      0,    0),
    -- Large foreign amounts (JPY ¥50,000,000 and KWD 500,000.000):
    (5, 25, 50000000, 600,  2000000, 50000, 0,     0,    0),
    (6, 25, 500000000, 500, 20000000, 100000, 0,   0,    0)
  ]
  let rands := (randoms 20262 85).map fun seed =>
    let part (k : Nat) := next (seed + 13 * k) / 2 ^ 20
    let curPool : List Nat := [3, 5, 6, 2, 1]
    let curId := curPool[part 1 % curPool.length]!
    let duePool : List Nat := [1, 5, 15, 25, 31]
    let dueDay := duePool[part 2 % duePool.length]!
    let owed := match curId with
      | 2 => ((part 3 % 5000000) + 1000) * 10   -- COP
      | 5 => (part 3 % 1000000) + 5000           -- JPY
      | 1 => (part 3 % 1000000) + 500            -- CLP
      | 6 => (part 3 % 5000000) + 100000         -- KWD
      | _ => (part 3 % 1000000) + 20000          -- EUR
    let aprBps := if part 4 % 6 = 0 then 0 else (part 4 % 2600) + 100
    let minPay := max 1 (owed / ((part 5 % 36) + 6))
    let extra := if part 6 % 3 = 0 then 0 else (part 6 % 30000) + 500
    let hasUsd := part 7 % 2 = 0
    let usdOwed := if hasUsd then (part 8 % 400000) + 20000 else 0
    let usdAprBps := if hasUsd then (part 9 % 2500) + 200 else 0
    let usdMin := if hasUsd then max 500 (usdOwed / ((part 10 % 30) + 8)) else 0
    (curId, dueDay, owed, aprBps, minPay, extra, usdOwed, usdAprBps, usdMin)
  (fixed ++ rands).filterMap fun (c, dd, ow, apr, mp, ex, uOw, uApr, uMin) =>
    ownRow? c dd ow apr mp ex uOw uApr uMin

/-! ### 3. `debt-pages-misc.tsv` -/

/-- Kind 0: multi-currency totals with missing FX rates (3 debt entries per row).
Fields: 0, (out, known, owed, cur) x 3, wantAmount, wantMissingCount, m0, m1, m2 (99=none). -/
def totalVectors : List String :=
  let mkEntry (outCode : Nat) (known : Bool) (owed curId : Nat) : TotalEntry :=
    let c := curSpec curId
    let o := match outCode with
      | 1 => .leftOut
      | 9 => .noExchange
      | 4 => .chosen
      | _ => .inPlan
    ⟨o, known, owed, c.id, c.hasFX, c.rate, c.scale⟩
  let fixed : List (List (Nat × Bool × Nat × Nat)) := [
    -- All rates present (USD + JPY + KWD): missing=[]
    [(4, true, 100000, 7), (4, true, 150000, 5), (4, true, 200000, 6)],
    -- One missing (BHD), two present (EUR, COP): missing=[0 (BHD)]
    [(9, true, 500000, 0), (4, true, 100000, 3), (4, true, 5000000, 2)],
    -- Two missing in reverse order (ZZZ, BHD) + duplicate ZZZ: missing=[0 (BHD), 8 (ZZZ)]
    [(9, true, 10000, 8), (9, true, 20000, 0), (9, true, 30000, 8)],
    -- Three distinct missing (ZZZ, GBP, BHD): sorted [0, 4, 8], amount=0
    [(9, true, 5000, 8), (9, true, 6000, 4), (9, true, 7000, 0)],
    -- LeftOut debt with missing currency BHD is NOT counted and NOT in missing:
    [(1, true, 999999, 0), (4, true, 25000, 7), (4, true, 10000, 5)],
    -- Weak COP + CLP + missing GBP:
    [(4, true, 100, 2), (4, true, 5000, 1), (9, true, 40000, 4)]
  ]
  let rands := (randoms 20263 40).map fun seed =>
    let part (k : Nat) := next (seed + 17 * k) / 2 ^ 20
    (List.range 3).map fun i =>
      let curId := part (3 * i + 1) % 9
      let c := curSpec curId
      let outCode := if part (3 * i + 2) % 7 = 0 then 1 else if !c.hasFX then 9 else 4
      let owed := (part (3 * i + 3) % 500000) + 100
      (outCode, true, owed, curId)
  (fixed ++ rands).map fun trip =>
    let entries := trip.map fun (o, k, ow, c) => mkEntry o k ow c
    let res := totalDebts 100 entries
    let m0 := res.missing[0]?.getD 99
    let m1 := res.missing[1]?.getD 99
    let m2 := res.missing[2]?.getD 99
    let inCols := trip.flatMap fun (o, k, ow, c) => [o, bool01 k, ow, c]
    let cols := [0] ++ inCols ++ [res.amount, res.missing.length, m0, m1, m2]
    "\t".intercalate (cols.map toString)

/-- Exact model of `books.needed` for a single USD debt that does not clear at `extra = 0`. -/
def neededFor (owed aprBps minPay : Nat) : Nat :=
  let d : Debt := ⟨0, owed, aprBps, minPay⟩
  let clears (ex : Nat) : Bool :=
    let b := minPay + ex
    if b ≤ Amortize.interest aprBps 120000 owed then false
    else decide (PayoffPlan.owed (run true 120000 b 1200 [d]).debts = 0)
  let high := owed + Amortize.interest aprBps 120000 owed + 1
  minPay + bisect clears 32 0 high

/-- Kind 1: `books.needed` (exact highest monthly payment that never clears).
Fields: 1, owed, aprBps, minPay, wantNeeded -/
def neededVectors : List String :=
  let cases : List (Nat × Nat × Nat) := [
    (100000,   2400, 1500),   -- $1,000 at 24%, min $15 (interest $20)
    (100000,   2400, 2000),   -- min == exact monthly interest $20
    (500000,   1800, 5000),   -- $5,000 at 18%, min $50 (interest $75)
    (1000000,  1200, 10000),  -- $10,000 at 12%, min $100 (interest $100)
    (2500000,  2999, 40000),  -- high APR 29.99%
    (10000000, 600,  40000),  -- $100,000 at 6%, min $400 (interest $500)
    (50000,    3600, 100),    -- small balance, 36% APR
    (20000000, 900,  100000)  -- $200,000 at 9%, min $1,000
  ]
  cases.map fun (ow, apr, mp) =>
    let n := neededFor ow apr mp
    s!"1\t{ow}\t{apr}\t{mp}\t{n}"

/-- Kind 2: `roadPoints(months, most)`.
Fields: 2, months, most, len, first, last -/
def roadPointVectors : List String :=
  let cases : List (Nat × Nat) := [
    (1, 59), (2, 59), (12, 59), (58, 59), (59, 59), (60, 59), (61, 59),
    (118, 59), (119, 59), (120, 59), (121, 59), (240, 59), (600, 59), (1200, 59),
    (1, 60), (59, 60), (60, 60), (61, 60), (120, 60), (121, 60), (360, 60), (1200, 60)
  ]
  cases.map fun (m, most) =>
    let pts := roadPoints m most
    s!"2\t{m}\t{most}\t{pts.length}\t{pts.head?.getD 0}\t{pts.getLast?.getD 0}"

/-- Kind 3: `books.combine` budget partition and `way` (2 replaced USD debts + 1 kept USD debt).
Fields: 3, keptBal, keptApr, keptMin, r1Bal, r1Apr, r1Min, r2Bal, r2Apr, r2Min,
extra, fee, loanApr, loanTerm, wantBorrowed, wantLoanMin, wantNow, wantAbove, wantCostWay, wantDiff -/
def wayCode : Way → Nat | .less => 0 | .equal => 1 | .more => 2

def combineVectors : List String :=
  let cases : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- Lower rate, fits inside old budget (above = 0, Cost = Less):
    (200000, 1000, 8000, 300000, 2400, 12000, 200000, 2200, 8000, 10000, 0,     1200, 36),
    -- Higher fee, short term raises monthly payment (above > 0):
    (200000, 1000, 8000, 300000, 2400, 12000, 200000, 2200, 8000, 5000,  25000, 1000, 12),
    -- Higher rate + fee makes consolidation more expensive (Cost = More):
    (100000, 800,  5000, 200000, 1000, 10000, 150000, 1100, 8000, 5000,  30000, 1800, 48),
    -- 0% consolidation loan with 0 fee (Cost = Less):
    (150000, 1200, 6000, 250000, 2000, 10000, 250000, 2000, 10000, 10000, 0,    0,    24),
    -- Large balances:
    (5000000, 600, 150000, 4000000, 1900, 120000, 3000000, 2100, 90000, 50000, 50000, 900, 60)
  ]
  cases.map fun (kb, ka, km, b1, a1, m1, b2, a2, m2, ex, fee, la, lt) =>
    let borrowed := b1 + b2 + fee
    let loanMin := Amortize.level la 120000 lt borrowed
    let nowMin := m1 + m2
    let before := km + m1 + m2 + ex
    let after := km + loanMin
    let (extraAfter, above) := combineBudget before after
    let kept : Debt := ⟨0, kb, ka, km⟩
    let r1 : Debt := ⟨1, b1, a1, m1⟩
    let r2 : Debt := ⟨2, b2, a2, m2⟩
    let loan : Debt := ⟨3, borrowed, la, loanMin⟩
    let z (_ : Nat) := 0
    let origMin (i : Nat) := if i = 0 then km else if i = 1 then m1 else if i = 2 then m2 else 0
    let nextMin (i : Nat) := if i = 0 then km else if i = 3 then loanMin else 0
    let nextTerm (i : Nat) := if i = 3 then lt else 0
    let saved := runPlan true 120000 before 0 z origMin z 1199 [kept, r1, r2]
    let nextP := runPlan true 120000 (after + extraAfter) 0 z nextMin nextTerm 1199 [kept, loan]
    let diff : Int := ((nextP.interest + fee : Nat) : Int) - (saved.interest : Int)
    let (w, sz) := wayOf diff
    let cols : List Nat :=
      [3, kb, ka, km, b1, a1, m1, b2, a2, m2, ex, fee, la, lt,
       borrowed, loanMin, nowMin, above, wayCode w, sz]
    "\t".intercalate (cols.map toString)

/-- Kind 4: `payoff.Months` truncated prefix conservation (including growing / non-clearing plans).
Fields: 4, avalanche, extra, months,
b0, a0, m0, ah0, t0, b1, a1, m1, ah1, t1,
wantInterest, wantPaid, wantLeft -/
def monthsVectors : List String :=
  let fixed : List (Bool × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- Growing plan (min < interest, extra = 0) truncated at 2 and 12 months:
    (true,  0,    2,  100000, 2400, 1000, 0,    0, 200000, 1800, 1500, 0,    0),
    (true,  0,    12, 100000, 2400, 1000, 0,    0, 200000, 1800, 1500, 0,    0),
    -- With paid-ahead and term ending inside the prefix:
    (true,  5000, 6,  100000, 1800, 8000, 3000, 4, 300000, 1200, 10000, 2000, 0),
    (false, 2000, 5,  50000,  0,    5000, 5000, 0, 400000, 2400, 6000,  0,    0)
  ]
  let rands := (randoms 20264 30).map fun seed =>
    let part (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let av := part 1 % 2 == 0
    let ex := if part 2 % 3 = 0 then 0 else part 2 % 20000
    let mo := (part 3 % 18) + 1
    let b0 := (part 4 % 500000) + 10000
    let a0 := if part 5 % 4 = 0 then 0 else part 5 % 3000
    let m0 := (part 6 % 15000) + 500
    let ah0 := if part 7 % 3 = 0 then 0 else part 7 % (m0 + 2000)
    let t0 := if part 8 % 4 = 0 then (part 8 % 10) + 2 else 0
    let b1 := (part 9 % 500000) + 10000
    let a1 := if part 10 % 4 = 0 then 0 else part 10 % 3000
    let m1 := (part 11 % 15000) + 500
    let ah1 := if part 12 % 3 = 0 then 0 else part 12 % (m1 + 2000)
    let t1 := 0
    (av, ex, mo, b0, a0, m0, ah0, t0, b1, a1, m1, ah1, t1)
  (fixed ++ rands).map fun (av, ex, mo, b0, a0, m0, ah0, t0, b1, a1, m1, ah1, t1) =>
    let d0 : Debt := ⟨0, b0, a0, m0⟩
    let d1 : Debt := ⟨1, b1, a1, m1⟩
    let budget := ex + m0 + m1
    let ah (i : Nat) := if i = 0 then ah0 else if i = 1 then ah1 else 0
    let mn (i : Nat) := if i = 0 then m0 else if i = 1 then m1 else 0
    let tm (i : Nat) := if i = 0 then t0 else if i = 1 then t1 else 0
    let res := runPlan av 120000 budget 0 ah mn tm (mo - 1) [d0, d1]
    let left := PayoffPlan.owed res.debts
    let cols : List Nat :=
      [4, bool01 av, ex, mo, b0, a0, m0, ah0, t0, b1, a1, m1, ah1, t1,
       res.interest, res.paid, left]
    "\t".intercalate (cols.map toString)

/-- Kind 5: `carduse.Excess`.
Fields: 5, owed, limit, wantExcess -/
def excessVectors : List String :=
  let maxI64 : Int := 2 ^ 63 - 1
  let fixed : List (Int × Int) := [
    (0, 0), (100, 0), (100, -500), (-500, 1000), (0, 1000),
    (999, 1000), (1000, 1000), (1001, 1000), (2500, 1000),
    (maxI64, maxI64), (maxI64, maxI64 - 1), (maxI64, 1), (-maxI64, maxI64)
  ]
  let rands := (randoms 20265 40).map fun seed =>
    let part (k : Nat) := next (seed + 23 * k) / 2 ^ 20
    let lim : Int := if part 1 % 8 = 0 then -(Int.ofNat (part 2 % 1000)) else Int.ofNat (draw (next (seed + 3)) 30)
    let ow : Int := if part 3 % 6 = 0 then -(Int.ofNat (part 4 % 10000)) else Int.ofNat (draw (next (seed + 5)) 31)
    (ow, lim)
  (fixed ++ rands).map fun (ow, lim) =>
    s!"5\t{ow}\t{lim}\t{cardExcess ow lim}"

def main (args : List String) : IO Unit := do
  write args "debt-pages-ahead.tsv" aheadVectors
  write args "debt-pages-own.tsv" ownVectors
  write args "debt-pages-misc.tsv" (totalVectors ++ neededVectors ++ roadPointVectors ++ combineVectors ++ monthsVectors ++ excessVectors)
