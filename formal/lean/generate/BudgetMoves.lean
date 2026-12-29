/-
SPDX-License-Identifier: MIT

Writes proved test vectors for CashFlux.BudgetMoves:
- budget-moves-cover.tsv: CoverOffer single-currency & multi-currency (USD, EUR, JPY, KWD, VND
  rate < 0.001, missing PLN), Cover + Undo conservation, and StandingCoverShares.
- budget-moves-adjust.tsv: AdjustAll / AdjustPreview, SpreadSavings, Raise, Release,
  planner.within across cadences & currencies, and FlexPlan.Over.
- budget-moves-annual.tsv: BuildAnnualGrid months and exact years across all 6 cadences,
  currencies, TrackingOnly, EffectiveFrom (including mid-month and day 31), shared-category
  deduplication, and FutureMonth.
- budget-moves-explain.tsv: whyover.Explain (including 1e15 amounts), SuggestTrueUps,
  ProjectPaceMarker, averageSpent, aibudget Begin/End/Allows, coverformula AmountMinor/Weight,
  and Assistant-vs-Budgets-page PaidByTransfer parity.
-/
import CashFlux.BudgetMoves
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MainCurrency CashFlux.BudgetMoves

def b01 (b : Bool) : Nat := if b then 1 else 0

/-- Currency table matching Go test setup:
0=USD (2 dec, 1), 1=EUR (2 dec, 1.13), 2=JPY (0 dec, 0.0067),
3=KWD (3 dec, 3.25), 4=VND (0 dec, 0.00004), 5=PLN (missing rate). -/
structure Cur where
  id : Nat
  scale : Nat
  rate : Worth
  noRate : Bool

def curOf (id : Nat) : Cur :=
  match id with
  | 0 => ⟨0, 100,  one,            false⟩ -- USD
  | 1 => ⟨1, 100,  ⟨113, 100⟩,     false⟩ -- EUR (1.13 USD)
  | 2 => ⟨2, 1,    ⟨67, 10000⟩,    false⟩ -- JPY (0.0067 USD, 0 dec)
  | 3 => ⟨3, 1000, ⟨325, 100⟩,     false⟩ -- KWD (3.25 USD, 3 dec)
  | 4 => ⟨4, 1,    ⟨4, 100000⟩,    false⟩ -- VND (0.00004 USD, rate < 0.001, 0 dec)
  | _ => ⟨5, 100,  one,            true⟩  -- PLN (missing exchange rate)

def toBaseRatio (c : Cur) : Nat × Nat :=
  (c.rate.num * 100, c.rate.den * c.scale)

def fromBaseRatio (c : Cur) : Nat × Nat :=
  (c.rate.den * c.scale, c.rate.num * 100)

/-! ### 1. `budget-moves-cover.tsv` -/

/-- Kind 0 (17 fields): single-currency CoverOffer + Cover + Undo. -/
def coverSingleRow (curId : Nat) (few : Bool) (n0 n1 f0 : Nat) (e0 : Bool) (f1 : Nat) (e1 : Bool) : String :=
  -- Offer sources arrive sorted descending by free room (matching offer.go:167)
  let s0 : OfferSource := ⟨f0, f0, f0, e0⟩
  let s1 : OfferSource := ⟨f1, f1, f1, e1⟩
  let out := coverOfferCurrency [n0, n1] [s0, s1] few
  -- Map chosen gives back to source slots 0 and 1
  let sel0 := e0 && decide (0 < f0) && (!few || decide (0 < n0 + n1))
  let remAfter0 := if sel0 then (n0 + n1) - min (n0 + n1) f0 else n0 + n1
  let sel1 := e1 && decide (0 < f1) && (!few || decide (0 < remAfter0))
  let g0 := if sel0 then out.gives[0]?.getD 0 else 0
  let g1 := if sel1 then (if sel0 then out.gives[1]?.getD 0 else out.gives[0]?.getD 0) else 0
  let m0 := out.moves[0]?.getD []
  let m1 := out.moves[1]?.getD []
  let m00 := if sel0 then m0[0]?.getD 0 else 0
  let m01 := if sel1 then (if sel0 then m0[1]?.getD 0 else m0[0]?.getD 0) else 0
  let m10 := if sel0 then m1[0]?.getD 0 else 0
  let m11 := if sel1 then (if sel0 then m1[1]?.getD 0 else m1[0]?.getD 0) else 0
  "\t".intercalate ([0, curId, b01 few, n0, n1, f0, b01 e0, f1, b01 e1,
    g0, g1, m00, m01, m10, m11, out.total, out.short].map toString)

/-- Kind 1 (12 fields): multi-currency CoverOffer totals (`sumOwn`). -/
def coverMultiRow (c0 n0 f0 c1 n1 f1 : Nat) : String :=
  let o0 := coverOfferCurrency [n0] [⟨f0, f0, f0, true⟩] true
  let o1 := coverOfferCurrency [n1] [⟨f1, f1, f1, true⟩] true
  let k0 := curOf c0
  let k1 := curOf c1
  let (p0, q0) := toBaseRatio k0
  let (p1, q1) := toBaseRatio k1
  let tot := sumOwnModel [⟨c0, o0.total, p0, q0, k0.noRate⟩, ⟨c1, o1.total, p1, q1, k1.noRate⟩]
  let sh := sumOwnModel [⟨c0, o0.short, p0, q0, k0.noRate⟩, ⟨c1, o1.short, p1, q1, k1.noRate⟩]
  "\t".intercalate ([1, c0, n0, f0, c1, n1, f1,
    b01 tot.sameCurrency, tot.amount, b01 tot.missing, sh.amount, b01 sh.missing].map toString)

