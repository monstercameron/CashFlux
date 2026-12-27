/-
SPDX-License-Identifier: MIT

Writes test vectors for Age of Money (internal/agemoney):
- kind 0: fast-path vs big.Int rounding equivalence (including odd/even denominators, exact halves,
          and huge values above 2^62)
- kind 1: Compute on 5 time-ordered flows with varied windows, maxAge caps, unmatched spends,
          zero flows, same-day spends, and multi-lot FIFO straddles.
-/
import CashFlux.AgeOfMoney
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.AgeOfMoney

def boolNum (b : Bool) : Nat := if b then 1 else 0

/-- Pad to 18 fields uniformly. -/
def row18 (fields : List String) : String :=
  let padded := fields ++ List.replicate (18 - fields.length) "0"
  "\t".intercalate (padded.take 18)

/-- Kind 0: roundedFast vs roundedBig on varied numerators and denominators (incl. exact halves).
Fields: 0, w, m, wantFast, wantBig -/
def roundVectors : List String :=
  let edges : List (Nat × Nat) :=
    [ (0, 1), (0, 3), (1, 2), (1, 3), (2, 3), (1, 4), (2, 4), (3, 4),
      (2, 5), (3, 5), (5, 10), (15, 10), (250000, 15000),
      (2 ^ 62, 3), (2 ^ 62 + 1, 3), (2 ^ 62 + 2, 3),
      (2 ^ 62, 2 ^ 62 - 1), (2 ^ 63 - 1, 2 ^ 63 - 1) ]
  let rand := (randoms 1001 400).map fun s =>
    let w := draw (next s) 60
    let m := draw (next (s + 1)) 58 + 1
    (w, m)
  (edges ++ rand).map fun (w, m) =>
    row18 ["0", toString w, toString m, toString (roundedFast w m), toString (roundedBig w m)]

/-- Kind 1: Compute on 5 flows (dayOff, amount).
Fields: 1, window, maxAge,
        d0, a0, d1, a1, d2, a2, d3, a3, d4, a4,
        wantDays, wantReady, wantTotalAged, wantWinCount, wantCapped -/
def computeVectors : List String :=
  let mk (win maxA : Nat) (fs : List (Int × Int)) : String :=
    let flows := fs.map fun (d, a) => Flow.mk d a
    let r := compute flows win maxA
    let g (i : Nat) := fs.getD i (0, 0)
    row18 ["1", toString win, toString maxA,
      toString (g 0).1, toString (g 0).2,
      toString (g 1).1, toString (g 1).2,
      toString (g 2).1, toString (g 2).2,
      toString (g 3).1, toString (g 3).2,
      toString (g 4).1, toString (g 4).2,
      toString r.days, toString (boolNum r.ready), toString r.totalAged,
      toString r.windowCount, toString (boolNum r.capped)]
  let edges : List String :=
    [ mk 10 365 [(0, 10000), (10, 10000), (20, -15000), (20, 0), (20, 0)],
      mk 10 365 [(0, 10000), (5, 0), (10, 10000), (20, -15000), (20, 0)],
      mk 10 365 [(0, -5000), (2, 10000), (5, -2000), (5, 0), (5, 0)],
      mk 1 365 [(0, -5000), (2, 10000), (5, -2000), (5, 0), (5, 0)],
      mk 1 365 [(0, 100000), (59, -1000), (60, -1000), (60, 0), (60, 0)],
      mk 2 30 [(0, 100000), (50, -40000), (100, -40000), (100, 0), (100, 0)],
      mk 10 365 [(0, 5000), (0, -5000), (0, 0), (0, 0), (0, 0)],
      mk 10 365 [(0, 10000), (1, 10000), (2, 0), (3, 0), (4, 0)],
      mk 10 365 [(0, 2 ^ 61), (2, -(2 ^ 61)), (2, 0), (2, 0), (2, 0)],
      mk 10 365 [(0, 2 ^ 60), (1, 2 ^ 60 + 1), (2, -(2 ^ 61 + 1)), (2, 0), (2, 0)] ]
  let rand := (randoms 1002 700).map fun s =>
    let win := 1 + s % 5
    let maxA := 10 + (s / 5) % 400
    let d0 : Int := 0
    let d1 : Int := d0 + Int.ofNat ((s / 17) % 40)
    let d2 : Int := d1 + Int.ofNat ((s / 680) % 40)
    let d3 : Int := d2 + Int.ofNat ((s / 27200) % 40)
    let d4 : Int := d3 + Int.ofNat ((s / 1088000) % 40)
    let amt (seed : Nat) (biasPos : Bool) : Int :=
      let m : Int := draw (next seed) 24
      if biasPos then
        if seed % 5 = 0 then 0 else m + 1
      else
        if seed % 7 = 0 then 0
        else if seed % 3 = 0 then m + 1
        else -(m + 1)
    let a0 := amt (s + 1) true
    let a1 := amt (s + 2) false
    let a2 := amt (s + 3) false
    let a3 := amt (s + 4) false
    let a4 := amt (s + 5) false
    mk win maxA [(d0, a0), (d1, a1), (d2, a2), (d3, a3), (d4, a4)]
  edges ++ rand

def main (args : List String) : IO Unit := do
  write args "age-of-money.tsv" (roundVectors ++ computeVectors)
