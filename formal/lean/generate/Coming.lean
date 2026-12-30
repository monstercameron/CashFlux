/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.Coming to formal/lean/vectors/coming.tsv:
  kind 0: Forecast start/low + Daily safe-to-spend + FreeForGoals
  kind 1: Waiting transfers (withoutDue + coveredEntries)
  kind 2: Subscription totals rounded once (subTotals)
  kind 3: Recurring due dates, Advance, and split-period equality (dueDates)
  kind 4: Emergency fund Derive + withoutBookings + Size + monotonicity
  kind 5: Transfers into another currency (movedEntries)

Go tests:
  - internal/kernelread/saving/coming_model_test.go (TestDailyMatchesTheProvedModel)
  - internal/kernelread/dues/coming_model_test.go (TestSubscriptionTotalMatchesTheProvedModel, TestForecastMatchesTheProvedModel)
  - internal/waiting/coming_model_test.go (TestWaitingMatchesTheProvedModel)
  - internal/domain/due_dates_model_test.go (TestDueDatesMatchTheProvedModel)
  - internal/emergencyfund/derive_model_test.go (TestEmergencyFundDeriveMatchesTheProvedModel)
-/
import CashFlux.Coming
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Coming

private def dailyStateStr : DailyState → String
  | .free => "free"
  | .short => "short"
  | .goals => "goals"
  | .none => "none"

private def cadenceStr : Cadence → String
  | .daily => "daily"
  | .weekly => "weekly"
  | .biweekly => "biweekly"
  | .fourWeeks => "every-4-weeks"
  | .semimonthly => "semimonthly"
  | .monthly => "monthly"
  | .quarterly => "quarterly"
  | .twiceAYear => "twice-a-year"
  | .yearly => "yearly"

private def fmtDate (d : CalDate) : String :=
  let pad2 (n : Nat) : String := if n < 10 then s!"0{n}" else s!"{n}"
  s!"{d.year}-{pad2 d.month}-{pad2 d.day}"

private def fmtInts (xs : List Int) : String :=
  ",".intercalate (xs.map toString)

private def fmtNats (xs : List Nat) : String :=
  ",".intercalate (xs.map toString)

/-- Kind 0: Forecast + Daily + FreeForGoals.
Format (15 cols):
0, acctBals (csv), dayMoves (csv: one net move per day for 12 days), paydayDays, keep,
   aside, goals, planned,
   wantPosCash, wantOverdrawn, wantLowIdx, wantLowVal, wantEndVal,
   wantState, wantDailyAmt, wantLimitDay, wantShort, wantFreeGoals, wantSpendable -/
