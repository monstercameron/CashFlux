/-
SPDX-License-Identifier: MIT

Writes days as banks write them, how they are read in both orders, and what the days of whole files show.
Go: internal/statement/bank_days_model_test.go, internal/ofx/bank_days_model_test.go.

A line is one of
  day    text, end of the statement, the day with the month first, the day with the day first, two meanings (0 or 1)
  digits text, the day
  sheet  number of a day, whether it counts from 1904, the day
  file   the days in the headings of a printed statement, those of its lines, month first, settled, asked, the days of
         the lines in both orders (the month first, then the day first). Lists have spaces.
A day is year-month-day without zeros in front, or - for none.
-/
import CashFlux.BankDays
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BankDays CashFlux.CardPayment

def dayText : Option CalDate → String
  | none => "-"
  | some c => s!"{c.year}-{c.month}-{c.day}"

def two (n : Nat) : String := if n < 10 then s!"0{n}" else toString n

/-- `padded` writes 3 as 03. A year of two digits always has both. -/
def text (padded slash : Bool) (w : Written) : String :=
  let sign := if w.dots then "." else if slash then "/" else "-"
  let number := fun n => if padded then two n else toString n
  let year := fun n => if w.fullYear then toString n else two n
  let last := match w.third with
    | none => ""
    | some t => sign ++ if w.yearFirst then number t else year t
  (if w.yearFirst then toString w.first else number w.first) ++ sign ++ number w.second ++ last

def bit (b : Bool) : String := if b then "1" else "0"

def tabs (l : List String) : String := "\t".intercalate l

def dayLine (padded slash : Bool) (last : Option CalDate) (w : Written) : String :=
  tabs ["day", text padded slash w, dayText last, dayText (read true last w), dayText (read false last w), bit (ambiguous (fun _ => last) w)]

def fileLine (heads ws : List Written) : String :=
  let last := ends (heads ++ ws)
  let o := order last (shownBy heads) ws
  let texts := fun l : List Written => " ".intercalate (l.map fun w => text true (!w.yearFirst) w)
  let days := fun mf => " ".intercalate (ws.map fun w => dayText (read mf (last mf) w))
  tabs ["file", texts heads, texts ws, bit o.monthFirst, bit o.settled, bit o.asks, days true, days false]

/-- A day without its year. -/
def short (a b : Nat) : Written := ⟨a, b, none, false, false, false⟩

/-- A day with all of its year. -/
def full (a b year : Nat) : Written := ⟨a, b, some year, false, true, false⟩

def ends : List (Option CalDate) :=
  [none, some ⟨2026, 12, 31⟩, some ⟨2026, 1, 12⟩, some ⟨2024, 2, 29⟩, some ⟨2024, 2, 28⟩, some ⟨2103, 3, 1⟩, some ⟨2104, 2, 28⟩, some ⟨1959, 1, 1⟩]

def chosenDays : List String :=
  (ends.flatMap fun last => [short 2 29, short 29 2, short 12 31, short 31 12, short 1 12, short 12 1, short 4 4, short 0 3, short 13 13].map
    (dayLine true true last)) ++
  ([full 2 29 2026, full 29 2 2028, full 2 29 2100, full 31 4 2026, full 12 31 1949, full 1 1 1950, full 12 31 2150, full 1 1 2151,
    full 3 0 2026, full 0 3 2026, full 12 13 2026, full 13 12 2026].map (dayLine true true none)) ++
  -- A year in front, one of two digits, dots without a year.
  ([⟨2026, 3, some 4, true, false, false⟩, ⟨2026, 13, some 4, true, false, false⟩, ⟨2026, 3, some 4, true, false, true⟩,
    ⟨3, 4, some 26, false, false, false⟩, ⟨3, 4, some 0, false, false, false⟩, ⟨3, 4, some 26, false, false, true⟩,
    ⟨3, 4, some 2026, false, true, true⟩, ⟨3, 4, none, false, false, true⟩].map (dayLine false false (some ⟨2026, 12, 31⟩)))

