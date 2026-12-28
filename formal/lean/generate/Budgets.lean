/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/budgeting compares its arithmetic with.
-/
import CashFlux.Budgets
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Budgets

def row (l : List Nat) : String := ",".intercalate (l.map toString)
def signed (l : List Int) : String := ",".intercalate (l.map toString)

/-- limit, hundredths of a percent, limit after the change -/
def adjustments : List String :=
  let small := ([1, 2, 3, 49, 50, 51, 99, 100, 101, 33333, 2 ^ 62] : List Int).flatMap fun a =>
    ([-9000, -5000, -3333, -50, -1, 1, 49, 50, 150, 3333, 10000, 50000] : List Int).map fun h => (a, h)
  let random := (randoms 11 2000).map fun s =>
    let h : Nat := draw (next s) 16 % 50000 + 1
    ((draw (next (next s)) 58 : Int) + 1, if s % 2 = 0 then (h : Int) else -((h % 9000 + 1 : Nat) : Int))
  (small ++ random).filterMap fun (a, h) =>
    let r := adjusted a h
    if fits r then some s!"{a}\t{h}\t{r}" else none

/-- Descending, so that the sources are already in the order in which they are asked. -/
def descending (l : List Nat) : List Nat := (l.toArray.qsort (· > ·)).toList

/-- amount needed, what pinned sources have, weights, caps, given by the pinned ones, given -/
def covers : List String :=
  (randoms 12 2000).map fun s =>
    let bits := if s % 3 = 0 then 5 else 40
    let weights := descending ((randoms (next s) (s / 16 % 6 + 1)).map fun w => draw w (if s % 2 = 0 then 2 else 30) + 1)
    let caps := (randoms (next (next s)) weights.length).map fun c => draw c bits
    let pins := (randoms (next (next (next s))) (s / 1024 % 3)).map fun c => draw c bits
    let need := draw (next (next (next (next s)))) bits + 1
    let first := pinned need pins
    let sources := (weights.zip caps).map fun (w, c) => { weight := w, cap := c, given := 0 : Source }
    let rest := rounds (sources.length + 1) (need - first.sum) sources
    s!"{need}\t{row pins}\t{row weights}\t{row caps}\t{row first}\t{row (rest.map Source.given)}"

/-- what budgets need, what sources give, and what each budget gets from each source, one budget after the other -/
def deliveries : List String :=
  (randoms 15 1500).map fun s =>
    let bits := if s % 3 = 0 then 5 else 40
    let amounts (seed count : Nat) := (randoms seed count).map fun a => draw a bits
    let needs := amounts (next s) (s / 16 % 5 + 1)
    let gives := amounts (next (next s)) (s / 1024 % 5 + 1)
    s!"{row needs}\t{row gives}\t{row (deliver needs gives).flatten}"

/-- how many plans may be carried (0: no limit), whole plans, plans, boosts, spending, carry-ins, effective caps, carry-outs -/
def carries : List String :=
  let formatChain (n : Nat) (periods : List (Int × Int × Int × Int)) : String :=
    let states := rollBoostedStates n 0 true periods
    let wholes := periods.map Prod.fst
    let bases := periods.map fun p => p.2.1
    let boosts := periods.map fun p => p.2.2.1
    let spends := periods.map fun p => p.2.2.2
    let cins := states.map Prod.fst
    let effs := states.map fun st => st.2.1
    let couts := states.map fun st => st.2.2
    s!"{n}\t{signed wholes}\t{signed bases}\t{signed boosts}\t{signed spends}\t{signed cins}\t{signed effs}\t{signed couts}"
  let whole (n : Nat) (periods : List (Int × Int × Int)) := (n, periods.map fun (b, rest) => (b, b, rest))
  let fixed : List (Nat × List (Int × Int × Int × Int)) := [
    -- Report Fault 1 exact numbers: base $100, cap 1, $150 left from prior, -20% / -50% / +20% this period
    whole 1 [(10000, 0, 0), (10000, 0, 5000), (10000, -4000, 10000), (10000, 0, 0)],
    whole 1 [(10000, 0, 0), (10000, 0, 5000), (10000, -10000, 0), (10000, 0, 0)],
    whole 1 [(10000, 0, 0), (10000, 0, 5000), (10000, 4000, 0), (10000, 0, 0)],
    -- Release & Cover on capped rollover
    whole 1 [(10000, 0, 0), (10000, 0, 5000), (10000, -8000, 12000), (10000, 0, 0)],
    whole 2 [(10000, 0, 0), (10000, 0, 0), (10000, 0, 0), (10000, -5000, 15000), (10000, 0, 0)],
    -- $70 a week, at most three may be carried, and the week that another rhythm cut to three days
    (3, [(7000, 7000, 0, 0), (7000, 7000, 0, 0), (7000, 7000, 0, 0), (7000, 3000, 0, 0), (30000, 30000, 0, 0)])
  ]
  let rand := (randoms 13 2000).map fun s =>
    let count : Nat := s / 16 % 12 + 1
    let n : Nat := s / 1024 % 4
    let amounts (seed : Nat) := (randoms seed count).map fun a => (draw a 40 : Int)
    let bases := amounts (next s)
    let spends := amounts (next (next s))
    let boosts := (randoms (next (next (next s))) count).map fun a =>
      if a % 3 == 0 then 0
      else if a % 2 == 0 then (draw a 38 : Int)
      else -((draw a 38 : Int))
    let periods := (bases.zip (boosts.zip spends)).map fun (b, (bo, sp)) => (b, if s % 5 == 0 then b * (bo % 7) / 7 else b, bo, sp)
    (n, periods)
  (fixed ++ rand).map fun (n, periods) => formatChain n periods