/-- Kind 2 (10 fields): StandingCoverShares (`amount`, 2 sources sorted by weight desc, id asc). -/
def standingRow (curId amt c0 w0 c1 w1 : Nat) : String :=
  let swapped := decide (w1 > w0)
  let ordered := if swapped then [(c1, w1), (c0, w0)] else [(c0, w0), (c1, w1)]
  match standingCoverModel amt ordered with
  | none =>
    "\t".intercalate ([2, curId, amt, c0, w0, c1, w1, 0, 0, 0].map toString)
  | some gs =>
    let g0 := if swapped then gs[1]?.getD 0 else gs[0]?.getD 0
    let g1 := if swapped then gs[0]?.getD 0 else gs[1]?.getD 0
    "\t".intercalate ([2, curId, amt, c0, w0, c1, w1, 1, g0, g1].map toString)

def coverVectors : List String :=
  let fixedSingle : List (Nat × Bool × Nat × Nat × Nat × Bool × Nat × Bool) := [
    -- USD basic, exact cover, shortfall, 1-cent free, zero need
    (0, true,  3800, 200,  8000, true,  5000, true),
    (0, false, 3800, 200,  8000, true,  5000, true),
    (0, false, 15000, 5000, 8000, true, 5000, true),
    (0, true,  1,    0,    1,    true,  1,    true),
    (0, false, 2,    0,    1,    true,  1,    true),
    (0, true,  500,  0,    1000, false, 300,  true),
    -- EUR (2 dec)
    (1, false, 3333, 1667, 4000, true,  2000, true),
    -- JPY (0 dec)
    (2, false, 1500, 500,  3000, true,  1000, true),
    (2, true,  1,    0,    1,    true,  0,    true),
    -- KWD (3 dec)
    (3, false, 12500, 7500, 15000, true, 10000, true),
    -- VND (rate < 0.001, 0 dec)
    (4, false, 250000, 100000, 300000, true, 150000, true),
    -- Large amounts (10^12 minor units)
    (0, false, 1000000000000, 500000000000, 900000000000, true, 800000000000, true)
  ]
  let randSingle := (randoms 7101 80).map fun seed =>
    let p (k : Nat) := next (seed + 13 * k) / 2 ^ 20
    let curId := p 1 % 5
    let few := p 2 % 2 == 0
    let n0 := (p 3 % 25000) + 1
    let n1 := if p 4 % 3 = 0 then 0 else (p 4 % 15000) + 1
    let rawA := (p 5 % 30000) + 1
    let rawB := (p 6 % 30000) + 1
    let f0 := max rawA rawB
    let f1 := min rawA rawB
    let e0 := p 7 % 5 != 0
    let e1 := p 8 % 5 != 0
    (curId, few, n0, n1, f0, e0, f1, e1)
  let fixedMulti : List (Nat × Nat × Nat × Nat × Nat × Nat) := [
    (0, 5000, 8000, 1, 3000, 2000),   -- USD + EUR
    (0, 5000, 4000, 2, 10000, 6000),  -- USD + JPY
    (2, 5000, 3000, 3, 2000, 5000),   -- JPY + KWD
    (0, 1000, 1000, 4, 50000, 25000), -- USD + VND (< 0.001)
    (0, 5000, 5000, 5, 3000, 1000),   -- USD + missing PLN -> missing = true!
    (5, 5000, 2000, 5, 3000, 4000)    -- PLN + PLN same currency -> no FX needed!
  ]
  let randMulti := (randoms 7201 40).map fun seed =>
    let p (k : Nat) := next (seed + 17 * k) / 2 ^ 20
    let c0 := p 1 % 6
    let c1 := p 2 % 6
    let n0 := (p 3 % 20000) + 1
    let f0 := (p 4 % 25000) + 1
    let n1 := (p 5 % 20000) + 1
    let f1 := (p 6 % 25000) + 1
    (c0, n0, f0, c1, n1, f1)
  let fixedStanding : List (Nat × Nat × Nat × Nat × Nat × Nat) := [
    (0, 5000, 3000, 2, 4000, 1),
    (0, 5000, 2000, 1, 2000, 1), -- short -> refused
    (0, 0,    3000, 1, 4000, 1), -- zero -> empty shares
    (2, 1500, 1000, 3, 1000, 1), -- JPY
    (3, 5000, 4000, 1, 4000, 1), -- KWD
    (4, 100000, 60000, 2, 60000, 1) -- VND
  ]
  let randStanding := (randoms 7301 40).map fun seed =>
    let p (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let curId := p 1 % 5
    let amt := if p 2 % 8 = 0 then 0 else (p 3 % 20000) + 1
    let c0 := (p 4 % 15000) + 1
    let w0 := (p 5 % 5) + 1
    let c1 := (p 6 % 15000) + 1
    let w1 := (p 7 % 5) + 1
    (curId, amt, c0, w0, c1, w1)
  (fixedSingle ++ randSingle).map (fun (c, f, n0, n1, f0, e0, f1, e1) => coverSingleRow c f n0 n1 f0 e0 f1 e1) ++
  (fixedMulti ++ randMulti).map (fun (c0, n0, f0, c1, n1, f1) => coverMultiRow c0 n0 f0 c1 n1 f1) ++
  (fixedStanding ++ randStanding).map (fun (c, a, c0, w0, c1, w1) => standingRow c a c0 w0 c1 w1)

/-! ### 2. `budget-moves-adjust.tsv` -/

/-- Kind 0 (18 fields): AdjustAll / AdjustPreview on 2 budgets. -/
def adjustRow (h : Int) (forGood : Bool) (p0 c0 : Nat) (base0 ov0 : Int) (trk0 : Bool)
    (p1 c1 : Nat) (base1 ov1 : Int) (trk1 : Bool) : String :=
  let b0 : AdjustBudget := ⟨p0, c0, base0, ov0, true, trk0⟩
  let b1 : AdjustBudget := ⟨p1, c1, base1, ov1, true, trk1⟩
  match adjustAllModel h forGood [b0, b1] with
  | none =>
    "\t".intercalate ["0", toString h, toString (b01 forGood),
      toString p0, toString c0, toString base0, toString ov0, toString (b01 trk0),
      toString p1, toString c1, toString base1, toString ov1, toString (b01 trk1),
      "0", "0", "0", "0", "0"]
  | some (lines, totOpt) =>
    let (hasT, tb, ta) := match totOpt with
      | none => (0, (0 : Int), (0 : Int))
      | some (b, a) => (1, b, a)
    "\t".intercalate ["0", toString h, toString (b01 forGood),
      toString p0, toString c0, toString base0, toString ov0, toString (b01 trk0),
      toString p1, toString c1, toString base1, toString ov1, toString (b01 trk1),
      "1", toString lines.length, toString hasT, toString tb, toString ta]

/-- Kind 1 (13 fields): SpreadSavings across 3 accounts in currencies `(c0, c1, c2)`, with
exact floor conversion, dropped zero-share count, and refusal when all shares are zero. -/
def spreadRow (amt c0 p0 c1 p1 c2 p2 : Nat) : String :=
  let ratios := [toBaseRatio (curOf c0), toBaseRatio (curOf c1), toBaseRatio (curOf c2)]
  match spreadFXModel amt ratios with
  | none =>
    "\t".intercalate ([1, amt, c0, p0, c1, p1, c2, p2, 0, 3, 0, 0, 0].map toString)
  | some (adds, dropped) =>
    let a0 := adds[0]?.getD 0
    let a1 := adds[1]?.getD 0
    let a2 := adds[2]?.getD 0
    "\t".intercalate ([1, amt, c0, p0, c1, p1, c2, p2, 1, dropped, a0, a1, a2].map toString)

/-- Kind 2 (9 fields): Raise. -/
def raiseRow (base boost topup byAmt : Int) (forGood : Bool) : String :=
  match raiseModel base boost topup byAmt forGood with
  | none => "\t".intercalate ["2", toString base, toString boost, toString topup, toString byAmt, toString (b01 forGood), "0", "0", "0"]
  | some (b', bo', _) => "\t".intercalate ["2", toString base, toString boost, toString topup, toString byAmt, toString (b01 forGood), "1", toString b', toString bo']

/-- Kind 3 (9 fields): Release. -/
def releaseRow (limit spent : Int) (pbt : Nat) (isSav trk ended : Bool) : String :=
  match releaseModel limit spent pbt isSav trk ended with
  | none => "\t".intercalate ["3", toString limit, toString spent, toString pbt, toString (b01 isSav), toString (b01 trk), toString (b01 ended), "0", "0"]
  | some nl => "\t".intercalate ["3", toString limit, toString spent, toString pbt, toString (b01 isSav), toString (b01 trk), toString (b01 ended), "1", toString nl]

/-- Kind 4 (6 fields): `planner.within` across cadences and currencies. -/
def withinRow (periodCode curId monthlyBase : Nat) : String :=
  let k := curOf curId
  let (p, q) := toBaseRatio k
  let own := plannerWithin periodCode p q monthlyBase
  let back := rowMonthlyBase periodCode p q own
  "\t".intercalate ([4, periodCode, curId, monthlyBase, own, back].map toString)

/-- Kind 5 (8 fields): `FlexPlan.Over` across 2 calendar months. -/
def flexOverRow (amt0 : Int) (d0 m0 : Nat) (amt1 : Int) (d1 m1 : Nat) : String :=
  let tot := flexOver [(amt0, d0, m0), (amt1, d1, m1)]
  "\t".intercalate ["5", toString amt0, toString d0, toString m0, toString amt1, toString d1, toString m1, toString tot]

def adjustVectors : List String :=
  let fixedAdj : List (Int × Bool × Nat × Nat × Int × Int × Bool × Nat × Nat × Int × Int × Bool) := [
    (1000,  true,  0, 0, 40000, 0,     false, 0, 0, 20000, 0,     false), -- +10% same period/cur
    (-2000, false, 0, 0, 40000, 5000,  false, 0, 0, 20000, -2000, false), -- -20% this period with overlays
    (-5000, true,  0, 0, 10000, -6000, false, 0, 0, 20000, 0,     false), -- SkipWouldInvert on b0!
    (1000,  true,  0, 0, 40000, 0,     true,  0, 0, 20000, 0,     false), -- trackingOnly skipped
    (1000,  true,  0, 0, 40000, 0,     false, 1, 0, 10000, 0,     false), -- mixed period -> no combined total
    (1000,  true,  0, 0, 40000, 0,     false, 0, 1, 20000, 0,     false), -- mixed currency -> no combined total
    (0,     true,  0, 0, 40000, 0,     false, 0, 0, 20000, 0,     false), -- 0% refused
    (-9001, true,  0, 0, 40000, 0,     false, 0, 0, 20000, 0,     false), -- < -90% refused
    (50001, true,  0, 0, 40000, 0,     false, 0, 0, 20000, 0,     false), -- > +500% refused
    (50000, true,  0, 0, 50000000000000, 0, false, 0, 0, 1000, 0, false)  -- exceeds MaxMinor -> refused
  ]
  let randAdj := (randoms 7401 40).map fun seed =>
    let p (k : Nat) := next (seed + 11 * k) / 2 ^ 20
    let h : Int := if p 1 % 2 == 0 then ((p 2 % 10000 + 1 : Nat) : Int) else -((p 2 % 8500 + 1 : Nat) : Int)
    let fg := p 3 % 2 == 0
    let p0 := p 4 % 2
    let c0 := p 5 % 2
    let b0 : Int := ((p 6 % 80000 + 100 : Nat) : Int)
    let o0 : Int := if p 7 % 3 == 0 then ((p 8 % 5000 : Nat) : Int) else 0
    let t0 := p 9 % 6 == 0
    let p1 := p 10 % 2
    let c1 := p 11 % 2
    let b1 : Int := ((p 12 % 80000 + 100 : Nat) : Int)
    let o1 : Int := if p 13 % 3 == 0 then -((p 14 % 2000 : Nat) : Int) else 0
    let t1 := false
    (h, fg, p0, c0, b0, o0, t0, p1, c1, b1, o1, t1)
  let fixedSpread : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    (1000, 0, 0, 0, 0, 0, 0),       -- $10 across 3 USD -> 334, 333, 333
    (1,    0, 500, 0, 500, 0, 500), -- 1 cent across 3 USD -> 1, 0, 0 (2 dropped)
    (1000, 1, 0, 1, 0, 1, 0),       -- Fault 4: $10 across 3 EUR at 1.13 -> 295, 294, 294 (8.83 EUR <= $10.00!)
    (1,    1, 0, 1, 0, 1, 0),       -- 1 cent across 3 EUR at 1.13 -> all 0 -> refused!
    (2,    0, 0, 1, 0, 1, 0),       -- 2 cents across USD, EUR, EUR -> EURs drop, USD gets 2!
    (1000, 2, 0, 3, 0, 4, 0),       -- $10 across JPY, KWD, VND
    (100000000, 0, 1000, 2, 5000, 3, 1000) -- $1,000,000 across USD, JPY, KWD
  ]
  let randSpread := (randoms 7501 35).map fun seed =>
    let p (k : Nat) := next (seed + 13 * k) / 2 ^ 20
    let amt := (p 1 % 50000) + 1
    let c0 := p 2 % 5
    let c1 := p 3 % 5
    let c2 := p 4 % 5
    (amt, c0, p 5 % 10000, c1, p 6 % 10000, c2, p 7 % 10000)
  let fixedRaise : List (Int × Int × Int × Int × Bool) := [
    (40000, 0, 0, 5000, false),
    (40000, 2000, 2000, 3000, true),
    (40000, 0, 0, 0, false),
    (40000, 0, 0, -100, false),
    (maxMinor - 50, 0, 0, 100, true),
    (maxMinor - 50, 0, 0, 100, false),
    (maxMinor - 50, 20, 20, 40, true) -- base' ok, base' + boost > MaxMinor -> refused
  ]
  let fixedRelease : List (Int × Int × Nat × Bool × Bool × Bool) := [
    (40000, 15000, 0, false, false, false),
    (40000, 15000, 10000, false, false, false), -- PaidByTransfer reduces releasable left!
    (40000, 15000, 25000, false, false, false), -- left == 0 -> refused
    (40000, 45000, 0, false, false, false),     -- overspent -> refused
    (40000, 10000, 0, true, false, false),      -- saving -> refused
    (40000, 10000, 0, false, true, false),      -- trackingOnly -> refused
    (40000, 10000, 0, false, false, true)       -- ended -> refused
  ]
  let fixedWithin : List (Nat × Nat × Nat) := [
    (0, 1, 50000),  -- monthly EUR
    (1, 0, 50000),  -- weekly USD
    (1, 2, 50000),  -- weekly JPY
    (4, 3, 50000),  -- quarterly KWD
    (1, 4, 1000),   -- weekly VND (< 0.001)
    (5, 2, 100),    -- yearly JPY
    (0, 4, 1),      -- 1 USD cent in VND
    (0, 2, 0)       -- zero
  ]
  let randWithin := (randoms 7601 40).map fun seed =>
    let p (k : Nat) := next (seed + 23 * k) / 2 ^ 20
    (p 1 % 6, p 2 % 5, (p 3 % 100000) + 1)
  let fixedFlex : List (Int × Nat × Nat × Int × Nat × Nat) := [
    (100000, 31, 31, 100000, 28, 28), -- Jan (31) + Feb (28) whole months
    (100000, 31, 31, 120000, 29, 29), -- leap Feb (29) with different amount
    (100000, 1,  31, 100000, 1,  28), -- day 31 of Jan + day 1 of Feb
    (100000, 7,  31, 100000, 7,  30)  -- split weeks across 31-day & 30-day months
  ]
  (fixedAdj ++ randAdj).map (fun (h, fg, p0, c0, b0, o0, t0, p1, c1, b1, o1, t1) =>
    adjustRow h fg p0 c0 b0 o0 t0 p1 c1 b1 o1 t1) ++
  (fixedSpread ++ randSpread).map (fun (a, c0, p0, c1, p1, c2, p2) => spreadRow a c0 p0 c1 p1 c2 p2) ++
  fixedRaise.map (fun (b, bo, tp, byA, fg) => raiseRow b bo tp byA fg) ++
  fixedRelease.map (fun (l, sp, pbt, sv, tr, en) => releaseRow l sp pbt sv tr en) ++
  (fixedWithin ++ randWithin).map (fun (pc, ci, mb) => withinRow pc ci mb) ++
  fixedFlex.map (fun (a0, d0, m0, a1, d1, m1) => flexOverRow a0 d0 m0 a1 d1 m1)

