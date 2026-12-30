/-
SPDX-License-Identifier: MIT

Writes proved test vectors for CashFlux.GoalSharing:
- goal-sharing-convert.tsv: cross-currency `convertDown`, `MostWithin`, `book.enough`, `book.give`,
  multi-goal `sharing.within` proposals (including JPY, KWD, VND/KRW/COP rates below 0.001,
  zero household free, and large amounts), and `EarmarkRoom`/`Room.Free`.
- goal-sharing-allocate.tsv: `kernel/allocation.divide` (both `Order` and `Each` splits, fixed
  amounts above total, `NoLimit`, equal ranks, zero scores, Fix-my-finances priority, and rest > 0)
  plus `scoreLines`.
- goal-sharing-retirement.tsv: `Retirement.work`, `Retirement.after`, `Retirement.needed`,
  `stepFor`, `Then.round`, and exact `minNestEgg` vs 4% SWR `FIRENumber` (including inflation
  above return, retiring today, nothing saved, negative return, zero spending, JPY/KWD, and
  pension-starting-later withdrawal schedules).
-/
import CashFlux.GoalSharing
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MainCurrency CashFlux.GoalSharing

def bool01 (b : Bool) : Nat := if b then 1 else 0

/-- Currency table matching Go test setup:
0=USD (2 dec, 1), 1=EUR (2 dec, 1.13), 2=JPY (0 dec, 0.0067), 3=KWD (3 dec, 3.25),
4=VND (0 dec, 0.00004), 5=KRW (0 dec, 0.0007), 6=COP (2 dec, 0.00025). -/
structure Cur where
  id : Nat
  scale : Nat
  rate : Worth

def curOf (id : Nat) : Cur :=
  match id with
  | 0 => ⟨0, 100,  one⟩                 -- USD
  | 1 => ⟨1, 100,  ⟨113, 100⟩⟩          -- EUR (1.13 USD)
  | 2 => ⟨2, 1,    ⟨67, 10000⟩⟩         -- JPY (0.0067 USD, 0 dec)
  | 3 => ⟨3, 1000, ⟨325, 100⟩⟩          -- KWD (3.25 USD, 3 dec)
  | 4 => ⟨4, 1,    ⟨4, 100000⟩⟩         -- VND (0.00004 USD, rate < 0.001, 0 dec)
  | 5 => ⟨5, 1,    ⟨7, 10000⟩⟩          -- KRW (0.0007 USD, rate < 0.001, 0 dec)
  | _ => ⟨6, 100,  ⟨25, 100000⟩⟩        -- COP (0.00025 USD, rate < 0.001, 2 dec)

/-! ### 1. `goal-sharing-convert.tsv` -/

/-- Kind 0 (10 fields): cross-currency `convertDown`, `MostWithin`, `book.enough`, `book.give`.
Columns: 0, fromCur, toCur, amount, giveAmt, wantDown, wantBackDown, wantEnough, wantBackEnough, wantArrives -/
def convertRow (fromId toId amount giveAmt : Nat) : String :=
  let f := curOf fromId
  let t := curOf toId
  let p := f.rate.num * t.rate.den * t.scale
  let q := f.rate.den * t.rate.num * f.scale
  let down := convertDownNat p q amount
  let backDown := convNat q p down
  let en := enoughDirect p q amount
  let backEn := convNat q p en
  let arr := giveArrives p q amount en giveAmt
  "\t".intercalate ([0, fromId, toId, amount, giveAmt, down, backDown, en, backEn, arr].map toString)

/-- Kind 1 (16 fields): 3-goal `sharing.within` proposal in different currencies sharing
household `free` (in USD cents) and 2 accounts (acct 0 in `c0`, acct 1 in `c1`).
Columns: 1, freeUSD, c0, left0, c1, left1,
         acct0, need0, acct1, need1, acct2, need2,
         wantG0, wantG1, wantG2, wantFreeAfter -/