def chosenFiles : List String :=
  let iso := fun (y m d : Nat) => (⟨y, m, some d, true, false, false⟩ : Written)
  let d := [iso 2026 12 31]
  [ -- The period with the day first, with the month first, and one that can be both.
    fileLine [full 1 12 2026, full 31 12 2026] [short 5 12, short 14 12, short 28 12],
    fileLine [full 1 2 2026, full 28 2 2026] [short 5 2, short 14 2, short 28 2],
    fileLine [full 31 12 2026] [short 5 12, short 6 12],
    fileLine [full 12 1 2026, full 12 31 2026] [short 12 5, short 12 14],
    fileLine [full 1 12 2026, full 10 12 2026] [short 5 12, short 6 12],
    fileLine [full 15 12 2026, full 14 1 2027] [short 28 12, short 5 1],
    -- Headings that contradict each other, and lines that contradict them.
    fileLine [full 31 12 2026, full 12 31 2026] [short 5 12],
    fileLine [full 31 12 2026] [full 12 13 2026, full 2 3 2026],
    fileLine [] [full 2 3 2026, full 4 5 2026],
    fileLine [] [full 2 3 2026, full 13 5 2026],
    fileLine [] [full 2 3 2026, full 5 13 2026],
    fileLine [] [full 2 3 2026, full 5 13 2026, full 13 5 2026],
    fileLine [] [full 2 3 2026, full 5 13 2026, full 13 5 2026, full 14 5 2026],
    fileLine [] [full 4 4 2026, full 5 5 2026],
    fileLine [] [full 31 31 2026, full 2 3 2026],
    fileLine [] [⟨2, 3, some 2026, false, true, true⟩, ⟨2026, 2, some 3, true, false, false⟩],
    fileLine d [short 2 3, short 2 30],
    fileLine d [short 2 3, short 30 3],
    fileLine [] [short 2 3, short 30 3] ]

/-- Numbers from 0 to 33, more often those that can be a month. -/
def part (n : Nat) : Nat := if n % 3 == 0 then n / 3 % 34 else 1 + n / 3 % 12

def drawnWritten (a b c kind : Nat) : Written :=
  match kind % 6 with
  | 0 => short (part a) (part b)
  | 1 => ⟨part a, part b, some (c % 100), false, false, kind / 6 % 2 == 0⟩
  | 2 => ⟨1945 + c % 210, part a, some (part b), true, false, false⟩
  | _ => ⟨part a, part b, some (1945 + c % 210), false, true, kind / 6 % 3 == 0⟩

/-- The headings of a drawn file: none, one day, or two. -/
def drawnHeads (a b c kind : Nat) : List Written :=
  let day := fun a b => if kind / 10 % 3 == 0 then (⟨2000 + c % 40, part a, some (part b), true, false, false⟩ : Written)
    else full (part a) (part b) (2000 + c % 40)
  match kind % 4 with
  | 0 => []
  | 1 => [day a b]
  | _ => [day a b, day (a / 7) (b / 7)]

def drawnEnd (n : Nat) : Option CalDate := if n % 4 == 0 then none else day (1959 + n / 4 % 190) (1 + n / 1000 % 12) (1 + n / 20000 % 28)

def main (args : List String) : IO Unit := do
  let r := ((randoms 281226 6000).map (· / 2 ^ 20)).toArray
  let days := (List.range 700).map fun i =>
    let at' := fun k => r[i * 5 + k]!
    dayLine (at' 3 / 100 % 2 == 0) (at' 3 / 200 % 2 == 0) (drawnEnd (at' 4)) (drawnWritten (at' 0) (at' 1) (at' 2) (at' 3))
  let files := (List.range 200).map fun i =>
    let at' := fun k => r[3500 + i * 12 + k]!
    let sameKind := at' 0 % 3
    fileLine (drawnHeads (at' 9) (at' 10) (at' 11) (at' 0 / 7)) <| (List.range (1 + at' 0 % 3)).map fun k =>
      let (a, b) := (part (at' (1 + 3 * k)), part (at' (2 + 3 * k)))
      if sameKind != 2 then short a b else drawnWritten (at' (1 + 3 * k)) (at' (2 + 3 * k)) (at' (3 + 3 * k)) (at' (3 + 3 * k) / 1000)
  let digits := ([20260803, 20260230, 20240229, 19491231, 19500101, 21501231, 21510101, 20261301, 20260100] ++
    (List.range 60).map fun i => (1950 + r[i]! % 200) * 10000 + (r[i + 60]! % 14) * 100 + r[i + 120]! % 33).map fun n =>
      tabs ["digits", toString n, dayText (compact n)]
  let sheets := ([20000, 20001, 79999, 80000, 18538, 18539, 78537, 78538, 46022, 46023, 36584, 36585, 73109, 73110] ++
    (List.range 60).map fun i => 18000 + r[i + 200]! % 64000).flatMap fun n =>
      [false, true].map fun b => tabs ["sheet", toString n, bit b, dayText (serial b n)]
  write args "bank-days.tsv" (chosenDays ++ days ++ digits ++ sheets ++ chosenFiles ++ files)
