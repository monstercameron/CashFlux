/-
SPDX-License-Identifier: MIT

Writes deterministic edge and randomized test vectors for budget rollover modes and the shared
overflow pool (`CashFlux.BudgetsOverflowPool`):
- Kind 0: 4-way month-end partition (`stays`, `pooled`, `goes`, `added`) across mixed modes,
  overspending, overlapping purchases, top-ups, transfer-paid bills, set-asides, and isolated
  saving/tracking-only budgets.
- Kind 1: Signed pool balance, chronological `availableAt`, `shortfallAt`, and future-contribution
  isolation.
- Kind 2: Pool-first + donor cover split (`poolDraw`, `donorSum`, `short`).
-/
import CashFlux.BudgetsOverflowPool
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BudgetsOverflowPool

def bool01 (b : Bool) : Nat := if b then 1 else 0

def modeFromNat (n : Nat) : RolloverMode :=
  match n % 3 with
  | 0 => .reset
  | 1 => .category
  | _ => .pool

def modeCode (m : RolloverMode) : Nat :=
  match m with
  | .reset => 0
  | .category => 1
  | .pool => 2

/-- Kind 0: 3-budget + 2-purchase month-end 4-way partition.
Format:
0, m1, lim1, top1, sav1, trk1, m2, lim2, top2, m3, lim3, top3,
   amt1, c1, p1, r1, amt2, c2, p2, r2,
   wantAll, wantStays, wantPooled, wantGoes, wantAdded, cur -/
def partitionRow (cur : Nat) (b1 b2 b3 : EndedBudget) (p1 p2 : EndedPurchase) : String :=
  let bs := [b1, b2, b3]
  let ps := [p1, p2]
  s!"0\t{modeCode b1.mode}\t{b1.limit}\t{b1.topup}\t{bool01 b1.saving}\t{bool01 b1.trackingOnly}\t{modeCode b2.mode}\t{b2.limit}\t{b2.topup}\t{modeCode b3.mode}\t{b3.limit}\t{b3.topup}\t{p1.amount}\t{bool01 p1.inCat}\t{bool01 p1.inPool}\t{bool01 p1.inReset}\t{p2.amount}\t{bool01 p2.inCat}\t{bool01 p2.inPool}\t{bool01 p2.inReset}\t{leftAll bs ps}\t{leftStays bs ps}\t{leftPooled bs ps}\t{leftGoes bs ps}\t{leftAdded bs ps}\t{cur}"

def partitionEdges : List String :=
  [ -- Overspend in reset caps pool: Groceries (pool) $100 left, Fuel (reset) $80 over -> pool = $20, goes = $0
    partitionRow 0 ⟨.pool, 10000, 0, false, false⟩ ⟨.reset, 10000, 0, false, false⟩ ⟨.reset, 0, 0, false, false⟩
      ⟨18000, false, false, true⟩ ⟨0, false, false, false⟩,
    -- Overlap charged once: $100 pool + $100 reset tracking same $80 purchase -> pool = $20, goes = $100
    partitionRow 0 ⟨.pool, 10000, 0, false, false⟩ ⟨.reset, 10000, 0, false, false⟩ ⟨.reset, 0, 0, false, false⟩
      ⟨8000, false, true, true⟩ ⟨0, false, false, false⟩,
    -- Set-aside reduces pool: $120 limit, $30 spent, $20 transfer-paid, $40 set-aside -> pool = $30
    partitionRow 0 ⟨.pool, 12000, 0, false, false⟩ ⟨.reset, 0, 0, false, false⟩ ⟨.reset, 0, 0, false, false⟩
      ⟨purchaseCharge 3000 2000 4000, false, true, false⟩ ⟨0, false, false, false⟩,
    -- All 3 modes with category overlap and unfunded top-ups
    partitionRow 0 ⟨.category, 10000, 1000, false, false⟩ ⟨.pool, 8000, 2000, false, false⟩ ⟨.reset, 6000, 1000, false, false⟩
      ⟨3000, true, true, false⟩ ⟨2000, false, true, true⟩,
    -- Saving budget isolated from pool
    partitionRow 1 ⟨.pool, 50000, 0, true, false⟩ ⟨.pool, 10000, 0, false, false⟩ ⟨.reset, 5000, 0, false, false⟩
      ⟨2000, false, true, false⟩ ⟨1000, false, false, true⟩,
    -- Tracking-only budget isolated from pool
    partitionRow 2 ⟨.pool, 50000, 0, false, true⟩ ⟨.category, 10000, 0, false, false⟩ ⟨.pool, 8000, 0, false, false⟩
      ⟨3000, true, false, false⟩ ⟨2000, false, true, false⟩,
    -- Pool unfunded top-up absorbed into leftAdded before entering pool
    partitionRow 0 ⟨.pool, 10000, 7000, false, false⟩ ⟨.reset, 5000, 1000, false, false⟩ ⟨.category, 4000, 0, false, false⟩
      ⟨1000, false, true, false⟩ ⟨500, false, false, true⟩,
    -- Category overspend exceeds non-category surplus: pooled = goes = added = 0
    partitionRow 0 ⟨.category, 10000, 0, false, false⟩ ⟨.pool, 5000, 0, false, false⟩ ⟨.reset, 5000, 0, false, false⟩
      ⟨25000, true, false, false⟩ ⟨0, false, false, false⟩,
    -- JPY (0 decimals) with mixed 3-way modes
    partitionRow 1 ⟨.category, 30000, 0, false, false⟩ ⟨.pool, 20000, 2000, false, false⟩ ⟨.reset, 15000, 1000, false, false⟩
      ⟨12000, true, false, false⟩ ⟨8000, false, true, true⟩,
    -- KWD (3 decimals) with all-mode overlap
    partitionRow 2 ⟨.category, 40000, 0, false, false⟩ ⟨.pool, 30000, 0, false, false⟩ ⟨.reset, 20000, 0, false, false⟩
      ⟨10000, true, true, true⟩ ⟨5000, false, true, false⟩ ]

