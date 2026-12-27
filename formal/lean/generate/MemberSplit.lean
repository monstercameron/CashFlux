/-
SPDX-License-Identifier: MIT

Writes test vectors for member allocation splitting (internal/memberallocation.SplitAmount),
covering positive, negative, zero, extreme int64 boundaries (including MinInt64 and MaxInt64),
and owner counts from 0 to 7.
-/
import CashFlux.MemberSplit
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.MemberSplit

/-- Format: amount, n, s0, s1, s2, s3, s4, s5, s6 (padded to 9 fields; unused trailing shares = 0). -/
def makeRow (amount : Int) (n : Nat) : String :=
  let shares := splitAmount amount n
  let padded := (List.range 7).map fun i => toString (shares.getD i 0)
  "\t".intercalate (toString amount :: toString n :: padded)

def edgeVectors : List String :=
  let amounts : List Int :=
    [ 0, 1, -1, 2, -2, 3, -3, 10, -10, 1001, -1001,
      2 ^ 63 - 1, -(2 ^ 63), -(2 ^ 63) + 1, 2 ^ 62, -(2 ^ 62) ]
  amounts.flatMap fun a =>
    ([0, 1, 2, 3, 4, 5, 6, 7] : List Nat).map fun n => makeRow a n

def randVectors : List String :=
  (randoms 1101 1100).map fun s =>
    let mag : Int := draw (next s) 62
    let amount : Int := if s % 2 = 0 then mag else -mag
    let n : Nat := (s / 2) % 8
    makeRow amount n

def main (args : List String) : IO Unit := do
  write args "member-split.tsv" (edgeVectors ++ randVectors)
