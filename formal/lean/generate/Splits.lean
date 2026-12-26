/-
SPDX-License-Identifier: MIT

Writes the split and refund-link vectors that internal/split and internal/txnlinks compare against.
-/
import CashFlux.Splits
import CashFlux.Testing

open CashFlux CashFlux.Allocation CashFlux.Splits CashFlux.Testing

def signed (l : List Int) : String := ",".intercalate (l.map toString)

/-- kind, amount, weights, parts -/
def weightRows : List String :=
  let amounts : List Int := [0, 1, -1, 2, -2, 3, -3, 100, -100, 101, -101, 999, -999, 2 ^ 62, -(2 ^ 62)]
  let weightSets : List (List Int) :=
    [[1], [1, 1], [1, 1, 1], [1, 1, 1, 1, 1, 1, 1], [2, 1], [3, 1, 0], [0, 1, -5, 2],
      [6000, 3000, 1000], [1, 2, 3, 4]]
  let small := amounts.flatMap fun a => weightSets.map fun ws => (a, ws)
  let random := (randoms 71 300).map fun s =>
    let n : Nat := s % 7 + 1
    let ws : List Int := (randoms (next s) n).map fun w =>
      if w % 7 = 0 then 0
      else if w % 11 = 0 then -((draw (next w) 10 : Int) + 1)
      else (draw (next w) 30 : Int) + 1
    let mag : Int := draw (next (next s)) 60
    let a : Int := if s / 16 % 2 = 0 then mag else -mag
    (a, ws)
  (small ++ random).filterMap fun (a, ws) =>
    if (cleanWeights ws).sum = 0 then none
    else some s!"weights\t{a}\t{signed ws}\t{signed (splitWeights a ws)}"

/-- kind, amount, basis points (sum 10000), parts -/
def percentRows : List String :=
  let amounts : List Int := [0, 1, 2, 3, 99, 100, 101, 999, 10000, 2 ^ 62, 2 ^ 63 - 1]
  let bpSets : List (List Int) :=
    [[10000], [5000, 5000], [3333, 3333, 3334], [7000, 3000], [1, 9999],
      [2500, 2500, 2500, 2500], [1000, 2000, 3000, 4000],
      [1428, 1428, 1428, 1428, 1429, 1429, 1430]]
  let small := amounts.flatMap fun a => bpSets.map fun bps => (a, bps)
  let random := (randoms 72 250).map fun s =>
    let k : Nat := s % 5 + 2
    let raw : List Nat := (randoms (next s) k).map fun w => draw w 10 + 1
    let bps : List Int := (allocate (percentScale - k) raw).map fun (p : Nat) => (p : Int) + 1
    let a : Int := draw (next (next s)) 62
    (a, bps)
  (small ++ random).map fun (a, bps) =>
    s!"percents\t{a}\t{signed bps}\t{signed (splitPercents a bps)}"

/-- kind, oldTotal, newTotal, splits, scaled -/
def scaleRows : List String :=
  let small : List (Int × Int × List Int) :=
    [(-300, -100, [-100, -100, -100]),
     (300, 100, [100, 100, 100]),
     (-1000, -501, [-333, -667]),
     (-10000, -7500, [-6000, -4000]),
     (-10000, 0, [-6000, -4000]),
     (1000, 400, [250, 750]),
     (-3, -1, [-1, -1, -1]),
     (-10000, -3333, [-5000, 0, -5000])]
  let random := (randoms 73 250).map fun s =>
    let k : Nat := s % 5 + 2
    let mags : List Nat := (randoms (next s) k).map fun w => draw w 20 + 1
    let oldMag : Nat := mags.sum
    let newMag : Nat := draw (next (next s)) 24 % (oldMag + 1)
    let neg : Bool := s / 16 % 3 != 0
    let oldTotal : Int := if neg then -(oldMag : Int) else (oldMag : Int)
    let newTotal : Int := if neg then -(newMag : Int) else (newMag : Int)
    let splits : List Int :=
      if neg then mags.map fun (m : Nat) => -(m : Int) else mags.map fun (m : Nat) => (m : Int)
    (oldTotal, newTotal, splits)
  (small ++ random).map fun (oldTotal, newTotal, splits) =>
    s!"scale\t{oldTotal}\t{newTotal}\t{signed splits}\t{signed (scaleSplit splits oldTotal newTotal)}"

/-- kind, original, links (refund:explicit), totalRefunded, netSpend, netOriginal -/
def refundRows : List String :=
  let small : List (Int × List (Int × Int)) :=
    [(-12000, []),
     (-12000, [(12000, 0)]),
     (-12000, [(4000, 4000)]),
     (-12000, [(6000, 2500)]),
     (-10000, [(20000, 0)]),
     (-10000, [(3000, 0), (2000, 0)]),
     (-10000, [(8000, 0), (8000, 0)]),
     (-10000, [(3000, 2000), (5000, 0), (5000, 4000)]),
     (5000, [(5000, 0)]),
     (0, [(5000, 0)]),
     (-10000, [(-5000, 0)]),
     (-(2 ^ 62), [(2 ^ 62, 0), (2 ^ 62, 0)])]
  let random := (randoms 74 300).map fun s =>
    let origMag : Nat := draw (next s) 40 + 1
    let orig : Int := if s / 16 % 10 = 0 then (origMag : Int) else -(origMag : Int)
    let k : Nat := s / 256 % 5
    let links : List (Int × Int) := (randoms (next (next s)) k).map fun r =>
      let refMag : Nat := draw r 40 + 1
      let ref : Int := if r % 11 = 0 then -(refMag : Int) else (refMag : Int)
      let exp : Int := if r / 16 % 2 = 0 then 0 else (draw (next r) 40 : Int)
      (ref, exp)
    (orig, links)
  (small ++ random).map fun (orig, links) =>
    let showLinks := ",".intercalate (links.map fun (r, e) => s!"{r}:{e}")
    s!"refund\t{orig}\t{showLinks}\t{totalRefunded orig links}\t{netSpend orig links}\t{netOriginal orig links}"

def main (args : List String) : IO Unit :=
  write args "splits.tsv" (weightRows ++ percentRows ++ scaleRows ++ refundRows)