/-! ### 3. `budget-moves-annual.tsv` -/

def monthDaysOf (year m : Nat) : Nat :=
  match m with
  | 0 => 31
  | 1 => if (year % 4 == 0 && year % 100 != 0) || year % 400 == 0 then 29 else 28
  | 2 => 31 | 3 => 30 | 4 => 31 | 5 => 30 | 6 => 31 | 7 => 31
  | 8 => 30 | 9 => 31 | 10 => 30 | _ => 31

/-- Kind 0 (21 fields): BuildAnnualGrid single-row 12-month plans across all cadences, currencies,
TrackingOnly, EffectiveFrom (including mid-month and day 31), and leap/non-leap years. The last field is
the plan of the year, which the rounded months do not always come to. -/
def annualRowStr (year curId periodCode base startMonth startDay : Nat) (trk : Bool) : String :=
  let k := curOf curId
  let (p, q) := toBaseRatio k
  let cells := (List.range 12).map fun m =>
    annualCellPlan base periodCode m startMonth startDay (monthDaysOf year m) p q trk
  let tot := annualYearPlan base periodCode startMonth startDay (monthDaysOf year) p q trk
  "\t".intercalate (([0, year, curId, periodCode, base, startMonth, startDay, b01 trk] ++ cells ++ [tot]).map toString)

