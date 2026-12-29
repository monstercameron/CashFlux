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

/-- Formats one 3-month rated recalculation case (with optional corrections) as a TSV row. `r1` is the first rate; `r2`
holds from the first day of month `from2` on, and `r3` from that of `from3`. A month without a payment between them has
one of those as well. -/
def ratedRow (opening r1 from2 r2 from3 r3 : Nat) (e1 e2 e3 : RatedMonth) : String :=
  let res := recalcRated 120000 (fun m => if m < from2 then r1 else if m < from3 then r2 else r3) opening none [e1, e2, e3]
  let i1 := (res[0]?.map BookedMonth.interest).getD 0
  let i2 := (res[1]?.map BookedMonth.interest).getD 0
  let i3 := (res[2]?.map BookedMonth.interest).getD 0
  let bal := endBalance opening res
  s!"{opening}\t{e1.month}\t{e1.paid}\t{r1}\t{corrText e1.corrected}\t{e2.month}\t{e2.paid}\t{r2}\t{corrText e2.corrected}\t{e3.month}\t{e3.paid}\t{r3}\t{corrText e3.corrected}\t{from2}\t{from3}\t{i1}\t{i2}\t{i3}\t{bal}"

/-- Fixed rated-recalculation cases: rate rise from 6% to 7%, corrected May feeding June, a gap, and a gap whose months
have rates of their own: the old one, the new one, and none until March. -/
def fixedRated : List String :=
  [
    ratedRow 30000000 600 11 600 12 700 ⟨10, 180000, none⟩ ⟨11, 180000, none⟩ ⟨12, 180000, none⟩,
    ratedRow 1620000 740 5 740 6 740 ⟨4, 62000, none⟩ ⟨5, 62000, some 9800⟩ ⟨6, 62000, none⟩,
    ratedRow 1620000 740 6 600 7 950 ⟨4, 62000, some 10135⟩ ⟨6, 62000, none⟩ ⟨7, 62000, none⟩,
    ratedRow 1620000 740 5 600 8 950 ⟨4, 62000, none⟩ ⟨6, 62000, none⟩ ⟨9, 62000, none⟩,
    ratedRow 940000 0 4 600 6 0 ⟨2, 40000, none⟩ ⟨4, 40000, none⟩ ⟨7, 40000, none⟩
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
    let from2 := m1 + 1 + (s4 / 2 ^ 24) % (m2 - m1)
    let from3 := m2 + 1 + (s4 / 2 ^ 28) % (m3 - m2)
    let paid1 := 1000 + (s3 / 2 ^ 20) % (opening / 5 + 1)
    let paid2 := 1000 + (s4 / 2 ^ 20) % (opening / 5 + 1)
    let paid3 := 1000 + (next s4 / 2 ^ 20) % (opening / 5 + 1)
    let c1 : Option Nat := if s4 % 7 = 0 then some (500 + (s1 / 2 ^ 24) % 20000) else none
    let c2 : Option Nat := if s4 % 5 = 0 then some (500 + (s2 / 2 ^ 24) % 20000) else none
    let c3 : Option Nat := if s4 % 11 = 0 then some (500 + (s3 / 2 ^ 24) % 20000) else none
    ratedRow opening r1 from2 r2 from3 r3 ⟨m1, paid1, c1⟩ ⟨m2, paid2, c2⟩ ⟨m3, paid3, c3⟩

def optNatText : Option Nat → String
  | none => "-1"
  | some n => toString n

/-- Formats one rate-history sequence:
initial rate (-1 = none), first dated change (from1, apr1), optional second change (from2 >= 0, apr2),
and four probe days (q1..q4) with their expected `rateAPROn` results (-1 = none). -/
def rateHistoryRow (init : Option Nat) (from1 apr1 : Nat) (second : Option (Nat × Nat))
    (q1 q2 q3 q4 : Nat) : String :=
  let a0 : RateAccount := ⟨init, []⟩
  let a1 := withRateChange a0 apr1 from1
  let a2 := match second with
    | none => a1
    | some (from2, apr2) => withRateChange a1 apr2 from2
  let (f2, r2) := match second with
    | none => ("-1", "-1")
    | some (from2, apr2) => (toString from2, toString apr2)
  s!"{optNatText init}\t{from1}\t{apr1}\t{f2}\t{r2}\t{q1}\t{q2}\t{q3}\t{q4}\t{optNatText (rateAPROn a2 q1)}\t{optNatText (rateAPROn a2 q2)}\t{optNatText (rateAPROn a2 q3)}\t{optNatText (rateAPROn a2 q4)}"

def fixedRateHistory : List String :=
  [
    -- Finding 1: nil initial rate + 7.00% from day 151 (June 1): before is none, on/after is 700.
    rateHistoryRow none 151 700 none 68 99 151 160,
    -- Nil initial rate + 0.00% from day 100: before is none, on/after is 0 (known 0%).
    rateHistoryRow none 100 0 none 50 99 100 120,
    -- Nil initial rate + 7% from day 151, then 8% from day 200: before 151 is none, 151..199 is 700, 200+ is 800.
    rateHistoryRow none 151 700 (some (200, 800)) 100 151 199 200,
    -- Nil initial rate + 7% from day 151, replaced earlier by 8% from day 120: before 120 is none, 120+ is 800.
    rateHistoryRow none 151 700 (some (120, 800)) 119 120 151 200,
    -- Existing 6% rate + 7% from day 334 (Dec 1): before is 600, on/after is 700.
    rateHistoryRow (some 600) 334 700 none 5 333 334 360,
    -- Existing 6% rate + 7% from day 100, replaced same day with 7.25%.
    rateHistoryRow (some 600) 100 700 (some (100, 725)) 99 100 150 200
  ]

def rateHistory : List String :=
  fixedRateHistory ++
  (randoms 83 1000).map fun seed =>
    let s1 := next seed
    let s2 := next s1
    let s3 := next s2
    let s4 := next s3
    let init : Option Nat := if s1 % 3 = 0 then none else some (rateOf s1)
    let from1 := 10 + (s2 / 2 ^ 20) % 300
    let apr1 := rateOf s2
    let second : Option (Nat × Nat) :=
      if s3 % 4 = 0 then none
      else some (10 + (s3 / 2 ^ 20) % 300, rateOf s4)
    let q1 := 1 + (s1 / 2 ^ 24) % 350
    let q2 := from1 - 1
    let q3 := from1
    let q4 := 1 + (s4 / 2 ^ 24) % 350
    rateHistoryRow init from1 apr1 second q1 q2 q3 q4

/-- Formats one 3-due-date recalculation case for a loan WITH a due day (`recalcByDue`).
`shift` is the signed day offset from each due date (negative = early, positive = late within grace).
Rates `r2` and `r3` take effect on the 1st of due-months `from2` and `from3`, so early or late
payments crossing a month boundary test that interest uses the due date's rate rather than the
payment day's rate. -/
def dueRecalcRow (dueDay opening r1 from2 r2 from3 r3 : Nat)
    (m1 : Nat) (s1 : Int) (p1 : Nat) (c1 : Option Nat)
    (m2 : Nat) (s2 : Int) (p2 : Nat) (c2 : Option Nat)
    (m3 : Nat) (s3 : Int) (p3 : Nat) (c3 : Option Nat) : String :=
  let rateOn := fun m => if m < from2 then r1 else if m < from3 then r2 else r3
  let ps : List DuePayment := [
    ⟨m1, m1 * 30 + (s1 + 15).toNat, p1, c1⟩,
    ⟨m2, m2 * 30 + (s2 + 15).toNat, p2, c2⟩,
    ⟨m3, m3 * 30 + (s3 + 15).toNat, p3, c3⟩
  ]
  let res := recalcByDue 120000 rateOn opening none ps
  let i1 := (res[0]?.map BookedMonth.interest).getD 0
  let i2 := (res[1]?.map BookedMonth.interest).getD 0
  let i3 := (res[2]?.map BookedMonth.interest).getD 0
  let bal := endBalance opening res
  s!"{dueDay}\t{opening}\t{m1}\t{s1}\t{p1}\t{r1}\t{corrText c1}\t{m2}\t{s2}\t{p2}\t{r2}\t{corrText c2}\t{m3}\t{s3}\t{p3}\t{r3}\t{corrText c3}\t{from2}\t{from3}\t{i1}\t{i2}\t{i3}\t{bal}"

def dueDaysPool : Array Nat := #[1, 3, 5, 10, 15, 20, 28, 31]

def fixedDueRecalc : List String :=
  [
    -- $200,000 mortgage @ 6%, due day 10: Jan 10 paid early Dec 29 (-12d), Feb 10, Mar 10.
    dueRecalcRow 10 20000000 600 2 600 3 600 1 (-12) 150000 none 2 0 150000 none 3 0 150000 none,
    -- Same mortgage paid on time (identical interest and balance).
    dueRecalcRow 10 20000000 600 2 600 3 600 1 0 150000 none 2 0 150000 none 3 0 150000 none,
    -- Always early across month boundaries (due day 3, -5d each month).
    dueRecalcRow 3 1000000 1200 2 1200 3 1200 1 (-5) 50000 none 2 (-5) 50000 none 3 (-5) 50000 none,
    -- Always late within grace across month boundaries (due day 31, +4d each month).
    dueRecalcRow 31 1000000 1200 2 1200 3 1200 1 4 50000 none 2 4 50000 none 3 4 50000 none,
    -- Rate rise 6% -> 12% on month 2: early payment (-12d) for month 2 gets month 2's 12%.
    dueRecalcRow 10 1000000 600 2 1200 3 1200 1 0 50000 none 2 (-12) 50000 none 3 0 50000 none,
    -- Rate rise 6% -> 12% on month 3: late payment (+4d) for month 2 (due day 28) keeps month 2's 6%.
    dueRecalcRow 28 1000000 600 2 600 3 1200 1 0 50000 none 2 4 50000 none 3 0 50000 none,
    -- Missed month 2 across rate change (0% -> 6% -> 9%) and corrected month 1.
    dueRecalcRow 15 1620000 740 3 600 5 950 1 (-5) 62000 (some 9800) 3 2 62000 none 5 0 62000 none
  ]

def dueRecalc : List String :=
  fixedDueRecalc ++
  (randoms 89 250).map fun seed =>
    let s1 := next seed
    let s2 := next s1
    let s3 := next s2
    let s4 := next s3
    let dueDay := dueDaysPool[(s1 / 2 ^ 20) % dueDaysPool.size]!
    let opening := 500000 + (s1 / 2 ^ 24) % 50000000
    let m1 := 1 + (s2 / 2 ^ 20) % 3
    let gap2 := 1 + (s2 / 2 ^ 24) % 3
    let gap3 := 1 + (s2 / 2 ^ 28) % 3
    let m2 := m1 + gap2
    let m3 := m2 + gap3
    let r1 := rateOf s1
    let r2 := if s3 % 3 = 0 then r1 else rateOf s2
    let r3 := if s3 % 2 = 0 then r2 else rateOf s3
    let from2 := m1 + 1 + (s4 / 2 ^ 24) % gap2
    let from3 := m2 + 1 + (s4 / 2 ^ 28) % gap3
    let shift1 : Int := ((s1 / 2 ^ 28) % 16 : Nat) - 10
    let shift2 : Int := if gap2 = 1 then ((s2 / 2 ^ 30) % 16 : Nat) - 10 else ((s2 / 2 ^ 30) % 6 : Nat)
    let shift3 : Int := if gap3 = 1 then ((s3 / 2 ^ 28) % 16 : Nat) - 10 else ((s3 / 2 ^ 28) % 6 : Nat)
    let paid1 := 10000 + (s3 / 2 ^ 20) % (opening / 6 + 1)
    let paid2 := 10000 + (s4 / 2 ^ 20) % (opening / 6 + 1)
    let paid3 := 10000 + (next s4 / 2 ^ 20) % (opening / 6 + 1)
    let c1 : Option Nat := if s4 % 7 = 0 then some (500 + (s1 / 2 ^ 24) % 20000) else none
    let c2 : Option Nat := if s4 % 5 = 0 then some (500 + (s2 / 2 ^ 24) % 20000) else none
    let c3 : Option Nat := if s4 % 11 = 0 then some (500 + (s3 / 2 ^ 24) % 20000) else none
    dueRecalcRow dueDay opening r1 from2 r2 from3 r3 m1 shift1 paid1 c1 m2 shift2 paid2 c2 m3 shift3 paid3 c3

/-- Formats one confirmed-balance partial-payment promotion case (`recalcByDueConfirmed`, 7a9d33b9d):
a partial payment `pay1` before `confDay` for due month `m1`, followed by `pay2` on or after `confDay`
completing `m1` (carrying `m1`'s interest on `confOwed`), followed by `pay3` for `m2 > m1` (possibly
skipping missed months between `m1` and `m2`). `confOwed` is the confirmed balance on `confDay` (after
`pay1`). -/
def dueConfirmedRow (dueDay confOwed r1 from2 r2 m1 m2 pay1 pay2 pay3 : Nat) : String :=
  let rateOn := fun m => if m < from2 then r1 else r2
  let confDay := m1 * 30 + 10
  let p1Day := m1 * 30 + 6
  let p2Day := m1 * 30 + 14
  let p3Day := m2 * 30 + 14
  let res := recalcByDueConfirmed 120000 rateOn (confOwed + pay1) confDay m1
    [⟨m1, p1Day, pay1⟩, ⟨m1, p2Day, pay2⟩, ⟨m2, p3Day, pay3⟩]
  let i1 := (res.1[0]?.map BookedMonth.interest).getD 0
  let i2 := (res.1[1]?.map BookedMonth.interest).getD 0
  let bal := res.2
  s!"{dueDay}\t{confOwed}\t{m1}\t{m2}\t{r1}\t{from2}\t{r2}\t{pay1}\t{pay2}\t{pay3}\t{i1}\t{i2}\t{bal}"

def fixedDueConfirmed : List String :=
  [
    -- $10,000 confirmed balance @ 6%, due day 15: half paid before confirm, second half on due day, next month full.
    dueConfirmedRow 15 1000000 600 4 600 3 4 25000 25000 50000,
    -- Missed month 4 after confirmed partial in month 3, with rate rise 6% -> 9% from month 4.
    dueConfirmedRow 10 2000000 600 4 900 3 5 30000 30000 60000,
    -- Due day 31 across short month (Feb/Mar) and rate drop 12% -> 0%.
    dueConfirmedRow 31 1500000 1200 4 0 3 4 20000 40000 60000,
    -- Due day 1 (early partial before confirm falls in prior calendar month).
    dueConfirmedRow 1 1200000 740 5 850 3 5 15000 35000 50000
  ]

def dueConfirmed : List String :=
  fixedDueConfirmed ++
  (randoms 97 200).map fun seed =>
    let s1 := next seed
    let s2 := next s1
    let s3 := next s2
    let s4 := next s3
    let dueDay := dueDaysPool[(s1 / 2 ^ 20) % dueDaysPool.size]!
    let confOwed := 500000 + (s1 / 2 ^ 24) % 40000000
    let m1 := 2 + (s2 / 2 ^ 20) % 3
    let gap := 1 + (s2 / 2 ^ 24) % 3
    let m2 := m1 + gap
    let r1 := rateOf s1
    let r2 := if s3 % 3 = 0 then r1 else rateOf s2
    let from2 := m1 + 1 + (s4 / 2 ^ 24) % gap
    let minPay := 20000 + (s3 / 2 ^ 20) % (confOwed / 10 + 1)
    let pay1 := 1000 + (s4 / 2 ^ 20) % (minPay - 2000 + 1)
    let pay2 := minPay - pay1
    let pay3 := minPay
    dueConfirmedRow dueDay confOwed r1 from2 r2 m1 m2 pay1 pay2 pay3

def main (args : List String) : IO Unit := do
  write args "loan-weeks.tsv" weeks
  write args "loan-interest.tsv" booking
  write args "loan-rated-recalc.tsv" ratedRecalc
  write args "loan-rate-history.tsv" rateHistory
  write args "loan-due-recalc.tsv" dueRecalc
  write args "loan-due-confirm.tsv" dueConfirmed