def proposalRow (freeUSD c0 left0 c1 left1 a0 n0 a1 n1 a2 n2 : Nat) : String :=
  let curFor (a : Nat) : Cur := if a = 0 then curOf c0 else curOf c1
  let mkGoal (a need : Nat) : PropGoal :=
    let c := curFor a
    -- Account currency -> base USD (scale 100, rate 1/1):
    ⟨a, c.rate.num * 100, c.rate.den * c.scale, need, true⟩
  let gs := [mkGoal a0 n0, mkGoal a1 n1, mkGoal a2 n2]
  let leftFn (a : Nat) : Nat := if a = 0 then left0 else left1
  let (gets, freeFin, _) := proposeGoals freeUSD leftFn gs
  let g0 := gets[0]?.getD 0
  let g1 := gets[1]?.getD 0
  let g2 := gets[2]?.getD 0
  "\t".intercalate
    ([1, freeUSD, c0, left0, c1, left1, a0, n0, a1, n1, a2, n2, g0, g1, g2, freeFin].map toString)

/-- Kind 2 (8 fields): `EarmarkRoom` and `Room.Free` with 3 earmarks (already converted in account currency).
Columns: 2, balance, e0, e1, e2, going, hasMissing, wantRoom, wantFree -/
def roomRow (bal e0 e1 e2 going : Int) (hasMissing : Bool) : String :=
  let er := earmarkRoom bal [e0, e1, e2]
  let rf := roomFree bal (e0 + e1 + e2) going hasMissing
  "\t".intercalate
    [ "2", toString bal, toString e0, toString e1, toString e2, toString going,
      toString (bool01 hasMissing), toString er, toString rf ]

def convertVectors : List String :=
  let fixedConv : List (Nat × Nat × Nat × Nat) := [
    -- Same currency identity & zero
    (0, 0, 0, 0),
    (0, 0, 12345, 5000),
    (2, 2, 10000, 10000),
    -- Yen <-> Dollars (0 decimals <-> 2 decimals)
    (2, 0, 1, 1),
    (2, 0, 100, 50),
    (2, 0, 149, 100),
    (2, 0, 150, 100),
    (2, 0, 100000, 67000),
    (0, 2, 1, 1),
    (0, 2, 100, 149),
    (0, 2, 50000, 74627),
    -- Dinars (3 decimals) <-> USD & JPY
    (3, 0, 1, 1),
    (3, 0, 1000, 325),
    (0, 3, 1, 3),
    (0, 3, 7, 22),
    (3, 2, 1000, 485),
    (2, 3, 1000, 2062),
    -- Rates below 0.001: VND (0.00004), KRW (0.0007), COP (0.00025) <-> USD & KWD
    (4, 0, 1, 0),
    (4, 0, 100, 0),
    (4, 0, 125, 1),
    (4, 0, 250, 1),
    (4, 0, 1000000, 4000),
    (0, 4, 0, 0),
    (0, 4, 1, 250),
    (0, 4, 100, 25000),
    (5, 0, 7, 0),
    (5, 0, 8, 1),
    (5, 0, 10000, 700),
    (0, 5, 1, 14),
    (6, 0, 1000, 0),
    (6, 0, 2000, 1),
    (6, 0, 400000, 100),
    (0, 6, 1, 4000),
    (4, 3, 10000, 123),
    (3, 4, 1, 81),
    -- EUR <-> USD (standard 2-dec)
    (1, 0, 1, 1),
    (1, 0, 5, 6),
    (0, 1, 100000, 88496),
    -- Large amounts ($10,000,000.00 = 10^9 cents)
    (0, 2, 1000000000, 1492537314),
    (2, 0, 1000000000, 670000000),
    (0, 3, 1000000000, 3076923077),
    (4, 0, 1000000000, 4000000)
  ]
  let randConv := (randoms 5001 160).map fun seed =>
    let p (k : Nat) := next (seed + 7 * k) / 2 ^ 20
    let fId := p 1 % 7
    let tId := p 2 % 7
    let amt := if p 3 % 13 = 0 then 0 else (p 4 % 500000) + 1
    let giveAmt := if p 5 % 4 = 0 then (p 6 % 500000) + 1 else amt
    (fId, tId, amt, giveAmt)
  let fixedProp : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- Zero household free with VND (rate < 0.001): MUST propose 0 for all rated goals!
    (0, 4, 10000, 0, 50000, 0, 100, 0, 200, 1, 5000),
    -- Zero household free with KRW (rate < 0.001) & JPY
    (0, 5, 50000, 2, 50000, 0, 7, 1, 1, 1, 500),
    -- Tight USD free shared across JPY and EUR accounts
    (100, 2, 50000, 1, 50000, 0, 100, 1, 50, 0, 200),
    -- Tight USD free shared across KWD (3 dec) and VND (< 0.001)
    (10, 3, 50000, 4, 100000, 0, 20, 1, 2000, 0, 10),
    -- Account cap binds before household free
    (100000, 2, 500, 0, 1000, 0, 400, 0, 300, 1, 2000),
    -- Large USD free across JPY and KWD
    (100000000, 2, 50000000, 3, 50000000, 0, 20000000, 1, 10000000, 0, 40000000)
  ]
  let randProp := (randoms 5101 60).map fun seed =>
    let p (k : Nat) := next (seed + 13 * k) / 2 ^ 20
    let freeUSD := if p 1 % 8 = 0 then 0 else p 2 % 200000
    let c0 := p 3 % 7
    let c1 := p 4 % 7
    let left0 := p 5 % 100000
    let left1 := p 6 % 100000
    let a0 := p 7 % 2
    let a1 := p 8 % 2
    let a2 := p 9 % 2
    let n0 := (p 10 % 50000) + 1
    let n1 := (p 11 % 50000) + 1
    let n2 := (p 12 % 50000) + 1
    (freeUSD, c0, left0, c1, left1, a0, n0, a1, n1, a2, n2)
  let fixedRoom : List (Int × Int × Int × Int × Int × Bool) := [
    (100000, 30000, 20000, 0, 10000, false),
    (100000, 60000, 50000, 10000, 0, false),
    (100000, 10000, 0, 0, 20000, true),
    (0, 0, 0, 0, 0, false),
    (-5000, 1000, 0, 0, 500, false),
    (1000000000, 400000000, 300000000, 200000000, 50000000, false)
  ]
  let randRoom := (randoms 5201 40).map fun seed =>
    let p (k : Nat) := next (seed + 17 * k) / 2 ^ 20
    let bal : Int := if p 1 % 10 == 0 then -((p 2 % 50000 : Nat) : Int) else ((p 2 % 500000 : Nat) : Int)
    let e0 : Int := ((p 3 % 150000 : Nat) : Int)
    let e1 : Int := ((p 4 % 150000 : Nat) : Int)
    let e2 : Int := ((p 5 % 150000 : Nat) : Int)
    let going : Int := ((p 6 % 100000 : Nat) : Int)
    let miss : Bool := p 7 % 5 == 0
    (bal, e0, e1, e2, going, miss)
  (fixedConv ++ randConv).map (fun (f, t, a, g) => convertRow f t a g) ++
  (fixedProp ++ randProp).map (fun (fr, c0, l0, c1, l1, a0, n0, a1, n1, a2, n2) =>
    proposalRow fr c0 l0 c1 l1 a0 n0 a1 n1 a2 n2) ++
  (fixedRoom ++ randRoom).map (fun (b, e0, e1, e2, go, m) => roomRow b e0 e1 e2 go m)

