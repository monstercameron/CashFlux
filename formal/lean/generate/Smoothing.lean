/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/smoothing/model_test.go compares against.
Run with `lake env lean --run generate/Smoothing.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.Smoothing
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Smoothing

def isLeapYear (y : Nat) : Bool :=
  (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

def daysInMonth (y m : Nat) : Nat :=
  match m with
  | 2 => if isLeapYear y then 29 else 28
  | 4 | 6 | 9 | 11 => 30
  | _ => 31

def datePos (cadenceMonths y m d : Nat) : Int × Int × Nat :=
  let inMonth := daysInMonth y m
  let month := y * 12 + (m - 1)
  let cycle : Int := (month / cadenceMonths : Nat)
  let step : Int := ((month % cadenceMonths) * inMonth + (d - 1) : Nat)
  let steps : Nat := cadenceMonths * inMonth
  (cycle, step, steps)

def formatBill (b : Bill) : String :=
  s!"{b.target}:{b.alreadySaved}:{b.months}"

def formatBills (l : List Bill) : String :=
  ",".intercalate (l.map formatBill)

/-- catchup rows: kind, target, alreadySaved, months, shortfall, monthly -/
def catchUpRows : List String :=
  let fixed : List (Int × Int × Int) := [
    (0, 0, 12),
    (0, 500, 6),
    (0, -100, 3),
    (-500, 0, 12),
    (1, 0, 1),
    (1, 0, 2),
    (1, 0, 12),
    (100, 0, 3),
    (100, 0, 6),
    (100, 0, 12),
    (120000, 0, 12),
    (120001, 0, 12),
    (120000, 30000, 9),
    (120000, 30001, 9),
    (120000, 120000, 3),
    (120000, 150000, 3),
    (10000, -2500, 5),
    (10000, 2500, 0),
    (10000, 2500, -4),
    (10000, 10000, 0),
    (2 ^ 63 - 1, 0, 1),
    (2 ^ 63 - 1, 0, 2),
    (2 ^ 63 - 1, 0, 3),
    (2 ^ 63 - 1, 0, 6),
    (2 ^ 63 - 1, 0, 12),
    (2 ^ 63 - 1, 1, 12),
    (2 ^ 63 - 1, 2 ^ 62, 6),
    (2 ^ 63 - 1, 2 ^ 63 - 1, 12),
    (2 ^ 63 - 1, 2 ^ 63 - 2, 12)
  ]
  let random : List (Int × Int × Int) :=
    (randoms 81 400).map fun s =>
      let bits := if s % 3 = 0 then 8 else 58
      let targetMag : Int := (draw (next s) bits : Nat)
      let target : Int := if s % 17 = 0 then -targetMag else targetMag
      let savedMag : Int := (draw (next (next s)) bits : Nat)
      let saved : Int :=
        if s % 11 = 0 then -savedMag
        else if s % 5 = 0 then target + savedMag
        else savedMag
      let monthsRaw : Int := (((next (next (next s))) / (2 ^ 20)) % 37 : Nat)
      let months : Int := if s % 13 = 0 then -(monthsRaw % 5) else monthsRaw
      (target, saved, months)
  (fixed ++ random).filterMap fun (target, saved, months) =>
    let sf := shortfall target saved
    let each := catchUp target saved months
    if fits target && fits saved && fits months && fits sf && fits each then
      some s!"catchup\t{target}\t{saved}\t{months}\t{sf}\t{each}"
    else
      none

/-- aggregate rows: kind, target:saved:months,..., totalMonthly -/
def aggregateRows : List String :=
  let fixed : List (List Bill) := [
    [],
    [⟨120000, 0, 12⟩],
    [⟨120000, 0, 12⟩, ⟨30000, 0, 3⟩, ⟨60001, 10000, 6⟩],
    [⟨50000, 50000, 3⟩, ⟨50000, 75000, 6⟩, ⟨10000, 2000, 0⟩],
    [⟨0, 0, 12⟩, ⟨-100, 0, 6⟩, ⟨1, 0, 12⟩, ⟨1, 0, 3⟩],
    [⟨2 ^ 62, 0, 2⟩, ⟨2 ^ 62, 0, 2⟩]
  ]
  let random : List (List Bill) :=
    (randoms 82 200).map fun s =>
      let count := (s / 16) % 6 + 1
      (randoms (next s) count).map fun b =>
        let bits := if b % 3 = 0 then 8 else 40
        let target : Int := (draw (next b) bits : Nat)
        let saved : Int := (draw (next (next b)) bits : Nat)
        let months : Int := (((next (next (next b))) / (2 ^ 20)) % 25 : Nat)
        Bill.mk target saved months
  (fixed ++ random).filterMap fun bills =>
    let total := totalMonthly bills
    if fits total then
      some s!"aggregate\t{formatBills bills}\t{total}"
    else
      none

/-- span rows: kind, amount, cadenceMonths, y1, m1, d1, y2, m2, d2, setAside -/
def spanRows : List String :=
  let fixed : List (Int × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    (120000, 12, 2027, 1, 1, 2027, 2, 1),
    (10001, 12, 2027, 2, 11, 2028, 2, 11),
    (10001, 12, 2027, 2, 11, 2031, 2, 11),
    (60001, 6, 2027, 1, 1, 2027, 7, 1),
    (60001, 6, 2027, 2, 15, 2027, 8, 15),
    (60001, 6, 2028, 2, 29, 2028, 8, 29),
    (30001, 3, 2027, 1, 1, 2027, 4, 1),
    (30001, 3, 2028, 2, 1, 2028, 3, 1),
    (-120001, 12, 2027, 3, 15, 2028, 3, 15),
    (0, 12, 2027, 1, 1, 2028, 1, 1),
    (2 ^ 62 + 1, 12, 2027, 11, 1, 2029, 1, 1),
    (2 ^ 62 + 1, 12, 2027, 7, 1, 2029, 1, 1),
    (-(2 ^ 62) - 2, 12, 2027, 11, 1, 2029, 1, 1),
    (2 ^ 63 - 1, 12, 2027, 11, 1, 2028, 2, 1),
    (2 ^ 63 - 1, 6, 2027, 5, 15, 2027, 11, 15),
    (2 ^ 63 - 1, 3, 2027, 2, 1, 2027, 5, 1)
  ]
  let cadences : List Nat := [3, 6, 12]
  let random : List (Int × Nat × Nat × Nat × Nat × Nat × Nat × Nat) :=
    (randoms 83 400).map fun s =>
      let bits := if s % 4 = 0 then 10 else 61
      let mag : Int := (draw (next s) bits : Nat)
      let amount : Int := if s % 7 = 0 then -mag else mag
      let cadence := cadences.getD ((s / 16) % 3) 12
      let s1 := next (next s)
      let s2 := next s1
      let y1 := 2025 + ((s1 / (2 ^ 16)) % 6)
      let m1 := ((s1 / (2 ^ 24)) % 12) + 1
      let d1 := ((s1 / (2 ^ 32)) % daysInMonth y1 m1) + 1
      let deltaMonths := (s2 / (2 ^ 16)) % 30
      let totalM := (y1 * 12 + (m1 - 1)) + deltaMonths
      let y2 := totalM / 12
      let m2 := totalM % 12 + 1
      let d2Raw := ((s2 / (2 ^ 32)) % daysInMonth y2 m2) + 1
      let d2 := if deltaMonths = 0 ∧ d2Raw ≤ d1 then d1 else d2Raw
      (amount, cadence, y1, m1, d1, y2, m2, d2)
  (fixed ++ random).filterMap fun (amount, cadence, y1, m1, d1, y2, m2, d2) =>
    let (c1, st1, den1) := datePos cadence y1 m1 d1
    let (c2, st2, den2) := datePos cadence y2 m2 d2
    let before := round (amount * st1) den1
    let after := round (amount * st2) den2
    let res := combineCycles amount (c2 - c1) before after
    if fits amount && fits res then
      some s!"span\t{amount}\t{cadence}\t{y1}\t{m1}\t{d1}\t{y2}\t{m2}\t{d2}\t{res}"
    else
      none

def main (args : List String) : IO Unit :=
  write args "smoothing.tsv" (catchUpRows ++ aggregateRows ++ spanRows)