/-- Kind 1 (12 fields): Multi-row annual grid with 2 spending budgets sharing a category,
1 saving budget, and FutureMonth. -/
def annualMultiRow (gridYear nowYear nowMonth lim0 lim1 savLim sharedSpend onlySpend0 : Nat) : String :=
  let year (limit : Nat) := planOf limit 0 (12 * BudgetsWhole.monthParts) 1 1
  let grandPlan := year lim0 + year lim1
  let grandActual := sharedSpend + onlySpend0
  let fm := futureMonthModel gridYear nowYear nowMonth
  "\t".intercalate ([1, gridYear, nowYear, nowMonth, lim0, lim1, savLim,
    sharedSpend, onlySpend0, grandPlan, grandActual, fm].map toString)

def annualVectors : List String :=
  let fixedRows : List (Nat × Nat × Nat × Nat × Nat × Nat × Bool) := [
    -- All 6 cadences in USD (full year: the exact amount)
    (2026, 0, 0, 40000, 0, 1, false), -- monthly: 480,000
    (2026, 0, 1, 10000, 0, 1, false), -- weekly: 520,000
    (2026, 0, 2, 15000, 0, 1, false), -- biweekly: 390,000
    (2026, 0, 3, 20000, 0, 1, false), -- semimonthly: 480,000
    (2026, 0, 4, 60000, 0, 1, false), -- quarterly: 240,000
    (2026, 0, 5, 100000, 0, 1, false), -- yearly: 100,000
    -- Odd yearly amount indivisible by 12 (weekly $100.01 = 520052/yr)
    (2026, 0, 1, 10001, 0, 1, false),
    -- Budget starting inside a month (March 16 semimonthly, March 31 weekly, Feb 29 leap year!)
    (2026, 0, 3, 10000, 2, 16, false),
    (2026, 0, 1, 10000, 2, 31, false),
    (2028, 0, 1, 10000, 1, 29, false),
    (2026, 0, 0, 25000, 12, 1, false), -- starts after year -> all 0
    -- TrackingOnly (always 0 even with stored limit)
    (2026, 0, 0, 50000, 0, 1, true),
    -- Foreign currencies: EUR, JPY (0 dec), KWD (3 dec), VND (rate < 0.001)
    (2026, 1, 5, 10000, 0, 1, false),
    (2026, 2, 1, 5000,  0, 1, false),
    (2026, 3, 4, 25000, 0, 1, false),
    (2026, 4, 0, 500000, 0, 1, false),
    -- Zero budget & large budget
    (2026, 0, 0, 0, 0, 1, false),
    (2026, 0, 0, 100000000000, 0, 1, false)
  ]
  let randRows := (randoms 7701 50).map fun seed =>
    let p (k : Nat) := next (seed + 17 * k) / 2 ^ 20
    let year := if p 1 % 4 = 0 then 2028 else 2026
    let curId := p 2 % 5
    let periodCode := p 3 % 6
    let base := if p 4 % 10 = 0 then 0 else (p 4 % 80000) + 1
    let startMonth := if p 5 % 3 = 0 then p 6 % 13 else 0
    let md := if startMonth < 12 then monthDaysOf year startMonth else 31
    let startDay := if startMonth < 12 && p 7 % 2 = 0 then (p 8 % md) + 1 else 1
    let trk := p 9 % 8 == 0
    (year, curId, periodCode, base, startMonth, startDay, trk)
  let fixedMulti : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    (2026, 2026, 2, 30000, 20000, 50000, 12000, 5000),
    (2026, 2025, 11, 30000, 20000, 50000, 0, 0),    -- future year -> FutureMonth = 0
    (2026, 2027, 0, 30000, 20000, 50000, 10000, 0), -- past year -> FutureMonth = 12
    (2026, 2026, 11, 10000, 10000, 10000, 5000, 2500) -- Dec -> FutureMonth = 12
  ]
  (fixedRows ++ randRows).map (fun (y, c, pc, b, sm, sd, t) => annualRowStr y c pc b sm sd t) ++
  fixedMulti.map (fun (gy, ny, nm, l0, l1, sl, sh, o0) => annualMultiRow gy ny nm l0 l1 sl sh o0)