/-- amount, what each month of its cycle sets aside -/
def setAsides : List String :=
  let amounts := [0, 1, 2, 5, 6, 7, 100, 10001, 2 ^ 63 - 1] ++ (randoms 14 700).map fun s => draw s 62
  [3, 12].flatMap fun n => amounts.map fun a =>
    s!"{a}\t{row ((List.range n).map fun x => saved a 0 (x + 1) n - saved a 0 x n)}"

/-- what was spent in each period, what is usual -/
def usuals : List String :=
  (randoms 16 1500).map fun s =>
    let spent := (randoms (next s) (s / 16 % 7)).map fun a => draw a (if s % 3 = 0 then 5 else 40)
    s!"{row spent}\t{usual spent}"

/-- what may be given out, what is used, the amounts, what they shrink to -/
def plans : List String :=
  (randoms 17 1500).filterMap fun s =>
    let bits := if s % 3 = 0 then 5 else 40
    let weights := (randoms (next s) (s / 16 % 6 + 1)).map fun a => draw a bits
    let free := draw (next (next s)) (bits + 1)
    let used := draw (next (next (next s))) bits % (free + 1)
    if weights.sum = 0 then none else some s!"{free}\t{used}\t{row weights}\t{row (fit free used weights)}"

/-- what may be given out, what the others have, the rest -/
def rests : List String :=
  (randoms 18 1500).filterMap fun s =>
    let may : Int := draw s (if s % 3 = 0 then 5 else 62)
    let others : Int := draw (next s) (if s % 3 = 0 then 5 else 62)
    let r := rest may others
    if fits r then some s!"{may}\t{others}\t{r}" else none

/-- limit, remaining, required, paid by transfer, committed, free on meter, signed free, cover movable, cover kept, cover free -/
def committeds : List String :=
  let small : List (Int × Int × Nat × Nat) :=
    [ (130000, 130000, 110000, 0)
    , (130000, 20000, 0, 0)
    , (130000, 130000, 0, 110000)
    , (130000, 130000, 48000, 62000)
    , (130000, 100000, 30000, 110000)
    , (10000, 5000, 9000, 0)
    , (10000, -500, 1600, 0)
    , (1, 1, 0, 0)
    , (0, 0, 0, 0)
    ]
  let random : List (Int × Int × Nat × Nat) :=
    (randoms 19 1500).map fun s =>
      let bits := if s % 3 = 0 then 5 else 40
      let limit : Int := draw (next s) bits
      let remMag : Int := draw (next (next s)) bits
      let rem : Int := if s % 5 = 0 then -remMag else remMag
      let req : Nat := draw (next (next (next s))) bits
      let paid : Nat := draw (next (next (next (next s)))) bits
      (limit, rem, req, paid)
  (small ++ random).filterMap fun (limit, rem, req, paid) =>
    let com := committedHeld rem req paid
    let fm := freeMeter rem req paid
    let fs := freeSigned rem req paid
    let mov := coverMovable limit rem paid
    let kp := coverKept limit rem req paid
    let cf := coverFree limit rem req paid
    if fits limit && fits rem && fits (req : Int) && fits (paid : Int)
        && fits com && fits fm && fits fs && fits mov && fits kp && fits cf then
      some s!"{limit}\t{rem}\t{req}\t{paid}\t{com}\t{fm}\t{fs}\t{mov}\t{kp}\t{cf}"
    else
      none

def main (args : List String) : IO Unit := do
  write args "adjust.tsv" adjustments
  write args "cover.tsv" covers
  write args "deliver.tsv" deliveries
  write args "carry.tsv" carries
  write args "set-aside.tsv" setAsides
  write args "usual.tsv" usuals
  write args "fit.tsv" plans
  write args "rest.tsv" rests
  write args "committed.tsv" committeds
