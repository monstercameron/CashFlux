/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/esttax, internal/holdings, and internal/capgains
compare their tax estimates, holding-period rules, and capital-loss limits with.
-/
import CashFlux.Tax
import CashFlux.Testing

open CashFlux CashFlux.Testing

def bit (b : Bool) : Nat := if b then 1 else 0

def formatEstimate (net days passed num last percent k sent : Nat) (known : Bool) : String :=
  let tax := Tax.year net days passed num 1000
  let safe := Tax.safe last percent
  let goal := Tax.target tax (if known then some safe else none)
  let shown : Int := if known then last else -1
  s!"{net}\t{days}\t{passed}\t{num}\t{shown}\t{percent}\t{k}\t{sent}\t{tax}\t{safe}\t{goal}\t{Tax.due goal k sent}"

/-- net, days, passed, rate as num / 1000, last year's tax or -1, percent, date, sent;
    tax, safe, target, due -/
def estimates : List String :=
  let edge := [
    formatEstimate 0 365 365 250 100000 100 4 0 true,
    formatEstimate 1000000 366 366 300 500000 110 4 250000 true,
    formatEstimate 1000000 365 1 250 200000 100 1 50000 true,
    formatEstimate 1000000 366 60 250 0 100 1 0 false,
    formatEstimate 1216438 365 74 300 0 100 1 0 false
  ]
  let random := (randoms 41 1500).map fun seed =>
    let net := next seed % 20000000
    let days := if seed % 4 = 0 then 366 else 365
    let passed := if seed % 5 = 0 then days else 1 + next (seed + 1) / 7 % (days - 1)
    let num := 1 + next (seed + 2) / 7 % 600
    let last := next (seed + 3) / 7 % 5000000
    let percent := if seed % 3 = 0 then 110 else 100
    let k := 1 + next (seed + 4) / 256 % 4
    let sent := next (seed + 5) / 7 % 3000000
    let known := seed % 7 != 0
    formatEstimate net days passed num last percent k sent known
  edge ++ random

def daysInMonth (y m : Nat) : Nat :=
  match m with
  | 2 => Tax.lastOfFebruary y
  | 4 | 6 | 9 | 11 => 30
  | _ => 31

/-- boughtYear, boughtMonth, boughtDay, soldYear, soldMonth, soldDay; heldLong (0/1) -/
def holdingPeriod : List String :=
  let edge : List (Tax.CalendarDay × Tax.CalendarDay) := [
    (⟨2025, 1, 10⟩, ⟨2026, 1, 10⟩),
    (⟨2025, 1, 10⟩, ⟨2026, 1, 11⟩),
    (⟨2023, 6, 15⟩, ⟨2024, 6, 14⟩),
    (⟨2023, 6, 15⟩, ⟨2024, 6, 15⟩),
    (⟨2023, 6, 15⟩, ⟨2024, 6, 16⟩),
    (⟨2024, 2, 29⟩, ⟨2025, 2, 28⟩),
    (⟨2024, 2, 29⟩, ⟨2025, 3, 1⟩),
    (⟨2024, 2, 29⟩, ⟨2024, 2, 29⟩),
    (⟨2024, 2, 29⟩, ⟨2028, 2, 28⟩),
    (⟨2020, 2, 29⟩, ⟨2021, 2, 28⟩),
    (⟨2020, 2, 29⟩, ⟨2021, 3, 1⟩),
    (⟨2000, 2, 29⟩, ⟨2001, 2, 28⟩),
    (⟨2000, 2, 29⟩, ⟨2001, 3, 1⟩),
    (⟨2023, 2, 28⟩, ⟨2024, 2, 28⟩),
    (⟨2023, 2, 28⟩, ⟨2024, 2, 29⟩),
    (⟨2023, 2, 28⟩, ⟨2024, 3, 1⟩),
    (⟨2024, 2, 28⟩, ⟨2025, 2, 28⟩),
    (⟨1999, 2, 28⟩, ⟨2000, 2, 29⟩),
    (⟨1999, 2, 28⟩, ⟨2000, 3, 1⟩),
    (⟨2099, 2, 28⟩, ⟨2100, 2, 28⟩),
    (⟨2099, 2, 28⟩, ⟨2100, 3, 1⟩),
    (⟨2022, 2, 28⟩, ⟨2023, 3, 1⟩),
    (⟨2024, 2, 28⟩, ⟨2025, 3, 1⟩),
    (⟨2023, 12, 31⟩, ⟨2024, 12, 31⟩),
    (⟨2023, 12, 31⟩, ⟨2025, 1, 1⟩),
    (⟨2024, 12, 31⟩, ⟨2025, 12, 31⟩),
    (⟨2024, 12, 31⟩, ⟨2026, 1, 1⟩),
    (⟨2024, 1, 1⟩, ⟨2025, 1, 1⟩),
    (⟨2024, 1, 1⟩, ⟨2025, 1, 2⟩),
    (⟨2025, 5, 15⟩, ⟨2025, 5, 15⟩),
    (⟨2025, 5, 15⟩, ⟨2025, 5, 14⟩),
    (⟨2025, 5, 15⟩, ⟨2024, 5, 15⟩)
  ]
  let random : List (Tax.CalendarDay × Tax.CalendarDay) := (randoms 61 500).map fun s =>
    let bYear := 2000 + next s % 30
    let bMonth := 1 + next (s + 1) % 12
    let bDay := 1 + next (s + 2) % (daysInMonth bYear bMonth)
    let sYear := bYear + next (s + 3) % 3
    let sMonth := if s % 3 = 0 then bMonth else 1 + next (s + 4) % 12
    let sDay := 1 + next (s + 5) % (daysInMonth sYear sMonth)
    (Tax.CalendarDay.mk bYear bMonth bDay, Tax.CalendarDay.mk sYear sMonth sDay)
  (edge ++ random).map fun (bought, sold) =>
    s!"{bought.year}\t{bought.month}\t{bought.day}\t{sold.year}\t{sold.month}\t{sold.day}\t{bit (Tax.heldLong bought sold)}"