/-! ### 4. `budget-moves-explain.tsv` -/

def whyReasonCode : WhyReason → Nat
  | .none => 0
  | .oneCharge => 1
  | .moreOften => 2
  | .pricier => 3
  | .earlyPace => 4
  | .steady => 5
  | .paidByTransfer => 6

def aiVerdictCode : AIVerdict → Nat
  | .fits => 0
  | .reached => 1
  | .noPrice => 2
  | .tooMuch => 3

/-- Kind 0 (17 fields): whyover.Explain (including PaidByTransferMinor). -/
def whyOverRow (limit spent pbt topDriver : Int) (count : Nat) (priorSpent : Int)
    (priorCount elapsedBP : Nat) (projected : Int) : String :=
  match whyOverModel limit spent pbt topDriver count priorSpent priorCount elapsedBP projected with
  | none =>
    "\t".intercalate ["0", toString limit, toString spent, toString pbt, toString topDriver, toString count,
      toString priorSpent, toString priorCount, toString elapsedBP, toString projected,
      "0", "0", "0", "0", "0", "0", "0"]
  | some r =>
    "\t".intercalate ["0", toString limit, toString spent, toString pbt, toString topDriver, toString count,
      toString priorSpent, toString priorCount, toString elapsedBP, toString projected,
      "1", toString (whyReasonCode r.reason), toString r.overMinor, toString r.projectedOverMinor,
      toString r.topDriverShareBP, toString r.avgMinor, toString r.priorAvgMinor]