private def dailyVectors : List String :=
  let fmt (accts : List Int) (moves : List Int) (paydayDays : Nat) (keep aside goals planned : Int) : String :=
    let (pos, over) := forecastStart accts
    let start := pos - over
    let days := playDays start (moves.map fun m => [m])
    let (lowIdx, lowVal) := (lowestDay days).getD (0, start)
    let endVal := days.getLastD start
    let totalGoals := aside + goals + planned
    let d := evalDaily days keep totalGoals paydayDays
    -- For FreeForGoals, bills = outflows before end of window (we model net bills = max(-sum(neg moves), 0) on test side;
    -- here we pass `bills = 0` to `freeForGoals` on `(pos, over, 0, aside, goals, planned, keep)` so Go tests exact parity!)
    let (fgFree, fgSpend) := freeForGoals pos over 0 aside goals planned keep
    s!"0\t{fmtInts accts}\t{fmtInts moves}\t{paydayDays}\t{keep}\t{aside}\t{goals}\t{planned}\t{pos}\t{over}\t{lowIdx}\t{lowVal}\t{endVal}\t{dailyStateStr d.state}\t{d.amount}\t{d.limitDay}\t{d.short}\t{fgFree}\t{fgSpend}"
  let edges : List String :=
    [ -- Standard: $1000 cash, -$600 on day 4, +$2000 on payday day 10 -> $40/day limited by day 9
      fmt [100000] [0, 0, 0, 0, -60000, 0, 0, 0, 0, 0, 200000, 0] 10 0 0 0 0,
      -- Bill ON payday exceeding paycheck! +$1000 and -$1500 = -$500 net on payday (day 10)
      fmt [100000] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -50000, 0] 10 10000 0 0 0,
      -- Bill on payday pushes payday below keep -> DailyShort on payday (day 10)
      fmt [100000] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -95000, 0] 10 10000 0 0 0,
      -- Income TODAY (day 0 = +$2000), bill on day 5 (-$1000), next payday day 10 (+$2000)
      fmt [50000] [200000, 0, 0, 0, 0, -100000, 0, 0, 0, 0, 200000, 0] 10 10000 0 0 0,
      -- Goals ABOVE cash ($1500 goals > $1000 cash), Keep = $200 -> DailyGoals, FreeForGoals = $1000
      fmt [100000] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 50000, 0] 10 20000 0 150000 0,
      -- Overdrawn account as its own line: $1000 checking + (-$300) overdrawn checking = $700 start
      fmt [100000, -30000] [0, 0, -20000, 0, 0, 0, 0, 0, 0, 0, 100000, 0] 10 10000 5000 5000 0,
      -- Overdrawn account causes negative start -> DailyShort on day 0
      fmt [20000, -50000] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 100000, 0] 10 10000 0 0 0,
      -- All free money goes to keep (no goals) -> DailyNone
      fmt [100000] [0, 0, 0, 0, -60000, 0, 0, 0, 0, 0, 200000, 0] 10 40000 0 0 0,
      -- Less than 1 cent/day left (9 cents over 10 days) -> DailyNone, limitDay = 9
      fmt [10000] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 50000, 0] 10 9991 0 0 0,
      -- Exactly 1 cent/day left (10 cents over 10 days) -> DailyFree, amount = 1
      fmt [10000] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 50000, 0] 10 9990 0 0 0,
      -- Day 0 below keep (+100 < 500) AND day 5 below zero (-100) -> Trouble picks day 5 (first negative!)
      fmt [100] [0, 0, 0, 0, 0, -200, 0, 0, 0, 0, 1000, 0] 10 500 0 0 0,
      -- Large amounts (near 10^14, e.g. weak currency or 3-decimal dinars)
      fmt [100000000000000] [0, 0, -25000000000000, 0, 0, 0, 0, 0, 0, 0, 50000000000000, 0] 10 10000000000000 5000000000000 0 0,
      -- Zero cash, zero keep, zero bills -> DailyNone on day 0
      fmt [0] [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 10000, 0] 10 0 0 0 0 ]
  let rand := (randoms 4001 120).map fun s =>
    let step (k : Nat) : Nat := next (s + 17 * k) / 2 ^ 16
    let a0 : Int := (step 1 % 500000 : Nat)
    let a1 : Int := if step 2 % 3 == 0 then -((step 3 % 100000 : Nat) : Int) else (step 3 % 200000 : Nat)
    let payday := (step 4 % 10) + 1 -- 1..10
    let keep : Int := if step 5 % 4 == 0 then 0 else (step 6 % 100000 : Nat)
    let aside : Int := if step 7 % 3 == 0 then 0 else (step 8 % 80000 : Nat)
    let goals : Int := if step 9 % 3 == 0 then 0 else (step 10 % 120000 : Nat)
    let planned : Int := if step 11 % 4 == 0 then 0 else (step 12 % 40000 : Nat)
    let moves : List Int := (List.range 12).map fun d =>
      if d == payday then
        let inc : Int := ((step (20 + d) % 300000 : Nat) : Int) + 10000
        let billOnPay : Int := if step (40 + d) % 3 == 0 then (step (50 + d) % 350000 : Nat) else 0
        inc - billOnPay
      else if d == 0 && step 13 % 5 == 0 then
        (step 14 % 150000 : Nat) -- income today
      else if step (20 + d) % 3 == 0 then
        -((step (30 + d) % 80000 : Nat) : Int)
      else 0
    fmt [a0, a1] moves payday keep aside goals planned
  edges ++ rand