/-! ### 2. `goal-sharing-allocate.tsv` -/

def noLimit : Nat := 9223372036854775807

/-- Kind 0 (35 fields): `kernel/allocation.divide` on 4 places.
For each place k ∈ 0..3: first, most, score, rank, isFixed, fixedVal (6 fields × 4 = 24).
Prefix: 0, amount, orderSplit (3). Suffix: wantG0, wantG1, wantG2, wantG3, wantRest, wantOver (6).
Total: 3 + 24 + 6 = 33 fields. -/
def divideRow (amount : Nat) (orderSplit : Bool) (ps : List AllocPlace) : String :=
  let (gets, rest, over) := divideModel amount ps orderSplit
  let encodePlace (p : AllocPlace) : List Nat :=
    match p.fixed with
    | none => [p.first, p.most, p.score, p.rank, 0, 0]
    | some v => [p.first, p.most, p.score, p.rank, 1, v]
  let pCols := ps.flatMap encodePlace
  let gCols := [gets[0]?.getD 0, gets[1]?.getD 0, gets[2]?.getD 0, gets[3]?.getD 0, rest, over]
  "\t".intercalate (([0, amount, bool01 orderSplit] ++ pCols ++ gCols).map toString)

/-- Kind 1 (12 fields): `score` on 5 lines `(points, weight)` → `wantScore`. -/
def scoreRow (p0 w0 p1 w1 p2 w2 p3 w3 p4 w4 : Nat) : String :=
  let s := scoreLines [(p0, w0), (p1, w1), (p2, w2), (p3, w3), (p4, w4)]
  "\t".intercalate ([1, p0, w0, p1, w1, p2, w2, p3, w3, p4, w4, s].map toString)