/-- Kind 1 (10 fields): SuggestTrueUps decision across 0-, 2-, and 3-decimal currencies. -/
def trueUpRow (curId : Nat) (isMonthly isSav trk : Bool) (months : Nat) (limit learned : Int) : String :=
  let unit := (curOf curId).scale
  match trueUpDecision isMonthly isSav trk months unit limit learned with
  | none => "\t".intercalate ["1", toString curId, toString (b01 isMonthly), toString (b01 isSav), toString (b01 trk),
      toString months, toString limit, toString learned, "0", "0"]
  | some s => "\t".intercalate ["1", toString curId, toString (b01 isMonthly), toString (b01 isSav), toString (b01 trk),
      toString months, toString limit, toString learned, "1", toString s]

/-- Kind 2 (11 fields): ProjectPaceMarker. -/
def paceMarkerRow (limit spent committed : Int) (elapsed span : Nat) (isSav : Bool) : String :=
  let m := paceMarkerModel limit spent committed elapsed span isSav
  "\t".intercalate ["2", toString limit, toString spent, toString committed, toString elapsed,
    toString span, toString (b01 isSav), toString m.ideal, toString m.delta,
    toString (b01 m.hot), toString m.markerPct]

/-- Kind 3 (8 fields): averageSpent (up to 4 periods). -/
def avgSpentRow (n : Nat) (s0 s1 s2 s3 : Int) : String :=
  let xs := ([s0, s1, s2, s3]).take n
  match averageSpentModel xs with
  | none => "\t".intercalate ["3", toString n, toString s0, toString s1, toString s2, toString s3, "0", "0"]
  | some a => "\t".intercalate ["3", toString n, toString s0, toString s1, toString s2, toString s3, "1", toString a]

/-- Kind 4 (13 fields): aibudget Allows + Begin + End. -/
def aiBudgetRow (booked openAmt : Nat) (hasLim : Bool) (lim atMost : Nat)
    (priced reached : Bool) (tokens cost : Nat) : String :=
  let s : AISpending := ⟨booked, openAmt, if hasLim then some lim else none⟩
  let v := aiAllows s atMost priced
  let (eb, eo) := match aiBegin s atMost priced with
    | none => (booked, openAmt)
    | some s' =>
      let fin := aiEnd s' atMost reached priced tokens cost
      (fin.booked, fin.openAmt)
  "\t".intercalate ([4, booked, openAmt, b01 hasLim, lim, atMost, b01 priced, b01 reached,
    tokens, cost, aiVerdictCode v, eb, eo].map toString)

/-- Kind 5 (6 fields): coverformula AmountMinor & Weight. -/
def coverFormulaRow (num : Int) (den scale : Nat) : String :=
  "\t".intercalate ["5", toString num, toString den, toString scale,
    toString (coverFormulaAmount num den scale), toString (coverFormulaWeight num den)]

/-- Kind 6 (7 fields): Assistant vs Budgets page PaidByTransfer parity. -/
def assistantParityRow (limit spent : Int) (pbt : Nat) : String :=
  let r := assistantSpendingCheck limit spent pbt
  "\t".intercalate ["6", toString limit, toString spent, toString pbt,
    toString r.trulyLeft, toString (b01 r.isOver), toString r.overBy]

/-- Kind 7 (11 fields): ActivePeriod mid-period EffectiveFrom proration + pre-start spend exclusion + carry-over.
Fields: `7, periodCode, base, periodDays, activeDays, preSpend, postSpend, wantBase, wantSpent, wantLeft, wantNextLimit`. -/
def activePeriodRow (periodCode base periodDays activeDays preSpend postSpend : Nat) : String :=
  let startDay := periodDays + 1 - activeDays
  let txns := if activeDays = 0 then [(1, preSpend)] else [(0, preSpend), (startDay, postSpend)]
  let effStart := if activeDays = 0 then periodDays + 2 else startDay
  let wantBase := activePeriodBase base periodDays activeDays
  let wantSpent := activePeriodSpend effStart txns
  let (carry, nextLim) := activePeriodRollover base periodDays activeDays effStart txns
  "\t".intercalate ["7", toString periodCode, toString base, toString periodDays, toString activeDays,
    toString preSpend, toString postSpend, toString wantBase, toString wantSpent,
    toString carry, toString nextLim]

