/-
SPDX-License-Identifier: MIT

Writes test vectors for checkpoint-anchored account balances, daily series, and household net
worth (internal/checkpoints: BalanceMinorAt, Series, NetWorthMinorAt).
-/
import CashFlux.Checkpoints
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Checkpoints

def signedVal (seed bits : Nat) : Int :=
  let m : Int := draw (next seed) bits
  if seed % 3 == 0 then -m else m

/-- Kind 0: BalanceMinorAt and Series across [start, finish].
hasCP: 0 = no checkpoints, 1 = one checkpoint (cp1), 2 = two checkpoints (cp1 <= cp2).
Format (16 fields):
0, opening, hasCP, cp1Day, cp1Bal, cp2Day, cp2Bal, d1, a1, d2, a2, d3, a3, start, finish, seriesVals -/
def seriesVectors : List String :=
  let edges : List (Int × Nat × Int × Int × Int × Int × Int × Int × Int × Int × Int × Int × Int × Int) :=
    [ (10000, 0, 0, 0, 0, 0, 5, 5000, 10, -2000, 12, 100, 1, 15),
      (10000, 1, 5, 100000, 0, 0, 5, 20000, 6, 5000, 8, -3000, 4, 9),
      (10000, 2, 5, 100000, 10, 500000, 4, 100, 7, -3000, 11, -1000, 3, 12),
      (10000, 2, 5, 100000, 5, 200000, 5, 9999, 6, 500, 7, -200, 4, 7),
      (50000, 1, 3, 50000, 0, 0, 5, -10000, 5, 2500, 6, 0, 8, 2),
      (-30000, 1, 5, -25000, 0, 0, 6, -5000, 7, 10000, 8, -1000, 4, 9) ]
  let rands := (randoms 901 300).map fun (s : Nat) =>
    let opening := signedVal s 22
    let hasCP := (next (s + 1)) % 3
    let cp1Day : Int := Int.ofNat (((next (s + 2)) % 10) + 3)
    let cp1Bal := signedVal (s + 3) 22
    let cp2Day : Int := cp1Day + Int.ofNat ((next (s + 4)) % 8)
    let cp2Bal := signedVal (s + 5) 22
    let d1 : Int := Int.ofNat (((next (s + 6)) % 18) + 1)
    let a1 := signedVal (s + 7) 20
    let d2 : Int := Int.ofNat (((next (s + 8)) % 18) + 1)
    let a2 := signedVal (s + 9) 20
    let d3 : Int := Int.ofNat (((next (s + 10)) % 18) + 1)
    let a3 := signedVal (s + 11) 20
    let start : Int := Int.ofNat (((next (s + 12)) % 12) + 1)
    let finish : Int :=
      if (next (s + 13)) % 10 == 0 then start - 2
      else start + Int.ofNat ((next (s + 13)) % 8)
    (opening, hasCP, cp1Day, cp1Bal, cp2Day, cp2Bal, d1, a1, d2, a2, d3, a3, start, finish)
  (edges ++ rands).map fun (opening, hasCP, cp1Day, cp1Bal, cp2Day, cp2Bal, d1, a1, d2, a2, d3, a3, start, finish) =>
    let anchors : List Snapshot :=
      match hasCP with
      | 0 => []
      | 1 => [⟨1, cp1Day, cp1Bal⟩]
      | _ => [⟨1, cp1Day, cp1Bal⟩, ⟨1, cp2Day, cp2Bal⟩]
    let txns : List Txn :=
      [ ⟨1, d1, a1⟩, ⟨2, d1, 999999⟩, ⟨1, d2, a2⟩, ⟨1, d3, a3⟩ ]
    let ser := series 1 opening txns anchors start finish
    let serStr := if ser.isEmpty then "-" else ",".intercalate (ser.map fun p => toString p.2)
    s!"0\t{opening}\t{hasCP}\t{cp1Day}\t{cp1Bal}\t{cp2Day}\t{cp2Bal}\t{d1}\t{a1}\t{d2}\t{a2}\t{d3}\t{a3}\t{start}\t{finish}\t{serStr}"