/-- net, isUSD (0/1), separate (0/1); ok (0/1), deductible, carryforward -/
def lossCap : List String :=
  let edge : List (Int × Bool) := [
    (0, true), (1, true), (-1, true), (-149999, true), (-150000, true), (-150001, true),
    (-299999, true), (-300000, true), (-300001, true),
    (-500000, true), (-1000000, true), (-(2 ^ 63), true), (2 ^ 63 - 1, true),
    (0, false), (1, false), (-1, false), (-300000, false), (-300001, false), (-1000000, false)
  ]
  let random := (randoms 59 500).map fun s =>
    let mag : Int := (draw (next s) 40 : Nat)
    let net : Int := if s % 5 = 0 then mag else -mag
    let isUSD := s % 7 != 0
    (net, isUSD)
  [false, true].flatMap fun separate => (edge ++ random).map fun (net, isUSD) =>
    s!"{net}\t{bit isUSD}\t{bit separate}\t{bit (Tax.hasDeductibleLoss net isUSD)}\t{Tax.deductibleLoss net isUSD separate}\t{Tax.carryforwardLoss net isUSD separate}"

/-- shortBefore, longBefore, then for each of three years short, long, separate (0/1), now, shortLater, longLater.
Each year begins with what the one before it left over. -/
def lossYears : List String :=
  let edge : List (Nat × Nat × List (Int × Int × Bool)) := [
    (0, 0, [(-1000000, 0, false), (-100000, 0, false), (0, 0, false)]),
    (0, 0, [(0, -1000000, false), (0, 0, false), (0, 400000, false)]),
    (0, 0, [(-200000, -500000, false), (0, 0, true), (0, 0, false)]),
    (0, 0, [(100000, -500000, false), (-1, 1, false), (0, 0, false)]),
    (0, 0, [(-500000, 100000, false), (100000, 0, false), (0, 0, false)]),
    (300000, 1, [(0, 0, false), (0, 0, false), (0, 0, false)]),
    (150000, 150001, [(0, 0, true), (0, 0, true), (0, 0, true)])
  ]
  let random := (randoms 67 400).map fun s =>
    let amount (k size : Nat) : Int := (if (draw (next (s + k)) 8) % 3 = 0 then 1 else -1) * (draw (next (s + k + 1)) size : Nat)
    let year (k : Nat) : Int × Int × Bool :=
      if s % 4 = k then (0, 0, false) else (amount (10 * k + 1) 21, amount (10 * k + 3) 21, draw (next (s + 10 * k + 5)) 8 % 4 = 0)
    (0, 0, [year 1, year 2, year 3])
  (edge ++ random).map fun (short, long, years) =>
    let step (state : Nat × Nat × String) (year : Int × Int × Bool) :=
      let (short, long, text) := state
      let (s, l, separate) := year
      let out := Tax.settle (s - short) (l - long) (Tax.lossLimit separate)
      (out.shortLater, out.longLater, text ++ s!"\t{s}\t{l}\t{bit separate}\t{out.now}\t{out.shortLater}\t{out.longLater}")
    (years.foldl step (short, long, s!"{short}\t{long}")).2.2

def main (args : List String) : IO Unit := do
  write args "tax.tsv" estimates
  write args "holding-period.tsv" holdingPeriod
  write args "loss-cap.tsv" lossCap
  write args "loss-years.tsv" lossYears