def allocateVectors : List String :=
  let mk (f m sc rk : Nat) (fx : Option Nat) : AllocPlace := ⟨f, m, sc, rk, fx⟩
  let fixedDiv : List (Nat × Bool × List AllocPlace) := [
    -- Fixed amounts above total (both Order and Each)
    (10000, true,  [mk 0 50000 80 0 (some 7000), mk 0 50000 60 1 (some 6000), mk 0 50000 40 2 none, mk 0 50000 20 3 none]),
    (10000, false, [mk 0 50000 80 0 (some 7000), mk 0 50000 60 1 (some 6000), mk 0 50000 40 2 none, mk 0 50000 20 3 none]),
    -- Fixed amounts equal to total
    (10000, false, [mk 0 50000 80 0 (some 4000), mk 0 50000 60 1 (some 6000), mk 0 noLimit 40 2 none, mk 0 noLimit 20 3 none]),
    -- No limits (`NoLimit`), equal ranks, both Order and Each
    (10001, true,  [mk 0 noLimit 50 1 none, mk 0 noLimit 50 1 none, mk 0 noLimit 50 0 none, mk 0 noLimit 50 1 none]),
    (10001, false, [mk 0 noLimit 50 1 none, mk 0 noLimit 50 1 none, mk 0 noLimit 50 0 none, mk 0 noLimit 50 1 none]),
    -- All places full -> rest > 0 (both Order and Each)
    (50000, true,  [mk 5000 10000 90 2 none, mk 0 8000 70 0 none, mk 3000 6000 50 1 none, mk 0 4000 30 3 none]),
    (50000, false, [mk 5000 10000 90 2 none, mk 0 8000 70 0 none, mk 3000 6000 50 1 none, mk 0 4000 30 3 none]),
    -- All zero scores (equal weight fallback in allocate.Each)
    (1000,  false, [mk 0 300 0 0 none, mk 0 1000 0 1 none, mk 0 1000 0 2 none, mk 0 0 0 3 none]),
    -- Fix-my-finances priority (`first`) > `most` (clamped to `most`) and partial `first`
    (20000, false, [mk 15000 8000 20 3 none, mk 5000 10000 90 0 none, mk 0 10000 60 1 none, mk 0 noLimit 40 2 none]),
    (20000, true,  [mk 15000 8000 20 3 none, mk 5000 10000 90 0 none, mk 0 10000 60 1 none, mk 0 noLimit 40 2 none]),
    -- Zero amount and 1-cent amount
    (0,     false, [mk 100 500 80 0 none, mk 0 noLimit 60 1 none, mk 0 100 40 2 none, mk 0 100 20 3 none]),
    (1,     false, [mk 0 500 33 1 none, mk 0 500 33 0 none, mk 0 500 33 2 none, mk 0 500 0 3 none]),
    -- Large amounts ($10,000,000,000.00 = 10^12 cents) with NoLimit
    (1000000000000, false, [mk 100000000000 250000000000 80 0 none, mk 0 noLimit 60 1 none, mk 0 50000000000 40 2 none, mk 0 noLimit 20 3 none]),
    (1000000000000, true,  [mk 100000000000 250000000000 80 2 none, mk 0 300000000000 60 0 none, mk 0 50000000000 40 1 none, mk 0 100000000000 20 3 none])
  ]
  let randDiv := (randoms 6001 140).map fun seed =>
    let p (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let amount := if p 1 % 15 = 0 then 0 else (p 2 % 200000) + 1
    let orderSplit : Bool := p 3 % 2 == 0
    let mkPlace (j : Nat) : AllocPlace :=
      let b := 4 + 6 * j
      let first := if p b % 3 = 0 then p (b + 1) % 60000 else 0
      let most :=
        if p (b + 2) % 7 = 0 then noLimit
        else if p (b + 2) % 7 = 1 then 0
        else (p (b + 3) % 80000) + 1
      let sc := if p (b + 4) % 9 = 0 then 0 else p (b + 4) % 101
      let rk := p (b + 5) % 4
      let fx := if p (b + 6) % 6 = 0 then some (p (b + 7) % 50000) else none
      ⟨first, most, sc, rk, fx⟩
    (amount, orderSplit, [mkPlace 0, mkPlace 1, mkPlace 2, mkPlace 3])
  let fixedScore : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    (100, 1, 100, 1, 100, 1, 100, 1, 100, 1),
    (0,   1, 0,   1, 0,   1, 0,   1, 0,   1),
    (50,  1, 51,  1, 0,   0, 0,   0, 0,   0), -- exact .5 rounds half up to 51
    (100, 3, 60,  2, 80,  2, 100, 1, 45,  2),
    (0,   5, 100, 1, 0,   0, 0,   0, 0,   0)
  ]
  let randScore := (randoms 6101 40).map fun seed =>
    let p (k : Nat) := next (seed + 11 * k) / 2 ^ 20
    (p 1 % 101, (p 2 % 10) + 1, p 3 % 101, p 4 % 10, p 5 % 101, p 6 % 10,
     p 7 % 101, p 8 % 10, p 9 % 101, p 10 % 10)
  (fixedDiv ++ randDiv).map (fun (a, o, ps) => divideRow a o ps) ++
  (fixedScore ++ randScore).map (fun (p0, w0, p1, w1, p2, w2, p3, w3, p4, w4) =>
    scoreRow p0 w0 p1 w1 p2 w2 p3 w3 p4 w4)