/-- Kind 1: NetWorthMinorAt with assets, positive-owed liabilities, negative-owed (ADR 0002 Rule 1)
liabilities, overpaid debts, and archived accounts.
liab2Mode: 0 = LiabilityPositiveOwed, 1 = LiabilityNegativeOwed, 2 = unset LiabilitySign w/ opening sign.
Format (16 fields):
1, a1Open, a1Arch, a1CP, a1Txn, l2Open, l2Mode, l2CP, l2Txn, l3Open, l3Txn, cpDay, txnDay, qDay, wantNW, 0 -/
def netWorthVectors : List String :=
  let edges : List (Int × Bool × Int × Int × Int × Nat × Int × Int × Int × Int × Int × Int × Int) :=
    [ (0, false, 800000, 0, 0, 0, 300000, 0, 0, 0, 5, 8, 10),
      (0, false, 800000, 0, 0, 1, -300000, 0, 0, 0, 5, 8, 10),
      (0, false, 800000, 0, -100000, 2, -300000, -50000, -200000, -10000, 5, 8, 10),
      (0, false, 800000, 0, 0, 1, 50000, 0, 0, 0, 5, 8, 10),
      (0, false, 800000, 0, 0, 0, -50000, 0, 0, 0, 5, 8, 10),
      (500000, true, 900000, 0, 0, 1, -250000, 0, -100000, 20000, 5, 8, 10),
      (200000, false, 800000, 10000, -50000, 1, -300000, -20000, -10000, -5000, 10, 5, 6) ]
  let rands := (randoms 902 300).map fun (s : Nat) =>
    let a1Open := signedVal s 22
    let a1Arch := (next (s + 1)) % 5 == 0
    let a1CP := signedVal (s + 2) 22
    let a1Txn := signedVal (s + 3) 20
    let l2Open := signedVal (s + 4) 22
    let l2Mode := (next (s + 5)) % 3
    let l2CP := signedVal (s + 6) 22
    let l2Txn := signedVal (s + 7) 20
    let l3Open := -(Int.ofNat (draw (next (s + 8)) 22))
    let l3Txn := signedVal (s + 9) 20
    let cpDay : Int := Int.ofNat (((next (s + 10)) % 10) + 3)
    let txnDay : Int := Int.ofNat (((next (s + 11)) % 14) + 1)
    let qDay : Int := Int.ofNat (((next (s + 12)) % 15) + 1)
    (a1Open, a1Arch, a1CP, a1Txn, l2Open, l2Mode, l2CP, l2Txn, l3Open, l3Txn, cpDay, txnDay, qDay)
  (edges ++ rands).map fun (a1Open, a1Arch, a1CP, a1Txn, l2Open, l2Mode, l2CP, l2Txn, l3Open, l3Txn, cpDay, txnDay, qDay) =>
    let l2Owed : Bool :=
      match l2Mode with
      | 0 => true
      | 1 => false
      | _ => decide (0 ≤ l2Open)
    let accts : List Account :=
      [ ⟨1, a1Open, a1Arch, false⟩,
        ⟨2, l2Open, false, l2Owed⟩,
        ⟨3, l3Open, false, false⟩ ]
    let txns : List Txn :=
      [ ⟨1, txnDay, a1Txn⟩, ⟨2, txnDay, l2Txn⟩, ⟨3, txnDay, l3Txn⟩ ]
    let anchorsOf : Nat → List Snapshot := fun id =>
      if id == 1 then [⟨1, cpDay, a1CP⟩]
      else if id == 2 then [⟨2, cpDay, l2CP⟩]
      else []
    let nw := netWorthMinorAt accts txns anchorsOf qDay
    let b2n := fun b => if b then 1 else 0
    s!"1\t{a1Open}\t{b2n a1Arch}\t{a1CP}\t{a1Txn}\t{l2Open}\t{l2Mode}\t{l2CP}\t{l2Txn}\t{l3Open}\t{l3Txn}\t{cpDay}\t{txnDay}\t{qDay}\t{nw}\t0"

def main (args : List String) : IO Unit := do
  write args "checkpoints.tsv" (seriesVectors ++ netWorthVectors)