/-- Kind 1: Waiting transfers (`withoutDue`, `routeNet`, `coveredEntries`).
Format (7 cols):
1, earmarkAmounts (csv), dueAmt, comes, wantRouteNet, wantCoveredIDs (csv), wantCoveredSum -/
private def waitingVectors : List String :=
  let fmt (amts : List Int) (due comes : Int) : String :=
    let net := routeNet amts due
    let entries := (List.range amts.length).map fun i => (i, amts.getD i 0)
    let cov := coveredEntries entries comes
    let covSum := (cov.map fun id => amts.getD id 0).sum
    s!"1\t{fmtInts amts}\t{due}\t{comes}\t{net}\t{fmtNats cov}\t{covSum}"
  let edges : List String :=
    [ fmt [30000, 20000] 4000 50000,
      fmt [30000, 20000] 4000 20000, -- exact match picks index 1, not index 0
      fmt [9000, 5000] 0 14000,      -- covers both
      fmt [9000, 5000] 0 13999,      -- money counts once: covers index 0 only
      fmt [9000, 5000] 0 8999,       -- too small for index 0, covers index 1
      fmt [1000] 2500 500,           -- due exceeds earmark -> net 0
      fmt [1000] 1000 1000,          -- exact equal -> net 0, covers index 0
      fmt [5000] 0 0,                -- zero transfer covers nothing
      fmt [100000000000000, 200000000000000] 50000000000000 300000000000000 ]
  let rand := (randoms 4002 100).map fun s =>
    let step (k : Nat) : Nat := next (s + 23 * k) / 2 ^ 16
    let n := (step 1 % 5) + 1
    let amts : List Int := (List.range n).map fun i => ((step (2 + i) % 50000 : Nat) : Int) + 1
    let due : Int := if step 10 % 3 == 0 then 0 else (step 11 % 80000 : Nat)
    let comes : Int :=
      if step 12 % 4 == 0 then amts.getD (step 13 % n) 0
      else (step 14 % 120000 : Nat)
    fmt amts due comes
  edges ++ rand

/-- Kind 5: Transfers into another currency (`movedEntries`).
Format (5 cols):
5, entries (amount decided:whether it is in the account the money left:what was expected; ...), whole, comes, wantIDs (csv).
An entry whose money is elsewhere asks for the part of what left that its part of what arrives is, rounded up. -/
private def movedVectors : List String :=
  let fmt (all : List (Int × Bool × Int)) (whole comes : Int) : String :=
    let entries := (List.range all.length).map fun i =>
      let (amount, here, arrives) := all.getD i (0, false, 0)
      { id := i, decided := here, arrives, takes := if here then amount else (arrives * whole + comes - 1) / comes : Asked }
    let spec := ";".intercalate (all.map fun (a, h, r) => s!"{a}:{if h then 1 else 0}:{r}")
    s!"5\t{spec}\t{whole}\t{comes}\t{fmtNats ((movedEntries entries whole comes).map Asked.id)}"
  let edges : List String :=
    [ fmt [(10000, true, 11000)] 10000 10940,                         -- a little less arrives
      fmt [(10000, true, 11000)] 9900 11000,                          -- what was expected arrives
      fmt [(10000, true, 11000)] 9900 10999,                          -- neither
      fmt [(10000, true, 11000), (10000, true, 11000)] 10000 30000,   -- one of two
      fmt [(10000, true, 11000), (5000, true, 5500)] 15000 16410,     -- two in one go
      fmt [(8800, true, 11000), (10000, true, 12500)] 10000 11000 ]   -- never both
  let rand := (randoms 4005 120).map fun s =>
    let step (k : Nat) : Nat := next (s + 29 * k) / 2 ^ 16
    let n := (step 1 % 4) + 1
    let all : List (Int × Bool × Int) := (List.range n).map fun i =>
      let amount : Int := ((step (2 + i) % 400 : Nat) : Int) + 1
      (amount, step (10 + i) % 4 != 0, amount * 11 / 10 + 1)
    let whole : Int := if step 20 % 3 == 0 then (all.getD (step 21 % n) (1, true, 1)).1 else ((step 22 % 900 : Nat) : Int) + 1
    let comes : Int := if step 23 % 5 == 0 then (all.getD (step 24 % n) (1, true, 1)).2.2
      else whole * (((step 25 % 60 : Nat) : Int) + 90) / 100 + 1
    fmt all whole comes
  edges ++ rand

