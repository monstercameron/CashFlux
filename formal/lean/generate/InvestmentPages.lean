/-
SPDX-License-Identifier: MIT

Writes proved test vectors for CashFlux.InvestmentPages:
- investment-pages-returns.tsv: TimeWeighted (kind 0), MoneyWeighted exact zero-growth, refusals,
  and rational-bisected bounds (kind 1), Share (kind 2), and Yearly exact cases (kind 3), including
  every odd input (payment on first day, worth of zero in between, everything sold and bought
  again, payment larger than worth, only one valuation, two payments on one day, JPY/KWD/large).
- investment-pages-mix.tsv: Mix percents, moves, and exact-value Off distances including finding
  R7-specialist-16-2's exact numbers, refusals, no-targets mode, JPY/KWD/large amounts, and random
  mixes.
- investment-pages-pace.tsv: balancesheet.projectNext / nextRoundAbove / decadeOf (kind 0) and
  balancesheet.Shares (kind 1).
- investment-pages-worth.tsv: multi-currency net worth with missing exchange rates named and
  account shares on both sides (USD, EUR, JPY, KWD, CLP, missing BHD/GBP/ZZZ, overdrawn assets,
  overpaid debts, excluded/archived accounts).
-/
import CashFlux.InvestmentPages
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MainCurrency CashFlux.CurrencyConvert
open CashFlux.Accounts CashFlux.NetWorth CashFlux.InvestmentPages

def bool01 (b : Bool) : Nat := if b then 1 else 0

def joinCSV (xs : List String) : String := ",".intercalate xs

/-! ### 1. `investment-pages-returns.tsv` -/

def twrCode : TWRResult → Nat × Int
  | .ok t => (0, t)
  | .notMeasurable => (1, 0)
  | .gap => (2, 0)

def showWorths (ws : List WorthPt) : String :=
  joinCSV (ws.map fun w => s!"{w.day}:{w.amount}")

def showFlows (fs : List FlowPt) : String :=
  joinCSV (fs.map fun f => s!"{f.day}:{f.amount}")

def twrRow (ws : List WorthPt) (fs : List FlowPt) : String :=
  let (code, val) := twrCode (timeWeighted ws fs)
  s!"0\t{showWorths ws}\t{showFlows fs}\t{code}\t{val}"

def mwrExactZeroRow (startDay startAmt endDay endAmt : Int) (fs : List FlowPt) : String :=
  s!"1\t{startDay}\t{startAmt}\t{endDay}\t{endAmt}\t{showFlows fs}\t1\t0\t0"

def mwrRefusedRow (startDay startAmt endDay endAmt : Int) (fs : List FlowPt) : String :=
  s!"1\t{startDay}\t{startAmt}\t{endDay}\t{endAmt}\t{showFlows fs}\t0\t0\t0"

/-- Bisects `mwrPoly` with exact rational arithmetic (`q = 100000`, 22 steps) to produce proved
integer bounds `[loTenths, hiTenths]` for `MoneyWeighted`. Emits `none` if `[lo0, hi0]` does not
bracket a root. -/
def mwrBisectedRow (startDay startAmt endDay endAmt : Int) (fs : List FlowPt) : Option String :=
  if endDay ≤ startDay then none
  else
    let span := (endDay - startDay).toNat
    let act := activeFlows startDay endDay fs
    let q : Nat := 100000
    let lo0 : Nat := 1
    let hi0 : Nat := 4 * q
    if mwrPoly span startAmt endAmt act lo0 q ≤ 0 && 0 ≤ mwrPoly span startAmt endAmt act hi0 q then
      let (lo', hi') := mwrBisect span startAmt endAmt act q 22 lo0 hi0
      let loT := tenthsOfPower span lo' q
      let hiT := tenthsOfPower span hi' q
      some s!"1\t{startDay}\t{startAmt}\t{endDay}\t{endAmt}\t{showFlows fs}\t1\t{loT}\t{hiT}"
    else none

def shareRow (part whole units : Int) : String :=
  match shareOf part whole units with
  | none => s!"2\t{part}\t{whole}\t{units}\t0\t0"
  | some s => s!"2\t{part}\t{whole}\t{units}\t1\t{s}"

def yearlyRow (growth : Int) (days : Nat) (withinOneYear : Bool) : String :=
  match yearlyExact growth days withinOneYear with
  | none => s!"3\t{growth}\t{days}\t{bool01 withinOneYear}\t0\t0"
  | some y => s!"3\t{growth}\t{days}\t{bool01 withinOneYear}\t1\t{y}"