/-! ### 3. `goal-sharing-retirement.tsv` -/

/-- Kind 0 (26 fields): full `Retirement.work` + `Retirement.after` + `Retirement.needed` + `round`
+ exact `minNestEgg`.
Columns:
0, curId (0=USD,2=JPY,3=KWD), now, added, spent, years, retBps, infBps,
wantEndNom, wantEndReal, wantAddedTot, wantGrowthNom, wantLasts, wantDepleted,
wantNeededExact, wantNeededByHorizon, wantReachKind, wantReachOffset,
wantStep, wantRoundedEnd, wantRoundedNeeded,
wantThenTotal, wantThenNow, wantThenAdded, wantThenGrowth, wantMinEgg -/
def retirementRow (curId now added spent years : Nat) (retBps infBps : Int) : String :=
  let unit := (curOf curId).scale
  let r := retirementModel now added spent years retBps infBps unit
  "\t".intercalate
    [ "0", toString curId, toString now, toString added, toString spent, toString years,
      toString retBps, toString infBps,
      toString r.endNominal, toString r.endReal, toString r.addedTotal, toString r.growthNominal,
      toString r.lastsYears, toString (bool01 r.depleted),
      toString r.neededExact, toString (bool01 r.neededByHorizon), toString r.reachKind, toString r.reachYearOffset,
      toString r.step, toString r.roundedEnd, toString r.roundedNeeded,
      toString r.thenRounded.total, toString r.thenRounded.now,
      toString r.thenRounded.added, toString r.thenRounded.growth,
      toString r.minEgg ]

/-- Kind 1 (9 fields): `minNestEgg` for a pension-starting-later schedule (horizon = 40 years,
annual spending `spent` for years `0 .. pensionStart - 1`, reduced to `spent - pension` from year
`pensionStart` onward, all inflation-indexed from `yearsUntil`).
Columns: 1, spent, pension, pensionStart, yearsUntil, retBps, infBps, wantMinEgg, wantLastsAtMinus1 -/
def pensionRow (spent pension pensionStart yearsUntil : Nat) (retBps infBps : Int) : String :=
  let rNum : Nat := (10000 + retBps).toNat
  let iNum : Nat := (10000 + infBps).toNat
  let sched : List Nat := (List.range 40).map fun i =>
    let base := if i < pensionStart then spent else spent - pension
    roundNat (base * iNum ^ (yearsUntil + i)) (10000 ^ (yearsUntil + i))
  let egg := minNestEgg rNum 10000 sched
  let minus1Lasts :=
    if egg = 0 then 40
    else (Retirement.spend (convert (10000 + retBps) 10000) ((egg - 1 : Nat) : Int) (sched.map Int.ofNat)).years
  "\t".intercalate
    [ "1", toString spent, toString pension, toString pensionStart, toString yearsUntil,
      toString retBps, toString infBps, toString egg, toString minus1Lasts ]