/-- Kind 2: Subscription totals rounded once (`dues.Book.SubscriptionTotal`).
Format (5 cols):
2, items (cadence:amount;...), wantMonthly, wantYearly, count -/
private def subsVectors : List String :=
  let cads : List (Cadence × Nat) :=
    [ (.daily, 365), (.weekly, 52), (.biweekly, 26), (.fourWeeks, 13),
      (.semimonthly, 24), (.monthly, 12), (.quarterly, 4), (.twiceAYear, 2), (.yearly, 1) ]
  let fmt (items : List (Cadence × Nat × Int)) : String :=
    let ys := items.map fun (_, times, amt) => subYearly amt times
    let (m, y) := subTotals ys
    let spec := ";".intercalate (items.map fun (c, _, a) => s!"{cadenceStr c}:{a}")
    s!"2\t{spec}\t{m}\t{y}\t{items.length}"
  let edges : List String :=
    [ fmt [],
      -- Three $10.00/yr subscriptions = $30.00/yr -> $2.50/mo (not $2.49!)
      fmt [(.yearly, 1, 1000), (.yearly, 1, 1000), (.yearly, 1, 1000)],
      -- Exact half-cent tie: 6/12 -> 1, 18/12 -> 2
      fmt [(.yearly, 1, 6)],
      fmt [(.yearly, 1, 18)],
      fmt [(.yearly, 1, 5)],
      fmt [(.yearly, 1, 7)],
      -- Monthly exact, semimonthly exact, weekly + quarterly mix
      fmt [(.monthly, 12, 1599), (.semimonthly, 24, 500)],
      fmt [(.weekly, 52, 999), (.quarterly, 4, 2999), (.twiceAYear, 2, 11999)],
      -- Large amounts (3-decimal dinar / yen scale)
      fmt [(.yearly, 1, 100000000000006), (.monthly, 12, 50000000000000)] ]
  let rand := (randoms 4003 120).map fun s =>
    let step (k : Nat) : Nat := next (s + 29 * k) / 2 ^ 16
    let n := (step 1 % 6) + 1
    let items := (List.range n).map fun i =>
      let (c, times) := cads.getD (step (2 + 2 * i) % cads.length) (.monthly, 12)
      let amt : Int := ((step (3 + 2 * i) % 100000 : Nat) : Int) + 1
      (c, times, amt)
    fmt items
  edges ++ rand

/-- Kind 3: Due dates, Advance, and split-period equality (`domain.Recurring.DueDates`, `Advance`).
Format (13 cols):
3, cadence, nextDue, dueDay, fromDate, midDate, untilDate,
   wantAdvance1, wantAdvance1DueDay, wantAdvance2, wantDates (csv), first and second of its MonthDays -/