def partitionRandoms : List String :=
  (randoms 881 50).map fun s =>
    let cur := s % 3
    let m1 := modeFromNat (s / 3)
    let lim1 : Int := Int.ofNat (draw (next s) 15)
    let top1 : Nat := if (s / 5) % 3 == 0 then draw (next (s + 1)) 12 else 0
    let sav1 := (s / 7) % 10 == 0
    let trk1 := (s / 11) % 10 == 0
    let m2 := modeFromNat (s / 13)
    let lim2 : Int := Int.ofNat (draw (next (s + 2)) 15)
    let top2 : Nat := if (s / 17) % 3 == 0 then draw (next (s + 3)) 12 else 0
    let m3 := modeFromNat (s / 19)
    let lim3 : Int := Int.ofNat (draw (next (s + 4)) 15)
    let top3 : Nat := if (s / 23) % 3 == 0 then draw (next (s + 5)) 12 else 0
    let amt1 : Int := Int.ofNat (draw (next (s + 6)) 15)
    let c1 := (s / 2) % 2 == 0
    let p1 := (s / 3) % 2 == 0
    let r1 := (s / 5) % 2 == 0
    let amt2 : Int := Int.ofNat (draw (next (s + 7)) 15)
    let c2 := (s / 7) % 2 == 0
    let p2 := (s / 11) % 2 == 0
    let r2 := (s / 13) % 2 == 0
    partitionRow cur
      ⟨m1, lim1, top1, sav1, trk1⟩
      ⟨m2, lim2, top2, false, false⟩
      ⟨m3, lim3, top3, false, false⟩
      ⟨amt1, c1, p1, r1⟩
      ⟨amt2, c2, p2, r2⟩

/-- Kind 1: Signed pool balance, chronological `availableAt`, `shortfallAt`, and future isolation.
Two contributions `(c1Day, c1Amt), (c2Day, c2Amt)` and two draws `(d1Day, d1Amt), (d2Day, d2Amt)`,
queried at `day` with checkpoints `[1, 2, 3, 4]`.
Format:
1, opening, c1Day, c1Amt, c2Day, c2Amt, d1Day, d1Amt, d2Day, d2Amt, day,
   wantBal, wantAvail, wantShortfall, cur -/
def poolTimeRow (cur : Nat) (opening : Int) (c1Day c1Amt c2Day c2Amt d1Day d1Amt d2Day d2Amt day : Nat) : String :=
  let contribs := [(c1Day, c1Amt), (c2Day, c2Amt)]
  let draws := [(d1Day, d1Amt), (d2Day, d2Amt)]
  let cps := [1, 2, 3, 4]
  let bal := signedBalance opening contribs draws day
  let avail := availableAt opening contribs draws day cps
  let sf := shortfallAt opening contribs draws day
  s!"1\t{opening}\t{c1Day}\t{c1Amt}\t{c2Day}\t{c2Amt}\t{d1Day}\t{d1Amt}\t{d2Day}\t{d2Amt}\t{day}\t{bal}\t{avail}\t{sf}\t{cur}"

