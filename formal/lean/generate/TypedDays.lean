/-
SPDX-License-Identifier: MIT

Writes days as somebody types them, and which day each is.
Go: internal/duedate/typed_days_model_test.go.

A line: 1 for a payment that was made and 0 for something to do; the order of day and month (0 month first, 1 day
first, 2 nobody knows); today; the words; the day, or - when they are not a day; and the first day of the week, 0 for
Sunday. Days are year-month-day without zeros in front.
-/
import CashFlux.TypedDays
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.TypedDays CashFlux.CardPayment CashFlux.NetWorthChange

def dayText : Option CalDate → String
  | none => "-"
  | some c => s!"{c.year}-{c.month}-{c.day}"

def monthNames : List String :=
  ["jan", "february", "mar", "april", "may", "june", "jul", "august", "sept", "oct", "november", "dec"]

def weekdayNames : List String := ["sunday", "mon", "tuesday", "wed", "thursday", "fri", "saturday"]

def ending (d : Nat) : String :=
  if d / 10 == 1 then "th" else match d % 10 with
    | 1 => "st"
    | 2 => "nd"
    | 3 => "rd"
    | _ => "th"

inductive Words where
  | named (m d : Nat) (style : Nat)
  | dated (m d y : Nat) (style : Nat)
  | numbered (d : Nat)
  | weekday (wd : Nat)
  | nextOf (wd : Nat)
  | slash (a b : Nat)
  | slashYear (a b y : Nat)
  | after (n : Nat) (unit : Nat)

/-- The ways to say a day of a month. -/
def styled (m d style : Nat) : String :=
  let name := monthNames.getD (m - 1) ""
  match style with
  | 0 => s!"{name} {d}"
  | 1 => s!"{d} {name}"
  | 2 => s!"{name} {d}{ending d}"
  | 3 => s!"the {d}{ending d} of {name}"
  | _ => s!"{name} the {d}{ending d}"

def Words.text : Words → String
  | .named m d style => styled m d style
  | .dated m d y style => s!"{styled m d style} {y}"
  | .numbered d => s!"the {d}{ending d}"
  | .weekday wd => weekdayNames.getD wd ""
  | .nextOf wd => s!"next {weekdayNames.getD wd ""}"
  | .slash a b => s!"{a}/{b}"
  | .slashYear a b y => s!"{a}/{b}/{y}"
  | .after n unit => s!"in {n} " ++ ["days", "weeks", "months", "years"].getD unit ""

def Words.day (past : Bool) (o : Order) (start : Nat) (now : CalDate) : Words → Option CalDate
  | .named m d _ => monthDay past now m d
  | .dated m d y _ => real y m d
  | .numbered d => ordinal past now d
  | .weekday wd => some (onWeekday past now wd)
  | .nextOf wd => some (nextWeekday start now wd)
  | .slash a b => (monthAndDay o a b).bind fun (m, d) => monthDay past now m d
  | .slashYear a b y => (monthAndDay o a b).bind fun (m, d) => real (if y < 100 then 2000 + y else y) m d
  | .after n unit => some <| match unit with
    | 0 => addDays n now
    | 1 => addDays (7 * n) now
    | 2 => addMonthsClamped now n
    | _ => addMonthsClamped now (12 * (n : Int))

def orders : List Order := [.monthFirst, .dayFirst, .eitherWay]

def lineOf (start : Nat) (past : Bool) (o : Nat) (now : CalDate) (w : Words) : String :=
  "\t".intercalate [if past then "1" else "0", toString o, dayText (some now), w.text, dayText (w.day past (orders.getD o .monthFirst) start now), toString start]

def line : Bool → Nat → CalDate → Words → String := lineOf 0

/-- "Next" and each day of the week, on each day of a week, for each first day of the week that there is. -/
def nextWeek : List String :=
  [0, 1, 6].flatMap fun start => (List.range 7).flatMap fun ahead => (List.range 7).flatMap fun wd =>
    [false, true].map fun past => lineOf start past 0 (addDays ahead ⟨2026, 12, 28⟩) (.nextOf wd)

/-- The ends of months and years, and days around February 29, also in 2100, which has none. -/
def days : List CalDate :=
  [⟨2026, 12, 28⟩, ⟨2026, 1, 1⟩, ⟨2026, 1, 31⟩, ⟨2026, 3, 1⟩, ⟨2026, 3, 30⟩, ⟨2026, 4, 30⟩, ⟨2024, 2, 29⟩, ⟨2024, 3, 1⟩, ⟨2024, 2, 28⟩,
    ⟨2096, 3, 1⟩, ⟨2104, 2, 28⟩, ⟨2100, 2, 28⟩]

def chosen : List String :=
  days.flatMap fun now => [false, true].flatMap fun past =>
    ([.named 2 29 0, .named 2 30 0, .named 2 30 2, .named 6 31 3, .named 6 31 4, .named 4 15 3, .named 4 15 4, .dated 4 15 2027 3,
      .dated 2 29 2027 3, .named now.month now.day 1, .named now.month now.day 3, .numbered 29, .numbered 30, .numbered 31, .numbered now.day,
      .weekday (weekday now), .weekday ((weekday now + 1) % 7), .after 1 2, .after 1 3, .after 1 0].map (line past 0 now)) ++
    (List.range 3).flatMap fun o => [Words.slash 3 4, .slash 15 3, .slash 3 15, .slash 5 5, .slash 0 3, .slash 13 14, .slash 2 29, .slash 4 31,
      .slashYear 3 4 26, .slashYear 29 2 2028, .slashYear 2 30 2028, .slash 12 13].map (line past o now)

def drawn (r : Array Nat) : String :=
  let pick := fun (i n : Nat) => r[i]! / 2 ^ 20 % n
  let (y, m) := (1960 + pick 0 160, 1 + pick 1 12)
  let now : CalDate := ⟨y, m, 1 + pick 2 (daysInMonth y m)⟩
  let w := match pick 3 7 with
    | 0 => Words.named (1 + pick 4 12) (1 + pick 5 31) (pick 6 5)
    | 1 => .dated (1 + pick 4 12) (1 + pick 5 31) (1950 + pick 6 200) (pick 7 5)
    | 2 => .numbered (1 + pick 5 31)
    | 3 => .weekday (pick 4 7)
    | 4 => .slash (pick 4 33) (pick 5 33)
    | 5 => .slashYear (pick 4 14) (pick 5 14) (if pick 6 2 == 0 then pick 7 100 else 1990 + pick 7 100)
    | _ => .after (1 + pick 5 40) (pick 6 4)
  line (pick 8 2 == 0) (pick 9 3) now w

def main (args : List String) : IO Unit := do
  let numbers := (randoms 20261229 (500 * 10)).toArray
  write args "typed-days.tsv" (chosen ++ nextWeek ++ (List.range 500).map fun i => drawn (numbers.extract (i * 10) (i * 10 + 10)))