def retirementVectors : List String :=
  let fixedRet : List (Nat × Nat × Nat × Nat × Nat × Int × Int) := [
    -- Counterexample 1: Inflation ABOVE return (2% ret, 5% inf), retiring today, $1,000,000 = FIRENumber
    (0, 100000000, 0,       4000000, 0,  200,  500),
    -- Counterexample 2: 0% return, 0% inflation, retiring today, $1,000,000 = FIRENumber
    (0, 100000000, 0,       4000000, 0,  0,    0),
    -- Counterexample 3: Default 7% return, 3% inflation, retiring today, $900,000 (< FIRENumber, still lasts 40y!)
    (0, 90000000,  0,       4000000, 0,  700,  300),
    -- Exact minNestEgg for 7%/3%, $40,000/yr, retiring today ($836,911.08) and 1 cent less ($836,911.07)
    (0, 83691108,  0,       4000000, 0,  700,  300),
    (0, 83691107,  0,       4000000, 0,  700,  300),
    -- Inflation ABOVE return with 10 years of saving before retirement
    (0, 20000000,  1500000, 4000000, 10, 200,  500),
    (0, 50000000,  2000000, 3000000, 15, 0,    400),
    (0, 30000000,  1000000, 2500000, 5,  -200, 300),
    -- Nothing saved (`now = 0, added = 0`) and `now = 0` with positive saving
    (0, 0,         0,       3000000, 0,  700,  300),
    (0, 0,         0,       3000000, 20, 700,  300),
    (0, 0,         2000000, 4000000, 25, 700,  300),
    -- Zero spending (`spent = 0`)
    (0, 10000000,  500000,  0,       10, 500,  200),
    (0, 0,         0,       0,       0,  0,    0),
    -- Negative return testing `Then.round` sign preservation
    (0, 10000000,  1000000, 500000,  5,  -500, 200),
    (0, 10000000,  100000,  500000,  1,  -1,   0),
    -- JPY (0 decimals, unit = 1) with inflation > return and default rates
    (2, 50000000,  1000000, 3000000, 10, 200,  400),
    (2, 80000000,  0,       3000000, 0,  600,  200),
    -- KWD (3 decimals, unit = 1000)
    (3, 150000000, 5000000, 12000000, 10, 500, 300),
    (3, 300000000, 0,       12000000, 0,  100, 400),
    -- Large USD savings ($50,000,000.00) testing `stepFor` scaling past 10M
    (0, 5000000000, 100000000, 150000000, 10, 700, 300)
  ]
  let randRet := (randoms 7001 70).map fun seed =>
    let p (k : Nat) := next (seed + 23 * k) / 2 ^ 20
    let curPool : List Nat := [0, 0, 0, 2, 3]
    let curId := curPool[p 1 % curPool.length]!
    let now := if p 2 % 9 = 0 then 0 else (p 3 % 200000000) + 10000
    let added := if p 4 % 6 = 0 then 0 else (p 5 % 5000000)
    let spent := if p 6 % 10 = 0 then 0 else (p 7 % 8000000) + 10000
    let years := if p 8 % 5 = 0 then 0 else (p 9 % 30) + 1
    let retBps : Int :=
      match p 10 % 5 with
      | 0 => -((p 11 % 400 : Nat) : Int)  -- negative return
      | 1 => 0                            -- 0% return
      | 2 => ((p 11 % 300 + 100 : Nat) : Int) -- low return (often below inflation)
      | _ => ((p 11 % 900 + 200 : Nat) : Int) -- 2%..11% return
    let infBps : Int := ((p 12 % 700 : Nat) : Int) -- 0%..7% inflation (frequently > retBps)
    (curId, now, added, spent, years, retBps, infBps)
  let fixedPension : List (Nat × Nat × Nat × Nat × Int × Int) := [
    -- Pension begins at year 10, cutting $40,000/yr spending by $18,000/yr:
    (4000000, 1800000, 10, 0,  700, 300),
    (4000000, 1800000, 10, 0,  200, 500), -- inflation > return!
    (4000000, 4000000, 5,  0,  500, 300), -- pension covers 100% from year 5 onward
    (4000000, 2000000, 15, 10, 600, 300), -- retiring in 10 years, pension 15 years later
    (4000000, 2000000, 10, 0,  0,   0)    -- 0%/0%: exact 10*40k + 30*20k = $1,000,000
  ]
  (fixedRet ++ randRet).map (fun (c, n, a, s, y, r, i) => retirementRow c n a s y r i) ++
  fixedPension.map (fun (s, p, ps, u, r, i) => pensionRow s p ps u r i)

def main (args : List String) : IO Unit := do
  write args "goal-sharing-convert.tsv" convertVectors
  write args "goal-sharing-allocate.tsv" allocateVectors
  write args "goal-sharing-retirement.tsv" retirementVectors