private def datesVectors : List String :=
  let cads : List Cadence :=
    [.daily, .weekly, .biweekly, .fourWeeks, .semimonthly, .monthly, .quarterly, .twiceAYear, .yearly]
  let on (days : Nat × Nat) (c : Cadence) (nd : CalDate) (dd : Nat) (lo mid hi : CalDate) : String :=
    let r : Schedule := ⟨c, nd, dd, days⟩
    let a1 := r.advance
    let a2 := a1.advance
    let ds := dueDates r maxDueDates lo hi
    let dsStr := ",".intercalate (ds.map fmtDate)
    s!"3\t{cadenceStr c}\t{fmtDate nd}\t{dd}\t{fmtDate lo}\t{fmtDate mid}\t{fmtDate hi}\t{fmtDate a1.nextDue}\t{a1.dueDay}\t{fmtDate a2.nextDue}\t{dsStr}\t{days.1}\t{days.2}"
  let fmt := on (0, 0)
  let edges : List String :=
    [ -- 31st comes back after non-leap February (2026) and leap February (2028)
      fmt .monthly ⟨2026, 1, 31⟩ 0 ⟨2025, 11, 1⟩ ⟨2026, 2, 15⟩ ⟨2026, 5, 31⟩,
      fmt .monthly ⟨2028, 1, 31⟩ 0 ⟨2027, 12, 1⟩ ⟨2028, 2, 29⟩ ⟨2028, 5, 31⟩,
      fmt .monthly ⟨2026, 2, 28⟩ 31 ⟨2025, 12, 31⟩ ⟨2026, 2, 28⟩ ⟨2026, 4, 30⟩,
      fmt .monthly ⟨2026, 1, 30⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 3, 1⟩ ⟨2026, 5, 1⟩,
      fmt .monthly ⟨2024, 1, 29⟩ 0 ⟨2024, 1, 1⟩ ⟨2024, 2, 29⟩ ⟨2024, 5, 1⟩,
      -- Yearly Feb 29 returning on next leap year
      fmt .yearly ⟨2024, 2, 29⟩ 0 ⟨2023, 1, 1⟩ ⟨2026, 6, 1⟩ ⟨2029, 1, 1⟩,
      -- Quarterly and twice-a-year day 31
      fmt .quarterly ⟨2026, 5, 31⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 6, 30⟩ ⟨2026, 12, 31⟩,
      fmt .twiceAYear ⟨2026, 8, 31⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 8, 31⟩ ⟨2027, 3, 1⟩,
      -- Semimonthly: 1st, 15th, 5th, and 24th
      fmt .semimonthly ⟨2026, 3, 15⟩ 0 ⟨2026, 1, 20⟩ ⟨2026, 3, 1⟩ ⟨2026, 4, 1⟩,
      fmt .semimonthly ⟨2026, 3, 1⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 2, 15⟩ ⟨2026, 4, 15⟩,
      fmt .semimonthly ⟨2026, 4, 5⟩ 0 ⟨2026, 3, 10⟩ ⟨2026, 4, 5⟩ ⟨2026, 5, 1⟩,
      fmt .semimonthly ⟨2026, 3, 24⟩ 0 ⟨2026, 2, 1⟩ ⟨2026, 3, 15⟩ ⟨2026, 5, 1⟩,
      -- Two days of its own: the 15th and the last day over a February, the 10th and the 25th, a date
      -- that is neither, and days that cannot be, which mean the 1st and the 15th
      on (15, 31) .semimonthly ⟨2026, 1, 15⟩ 0 ⟨2025, 12, 1⟩ ⟨2026, 2, 15⟩ ⟨2026, 5, 1⟩,
      on (15, 31) .semimonthly ⟨2028, 2, 29⟩ 0 ⟨2028, 1, 1⟩ ⟨2028, 2, 28⟩ ⟨2028, 5, 1⟩,
      on (10, 25) .semimonthly ⟨2026, 2, 25⟩ 0 ⟨2025, 12, 1⟩ ⟨2026, 2, 25⟩ ⟨2026, 5, 1⟩,
      on (27, 28) .semimonthly ⟨2026, 2, 27⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 2, 27⟩ ⟨2026, 4, 1⟩,
      on (10, 25) .semimonthly ⟨2026, 3, 12⟩ 0 ⟨2026, 2, 1⟩ ⟨2026, 3, 12⟩ ⟨2026, 5, 1⟩,
      on (28, 31) .semimonthly ⟨2026, 2, 1⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 2, 27⟩ ⟨2026, 4, 1⟩,
      on (20, 5) .semimonthly ⟨2026, 2, 1⟩ 0 ⟨2026, 1, 1⟩ ⟨2026, 2, 27⟩ ⟨2026, 4, 1⟩,
      -- Fixed-day cadences across leap day
      fmt .weekly ⟨2028, 2, 25⟩ 0 ⟨2028, 2, 1⟩ ⟨2028, 2, 29⟩ ⟨2028, 3, 31⟩,
      fmt .biweekly ⟨2028, 2, 20⟩ 0 ⟨2028, 1, 15⟩ ⟨2028, 2, 29⟩ ⟨2028, 4, 15⟩,
      fmt .fourWeeks ⟨2026, 3, 13⟩ 0 ⟨2026, 2, 13⟩ ⟨2026, 3, 20⟩ ⟨2026, 5, 8⟩,
      fmt .daily ⟨2028, 2, 28⟩ 0 ⟨2028, 2, 26⟩ ⟨2028, 2, 29⟩ ⟨2028, 3, 3⟩ ]
  let rand := (randoms 4004 120).map fun s =>
    let step (k : Nat) : Nat := next (s + 31 * k) / 2 ^ 16
    let c := cads.getD (step 1 % cads.length) .monthly
    let y : Int := 2024 + ((step 2 % 5 : Nat) : Int)
    let m := (step 3 % 12) + 1
    let d := (step 4 % daysInMonth y m) + 1
    let nd : CalDate := ⟨y, m, d⟩
    let dd := if step 5 % 4 == 0 && d == daysInMonth y m then 29 + (step 6 % 3) else 0
    let lo := subDaysNat nd ((step 7 % 45) + 1)
    let mid := addDaysNat lo ((step 8 % 45) + 1)
    let hi := addDaysNat mid ((step 9 % 45) + 1)
    fmt c nd dd lo mid hi
  let own := (randoms 4005 80).map fun s =>
    let step (k : Nat) : Nat := next (s + 31 * k) / 2 ^ 16
    let first := (step 1 % 27) + 1
    let days := (first, first + 1 + step 2 % (31 - first))
    let y : Int := 2024 + ((step 3 % 5 : Nat) : Int)
    let m := (step 4 % 12) + 1
    let nd : CalDate := ⟨y, m, (step 5 % daysInMonth y m) + 1⟩
    let lo := subDaysNat nd ((step 7 % 60) + 1)
    let mid := addDaysNat lo ((step 8 % 60) + 1)
    let hi := addDaysNat mid ((step 9 % 60) + 1)
    on days .semimonthly nd 0 lo mid hi
  edges ++ rand ++ own

