/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/repay compares its own with.
-/
import CashFlux.Loans
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Amortize CashFlux.Loans

/-- A yearly rate in hundredths of a percent; a month's rate is a 120000th of it. -/
def rateOf (seed : Nat) : Nat :=
  if seed % 9 = 0 then 0 else next seed / 2 ^ 20 % (if seed % 5 = 0 then 9000 else 3000)

/-- payment; half of it, what 26 halves are more in a year, and that for each month -/
def weeks : List String :=
  ((List.range 200) ++ (randoms 71 1000).map (draw · 40)).map fun payment =>
    s!"{payment}\t{half payment}\t{moreAYear payment}\t{weeksExtra payment}"

/-- The $16,200 at 7.4% car-loan figures (April, May, June in order and June with May removed). -/
def fixedBooking : List (Nat × Nat × Nat) :=
  [(1620000, 740, 1), (1567990, 740, 1), (1515659, 740, 1), (1567990, 740, 2)]

/-- balance, rate, months; the interest that is booked with a payment -/
def booking : List String :=
  (fixedBooking.map fun (balance, rate, months) =>
    s!"{balance}\t{rate}\t{months}\t{since rate 120000 months balance}") ++
  (randoms 73 1500).map fun seed =>
    let balance := draw (next seed) 40
    let rate := rateOf (next (seed + 1))
    let months := if seed % 2 = 0 then 1 else next (seed + 2) / 2 ^ 20 % 25
    s!"{balance}\t{rate}\t{months}\t{since rate 120000 months balance}"

def corrText : Option Nat → String
  | none => "-1"
  | some c => toString c

/-- Formats one 3-month rated recalculation case (with optional corrections) as a TSV row. -/
def ratedRow (opening : Nat) (e1 e2 e3 : RatedMonth) : String :=
  let res := recalcRated 120000 opening none [e1, e2, e3]
  let i1 := (res[0]?.map BookedMonth.interest).getD 0
  let i2 := (res[1]?.map BookedMonth.interest).getD 0
  let i3 := (res[2]?.map BookedMonth.interest).getD 0
  let bal := endBalance opening res
  s!"{opening}\t{e1.month}\t{e1.paid}\t{e1.rate}\t{corrText e1.corrected}\t{e2.month}\t{e2.paid}\t{e2.rate}\t{corrText e2.corrected}\t{e3.month}\t{e3.paid}\t{e3.rate}\t{corrText e3.corrected}\t{i1}\t{i2}\t{i3}\t{bal}"

/-- Fixed rated-recalculation cases: rate rise from 6% to 7%, corrected May feeding June, and a gap. -/
def fixedRated : List String :=
  [
    ratedRow 30000000 ⟨10, 180000, 600, none⟩ ⟨11, 180000, 600, none⟩ ⟨12, 180000, 700, none⟩,
    ratedRow 1620000 ⟨4, 62000, 740, none⟩ ⟨5, 62000, 740, some 9800⟩ ⟨6, 62000, 740, none⟩,
    ratedRow 1620000 ⟨4, 62000, 740, some 10135⟩ ⟨6, 62000, 600, none⟩ ⟨7, 62000, 950, none⟩
  ]

/-- Multi-month sequences with per-month rates and optional person-corrected interest amounts. -/
def ratedRecalc : List String :=
  fixedRated ++
  (randoms 79 1000).map fun seed =>
    let s1 := next seed
    let s2 := next s1
    let s3 := next s2
    let s4 := next s3
    let opening := 500000 + (s1 / 2 ^ 20) % 50000000
    let m1 := 1 + (s2 / 2 ^ 20) % 4
    let m2 := m1 + 1 + (s2 / 2 ^ 24) % 3
    let m3 := m2 + 1 + (s2 / 2 ^ 28) % 3
    let r1 := rateOf s1
    let r2 := if s3 % 3 = 0 then r1 else rateOf s2
    let r3 := if s3 % 2 = 0 then r2 else rateOf s3
    let paid1 := 1000 + (s3 / 2 ^ 20) % (opening / 5 + 1)
    let paid2 := 1000 + (s4 / 2 ^ 20) % (opening / 5 + 1)
    let paid3 := 1000 + (next s4 / 2 ^ 20) % (opening / 5 + 1)
    let c1 : Option Nat := if s4 % 7 = 0 then some (500 + (s1 / 2 ^ 24) % 20000) else none
    let c2 : Option Nat := if s4 % 5 = 0 then some (500 + (s2 / 2 ^ 24) % 20000) else none
    let c3 : Option Nat := if s4 % 11 = 0 then some (500 + (s3 / 2 ^ 24) % 20000) else none
    ratedRow opening ⟨m1, paid1, r1, c1⟩ ⟨m2, paid2, r2, c2⟩ ⟨m3, paid3, r3, c3⟩

def main (args : List String) : IO Unit := do
  write args "loan-weeks.tsv" weeks
  write args "loan-interest.tsv" booking
  write args "loan-rated-recalc.tsv" ratedRecalc
