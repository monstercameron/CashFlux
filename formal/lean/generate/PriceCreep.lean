/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.PriceCreep:
  kind 0: pricecreep.Raise (internal/pricecreep/model_test.go)
  kind 1: subscriptions.DetectPriceChanges + percentChange (internal/subscriptions/price_model_test.go)
-/
import CashFlux.PriceCreep
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.PriceCreep

private def validPeriods : List Nat := [52, 26, 24, 12, 4, 1]

/-- Kind 0: pricecreep.Raise.
Format (6 cols): 0, previous, current, fromPeriods, toPeriods, wantRaise -/
private def raiseVectors : List String :=
  let fmt (prev cur : Int) (fp tp : Nat) : Option String :=
    let d := delta prev cur
    let pr := periodRaise prev cur fp tp
    if fits prev && fits cur && fits d && fits pr then
      some s!"0\t{prev}\t{cur}\t{fp}\t{tp}\t{pr}"
    else none
  let edges : List (Int × Int × Nat × Nat) :=
    [ (10000, 10101, 12, 12),
      (10000, 10000, 12, 12),
      (10000, 9000, 12, 12),
      (1000, 2300, 12, 52),
      (1000, 1005, 1, 12),
      (1000, 1006, 1, 12),
      (1006, 1000, 1, 12),
      (1000, 1500, 52, 12),
      (1000, 1501, 52, 1),
      (500000000000000000, 505000000000000000, 1, 1),
      (9223372036854775806, 9223372036854775807, 1, 1) ]
  let rands : List (Int × Int × Nat × Nat) := (randoms 2901 300).map fun s =>
    let s1 := next s
    let s2 := next s1
    let bits : Nat := if s % 5 = 0 then 50 else if s % 3 = 0 then 12 else 34
    let prev : Int := (draw s1 bits : Nat)
    let cur : Int := (draw s2 bits : Nat)
    let fp := validPeriods.getD (s / 16 % 6) 12
    let tp := validPeriods.getD (s / 128 % 6) 12
    (prev, cur, fp, tp)
  (edges ++ rands).filterMap fun (p, c, fp, tp) => fmt p c fp tp

/-- Kind 1: subscriptions.DetectPriceChanges + percentChange.
Format (8 cols): 1, charges (csv), minCount, found (0/1), oldAmt, newAmt, delta, pct, oldRun, newRun -/
private def stepVectors : List String :=
  let fmt (charges : List Int) (minCount : Nat) : String :=
    let cs := ",".intercalate (charges.map toString)
    match detectStep charges minCount with
    | none => s!"1\t{cs}\t{minCount}\t0\t0\t0\t0\t0\t0\t0"
    | some out => s!"1\t{cs}\t{minCount}\t1\t{out.oldAmt}\t{out.newAmt}\t{out.delta}\t{out.pct}\t{out.oldRun}\t{out.newRun}"
  let edges : List (List Int × Nat) :=
    [ -- Exact half-percent tie that float64 gets wrong: 4000 -> 6300 (+57.5% -> 58%)
      ([4000, 4000, 6300], 3),
      ([4000, 4000, 1700], 3),
      -- Standard Netflix hike and Spotify drop
      ([1599, 1599, 1599, 1799, 1799], 3),
      ([1099, 1099, 1099, 999], 3),
      -- Constant series: no change
      ([2500, 2500, 2500, 2500], 3),
      -- Wandering spending (C347): no settled old run
      ([8800, 9500, 10200, 9600, 10400], 3),
      -- Single old charge before new run: oldRun = 1 < 2 -> none
      ([1000, 1200, 1200, 1200], 3),
      -- Too few charges (minCount floored at 3)
      ([800, 900], 2),
      -- Two steps: reports the MOST RECENT step
      ([1000, 1000, 1200, 1200, 1500], 3),
      -- Large amounts (dinars / yen scale)
      ([100000000000, 100000000000, 125000000000], 3) ]
  let rands : List (List Int × Nat) := (randoms 2902 200).map fun s =>
    let step (k : Nat) : Nat := next (s + 19 * k) / 2 ^ 16
    let mode := step 1 % 5
    let oldA : Int := ((step 2 % 50000 : Nat) : Int) + 10
    let newA : Int := ((step 3 % 50000 : Nat) : Int) + 10
    let oldN := (step 4 % 4) + 1
    let newN := (step 5 % 3) + 1
    let charges :=
      if mode == 0 then List.replicate (oldN + newN) oldA
      else if mode == 1 then [oldA, oldA + 100, oldA + 250, oldA + 50]
      else List.replicate oldN oldA ++ List.replicate newN newA
    (charges, 3)
  (edges ++ rands).map fun (cs, mc) => fmt cs mc

def main (args : List String) : IO Unit :=
  write args "price-creep.tsv" (raiseVectors ++ stepVectors)
