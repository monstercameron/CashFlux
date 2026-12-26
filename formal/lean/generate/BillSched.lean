/-
SPDX-License-Identifier: MIT

Writes the inputs and results that internal/billsched compares its payday scheduling,
income scaling, and daily balance projections with.
-/
import CashFlux.BillSched
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.BillSched

def formatDate (d : CalDate) : String :=
  s!"{d.year}-{d.month}-{d.day}"

def formatFreq : PayFreq → String
  | .weekly => "weekly"
  | .biweekly => "biweekly"
  | .semimonthly => "semimonthly"
  | .monthly => "monthly"

def freqAt (k : Nat) : PayFreq :=
  match k % 4 with
  | 0 => .weekly
  | 1 => .biweekly
  | 2 => .semimonthly
  | _ => .monthly

structure Case where
  anchor : CalDate
  freq : PayFreq
  fromD : CalDate
  horizonDays : Nat
  yearlyIncome : Nat
  startMinor : Int
  billOffset : Nat
  billAmount : Nat

def formatCase (c : Case) : String :=
  let perPay := scaleYearlyToPayday c.yearlyIncome c.freq
  let ps := paydays c.anchor c.freq c.fromD c.horizonDays
  let winInc := windowTotal ps (perPay : Int)
  let closing := projectSchedule c.startMinor ps (perPay : Int) c.billOffset (c.billAmount : Int) c.fromD c.horizonDays
  let endBal := closing.getLastD c.startMinor
  let lowBal := walkLow c.startMinor closing
  let shorts := daysShort closing
  let dateList := ",".intercalate (ps.map formatDate)
  s!"{formatDate c.anchor}\t{formatFreq c.freq}\t{formatDate c.fromD}\t{c.horizonDays}\t{c.yearlyIncome}\t{c.startMinor}\t{c.billOffset}\t{c.billAmount}\t{perPay}\t{dateList}\t{winInc}\t{endBal}\t{lowBal}\t{shorts}"