def poolTimeEdges : List String :=
  [ -- Shortfall -50 on day 1, future contrib +80 on day 2 -> day 1 avail=0 shortfall=50
    poolTimeRow 0 (-5000) 2 8000 4 0 1 0 3 0 1,
    -- Same events on day 2 -> balance=+30, avail=30, shortfall=0
    poolTimeRow 0 (-5000) 2 8000 4 0 1 0 3 0 2,
    -- Future draw on day 3 caps day 1 availability (100 - 70 = 30, not 100)
    poolTimeRow 0 0 1 10000 4 0 3 7000 4 0 1,
    -- Late historical spending edit drops opening to -2000 -> avail=0, shortfall=2000
    poolTimeRow 0 (-2000) 3 5000 4 0 1 0 2 0 1,
    -- Future contrib on day 4 cannot fund draw on day 1
    poolTimeRow 0 0 1 1000 4 9000 1 0 2 0 1,
    -- Future contrib on day 4 offsets day 1 draw shortfall
    poolTimeRow 1 0 1 1000 4 9000 1 4000 2 0 4,
    -- KWD zero-headroom exact balance
    poolTimeRow 2 5000 2 3000 3 2000 1 5000 2 3000 2,
    -- Shortfall deepens after earlier draw and is partially offset on day 3
    poolTimeRow 0 (-1000) 3 2500 4 0 1 2000 2 0 3 ]

def poolTimeRandoms : List String :=
  (randoms 882 40).map fun s =>
    let cur := s % 3
    let rawOpen : Int := Int.ofNat (draw (next s) 14)
    let opening : Int := if (s / 2) % 4 == 0 then -rawOpen else rawOpen
    let c1Day := 1 + (s % 4)
    let c1Amt := draw (next (s + 1)) 14
    let c2Day := 1 + ((s / 3) % 4)
    let c2Amt := draw (next (s + 2)) 14
    let d1Day := 1 + ((s / 5) % 4)
    let d1Amt := draw (next (s + 3)) 13
    let d2Day := 1 + ((s / 7) % 4)
    let d2Amt := draw (next (s + 4)) 13
    let day := 1 + ((s / 11) % 4)
    poolTimeRow cur opening c1Day c1Amt c2Day c2Amt d1Day d1Amt d2Day d2Amt day

/-- Kind 2: Pool-first + donor cover split with 3 donors.
Format:
2, need, poolAvail, donor1, donor2, donor3,
   wantPoolDraw, wantG1, wantG2, wantG3, wantDonorSum, wantShort, cur -/
def coverRow (cur : Nat) (need poolAvail d1 d2 d3 : Nat) : String :=
  let (pd, gives, short) := coverWithPool need poolAvail [d1, d2, d3]
  let g1 := gives[0]?.getD 0
  let g2 := gives[1]?.getD 0
  let g3 := gives[2]?.getD 0
  s!"2\t{need}\t{poolAvail}\t{d1}\t{d2}\t{d3}\t{pd}\t{g1}\t{g2}\t{g3}\t{gives.sum}\t{short}\t{cur}"

def coverEdges : List String :=
  [ -- Pool covers everything
    coverRow 0 5000 8000 1000 1000 1000,
    -- Pool covers part, donors cover rest
    coverRow 0 10000 4000 3000 5000 2000,
    -- Pool empty, donors cover all
    coverRow 0 6000 0 2000 3000 4000,
    -- Pool + donors still short
    coverRow 1 15000 3000 2000 4000 1000,
    -- Zero need
    coverRow 2 0 5000 1000 2000 3000,
    -- Exact match with zero shortfall
    coverRow 0 9000 2000 1000 2000 4000 ]

def coverRandoms : List String :=
  (randoms 883 30).map fun s =>
    let cur := s % 3
    let need := draw (next s) 15
    let poolAvail := draw (next (s + 1)) 14
    let d1 := draw (next (s + 2)) 13
    let d2 := draw (next (s + 3)) 13
    let d3 := draw (next (s + 4)) 13
    coverRow cur need poolAvail d1 d2 d3

def main (args : List String) : IO Unit := do
  write args "budgets-overflow-pool.tsv"
    (partitionEdges ++ partitionRandoms ++ poolTimeEdges ++ poolTimeRandoms ++ coverEdges ++ coverRandoms)