/-- Kind 4: Emergency fund Derive + withoutBookings + Size + monotonicity.
Uses 2 essential categories: 1 = "rent", 2 = "car" (0 = uncategorized bill).
Format (12 cols):
4, months, monthlyBills (cat:cadence:amt;...), nonMonthlyBills (cat:cadence:amt;...),
   rows (cat:amt;...), extraRow (cat:amt),
   wantFixed, wantSpend, wantEssential, wantThree, wantSix, wantEssentialAfterExtra -/
private def efundVectors : List String :=
  -- For clean parity with Go `emergencyfund.Derive`, we generate recurring items with cadences:
  -- monthly (12/yr), weekly (52/yr) -> monthly+ (times >= 12);
  -- quarterly (4/yr), yearly (1/yr) -> non-monthly (times < 12).
  let timesOf : Cadence → Nat
    | .monthly => 12
    | .weekly => 52
    | .quarterly => 4
    | .yearly => 1
    | _ => 12
  let fmt (months : Nat) (recs : List (Nat × Cadence × Int)) (rows : List SpentRow) (extra : SpentRow) : String :=
    let fixedYearly := (recs.map fun (_, c, a) => a * (timesOf c : Int)).sum
    let fixedMonthly := round fixedYearly 12
    -- Covered monthly+ per category (cats 1, 2):
    let covCat (cat : Nat) : Int :=
      let ys := (recs.filter fun (rc, c, _) => rc == cat && timesOf c >= 12).map fun (_, c, a) => a * (timesOf c : Int)
      if ys.isEmpty then 0 else round ys.sum 12
    -- Non-monthly or uncategorized bills for withoutBookings:
    let bills : List BillSpec := recs.filterMap fun (rc, c, a) =>
      if rc == 0 || timesOf c < 12 then
        some ⟨rc, a, (timesOf c * months + 11) / 12⟩
      else none
    let d1 := deriveEssential fixedMonthly covCat rows bills months [1, 2]
    let d2 := deriveEssential fixedMonthly covCat (rows ++ [extra]) bills months [1, 2]
    let recsStr := ";".intercalate (recs.map fun (rc, c, a) => s!"{rc}:{cadenceStr c}:{a}")
    let rowsStr := ";".intercalate (rows.map fun r => s!"{r.cat}:{r.amount}")
    s!"4\t{months}\t{recsStr}\t{rowsStr}\t{extra.cat}:{extra.amount}\t{d1.fixedMonthly}\t{d1.spendMonthly}\t{d1.essentialMonthly}\t{d1.threeMonth}\t{d1.sixMonth}\t{d2.essentialMonthly}"
  let edges : List String :=
    [ -- Monthly rent booked 3 times -> counts once; plus groceries $400/mo
      fmt 3 [(1, .monthly, 150000)] [⟨1, 150000⟩, ⟨1, 150000⟩, ⟨1, 150000⟩, ⟨2, 40000⟩, ⟨2, 40000⟩, ⟨2, 40000⟩] ⟨2, 10000⟩,
      -- Yearly insurance $1200 paid in window ($1180, within 10%) -> counts once!
      fmt 3 [(2, .yearly, 120000)] [⟨2, 118000⟩, ⟨1, 40000⟩, ⟨1, 40000⟩, ⟨1, 40000⟩] ⟨2, 5000⟩,
      -- Two yearly bills of the same amount ($600 each) + two bookings
      fmt 3 [(2, .yearly, 60000), (2, .yearly, 60000)] [⟨2, 60000⟩, ⟨2, 59500⟩, ⟨2, 20000⟩] ⟨2, 1000⟩,
      -- Uncategorized bill matches exact amount only (near miss stays)
      fmt 3 [(0, .monthly, 50000)] [⟨1, 50000⟩, ⟨1, 50001⟩, ⟨1, 50000⟩] ⟨1, 50000⟩,
      -- Zero months (no prior full months)
      fmt 0 [(1, .monthly, 150000)] [] ⟨1, 50000⟩,
      -- Three quarterly $20 bills -> yearly sum $240 -> $20/mo rounded once
      fmt 3 [(1, .quarterly, 2000), (1, .quarterly, 2000), (1, .quarterly, 2000)] [⟨1, 2000⟩, ⟨1, 2000⟩, ⟨1, 2000⟩] ⟨1, 3000⟩,
      -- Half-cent tie in average over 2 months
      fmt 2 [] [⟨1, 40000⟩, ⟨1, 40001⟩] ⟨1, 1⟩,
      -- Large amounts (dinars / yen scale)
      fmt 3 [(1, .monthly, 10000000000000), (2, .yearly, 12000000000000)] [⟨1, 30000000000000⟩, ⟨2, 12000000000000⟩, ⟨2, 300000000000⟩] ⟨1, 100000000000⟩ ]
  let recCads : List Cadence := [.monthly, .weekly, .quarterly, .yearly]
  let rand := (randoms 4005 120).map fun s =>
    let step (k : Nat) : Nat := next (s + 37 * k) / 2 ^ 16
    let months := (step 1 % 3) + 1
    let nRec := step 2 % 4
    let recs := (List.range nRec).map fun i =>
      let rc := step (3 + 3 * i) % 3 -- 0, 1, or 2
      let c := recCads.getD (step (4 + 3 * i) % 4) .monthly
      let a : Int := ((step (5 + 3 * i) % 80000 : Nat) : Int) + 100
      (rc, c, a)
    let nRow := (step 20 % 6) + 1
    let rows := (List.range nRow).map fun i =>
      let rc := (step (21 + 2 * i) % 2) + 1 -- 1 or 2
      let a : Int := ((step (22 + 2 * i) % 100000 : Nat) : Int) + 1
      ⟨rc, a⟩
    let extra : SpentRow := ⟨(step 40 % 2) + 1, ((step 41 % 50000 : Nat) : Int) + 1⟩
    fmt months recs rows extra
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "coming.tsv" (dailyVectors ++ waitingVectors ++ subsVectors ++ datesVectors ++ efundVectors ++ movedVectors)