def edgeCases : List Case := [
  -- Month-end clamping across leap year 2024 (Jan 31 -> Feb 29 -> Mar 31 -> Apr 30)
  ⟨⟨2024, 1, 31⟩, .monthly, ⟨2024, 1, 1⟩, 120, 6000000, 100000, 45, 250000⟩,
  -- Month-end clamping across common year 2026 (Jan 31 -> Feb 28 -> Mar 31 -> Apr 30)
  ⟨⟨2026, 1, 31⟩, .monthly, ⟨2026, 1, 1⟩, 120, 6000000, 100000, 45, 250000⟩,
  -- Leap-day anchor Feb 29 stepping across full year into common 2025 (Feb 28) and Mar 29
  ⟨⟨2024, 2, 29⟩, .monthly, ⟨2024, 2, 1⟩, 425, 1200006, 50000, 20, 150000⟩,
  -- Century non-leap year 2100 (Feb 28)
  ⟨⟨2100, 1, 31⟩, .monthly, ⟨2100, 1, 1⟩, 90, 3600000, 0, 30, 100000⟩,
  -- 400-year leap year 2000 (Feb 29)
  ⟨⟨2000, 1, 31⟩, .monthly, ⟨2000, 1, 1⟩, 90, 3600000, 0, 30, 100000⟩,
  -- Year boundary monthly rollover (Dec -> Jan -> Feb)
  ⟨⟨2025, 12, 31⟩, .monthly, ⟨2025, 12, 15⟩, 75, 4800005, -20000, 10, 50000⟩,
  -- Anchor day 30 across Feb (28) and Apr (30)
  ⟨⟨2026, 1, 30⟩, .monthly, ⟨2026, 2, 1⟩, 89, 2400006, 75000, 27, 200000⟩,
  -- Anchor day 29 in common year Feb (28) vs leap year Feb (29)
  ⟨⟨2026, 1, 29⟩, .monthly, ⟨2026, 2, 1⟩, 27, 1200000, 10000, 10, 50000⟩,
  ⟨⟨2024, 1, 29⟩, .monthly, ⟨2024, 2, 1⟩, 28, 1200000, 10000, 10, 50000⟩,
  -- Semimonthly anchor 1st (1st + 16th)
  ⟨⟨2026, 6, 1⟩, .semimonthly, ⟨2026, 7, 1⟩, 30, 7200000, 50000, 14, 200000⟩,
  -- Semimonthly anchor 13th (13th + 28th, max before wrap)
  ⟨⟨2026, 1, 13⟩, .semimonthly, ⟨2026, 2, 1⟩, 58, 4800023, 0, 12, 180000⟩,
  -- Semimonthly anchor 14th (1st + 14th, first wrapped day)
  ⟨⟨2026, 1, 14⟩, .semimonthly, ⟨2026, 2, 1⟩, 58, 4800000, 25000, 5, 120000⟩,
  -- Semimonthly anchor 15th (2nd + 15th)
  ⟨⟨2026, 1, 15⟩, .semimonthly, ⟨2026, 7, 1⟩, 30, 5200000, 100000, 1, 150000⟩,
  -- Semimonthly anchor 20th (7th + 20th)
  ⟨⟨2026, 1, 20⟩, .semimonthly, ⟨2026, 7, 1⟩, 30, 6000000, -10000, 6, 80000⟩,
  -- Semimonthly anchor 28th (15th + 28th)
  ⟨⟨2026, 1, 28⟩, .semimonthly, ⟨2026, 2, 1⟩, 58, 3600000, 40000, 20, 90000⟩,
  -- Semimonthly anchor 29th in leap Feb (16th + 29th) vs common Feb (16th + 28th)
  ⟨⟨2024, 1, 29⟩, .semimonthly, ⟨2024, 2, 1⟩, 28, 4800000, 10000, 15, 100000⟩,
  ⟨⟨2026, 1, 29⟩, .semimonthly, ⟨2026, 2, 1⟩, 27, 4800000, 10000, 15, 100000⟩,
  -- Semimonthly anchor 31st across leap Feb (18th + 29th -> 18th + 31st)
  ⟨⟨2024, 1, 31⟩, .semimonthly, ⟨2024, 2, 1⟩, 59, 9600000, 200000, 28, 350000⟩,
  -- Semimonthly anchor 31st across common Feb (18th + 28th -> 18th + 31st)
  ⟨⟨2026, 1, 31⟩, .semimonthly, ⟨2026, 2, 1⟩, 58, 9600000, 200000, 27, 350000⟩,
  -- Weekly: anchor in past, crossing leap day Feb 29 2024
  ⟨⟨2024, 1, 5⟩, .weekly, ⟨2024, 2, 20⟩, 21, 5200000, 10000, 3, 95000⟩,
  -- Weekly: anchor in past, crossing common Feb 28 2026
  ⟨⟨2026, 1, 2⟩, .weekly, ⟨2026, 2, 20⟩, 21, 5200051, 10000, 3, 95000⟩,
  -- Weekly: anchor in future stepped back onto window
  ⟨⟨2027, 6, 18⟩, .weekly, ⟨2026, 7, 1⟩, 30, 2600000, 50000, 0, 60000⟩,
  -- Weekly: anchor equals from, short 1-day horizon
  ⟨⟨2026, 7, 1⟩, .weekly, ⟨2026, 7, 1⟩, 1, 5200000, 0, 0, 100000⟩,
  -- Weekly: horizon too short to hit next payday (0 paydays in window)
  ⟨⟨2026, 7, 1⟩, .weekly, ⟨2026, 7, 2⟩, 5, 5200000, 50000, 2, 80000⟩,
  -- Biweekly: anchor far in past onto July 2026
  ⟨⟨2026, 1, 2⟩, .biweekly, ⟨2026, 7, 1⟩, 30, 3600000, 100000, 15, 250000⟩,
  -- Biweekly: anchor in future onto leap-year window
  ⟨⟨2025, 3, 14⟩, .biweekly, ⟨2024, 2, 15⟩, 30, 5200000, 80000, 14, 150000⟩,
  -- Biweekly: 3-paycheck month
  ⟨⟨2026, 7, 3⟩, .biweekly, ⟨2026, 7, 1⟩, 30, 6500000, 0, 2, 200000⟩,
  -- Biweekly: payday lands on exact end of horizon
  ⟨⟨2026, 7, 1⟩, .biweekly, ⟨2026, 7, 2⟩, 13, 5200000, 20000, 13, 220000⟩,
  -- Biweekly: zero paydays inside 10-day window
  ⟨⟨2026, 7, 1⟩, .biweekly, ⟨2026, 7, 2⟩, 10, 5200000, 20000, 5, 30000⟩,
  -- Zero yearly income with negative starting balance
  ⟨⟨2026, 8, 1⟩, .monthly, ⟨2026, 8, 1⟩, 30, 0, -50000, 10, 25000⟩,
  -- Bill on payday: income credits before debit (no shortfall)
  ⟨⟨2026, 8, 10⟩, .biweekly, ⟨2026, 8, 1⟩, 20, 5200000, 0, 9, 200000⟩,
  -- Bill day before payday: 1 day shortfall then recovery
  ⟨⟨2026, 8, 10⟩, .biweekly, ⟨2026, 8, 1⟩, 20, 5200000, 100000, 8, 150000⟩,
  -- Monthly half-away-from-zero tie (6/12 rounds up to 1)
  ⟨⟨2026, 5, 15⟩, .monthly, ⟨2026, 5, 1⟩, 30, 6, 0, 0, 0⟩,
  -- Monthly half-away-from-zero below tie (5/12 rounds down to 0)
  ⟨⟨2026, 5, 15⟩, .monthly, ⟨2026, 5, 1⟩, 30, 5, 0, 0, 0⟩,
  -- Year-end weekly crossing Dec 31 -> Jan 1
  ⟨⟨2025, 12, 26⟩, .weekly, ⟨2025, 12, 20⟩, 25, 7800000, 30000, 12, 120000⟩,
  -- Full-year biweekly (365 days)
  ⟨⟨2026, 1, 2⟩, .biweekly, ⟨2026, 1, 1⟩, 364, 5200000, 100000, 180, 500000⟩
]