def explainVectors : List String :=
  let fixedWhy : List (Int × Int × Int × Int × Nat × Int × Nat × Nat × Int) := [
    (0, 10000, 0, 10000, 1, 0, 0, 5000, 20000),                       -- limit 0 -> none
    (40000, 55000, 0, 12000, 5, 30000, 5, 5000, 55000),               -- oneCharge (12000/15000 = 80%)
    (40000, 55000, 0, 20000, 3, 30000, 3, 5000, 55000),               -- oneCharge capped at 10000bp
    (40000, 55000, 0, 3000,  10, 25000, 4, 5000, 55000),              -- moreOften
    (40000, 55000, 0, 3000,  5,  30000, 5, 5000, 55000),              -- pricier
    (40000, 55000, 0, 3000,  10, 10000, 4, 5000, 55000),              -- both jumped -> count vs avg tie-break
    (40000, 55000, 0, 3000,  6,  0,     0, 5000, 55000),              -- no prior -> steady
    (40000, 25000, 0, 5000,  3,  0,     0, 5000, 50000),              -- earlyPace
    (40000, 25000, 0, 5000,  3,  0,     0, 2499, 50000),              -- too early (< 25%) -> none
    (130000, 0,     140000, 0,     0, 0, 0, 1000, 140000),            -- Fault 3 exact: $1,300 limit, $0 spent, $1,400 transfer -> paidByTransfer by $100
    (130000, 30000, 110000, 30000, 1, 0, 0, 5000, 140000),            -- mixed spend + transfer -> paidByTransfer by $100
    (130000, 180000, 5000, 150000, 2, 0, 0, 5000, 185000),            -- spend dominates over small transfer -> oneCharge
    (500000000000000, 1000000000000000, 0, 1000000000000000, 10, 0, 0, 5000, 1000000000000000), -- 1e15 no overflow!
    (999999999999999, 1000000000000000, 0, 1000000000000000, 10, 0, 0, 5000, 1000000000000000), -- over=1, 1e15 no overflow!
    (1000000000000000, 1500000000000000, 0, 100000000000000, 1, 1000000000000000, 1, 5000, 1500000000000000) -- 1e15 pricier
  ]
  let randWhy := (randoms 7801 40).map fun seed =>
    let p (k : Nat) := next (seed + 13 * k) / 2 ^ 20
    let lim : Int := ((p 1 % 60000 + 1000 : Nat) : Int)
    let spent : Int := ((p 2 % 90000 + 500 : Nat) : Int)
    let pbt : Int := if p 9 % 4 = 0 then ((p 10 % 50000 : Nat) : Int) else 0
    let td : Int := ((p 3 % 40000 : Nat) : Int)
    let cnt := (p 4 % 15) + 1
    let pSpent : Int := if p 5 % 4 = 0 then 0 else ((p 5 % 60000 + 500 : Nat) : Int)
    let pCnt := if pSpent = 0 then 0 else (p 6 % 12) + 1
    let elap := p 7 % 10001
    let proj : Int := spent + pbt + ((p 8 % 40000 : Nat) : Int)
    (lim, spent, pbt, td, cnt, pSpent, pCnt, elap, proj)
  let fixedTrueUp : List (Nat × Bool × Bool × Bool × Nat × Int × Int) := [
    (0, true,  false, false, 6, 40000, 48000), -- USD: fires 48000
    (0, true,  false, false, 6, 40000, 42000), -- USD: < 110% -> none
    (0, true,  false, false, 6, 40000, 44040), -- USD: >= 110%, rounded 44000, delta 4000 >= 1000 -> fires
    (0, true,  false, false, 6, 5000,  5800),  -- USD: >= 110%, rounded 5800, delta 800 < 1000 -> none
    (2, true,  false, false, 6, 500,   575),   -- JPY (0 dec): whole yen 575, delta 75 >= 10 -> fires
    (2, true,  false, false, 6, 50,    58),    -- JPY (0 dec): delta 8 < 10 -> none
    (2, true,  false, false, 6, 50,    60),    -- JPY (0 dec): delta 10 >= 10 -> fires 60
    (3, true,  false, false, 6, 40000, 48400), -- KWD (3 dec): rounded 48000, delta 8000 < 10000 -> none
    (3, true,  false, false, 6, 40000, 50600), -- KWD (3 dec): rounded 51000, delta 11000 >= 10000 -> fires
    (0, true,  false, true,  6, 10000, 40000), -- trackingOnly -> none
    (0, true,  true,  false, 6, 10000, 40000), -- saving -> none
    (0, false, false, false, 6, 10000, 40000), -- non-monthly -> none
    (0, true,  false, false, 0, 10000, 40000), -- 0 months -> none
    (0, true,  false, false, 6, 0,     40000)  -- 0 limit -> none
  ]
  let fixedPace : List (Int × Int × Int × Nat × Nat × Bool) := [
    (40000, 25000, 10000, 15, 30, false), -- discLimit 30000, ideal 15000, discSpent 15000 -> delta 0, not hot
    (40000, 26000, 10000, 15, 30, false), -- delta +1000 -> hot
    (40000, 26000, 10000, 15, 30, true),  -- saving -> never hot
    (40000, 5000,  10000, 15, 30, false), -- spent < committed -> discSpent = 0
    (40000, 10000, 50000, 15, 30, false), -- committed > limit -> discLimit = 0
    (40000, 10000, 0,     0,  31, false), -- day 0 -> ideal 0
    (40000, 10000, 0,     31, 31, false), -- day 31 -> ideal = discLimit
    (0,     5000,  0,     15, 30, false)  -- limit 0 -> markerPct 0
  ]
  let randPace := (randoms 7901 30).map fun seed =>
    let p (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let lim : Int := ((p 1 % 80000 : Nat) : Int)
    let sp : Int := ((p 2 % 90000 : Nat) : Int)
    let cm : Int := ((p 3 % 50000 : Nat) : Int)
    let span := (p 4 % 31) + 1
    let elap := p 5 % (span + 1)
    let isSav := p 6 % 4 == 0
    (lim, sp, cm, elap, span, isSav)
  let fixedAvg : List (Nat × Int × Int × Int × Int) := [
    (0, 0, 0, 0, 0),
    (1, 12345, 0, 0, 0),
    (2, 10000, 10001, 0, 0), -- half away from zero -> 10001
    (3, 10000, 20000, 30001, 0),
    (4, 500, 1500, 2500, 3500)
  ]
  let fixedAI : List (Nat × Nat × Bool × Nat × Nat × Bool × Bool × Nat × Nat) := [
    (0,        40000000, true,  100000000, 50000000, true,  true,  100, 25000000), -- fits, books 25M
    (0,        40000000, true,  100000000, 50000000, true,  false, 100, 25000000), -- fits, not reached -> books 0
    (0,        40000000, true,  100000000, 50000000, true,  true,  0,   25000000), -- tokens=0 -> books atMost (50M)
    (0,        60000000, true,  100000000, 50000000, true,  true,  100, 10000000), -- tooMuch
    (100000000, 0,       true,  100000000, 1000000,  true,  true,  100, 1000000),  -- reached
    (0,        0,        true,  100000000, 1000000,  false, true,  100, 1000000),  -- noPrice
    (50000000, 20000000, false, 0,         90000000, false, true,  100, 10000000)  -- no limit -> fits even unpriced
  ]
  let fixedCF : List (Int × Nat × Nat) := [
    (50, 1, 100),     -- $50 -> 5000 cents, weight 50
    (12345, 100, 100), -- $123.45 -> 12345 cents, weight 123
    (12345, 1000, 1000), -- 12.345 KWD -> 12345 fils, weight 12
    (500, 1, 1),      -- ¥500 -> 500 JPY, weight 500
    (-25, 1, 100),    -- negative clamped to 0
    (0, 1, 100)       -- zero
  ]
  let fixedParity : List (Int × Int × Nat) := [
    (130000, 0,      110000), -- $1,300 limit, $0 spent, $1,100 transfer-paid -> $200 left
    (130000, 30000,  110000), -- $1,300 limit, $300 spent, $1,100 transfer-paid -> Over by $100
    (130000, 0,      140000), -- over solely by transfer-paid -> Over by $100
    (40000,  15000,  0),      -- ordinary under-limit -> $250 left
    (40000,  40000,  0),      -- exact limit -> $0 left, not over
    (40000,  52000,  0)       -- ordinary over -> Over by $120
  ]
  let fixedActivePeriod : List (Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- Exact Finding 3: monthly $500 starting Mar 15 (17/31 days) -> $274.19, $60 pre ignored, $100 post -> $174.19 left, $674.19 next
    (0, 50000,  31, 17, 6000,  10000),
    -- Monthly day 1 (31/31), last day (1/31), leap Feb mid-month (15/29), pre-start (0/31)
    (0, 50000,  31, 31, 0,     10000),
    (0, 50000,  31, 1,  6000,  1000),
    (0, 50000,  31, 1,  6000,  5000),
    (0, 50000,  31, 0,  6000,  0),
    -- Weekly day 1 (7/7), mid-week Wed (4/7), last day Sat (1/7), Tue Mar 31 (5/7)
    (1, 15000,  7,  7,  0,     3000),
    (1, 15000,  7,  4,  4000,  3000),
    (1, 15000,  7,  5,  4000,  12000),
    (1, 15000,  7,  1,  4000,  1000),
    -- Quarterly Q1 (90 days): day 1, Mar 15 (17/90), last day Mar 31 (1/90)
    (4, 150000, 90, 90, 0,     20000),
    (4, 150000, 90, 17, 6000,  10000),
    (4, 150000, 90, 1,  6000,  1000),
    -- Yearly 2026 (365 days): day 1, Mar 15 (292/365), last day Dec 31 (1/365)
    (5, 600000, 365, 365, 0,    50000),
    (5, 600000, 365, 292, 6000, 10000),
    (5, 600000, 365, 1,   6000, 1000)
  ]
  let randActivePeriod := (randoms 7951 20).map fun seed =>
    let p (k : Nat) := next (seed + 29 * k) / 2 ^ 20
    let pc := match p 1 % 4 with | 0 => 0 | 1 => 1 | 2 => 4 | _ => 5
    let pd := match pc with | 0 => 31 | 1 => 7 | 4 => 90 | _ => 365
    let ad := (p 2 % pd) + 1
    let base := (p 3 % 90000) + 1000
    let pre := p 4 % 10000
    let post := p 5 % 40000
    (pc, base, pd, ad, pre, post)
  (fixedWhy ++ randWhy).map (fun (l, s, pb, td, c, ps, pc, el, pr) => whyOverRow l s pb td c ps pc el pr) ++
  fixedTrueUp.map (fun (c, m, sv, tr, mo, l, lr) => trueUpRow c m sv tr mo l lr) ++
  (fixedPace ++ randPace).map (fun (l, s, cm, el, sp, sv) => paceMarkerRow l s cm el sp sv) ++
  fixedAvg.map (fun (n, s0, s1, s2, s3) => avgSpentRow n s0 s1 s2 s3) ++
  fixedAI.map (fun (bk, op, hl, lm, am, pr, rc, tk, cs) => aiBudgetRow bk op hl lm am pr rc tk cs) ++
  fixedCF.map (fun (n, d, sc) => coverFormulaRow n d sc) ++
  fixedParity.map (fun (l, s, pbt) => assistantParityRow l s pbt) ++
  (fixedActivePeriod ++ randActivePeriod).map (fun (pc, b, pd, ad, pre, post) => activePeriodRow pc b pd ad pre post)

def main (args : List String) : IO Unit := do
  write args "budget-moves-cover.tsv" coverVectors
  write args "budget-moves-adjust.tsv" adjustVectors
  write args "budget-moves-annual.tsv" annualVectors
  write args "budget-moves-explain.tsv" explainVectors