def returnsVectors : List String :=
  let twrEdge : List String := [
    -- Pure paid-in multi-month (#627): 0.0%
    twrRow [⟨0, 1000000⟩, ⟨30, 1100000⟩, ⟨60, 1200000⟩, ⟨90, 1300000⟩, ⟨180, 1300000⟩]
           [⟨30, 100000⟩, ⟨60, 100000⟩, ⟨90, 100000⟩],
    -- Odd input 1: payment on the first day (flat 0% and +10% growth, and two payments on day 0)
    twrRow [⟨0, 100000⟩, ⟨30, 100000⟩] [⟨0, 100000⟩],
    twrRow [⟨0, 100000⟩, ⟨30, 110000⟩] [⟨0, 100000⟩],
    twrRow [⟨0, 100000⟩, ⟨30, 150000⟩] [⟨0, 40000⟩, ⟨0, 60000⟩, ⟨30, 50000⟩],
    -- Odd input 2: worth of zero in between (flat, empty at first, drop to zero then rise)
    twrRow [⟨0, 100000⟩, ⟨10, 0⟩, ⟨20, 100000⟩, ⟨30, 100000⟩] [⟨10, -100000⟩, ⟨20, 100000⟩],
    twrRow [⟨0, 0⟩, ⟨10, 100000⟩, ⟨20, 105000⟩] [⟨10, 100000⟩],
    twrRow [⟨0, 0⟩, ⟨10, 0⟩, ⟨20, 100000⟩] [⟨20, 100000⟩],
    twrRow [⟨0, 100000⟩, ⟨10, 0⟩, ⟨20, 50000⟩] [],
    -- Odd input 3: everything sold and bought again (with growth 1.1 * 1.2 = 1.32 -> 320, and flat -> 0)
    twrRow [⟨0, 100000⟩, ⟨10, 0⟩, ⟨20, 200000⟩, ⟨30, 240000⟩] [⟨10, -110000⟩, ⟨20, 200000⟩],
    twrRow [⟨0, 100000⟩, ⟨10, 0⟩, ⟨20, 200000⟩, ⟨30, 200000⟩] [⟨10, -100000⟩, ⟨20, 200000⟩],
    twrRow [⟨0, 100000⟩, ⟨10, 0⟩, ⟨20, 100000⟩] [⟨10, -100000⟩, ⟨20, 100000⟩],
    -- Odd input 4: payment larger than worth (before > 0 -> refused; before == 0 -> skipped)
    twrRow [⟨0, 100000⟩, ⟨30, 10000⟩] [⟨30, 50000⟩],
    twrRow [⟨0, 100000⟩, ⟨15, 40000⟩, ⟨30, 44000⟩] [⟨15, 50000⟩],
    twrRow [⟨0, 0⟩, ⟨15, 10000⟩, ⟨30, 11000⟩] [⟨15, 50000⟩],
    -- Odd input 5: only one valuation (and zero valuations)
    twrRow [⟨0, 100000⟩] [],
    twrRow [⟨0, 100000⟩] [⟨0, 100000⟩],
    twrRow [] [],
    -- Odd input 6: two payments on one day (two deposits, mixed, canceling)
    twrRow [⟨0, 100000⟩, ⟨15, 150000⟩] [⟨15, 20000⟩, ⟨15, 30000⟩],
    twrRow [⟨0, 100000⟩, ⟨15, 150000⟩, ⟨30, 165000⟩] [⟨15, 20000⟩, ⟨15, 30000⟩],
    twrRow [⟨0, 100000⟩, ⟨15, 140000⟩] [⟨15, 50000⟩, ⟨15, -10000⟩],
    twrRow [⟨0, 100000⟩, ⟨15, 100000⟩] [⟨15, 50000⟩, ⟨15, -50000⟩],
    -- Gap error, all lost, negative start, up-and-down, JPY, KWD, large amounts
    twrRow [⟨0, 100000⟩, ⟨30, 200000⟩] [⟨15, 100000⟩],
    twrRow [⟨0, 100000⟩, ⟨30, 0⟩] [],
    twrRow [⟨0, -100000⟩, ⟨30, 100000⟩] [],
    twrRow [⟨0, 1000⟩, ⟨31, 2100⟩, ⟨59, 1890⟩] [⟨31, 1000⟩],
    twrRow [⟨0, 1000000⟩, ⟨31, 1550000⟩, ⟨62, 1705000⟩] [⟨31, 500000⟩], -- JPY-scale (0 dec)
    twrRow [⟨0, 5000000⟩, ⟨30, 5250000⟩] [],                            -- KWD-scale (3 dec)
    twrRow [⟨0, 10000000000000⟩, ⟨30, 11000000000000⟩] [⟨30, 1000000000000⟩] -- large ($100B)
  ]
  -- Randomized pure paid-in sequences (guaranteed 0% by twr_paid_in_is_zero) + random growth sequences
  let twrRandPure : List String := (randoms 601 60).map fun seed =>
    let s0 : Int := (draw seed 28 + 1 : Nat)
    let f1 : Int := if seed % 5 = 0 then -s0 else (draw (next seed) 26 : Nat)
    let s1 : Int := s0 + f1
    let f2 : Int := (draw (next (seed + 1)) 26 + 1 : Nat)
    let s2 : Int := s1 + f2
    let f3 : Int := if seed % 3 = 0 then (draw (next (seed + 2)) 24 : Nat) else 0
    let s3 : Int := s2 + f3
    twrRow [⟨0, s0⟩, ⟨10, s1⟩, ⟨20, s2⟩, ⟨30, s3⟩] [⟨10, f1⟩, ⟨20, f2⟩, ⟨30, f3⟩]
  let twrRandGrow : List String := (randoms 607 60).map fun seed =>
    let s0 : Int := (draw seed 26 + 100 : Nat)
    let g1 : Int := ((draw (next seed) 24) % 50000 : Nat)
    let f1 : Int := if seed % 4 = 0 then -((s0 / 3) : Int) else ((draw (next (seed + 1)) 24) % 50000 : Nat)
    let s1 : Int := max 0 (s0 + g1 + f1)
    let g2 : Int := ((draw (next (seed + 2)) 24) % 50000 : Nat)
    let f2 : Int := ((draw (next (seed + 3)) 24) % 50000 : Nat)
    let s2 : Int := max 0 (s1 + g2 + f2)
    twrRow [⟨0, s0⟩, ⟨15, s1⟩, ⟨30, s2⟩] [⟨15, f1⟩, ⟨30, f2⟩]

  -- MoneyWeighted exact zero-growth (proved via mwr_paid_in_unique_root)
  let mwrZero : List String := [
    -- Pure paid-in over 183 days and 365 days (day 31 / leap year)
    mwrExactZeroRow 0 1000000 183 1600000
      [⟨9, 100000⟩, ⟨40, 100000⟩, ⟨71, 100000⟩, ⟨101, 100000⟩, ⟨132, 100000⟩, ⟨162, 100000⟩],
    mwrExactZeroRow 0 1000000 366 1500000 [⟨31, 250000⟩, ⟨183, 250000⟩],
    -- Odd input 1: payment on the first day (ignored because start already holds it)
    mwrExactZeroRow 0 100000 30 100000 [⟨0, 100000⟩],
    mwrExactZeroRow 0 100000 30 150000 [⟨0, 50000⟩, ⟨15, 50000⟩],
    -- Odd input 2 & 3: worth of zero in between / everything sold and bought again (flat 0%)
    mwrExactZeroRow 0 100000 30 100000 [⟨10, -100000⟩, ⟨20, 100000⟩],
    mwrExactZeroRow 0 100000 30 200000 [⟨10, -100000⟩, ⟨20, 200000⟩],
    mwrExactZeroRow 0 100000 30 100000 [⟨10, -100000⟩, ⟨30, 100000⟩],
    mwrExactZeroRow 0 0 30 100000 [⟨15, 100000⟩],
    -- Odd input 6: two payments on one day (two deposits, mixed, canceling)
    mwrExactZeroRow 0 100000 30 150000 [⟨15, 20000⟩, ⟨15, 30000⟩],
    mwrExactZeroRow 0 100000 30 140000 [⟨15, 50000⟩, ⟨15, -10000⟩],
    mwrExactZeroRow 0 100000 30 100000 [⟨15, 50000⟩, ⟨15, -50000⟩],
    -- JPY, KWD, large amounts (within 2^53)
    mwrExactZeroRow 0 5000000 365 8000000 [⟨100, 3000000⟩],
    mwrExactZeroRow 0 10000000000000 365 12500000000000 [⟨180, 2500000000000⟩]
  ]
  -- MoneyWeighted refused cases (proved via span ≤ 0, mwr_no_positive_root_when_end_le_end_flows,
  -- mwr_only_end_day_identically_zero)
  let mwrRefused : List String := [
    -- Odd input 5: only one valuation (span = 0)
    mwrRefusedRow 0 100000 0 100000 [],
    mwrRefusedRow 0 100000 0 120000 [],
    -- All lost (end = 0)
    mwrRefusedRow 0 100000 30 0 [],
    mwrRefusedRow 0 0 30 0 [⟨15, 100000⟩],
    -- Odd input 4: payment on last day larger than worth (end = 10000 < 50000)
    mwrRefusedRow 0 100000 30 10000 [⟨30, 50000⟩],
    -- Only on the last day (identically zero polynomial)
    mwrRefusedRow 0 0 30 100000 [⟨30, 100000⟩],
    -- All zero
    mwrRefusedRow 0 0 30 0 []
  ]
  -- MoneyWeighted non-trivial growth/loss cases with exact Lean-bisected bounds [loTenths, hiTenths]
  let mwrGrowEdge : List String := [
    -- No payments (+10%, -25%, +100%)
    mwrBisectedRow 0 100000 10 110000 [],
    mwrBisectedRow 0 100000 10 75000 [],
    mwrBisectedRow 0 100000 10 200000 [],
    -- Paid in halfway: x^2 + x = 2.31 -> g = 1.21 (+21.0%)
    mwrBisectedRow 0 1000000 2 2310000 [⟨1, 1000000⟩],
    -- Payment on first day (ignored) + 10% growth
    mwrBisectedRow 0 100000 10 110000 [⟨0, 50000⟩],
    -- Payment after end day (ignored) + 10% growth
    mwrBisectedRow 0 100000 10 110000 [⟨0, 50000⟩, ⟨11, 50000⟩],
    -- Odd input 3: everything sold and bought again WITH growth (10% on 100k, sold, 20% on 200k)
    mwrBisectedRow 0 100000 3 240000 [⟨1, -110000⟩, ⟨2, 200000⟩],
    -- Odd input 4: payment larger than worth mid-period (still has a unique positive root in MWR!)
    mwrBisectedRow 0 100000 2 44000 [⟨1, 50000⟩],
    mwrBisectedRow 0 100000 2 10000 [⟨1, 50000⟩],
    -- Odd input 6: two payments on one day with growth
    mwrBisectedRow 0 1000000 2 2310000 [⟨1, 400000⟩, ⟨1, 600000⟩],
    mwrBisectedRow 0 100000 6 190000 [⟨2, 30000⟩, ⟨2, 20000⟩, ⟨4, 15000⟩],
    -- Started empty, paid in halfway, grew 10%
    mwrBisectedRow 0 0 2 110000 [⟨1, 100000⟩],
    -- JPY, KWD, large amount
    mwrBisectedRow 0 1000000 12 1350000 [⟨6, 200000⟩],
    mwrBisectedRow 0 5000000 12 4600000 [⟨4, 500000⟩],
    mwrBisectedRow 0 1000000000000 4 1350000000000 [⟨2, 200000000000⟩]
  ].filterMap id
  let mwrRand : List String := (randoms 613 60).filterMap fun seed =>
    let span : Nat := [2, 3, 4, 6, 10, 12].getD (seed % 6) 4
    let s0 : Int := (draw seed 22 + 1000 : Nat)
    let f1 : Int := (draw (next seed) 20 : Nat)
    let d1 : Int := (seed / 17 % (span - 1) + 1 : Nat)
    let mult : Nat := 40 + (next (seed + 1) % 220) -- 0.40x to 2.59x
    let endAmt : Int := ((s0 + f1) * (mult : Int)) / 100
    if endAmt > 0 then
      mwrBisectedRow 0 s0 (span : Int) endAmt [⟨d1, f1⟩]
    else none

  let shareVecs : List String := [
    shareRow 647102 2166000 1000,
    shareRow 5000 0 100,
    shareRow 5000 (-100) 100,
    shareRow 0 10000 100,
    shareRow 10000 10000 100,
    shareRow 10000 10000 1000,
    shareRow 1 3 100,
    shareRow 2 3 100,
    shareRow 1 2 100,
    shareRow (-1) 2 100,
    shareRow 1000000000000 3000000000000 1000
  ]
  let yearlyVecs : List String := [
    yearlyRow 60 181 false,
    yearlyRow 60 364 true,
    yearlyRow 60 365 true,
    yearlyRow 60 366 true,
    yearlyRow (-1001) 400 false,
    yearlyRow (-1000) 365 true,
    yearlyRow (-1000) 730 false,
    yearlyRow 0 365 true,
    yearlyRow 0 730 false,
    yearlyRow 0 1096 false
  ]
  twrEdge ++ twrRandPure ++ twrRandGrow ++ mwrZero ++ mwrRefused ++ mwrGrowEdge ++ mwrRand ++ shareVecs ++ yearlyVecs

/-! ### 2. `investment-pages-mix.tsv` -/

def mixRow (values : List Int) (targets : List Nat) : String :=
  let vs := joinCSV (values.map toString)
  let ts := joinCSV (targets.map toString)
  match mixChecked values targets with
  | none => s!"{vs}\t{ts}\t0\t\t\t"
  | some parts =>
    let ps := joinCSV (parts.map fun p => toString p.percent)
    let os := joinCSV (parts.map fun p => toString p.off)
    let ms := joinCSV (parts.map fun p => toString p.move)
    s!"{vs}\t{ts}\t1\t{ps}\t{os}\t{ms}"

def mixVectors : List String :=
  let edge : List String := [
    -- Finding R7-specialist-16-2 exact examples:
    mixRow [100000, 100000, 100000] [3333, 3333, 3334],
    mixRow [2299037, 4224794, 3714261] [2246, 540, 7214],
    -- Existing doc/test example & no-targets mode:
    mixRow [1699912, 1113190, 116898] [6000, 3600, 400],
    mixRow [1, 1, 1] [],
    mixRow [100000, 200000, 300000] [],
    -- Refusals (zero total, negative value, empty):
    mixRow [0, 0] [5000, 5000],
    mixRow [5, -1] [5000, 5000],
    mixRow [-100, 200] [],
    mixRow [] [],
    -- Edge cases: zero class alongside positive, JPY, KWD, huge amounts ($100T):
    mixRow [0, 100000, 0] [2500, 5000, 2500],
    mixRow [1000000, 500000, 250000] [5000, 3000, 2000],
    mixRow [123456789000, 987654321000, 555555555000] [1000, 6000, 3000],
    mixRow [100000000000000, 100000000000000, 100000000000000] [3333, 3333, 3334]
  ]
  let rand : List String := (randoms 619 120).filterMap fun seed =>
    let count := seed / 3 % 6 + 1
    let values : List Int := (randoms (seed + 1) count).map fun s =>
      if s % 7 = 0 then 0 else (draw s 42 : Nat)
    let targets := Allocation.allocate 10000 ((randoms (seed + 2) count).map fun s => s / 512 % 10 + 1)
    if (values.map Int.toNat).sum > 0 then
      some (mixRow values (if seed % 9 = 0 then [] else targets))
    else none
  edge ++ rand

/-! ### 3. `investment-pages-pace.tsv` -/

def paceRow (pts : List NetPt) : String :=
  let r := projectNext pts
  let ps := joinCSV (pts.map fun p => s!"{p.monthIdx}:{p.net}")
  s!"0\t{ps}\t{bool01 r.ok}\t{bool01 r.stalled}\t{r.valueMinor}\t{r.months}\t{r.perMonth}\t{r.lookbackMonths}"

def bsSharesRow (parts : List Int) (total : Int) : String :=
  let out := bsShares parts total
  s!"1\t{joinCSV (parts.map toString)}\t{total}\t{joinCSV (out.map toString)}"

def paceVectors : List String :=
  let m0 : Nat := 2025 * 12 -- Jan 2025
  let paceEdge : List String := [
    -- Steady climb: $151,170.47 -> target $200,000
    paceRow [⟨m0, 9117047⟩, ⟨m0 + 6, 12117047⟩, ⟨m0 + 12, 15117047⟩],
    -- Exact division boundary vs +1 cent remainder:
    paceRow [⟨m0, 4000000⟩, ⟨m0 + 10, 4900000⟩], -- 90k/mo -> 100k gap -> ceil(100k/90k) = 2 mo
    paceRow [⟨m0, 4000000⟩, ⟨m0 + 10, 4900000⟩, ⟨m0 + 11, 4910000⟩],
    paceRow [⟨m0, 4000000⟩, ⟨m0 + 10, 4500000⟩], -- 50k/mo, target 5000000, gap 500k -> exact 10 mo
    paceRow [⟨m0, 4000000⟩, ⟨m0 + 10, 4499999⟩], -- 49999.9 -> rounds to 50000/mo, gap 500001 -> 11 mo
    -- 60-month horizon boundary: away = 60 (OK) vs away = 61 (not OK)
    paceRow [⟨m0, 4940000⟩, ⟨m0 + 1, 4940000 + 1000⟩], -- now=4941000, target=5000000, gap=59000, pm=1000 -> 59 mo (OK)
    paceRow [⟨m0, 4939000⟩, ⟨m0 + 1, 4940000⟩],        -- now=4940000, target=5000000, gap=60000, pm=1000 -> 60 mo (OK)
    paceRow [⟨m0, 4938000⟩, ⟨m0 + 1, 4939000⟩],        -- now=4939000, target=5000000, gap=61000, pm=1000 -> 61 mo (refused!)
    -- Stalled: flat, falling, tiny gain rounding to 0 vs rounding to 1
    paceRow [⟨m0, 5000000⟩, ⟨m0 + 12, 5000000⟩],
    paceRow [⟨m0, 9000000⟩, ⟨m0 + 12, 8400000⟩],
    paceRow [⟨m0, 5000000⟩, ⟨m0 + 12, 5000005⟩], -- 5/12 rounds to 0 -> stalled!
    paceRow [⟨m0, 500⟩, ⟨m0 + 12, 506⟩],         -- 6/12 rounds to 1 -> target 550, gap 44 -> 44 mo!
    -- Non-positive now, tiny now < 10 (decadeOf/2 = 0), now = 10, same-month span
    paceRow [⟨m0, -500000⟩, ⟨m0 + 6, 0⟩],
    paceRow [⟨m0, -500000⟩, ⟨m0 + 6, -100000⟩],
    paceRow [⟨m0, 1⟩, ⟨m0 + 1, 9⟩],              -- now = 9 -> nextRoundAbove = 0 -> ok = false
    paceRow [⟨m0, 5⟩, ⟨m0 + 1, 10⟩],             -- now = 10 -> nextRoundAbove = 15, pm = 5 -> 1 mo!
    paceRow [⟨m0, 100000⟩, ⟨m0, 200000⟩],        -- same month -> months = 0 -> ok = false
    -- Lookback trims points older than 12 months:
    paceRow [⟨m0 - 24, 0⟩, ⟨m0 - 12, 1000000⟩, ⟨m0, 1000000⟩, ⟨m0 + 6, 1600000⟩],
    paceRow [⟨m0 - 24, 5000000⟩, ⟨m0 - 13, 1000000⟩, ⟨m0 - 12, 4000000⟩, ⟨m0, 4600000⟩],
    -- JPY / KWD / large amounts and int64 overflow boundary of nextRoundAbove:
    paceRow [⟨m0, 800000⟩, ⟨m0 + 6, 950000⟩],                          -- JPY
    paceRow [⟨m0, 120000000⟩, ⟨m0 + 12, 150000000⟩],                   -- KWD
    paceRow [⟨m0, 8900000000000000000⟩, ⟨m0 + 1, 9000000000000000000⟩] -- 9e18 -> next = 9.5e18 > maxInt64 -> ok = false
  ]
  let paceRand : List String := (randoms 631 100).map fun seed =>
    let span1 := seed % 12 + 1
    let span2 := (seed / 13) % 12 + 1
    let base : Int := (draw (next seed) 34 : Nat)
    let d1 : Int := let v : Int := (draw (next (seed + 1)) 28 : Nat); if seed % 5 = 0 then -v else v
    let d2 : Int := let v : Int := (draw (next (seed + 2)) 28 : Nat); if seed % 7 = 0 then -v else v
    paceRow [⟨m0, base⟩, ⟨m0 + span1, base + d1⟩, ⟨m0 + span1 + span2, base + d1 + d2⟩]
  let sharesEdge : List String := [
    bsSharesRow [4929165, 3149000, 30400000] (4929165 + 3149000 + 30400000),
    bsSharesRow [1105118, 6684000, 15372000] (1105118 + 6684000 + 15372000),
    bsSharesRow [1, 1, 1] 3,
    bsSharesRow [0, 1000, 0] 1000,
    bsSharesRow [999999, 1] 1000000,
    bsSharesRow [25, 25] 100,    -- partial set: not normalized to 100
    bsSharesRow [5, 5] 0,        -- zero total
    bsSharesRow [5, 5] (-100),   -- negative total
    bsSharesRow [1000000000000, 2000000000000, 3000000000000] 6000000000000
  ]
  paceEdge ++ paceRand ++ sharesEdge

/-! ### 4. `investment-pages-worth.tsv` -/

/-- Currency table ordered alphabetically so `Nat <` matches Go lexicographic sorting:
0=BHD (3 dec, missing FX), 1=CLP (0 dec, 0.0001 USD — very weak), 2=EUR (2 dec, 1.13 USD),
3=GBP (2 dec, missing FX), 4=JPY (0 dec, 0.0067 USD), 5=KWD (3 dec, 3.25 USD),
6=USD (2 dec, base 1.0), 7=ZZZ (2 dec, missing FX). -/
structure CurInfo where
  id : Nat
  scale : Nat
  rate : Option Worth

def curInfo (id : Nat) : CurInfo :=
  match id with
  | 0 => ⟨0, 1000, none⟩                 -- BHD (missing)
  | 1 => ⟨1, 1,    some ⟨1, 10000⟩⟩      -- CLP (0 dec, 0.0001 USD)
  | 2 => ⟨2, 100,  some ⟨113, 100⟩⟩      -- EUR (2 dec, 1.13 USD)
  | 3 => ⟨3, 100,  none⟩                 -- GBP (missing)
  | 4 => ⟨4, 1,    some ⟨67, 10000⟩⟩     -- JPY (0 dec, 0.0067 USD)
  | 5 => ⟨5, 1000, some ⟨325, 100⟩⟩      -- KWD (3 dec, 3.25 USD)
  | 6 => ⟨6, 100,  some one⟩             -- USD (base)
  | _ => ⟨7, 100,  none⟩                 -- ZZZ (missing)

/-- Raw account spec: `(counts, isLiability, owedStoredPos, curId, nativeBalance)`. -/
def mkMCAccount (counts isLiab owedPos : Bool) (curId : Nat) (nativeBal : Int) : MCAccount :=
  let c := curInfo curId
  ⟨counts, isLiab, owedPos, nativeBal, c.id, c.scale, c.rate⟩

/-- Insertion sort matching `kernel/accounts/shares.go`: rated first, descending by base amount;
unrated last, preserving original relative order (stable). -/
def insertShareItem (x : ShareItem) : List ShareItem → List ShareItem
  | [] => [x]
  | y :: ys =>
    let before : Bool :=
      if x.noRate && !y.noRate then false
      else if !x.noRate && y.noRate then true
      else if x.noRate && y.noRate then false
      else y.amount < x.amount
    if before then x :: y :: ys else y :: insertShareItem x ys

def sortShareItems : List ShareItem → List ShareItem
  | [] => []
  | x :: xs => insertShareItem x (sortShareItems xs)

/-- Builds `(ownItems, oweItems)` matching `kernel/accounts.(*books).shares`, sorted in page order. -/
def buildAccountSides (baseScale : Nat) (accts : List MCAccount) : List ShareItem × List ShareItem :=
  let rec go (idx : Nat) (ownRev oweRev : List ShareItem) : List MCAccount → List ShareItem × List ShareItem
    | [] => (sortShareItems ownRev.reverse, sortShareItems oweRev.reverse)
    | a :: rest =>
      let stated := flip a.owedStoredPos a.nativeBalance
      if !a.counts || stated = 0 then
        go (idx + 1) ownRev oweRev rest
      else
        let mine := isOwned (a.isLiability, stated)
        let magNative : Int := if mine then stated else -stated
        let item : ShareItem :=
          match a.rate with
          | none => ⟨idx, magNative.toNat, true⟩
          | some w => ⟨idx, (convertCross w one a.scale baseScale magNative).toNat, false⟩
        if mine then go (idx + 1) (item :: ownRev) oweRev rest
        else go (idx + 1) ownRev (item :: oweRev) rest
  go 0 [] [] accts

def showMCAccount (a : MCAccount) : String :=
  s!"{bool01 a.counts}:{bool01 a.isLiability}:{bool01 a.owedStoredPos}:{a.currency}:{a.nativeBalance}"

def worthRow (accts : List MCAccount) : String :=
  let w := mcNetWorth 100 accts
  let miss := mcMissingBySide accts
  let (ownSide, oweSide) := buildAccountSides 100 accts
  let ownPcts := portionSide ownSide
  let owePcts := portionSide oweSide
  s!"{joinCSV (accts.map showMCAccount)}\t{w.assets}\t{w.debts}\t{w.net}\t{joinCSV (miss.own.map toString)}\t{joinCSV (miss.owe.map toString)}\t{joinCSV (miss.net.map toString)}\t{joinCSV (ownPcts.map toString)}\t{joinCSV (owePcts.map toString)}"

def worthVectors : List String :=
  let a := mkMCAccount
  let edge : List String := [
    -- Basic USD assets + debts
    worthRow [a true false false 6 100000, a true false false 6 50000, a true true false 6 (-30000)],
    -- Three equal USD assets -> 34, 33, 33 + tiny 1 cent -> 0
    worthRow [a true false false 6 10000, a true false false 6 10000, a true false false 6 10000, a true false false 6 1],
    -- Multi-currency: USD + EUR + JPY (0 dec) + KWD (3 dec) + missing BHD & GBP & ZZZ
    worthRow [
      a true false false 6 500000,
      a true false false 2 200000,
      a true false false 4 150000,
      a true false false 5 1000000,
      a true false false 0 500000,
      a true true  true  3 80000,
      a true true  false 6 (-120000),
      a true true  true  4 50000,
      a true false false 7 90000
    ],
    -- Overdrawn checking (asset < 0 -> debt!) and overpaid credit card (liability > 0 -> asset!)
    worthRow [
      a true false false 6 (-25000),
      a true true  false 6 15000,
      a true true  true  6 (-10000), -- positive-owed convention with negative balance = overpaid = +10000 asset!
      a true true  true  6 40000     -- positive-owed convention with positive balance = -40000 debt!
    ],
    -- Archived / excluded accounts (even with missing rate!) are ignored completely:
    worthRow [
      a true  false false 6 200000,
      a false false false 0 999999,
      a false true  false 3 (-888888),
      a true  true  false 6 (-50000)
    ],
    -- All-unrated side (missing currencies named, percents all 0):
    worthRow [a true false false 0 100000, a true false false 3 200000, a true true false 7 (-50000)],
    -- Weak currency CLP: 1 CLP -> rounds to 0 USD cents, so all-zero rated side gives 0%
    worthRow [a true false false 1 1, a true false false 1 2],
    -- Weak currency CLP alongside USD: USD gets 100%, CLP (0 base cents) gets 0%
    worthRow [a true false false 6 10000, a true false false 1 1],
    -- Duplicate missing currencies (two GBP + two BHD -> sorted deduplicated "0,3")
    worthRow [a true false false 3 1000, a true true false 0 (-2000), a true false false 3 5000, a true false false 0 3000],
    -- Single large asset + tiny asset -> 100% / 0%, and large amounts ($100M+)
    worthRow [a true false false 6 10000000000, a true false false 6 1, a true true false 2 (-500000000)],
    -- Zero-balance rated & unrated accounts (ignored in shares; unrated still named in missing)
    worthRow [a true false false 6 0, a true false false 0 0, a true false false 6 50000]
  ]
  let rand : List String := (randoms 641 90).map fun seed =>
    let count := seed % 6 + 2
    let accts := (randoms (seed + 1) count).map fun s =>
      let counts := s % 7 != 0
      let isLiab := s / 7 % 3 == 0
      let owedPos := isLiab && (s / 21 % 2 == 0)
      let curId := s / 42 % 8
      let mag : Int := (draw (next s) 28 : Nat)
      let bal : Int :=
        if !isLiab then (if s / 336 % 9 == 0 then -mag else mag)
        else if owedPos then (if s / 336 % 9 == 0 then -mag else mag)
        else (if s / 336 % 9 == 0 then mag else -mag)
      mkMCAccount counts isLiab owedPos curId bal
    worthRow accts
  edge ++ rand

def main (args : List String) : IO Unit := do
  write args "investment-pages-returns.tsv" returnsVectors
  write args "investment-pages-mix.tsv" mixVectors
  write args "investment-pages-pace.tsv" paceVectors
  write args "investment-pages-worth.tsv" worthVectors