def randomCases : List Case :=
  (randoms 83 500).map fun s =>
    let s1 := next s
    let s2 := next s1
    let s3 := next s2
    let s4 := next s3
    let s5 := next s4
    let s6 := next s5
    let s7 := next s6
    let s8 := next s7
    let s9 := next s8
    let aYear := 2000 + s % 36
    let aMonth := 1 + s1 % 12
    let aDay := 1 + s2 % daysInMonth aYear aMonth
    let freq := freqAt (s3 / 16)
    let fYear := 2000 + s4 % 36
    let fMonth := 1 + s5 % 12
    let fDay := 1 + s6 % daysInMonth fYear fMonth
    let horizon := 1 + s7 % 95
    let yearly := (s8 / 256) % 25000000
    let startMag : Int := ((s9 / 256) % 500000 : Nat)
    let startMinor : Int := if s9 % 5 = 0 then -startMag else startMag
    let billOffset := (s8 / 65536) % (horizon + 1)
    let billAmount := (s9 / 65536) % 350000
    ⟨⟨aYear, aMonth, aDay⟩, freq, ⟨fYear, fMonth, fDay⟩, horizon, yearly, startMinor, billOffset, billAmount⟩

def billSchedRows : List String :=
  (edgeCases ++ randomCases).map formatCase

def main (args : List String) : IO Unit := do
  write args "bill-sched.tsv" billSchedRows
