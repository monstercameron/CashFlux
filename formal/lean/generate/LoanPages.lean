/-
SPDX-License-Identifier: MIT

Writes proved test vectors for CashFlux.LoanPages:
- loan-pages-terms.tsv:
  - kind 0: Terms.With, Terms.Summary, Terms.LeftAtTerm, and loan.years (principal adds up to debt,
    summary equals schedule, LeftAtTerm equals schedule, worked-out vs recorded, a first payment for some months
    or for a rest incl. negative principal, one that changes the interest of taxes booked before, day 31, 0% APR, last payment, never-clearing, USD/JPY/KWD).
  - kind 1: OfPlan and OfSummary from an open payment on, with the payment that is worked out.
- loan-pages-payments.tsv:
  - kind 0: Payments.On, Payments.Done, Payments.PaidOn, Due.DaysAfter, consecutive-month On window
    disjointness (incl. day 31 across Feb 28 and leap Feb 29, StatementDay, grace boundary, two
    part payments, unsure credits, zero owed, and the Done late-payment overlap witness).
  - kind 1: purchases.refunds (isRefund).
  - kind 2: Household.Rest of four open bills of a debt without interest (payOff).
- loan-pages-transfer.tsv: a payment to a loan, previewed and saved: what the loan owes before and
  after with the interest and escrow of the month, and every booked entry that saving leaves (first
  and later payments of a month, corrected and cleared shares, no rate, a payment dated earlier or
  before the debt was confirmed, a charge of the lender, a dated rate change, JPY and KWD).
- loan-pages-booking.tsv:
  - kind 0: Book.Missing, idempotency after booking, Book.Restate, Book.Anchor, Book.PartMonths,
    PreviewTermsChange == saved SetTerms, and ledger conservation (paid + owed = borrowed + interest
    + escrow) across all odd inputs (payment already made this month before/after Confirmed, day 31,
    0% APR, last payment / payoff, mid-month rate change, JPY/KWD, lender charges, protected rows).
  - kind 1: Credit page Answer (Low/High cap) and payment tallies across all 5 verdicts.
  - kind 2: reconcile.Holds (other accounts, after-through, later-cleared, sign conventions, diff).
  - kind 3: reconcile.Record and reconcile.Undo (ordering, MaxHistory = 36 cap, round-trip).
-/
import CashFlux.LoanPages
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Amortize CashFlux.Loans CashFlux.LoanPages

def bool01 (b : Bool) : Nat := if b then 1 else 0

def epoch2025 : Nat := serialDay 2025 1 1
def epoch2026 : Nat := serialDay 2026 1 1

/-- Calendar month index `y * 12 + (m - 1)` for a day offset from `2026-01-01` (valid 2026..2030). -/
def off2026ToYM (off : Nat) : Nat :=
  let s := epoch2026 + off
  let rec go (ym : Nat) (fuel : Nat) : Nat :=
    match fuel with
    | 0 => ym
    | k + 1 =>
      let nextYM := ym + 1
      let nextStart := serialDay (nextYM / 12) (nextYM % 12 + 1) 1
      if s < nextStart then ym else go nextYM k
  go (2026 * 12) 60

/-- Exact model of `repay.previous(day, before)` for `before = dueSerial dueDay ym`. -/
def prevDayOfMonth (day ym due : Nat) : Nat :=
  let cand := dueSerial day ym
  if cand < due then cand else dueSerial day (ym - 1)

/-! ### 1. `loan-pages-terms.tsv` -/

/-- Kind 0 (19 fields):
0, curId (0=USD, 1=JPY, 2=KWD), owed, aprBps, payment, extra, workedOut, leftTerm, moreMonths, ahead, dueDay, restated,
wantMonths, wantInterest, wantPaid, wantPrincipal, wantClears, wantLeftAtTerm, wantYearCount -/
def termsRow (curId owed aprBps payment extra : Nat) (workedOut : Bool)
    (leftTerm : Nat) (more ahead : Int) (dueDay : Nat) (restated : Int := 0) : String :=
  let n := if workedOut then min leftTerm 1200 else 1200
  let want := payment + extra
  let months := (1 + more).toNat
  let first := (want : Int) - ahead
  let rows := termsWith aprBps 120000 owed months restated first want workedOut n
  let sum := termsSummary aprBps 120000 owed months restated first want workedOut n leftTerm
  let prin := termsWithPrincipal rows
  let clears := termsWithClears owed rows
  let lat := leftAtTerm leftTerm owed clears rows
  let ym0 := 2026 * 12 + 5 -- June 2026 (First = NextDue(dueDay, 2026-06-01))
  let dated := rows.zipIdx.map fun (r, i) => ((ym0 + i) / 12, r)
  let yrs := loanYears dated
  s!"0\t{curId}\t{owed}\t{aprBps}\t{payment}\t{extra}\t{bool01 workedOut}\t{leftTerm}\t{more}\t{ahead}\t{dueDay}\t{restated}\t{sum.months}\t{sum.interest}\t{sum.paid}\t{prin}\t{bool01 clears}\t{lat}\t{yrs.length}"

/-- Kind 1 (16 fields): `OfPlan` and `OfSummary` of an account from an open payment on. Each of the months besides its
own that the payment is charged for has the rate `missedBps`.
1, curId, owed, aprBps, recordedPay, workedOut, leftTerm, dueDay, moreMonths, missedBps,
wantPayment, wantMonths, wantInterest, wantPaid, wantClears, wantAtBalance -/
def openRow (curId owed aprBps recordedPay : Nat) (workedOut : Bool)
    (leftTerm dueDay : Nat) (more : Int) (missedBps : Nat) : String :=
  let months := (1 + more).toNat
  let first := if months = 0 then 0 else aprBps + missedBps * (months - 1)
  let restated : Int := (Amortize.interest first 120000 owed : Int) - Amortize.interest (aprBps * months) 120000 owed
  let n := if workedOut then min leftTerm 1200 else 1200
  let pay := if workedOut then levelAfter aprBps 120000 n first owed else recordedPay
  let sum := termsSummary aprBps 120000 owed months restated pay pay workedOut n leftTerm
  s!"1\t{curId}\t{owed}\t{aprBps}\t{recordedPay}\t{bool01 workedOut}\t{leftTerm}\t{dueDay}\t{more}\t{missedBps}\t{pay}\t{sum.months}\t{sum.interest}\t{sum.paid}\t{bool01 sum.clears}\t{sum.atBalance}"

def termsVectors : List String :=
  let fixed0 : List (Nat × Nat × Nat × Nat × Nat × Bool × Nat × Int × Int × Nat) := [
    -- Standard USD car loan ($16,200, 7.40%, $620/mo, 36m term):
    (0, 1620000,   740,  62000,   0,      false, 36,  0, 0,     15),
    (0, 1620000,   740,  62000,   10000,  false, 36,  0, 0,     15),
    -- Recorded payment smaller than level payment -> LeftAtTerm > 0:
    (0, 1000000,   600,  20000,   0,      false, 36,  0, 0,     1),
    (0, 25000000,  650,  150000,  0,      false, 360, 0, 0,     1),
    -- Worked-out payment (settle = true): last payment settles exact balance:
    (0, 1620000,   740,  Amortize.level 740 120000 36 1620000, 0, true, 36, 0, 0, 15),
    (0, 500000,    0,    Amortize.level 0 120000 12 500000,    0, true, 12, 0, 0, 31),
    -- Day 31 due date with 0% APR and with positive APR:
    (0, 1200000,   0,    50000,   0,      false, 24,  0, 0,     31),
    (0, 1200000,   550,  55000,   5000,   false, 24,  0, 0,     31),
    -- Last payment (clears in 1 month):
    (0, 45000,     740,  62000,   0,      false, 1,   0, 0,     15),
    (0, 45000,     0,    62000,   0,      false, 1,   0, 0,     31),
    -- A month that was paid before it began:
    (0, 1620000,   740,  62000,   0,      false, 35,  1, 0,  15),
    -- The first payment is less than the interest of two months:
    (0, 10000000,  1200, 120000,  0,      false, 240, 1, 0, 5),
    -- Its own month is booked already with a part of the payment, and only the rest is paid:
    (0, 1620000,   740,  62000,   0,      false, 35,  -1, 20000, 15),
    (0, 10000000,  600,  120000,  0,      false, 240, -1, 60000, 15),
    (0, 1620000,   740,  62000,   10000,  false, 35,  0, 61999, 15),
    -- The rest does not cover the taxes and insurance that are booked with it:
    (0, 10000000,  600,  120000,  0,      false, 240, -1, 149999, 15),
    -- More is asked for than the payment is now, and three months at once:
    (0, 10000000,  600,  120000,  0,      false, 240, 2, -5000, 15),
    -- The payment covers a month, but the debt grew too much with the first one:
    (0, 1000000,   1200, 10050,   0,      false, 36,  1,  0, 10),
    -- The rest pays off the debt:
    (0, 30000,     740,  62000,   0,      false, 1,   1,  20000, 15),
    (0, 30000,     740,  62000,   0,      true,  1,   1,  0, 15),
    -- Never clears (payment <= monthly interest):
    (0, 1000000,   1200, 10000,   0,      false, 36,  0, 0,     10),
    (0, 1000000,   1200, 9000,    0,      false, 36,  0, 0,     10),
    -- JPY (0 decimals): 0% APR, standard, day 31, two months:
    (1, 2000000,   350,  60000,   0,      false, 36,  0, 0,     31),
    (1, 2000000,   0,    80000,   10000,  false, 25,  0, 0,     31),
    (1, 500000,    450,  20000,   0,      false, 24,  1, 0,  15),
    -- KWD (3 decimals): standard, worked-out:
    (2, 15000000,  525,  450000,  50000,  false, 36,  0, 0,     25),
    (2, 5000000,   600,  Amortize.level 600 120000 24 5000000, 0, true, 24, 0, 0, 15),
    -- Large USD mortgage ($100,000,000.00):
    (0, 10000000000, 500, 60000000, 0,    false, 360, 0, 0,     1)
  ]
  let rands0 := (randoms 30301 110).map fun seed =>
    let part (k : Nat) := next (seed + 11 * k) / 2 ^ 20
    let curId := part 1 % 3
    let duePool : List Nat := [1, 10, 15, 28, 31]
    let dueDay := duePool[part 2 % duePool.length]!
    let owed := (part 3 % 5000000) + 5000
    let aprBps := if part 4 % 5 = 0 then 0 else (part 4 % 1800) + 50
    let workedOut := part 5 % 4 == 0
    let leftTerm := if part 6 % 5 = 0 then 0 else (part 6 % 120) + 1
    let more : Int := if part 7 % 3 = 0 then ((part 7 / 3 % 4 : Nat) : Int) - 1 else 0
    let months := (1 + more).toNat
    let effTerm := if leftTerm = 0 then 36 else leftTerm
    let payment :=
      if workedOut && leftTerm > 0 then levelAfter aprBps 120000 leftTerm (aprBps * months) owed
      else
        let base := Amortize.interest aprBps 120000 owed * max 1 months
        if part 8 % 10 = 0 then max 1 base -- never-clearing case
        else max 100 (base + (owed / ((part 8 % 48) + 2)) + 1)
    let ahead : Int := if workedOut || part 10 % 3 > 0 then 0 else ((part 10 / 3 % (payment + payment / 4 + 1) : Nat) : Int) - ((payment / 8 : Nat) : Int)
    let extra := if workedOut || part 9 % 2 = 0 then 0 else (part 9 % 25000)
    (curId, owed, aprBps, payment, extra, workedOut && leftTerm > 0, if workedOut then effTerm else leftTerm, more, ahead, dueDay)
  -- The payment takes older taxes to its own day, and the interest on them back (or on something new):
  let restated : List (Nat × Nat × Nat × Nat × Nat × Bool × Nat × Int × Int × Nat × Int) := [
    (0, 1880000,   600,  130000,  0,      false, 0,   0, 0,      14, -100),
    -- The interest of its month is booked already, so it is below zero:
    (0, 1608750,   600,  130000,  0,      false, 24,  -1, 0,     14, -100),
    (0, 1608750,   600,  130000,  5000,   false, 24,  -1, 60000, 14, -250),
    -- The rest pays off the debt, or more than the interest is taken back, or a first one is not like the others:
    (0, 30000,     740,  62000,   0,      true,  1,   0, 0,      15, -100),
    (0, 1000000,   1200, 10050,   0,      false, 36,  0, 0,      10, 60),
    (0, 1000000,   1200, 10000,   0,      false, 36,  0, 0,      10, -500),
    (1, 2000000,   350,  60000,   0,      false, 36,  0, 0,      31, -7),
    (2, 15000000,  525,  450000,  50000,  false, 36,  1, 20000,  25, -875)
  ]
  let randsR := (rands0.take 40).zipIdx.map fun ((c, ow, apr, pay, ex, wo, lt, mo, ah, dd), i) =>
    (c, ow, apr, pay, ex, wo, lt, mo, ah, dd, ((next (30303 + 17 * i) / 2 ^ 20 % 3000 : Nat) : Int) - 2500)
  let fixed1 : List (Nat × Nat × Nat × Nat × Bool × Nat × Nat × Int × Nat) := [
    (0, 1620000,  740,  62000,  false, 35, 15, 1, 740),
    (0, 1000000,  600,  20000,  false, 35, 1, 1, 600),
    (0, 1620000,  740,  0,      true,  35, 15, 1, 740),
    (0, 500000,   0,    50000,  false, 11, 31, 1, 0),
    (0, 10000000, 1200, 120000, false, 60, 5, 1, 1200),
    (1, 2000000,  350,  60000,  false, 35, 31, 1, 350),
    (0, 1620000,  740,  0,      true,  35, 15, -1, 740),
    (0, 1620000,  740,  0,      true,  35, 15, 3, 740),
    (2, 5000000,  600,  0,      true,  23, 25, 1, 600),
    -- The missed month was free, or the payment is free and the missed months were not:
    (0, 900000,   600,  40000,  false, 24, 15, 1, 0),
    (0, 900000,   600,  0,      true,  24, 15, 1, 0),
    (0, 900000,   0,    40000,  false, 24, 15, 2, 600),
    (0, 900000,   0,    0,      true,  24, 15, 2, 600)
  ]
  let rands1 := (randoms 30302 30).map fun seed =>
    let part (k : Nat) := next (seed + 13 * k) / 2 ^ 20
    let curId := part 1 % 3
    let duePool : List Nat := [1, 15, 28, 31]
    let dueDay := duePool[part 2 % duePool.length]!
    let owed := (part 3 % 3000000) + 10000
    let aprBps := if part 4 % 5 = 0 then 0 else (part 4 % 1500) + 50
    let workedOut := part 5 % 3 == 0
    let leftTerm := (part 6 % 60) + 2
    let recordedPay :=
      if workedOut then 0
      else max 500 (Amortize.interest aprBps 120000 owed * 2 + owed / 24 + 1)
    let missedBps := if part 8 % 3 = 0 then aprBps else part 9 % 1500
    (curId, owed, aprBps, recordedPay, workedOut, leftTerm, dueDay, ((part 7 % 4 : Nat) : Int) - 1, missedBps)
  (fixed0 ++ rands0).map (fun (c, ow, apr, pay, ex, wo, lt, mo, ah, dd) => termsRow c ow apr pay ex wo lt mo ah dd) ++
  (restated ++ randsR).map (fun (c, ow, apr, pay, ex, wo, lt, mo, ah, dd, re) => termsRow c ow apr pay ex wo lt mo ah dd re) ++
  (fixed1 ++ rands1).map (fun (c, ow, apr, pay, wo, lt, dd, mo, mi) => openRow c ow apr pay wo lt dd mo mi)

/-! ### 2. `loan-pages-payments.tsv` -/

def verdictCode : Verdict → Nat
  | .paid => 0
  | .missed => 1
  | .waiting => 2
  | .unsure => 3
  | .unjudged => 4

/-- Kind 0 (29 fields): `Payments.On`, `Payments.PaidFor`, `Payments.Done`, `Payments.PaidOn`,
`Due.DaysAfter`, `On` disjointness with `ym+1`, and once-per-cent oldest-first assignment for
both `ym` and `ym+1`.
0, dueDay, stmtDay, ym, todayOff, minPay, known, statedToday, marked,
firstOff (-1=none), p1Off, p1Amt, p2Off, p2Amt, u1Off, u1Amt,
wantFromOff, wantToOff, wantOnAmt, wantDaysAfter, wantVerdict,
wantPaidCurr, wantDoneCurr, wantPaidOnCurr (-1=none),
wantNextFromOff, wantPaidNext, wantDoneNext, wantPaidOnNext (-1=none),
settledOff: the day for which it was marked (-1=none) -/
def paymentRow (dueDay stmtDay ym todayOff minPay : Nat) (known : Bool) (statedToday : Int)
    (marked : Bool) (firstOff : Int) (p1Off p1Amt p2Off p2Amt u1Off u1Amt : Nat)
    (settledOff : Int := -1) : String :=
  let prev2Due := dueSerial dueDay (ym - 2)
  let prevDue := dueSerial dueDay (ym - 1)
  let due := dueSerial dueDay ym
  let nextDue := dueSerial dueDay (ym + 1)
  let next2Due := dueSerial dueDay (ym + 2)
  let prevStmtOpt := if stmtDay = 0 then none else some (prevDayOfMonth stmtDay (ym - 1) prevDue)
  let stmtOpt := if stmtDay = 0 then none else some (prevDayOfMonth stmtDay ym due)
  let nextStmtOpt := if stmtDay = 0 then none else some (prevDayOfMonth stmtDay (ym + 1) nextDue)
  let next2StmtOpt := if stmtDay = 0 then none else some (prevDayOfMonth stmtDay (ym + 2) next2Due)
  let next3StmtOpt := if stmtDay = 0 then none else some (prevDayOfMonth stmtDay (ym + 3) (dueSerial dueDay (ym + 3)))
  let prevFromDay := opensDay prev2Due prevStmtOpt
  let (fromDay, toDay) := onWindow prevDue due stmtOpt
  let (nextFromDay, _) := onWindow due nextDue nextStmtOpt
  let next2FromDay := opensDay nextDue next2StmtOpt
  let today := epoch2025 + todayOff
  -- Build moves up to today (matching repay/due.go:buildMoves):
  let rawMoves : List (Nat × Int × Nat × Bool) :=
    (if firstOff ≥ 0 ∧ firstOff.toNat ≤ todayOff then [(epoch2025 + firstOff.toNat, (-10000 : Int), 0, false)] else []) ++
    (if p1Amt > 0 ∧ p1Off ≤ todayOff then [(epoch2025 + p1Off, (p1Amt : Int), p1Amt, false)] else []) ++
    (if p2Amt > 0 ∧ p2Off ≤ todayOff then [(epoch2025 + p2Off, (p2Amt : Int), p2Amt, false)] else []) ++
    (if u1Amt > 0 ∧ u1Off ≤ todayOff then [(epoch2025 + u1Off, (u1Amt : Int), 0, true)] else [])
  let hasRecords := !rawMoves.isEmpty
  let firstDay := rawMoves.foldl (fun acc m => if acc = 0 || m.1 < acc then m.1 else acc) 0
  let owedAt (fromD : Nat) : Int :=
    (-statedToday) + rawMoves.foldl (fun acc m => if m.1 < fromD then acc else acc + m.2.1) 0
  let owedThen : Int := owedAt fromDay
  -- Once-per-cent oldest-first assignment across [prevDue, due, nextDue]:
  let payList := rawMoves.filterMap fun m => if m.2.2.1 > 0 then some (m.1, m.2.2.1) else none
  let sortedPays := match payList with
    | [a, b] => if b.1 < a.1 || (b.1 = a.1 && a.2 < b.2) then [b, a] else [a, b]
    | xs => xs
  let settledOn := if settledOff ≥ 0 && payList.any (fun m => m.1 = epoch2025 + settledOff.toNat)
    then some (epoch2025 + settledOff.toNat) else none
  let mkSlot (d nextOp nextD : Nat) (fromD : Nat) (isMarked nextMarked : Bool) (closed nextClosed : Option Nat) : DueSlot :=
    { due := d
      graceEnd := d + graceDays
      nextOpens := nextOp
      nextDue := nextD
      marked := isMarked
      recordsCover := hasRecords && decide (firstDay < fromD)
      owedPositive := !known || decide (0 < owedAt fromD)
      paidWith := if isMarked then settledOn else none
      nextPaidWith := if nextMarked then settledOn else none
      closed := closed
      nextClosed := nextClosed }
  let slots : List DueSlot := [
    mkSlot prevDue fromDay due prevFromDay false marked stmtOpt nextStmtOpt,
    mkSlot due nextFromDay nextDue fromDay marked false nextStmtOpt next2StmtOpt,
    mkSlot nextDue next2FromDay next2Due nextFromDay false false next2StmtOpt next3StmtOpt
  ]
  let (shares, passed) := assignLoop minPay sortedPays {} slots
  -- What `On` counts: the payments of the window without those passed on, and those passed to it.
  let passedFrom (d : Nat) := passed.filterMap fun m => if m.1 = d then some m.2 else none
  let window := (passedFrom due).foldl List.erase (payList.filter fun m => fromDay ≤ m.1 && m.1 ≤ toDay)
  let counted := window.filter (fun m => !(passedFrom prevDue).contains m) ++ passedFrom prevDue
  let paidAmt := (counted.map Prod.snd).sum
  let booked := counted.foldl (fun acc m => if acc = 0 || m.1 < acc then m.1 else acc) 0
  let unsureCnt := (rawMoves.filter fun m => m.2.2.2 && fromDay ≤ m.1 && m.1 ≤ toDay).length
  let verdict := onVerdict marked paidAmt hasRecords firstDay fromDay due toDay today known owedThen unsureCnt
  let dAfter := if booked = 0 then 0 else daysAfter due booked
  let shCurr := shares[1]!
  let shNext := shares[2]!
  let doneCurr := isDone marked known (-statedToday) shCurr.paid minPay
  let doneNext := isDone false known (-statedToday) shNext.paid minPay
  let pOnOff (opt : Option Nat) : Int := match opt with | some d => Int.ofNat (d - epoch2025) | none => -1
  s!"0\t{dueDay}\t{stmtDay}\t{ym}\t{todayOff}\t{minPay}\t{bool01 known}\t{statedToday}\t{bool01 marked}\t{firstOff}\t{p1Off}\t{p1Amt}\t{p2Off}\t{p2Amt}\t{u1Off}\t{u1Amt}\t{fromDay - epoch2025}\t{toDay - epoch2025}\t{paidAmt}\t{dAfter}\t{verdictCode verdict}\t{shCurr.paid}\t{bool01 doneCurr}\t{pOnOff shCurr.paidOn}\t{nextFromDay - epoch2025}\t{shNext.paid}\t{bool01 doneNext}\t{pOnOff shNext.paidOn}\t{settledOff}"

/-- Kind 1 (8 fields): `purchases.refunds` (`isRefund`).
1, b1Day, b1Amt, b2Day, b2Amt, creditDay, creditAmt, wantIsRefund -/
def refundRow (b1Day b1Amt b2Day b2Amt creditDay creditAmt : Nat) : String :=
  let buys := (if b1Amt > 0 then [(b1Day, b1Amt)] else []) ++ (if b2Amt > 0 then [(b2Day, b2Amt)] else [])
  s!"1\t{b1Day}\t{b1Amt}\t{b2Day}\t{b2Amt}\t{creditDay}\t{creditAmt}\t{bool01 (isRefund buys creditDay creditAmt)}"

/-- Kind 2 (9 fields): `Household.Rest` of the next four bills of a card, each with what it asks for by itself.
2, owed, ask1..ask3 (the one of the fourth is that of the third), want1..want4 -/
def payOffRow (seed : Nat) : String :=
  let part (k : Nat) := next (seed + 23 * k) / 2 ^ 20
  let owed := part 1 % 90000 + 1
  let asks := [part 2 % 30000 + 1000, part 3 % 30000 + 1000, part 4 % 30000 + 1000]
  let all := asks ++ [asks[2]!]
  let wants := (payOff owed (all.map fun ask => (0, ask))).1
  "2\t" ++ "\t".intercalate ((owed :: asks ++ wants).map toString)

def paymentsVectors : List String :=
  -- Offsets from 2025-01-01:
  let off (y m d : Nat) : Nat := serialDay y m d - epoch2025
  let ym26 (m : Nat) : Nat := 2026 * 12 + (m - 1)
  let ym28 (m : Nat) : Nat := 2028 * 12 + (m - 1)
  let fixed0 : List (Nat × Nat × Nat × Nat × Nat × Bool × Int × Bool × Int × Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- Case 1: due 10th, no stmtDay, min $220, balance -$900, Dec 2026, today Dec 22,
    -- late $220 on Dec 18 (due+8): On(Dec 10)=Missed, Done(Dec 10)=true, Done(Jan 10)=false!
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 18, 22000, 0, 0, 0, 0),
    -- Case 3a: $440 on Dec 18 -> both Dec 10 and Jan 10 done, PaidOn(Jan 10)=Dec 18:
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 18, 44000, 0, 0, 0, 0),
    -- Case 3b: $300 on Dec 18 -> Dec 10 gets $220 (done), Jan 10 gets $80 (not done, $140 left):
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 18, 30000, 0, 0, 0, 0),
    -- Self-healing (marked): Dec 10 marked paid -> Dec 18 $220 counts for Jan 10, PaidOn(Jan 10)=Dec 18:
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  true,  Int.ofNat (off 2026 11 1), off 2026 12 18, 22000, 0, 0, 0, 0),
    -- Self-healing (on-time payment): $220 on Dec 10 + $220 early on Dec 20 -> Dec 10 & Jan 10 both done:
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 10, 22000, off 2026 12 20, 22000, 0, 0),
    -- Grace boundary: due+0 (Paid, 0d), due+3 (Paid, 3d), due+5 (Paid, 5d), due+6 (Missed in On, Done=true, next=false):
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 10, 22000, 0, 0, 0, 0),
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 13, 22000, 0, 0, 0, 0),
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 15, 22000, 0, 0, 0, 0),
    (10, 0,  ym26 12, off 2026 12 22, 22000, true, -90000,  false, Int.ofNat (off 2026 11 1), off 2026 12 16, 22000, 0, 0, 0, 0),
    -- Day 31 across non-leap Feb 28 (2026) and leap Feb 29 (2028):
    (31, 0,  ym26 2,  off 2026 3 15,  50000, true, -200000, false, Int.ofNat (off 2026 1 1),  off 2026 2 28,  50000, 0, 0, 0, 0),
    (31, 0,  ym26 3,  off 2026 4 15,  50000, true, -200000, false, Int.ofNat (off 2026 1 1),  off 2026 3 31,  50000, 0, 0, 0, 0),
    (31, 0,  ym28 2,  off 2028 3 15,  50000, true, -200000, false, Int.ofNat (off 2028 1 1),  off 2028 2 29,  50000, 0, 0, 0, 0),
    (31, 25, ym28 3,  off 2028 4 15,  50000, true, -200000, false, Int.ofNat (off 2028 1 1),  off 2028 3 31,  50000, 0, 0, 0, 0),
    -- StatementDay = 17, 25, 31:
    (10, 17, ym26 6,  off 2026 6 20,  15000, true, -80000,  false, Int.ofNat (off 2026 5 1),  off 2026 6 5,   15000, 0, 0, 0, 0),
    (10, 25, ym26 6,  off 2026 6 20,  15000, true, -80000,  false, Int.ofNat (off 2026 5 1),  off 2026 5 26,  15000, 0, 0, 0, 0),
    (10, 31, ym26 3,  off 2026 3 20,  15000, true, -80000,  false, Int.ofNat (off 2026 2 1),  off 2026 3 1,   15000, 0, 0, 0, 0),
    -- Two part payments (p2 earlier than p1 in input order; PaidOn returns second day, Booked returns first):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, true, -100000, false, Int.ofNat (off 2026 5 1),  off 2026 6 12,  18000, off 2026 6 8, 12000, 0, 0),
    -- Two part payments that still fall short of minPay (On=Paid, Done=false, PaidOn=none):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, true, -100000, false, Int.ofNat (off 2026 5 1),  off 2026 6 8,   10000, off 2026 6 12, 15000, 0, 0),
    -- Waiting (today inside grace window, no payment):
    (15, 0,  ym26 6,  off 2026 6 20,  30000, true, -100000, false, Int.ofNat (off 2026 4 1),  0, 0, 0, 0, 0, 0),
    -- Missed (today = due + 6, no payment):
    (15, 0,  ym26 6,  off 2026 6 21,  30000, true, -100000, false, Int.ofNat (off 2026 4 1),  0, 0, 0, 0, 0, 0),
    -- Unsure credit (never Paid, Verdict=Unsure, Done=false):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, true, -100000, false, Int.ofNat (off 2026 4 1),  0, 0, 0, 0, off 2026 6 14, 30000),
    -- Marked as paid (Paid, Done=true, PaidOn=none):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, true, -100000, true,  Int.ofNat (off 2026 4 1),  0, 0, 0, 0, 0, 0),
    -- Zero owed & upcoming due date (On=Unjudged, Done=true):
    (15, 0,  ym26 6,  off 2026 6 10,  30000, true, 0,       false, Int.ofNat (off 2026 4 1),  0, 0, 0, 0, 0, 0),
    -- Zero owed & past due date (On=Unjudged, Done=true):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, true, 0,       false, Int.ofNat (off 2026 4 1),  0, 0, 0, 0, 0, 0),
    -- Unknown balance (known=false, past due+6, no payment -> Missed):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, false, 0,      false, Int.ofNat (off 2026 4 1),  0, 0, 0, 0, 0, 0),
    -- Records start inside window (first >= from -> Unjudged):
    (15, 0,  ym26 6,  off 2026 6 25,  30000, true, -100000, false, Int.ofNat (off 2026 5 25), 0, 0, 0, 0, 0, 0),
    -- No minPay saved (minPay=0): first late payment goes whole to Dec 10, second goes to Jan 10:
    (10, 0,  ym26 12, off 2026 12 22, 0,     true, -100000, false, Int.ofNat (off 2026 11 1), off 2026 12 18, 5000, off 2026 12 20, 3000, 0, 0)
  ]
  let rands0 := (randoms 30303 95).map fun seed =>
    let part (k : Nat) := next (seed + 17 * k) / 2 ^ 20
    let duePool : List Nat := [1, 5, 10, 15, 20, 28, 30, 31]
    let dueDay := duePool[part 1 % duePool.length]!
    let stmtPool : List Nat := [0, 0, 1, 15, 25, 31]
    let stmtDay := stmtPool[part 2 % stmtPool.length]!
    let ym := 2026 * 12 + (part 3 % 28) -- spans 2026..2028 including leap Feb 2028
    let due := dueSerial dueDay ym
    let dueOff := due - epoch2025
    let todayDelta : Int := Int.ofNat (part 4 % 25) - 5 -- due-5 .. due+19
    let todayOff := (Int.ofNat dueOff + todayDelta).toNat
    let minPay := if part 5 % 6 = 0 then 0 else ((part 5 % 40) + 1) * 1000
    let known := part 6 % 5 != 0
    let statedToday : Int := if !known then 0 else if part 7 % 7 = 0 then 0 else -Int.ofNat (((part 7 % 200) + 5) * 1000)
    let marked := part 8 % 10 == 0
    let firstOff : Int := if part 9 % 8 = 0 then Int.ofNat (dueOff - 5) else Int.ofNat (dueOff - 60)
    let hasP1 := part 10 % 3 != 0
    let p1Off := if hasP1 then dueOff - 10 + (part 11 % 22) else 0
    let p1Amt := if hasP1 then ((part 12 % 40) + 1) * 1000 else 0
    let hasP2 := part 13 % 4 == 0
    let p2Off := if hasP2 then dueOff - 10 + (part 14 % 20) else 0
    let p2Amt := if hasP2 then ((part 15 % 30) + 1) * 1000 else 0
    let hasU1 := part 16 % 4 == 0
    let u1Off := if hasU1 then dueOff - 8 + (part 17 % 16) else 0
    let u1Amt := if hasU1 then ((part 18 % 25) + 1) * 1000 else 0
    (dueDay, stmtDay, ym, todayOff, minPay, known, statedToday, marked, firstOff, p1Off, p1Amt, p2Off, p2Amt, u1Off, u1Amt)
  -- Marked with a payment: the parts up to that day stay with it, and later money is for the next one.
  let settled := (randoms 30304 60).map fun seed =>
    let part (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let duePool : List Nat := [1, 10, 15, 28, 30, 31]
    let dueDay := duePool[part 1 % duePool.length]!
    let ym := 2026 * 12 + (part 2 % 28)
    let dueOff := dueSerial dueDay ym - epoch2025
    let minPay := ((part 3 % 40) + 5) * 1000
    let p1Off := dueOff + (part 4 % 24)
    let p2Off := dueOff + (part 5 % 24)
    let p1Amt := if part 6 % 3 = 0 then minPay else ((part 6 % 60) + 1) * 1000
    let p2Amt := if part 7 % 4 = 0 then 0 else ((part 7 % 60) + 1) * 1000
    let settledOff : Int := if part 8 % 5 = 0 then Int.ofNat (dueOff + 2) else Int.ofNat p1Off
    paymentRow dueDay 0 ym (dueOff + 24) minPay true (-900000) true (Int.ofNat (dueOff - 60)) p1Off p1Amt p2Off p2Amt 0 0 settledOff
  let fixed1 : List (Nat × Nat × Nat × Nat × Nat × Nat) := [
    (10, 5000, 0,  0,     10, 5000),  -- same day, exact amount -> refund
    (10, 5000, 0,  0,     15, 2500),  -- later day, smaller -> refund
    (10, 5000, 0,  0,     15, 5001),  -- larger than purchase -> NOT refund
    (10, 5000, 0,  0,     9,  5000),  -- earlier than purchase -> NOT refund
    (10, 3000, 20, 10000, 15, 5000),  -- larger than first, earlier than second -> NOT refund
    (10, 3000, 20, 10000, 20, 9999),  -- matches second purchase -> refund
    (0,  0,    0,  0,     15, 1000)   -- no purchases -> NOT refund
  ]
  (fixed0 ++ rands0).map (fun (dd, sd, ym, td, mp, kn, st, mk, fo, p1o, p1a, p2o, p2a, u1o, u1a) =>
    paymentRow dd sd ym td mp kn st mk fo p1o p1a p2o p2a u1o u1a) ++ settled ++
  fixed1.map (fun (b1d, b1a, b2d, b2a, cd, ca) => refundRow b1d b1a b2d b2a cd ca) ++
  (randoms 30305 60).map payOffRow

/-! ### 3. `loan-pages-booking.tsv` -/

def mkBookRow (idx dayOff kindCode amt flags : Nat) : Option BookRow :=
  if kindCode = 0 then none
  else
    let day := epoch2026 + dayOff
    let month := off2026ToYM dayOff
    let cleared := flags % 2 == 1
    let byPerson := (flags / 2) % 2 == 1
    match kindCode with
    | 1 => some { id := idx, day := day, month := month, kind := .payment, stated := (amt : Int), cleared := cleared, isTransfer := true, byPerson := false }
    | 2 => some { id := idx, day := day, month := month, kind := .charge, stated := -(amt : Int), cleared := cleared, isTransfer := false, byPerson := false }
    | 3 => some { id := idx, day := day, month := month, kind := .share .interest, stated := -(amt : Int), cleared := cleared, isTransfer := false, byPerson := byPerson }
    | _ => some { id := idx, day := day, month := month, kind := .share .included, stated := -(amt : Int), cleared := cleared, isTransfer := false, byPerson := byPerson }

/-- Kind 0 (36 fields): `Book.Missing`, idempotency, `Restate`, `Anchor`, `PartMonths`,
`PreviewTermsChange` == saved `SetTerms`, ledger conservation. -/
def bookingRow (curId opening apr1Bps rateChangeOff apr2Bps previewKind previewFromOff previewAprBps
    minPay includes confirmedOff todayOff : Nat)
    (t1 t2 t3 t4 : Nat × Nat × Nat × Nat) : String :=
  let confirmedDay := if confirmedOff = 0 then 0 else epoch2026 + confirmedOff
  let confirmedMonth := if confirmedOff = 0 then 0 else off2026ToYM confirmedOff
  let today := epoch2026 + todayOff
  let rateBefore (d : Nat) : Nat :=
    if rateChangeOff > 0 && epoch2026 + rateChangeOff ≤ d then apr2Bps else apr1Bps
  let rows : List BookRow :=
    ([ (1, t1), (2, t2), (3, t3), (4, t4) ].filterMap fun (idx, (d, k, a, f)) => mkBookRow idx d k a f)
  let bBefore : LoanBook :=
    { opening := -(opening : Int), confirmedDay := confirmedDay, minPay := minPay, includes := includes,
      rateOn := rateBefore, rows := rows }
  -- Confirmed months (payments on or before confirmedDay):
  let confirmedMonths : List Nat :=
    rows.foldl (fun acc r =>
      if isPaymentRow r && r.day ≤ confirmedDay then insertMonth r.month acc else acc) []
  -- Payments sorted by day (the 4 slots are given in chronological order in our vectors):
  let payments := rows.filter isPaymentRow
  let (missTot, missBooked) := missingFold confirmedMonth confirmedMonths today bBefore none payments
  let bAfterBook := applyMissing bBefore missBooked
  let (afterMissTot, _) := missingFold confirmedMonth confirmedMonths today bAfterBook none payments
  -- Terms change preview & saved outcome:
  let (recalcAll, recalcFrom, rateAfter) : Bool × Option Nat × (Nat → Nat) :=
    match previewKind with
    | 1 => (true, none, fun _ => previewAprBps) -- RateWasWrong
    | 2 =>
      let cut := epoch2026 + previewFromOff
      (false, some (off2026ToYM previewFromOff), fun d => if cut ≤ d then previewAprBps else rateBefore d)
    | _ => (false, none, rateBefore)
  let bAfterTerms : LoanBook := { bBefore with rateOn := rateAfter }
  let pmCount := (partMonths bAfterTerms.rows .interest recalcFrom recalcAll).length
  let (prevMonths, prevDelta) :=
    if previewKind = 0 then (0, (0 : Int))
    else previewTermsChange confirmedMonth recalcFrom recalcAll bAfterTerms
  let (_, savedDelta) :=
    if previewKind = 0 then (0, (0 : Int))
    else savedTermsOutcome confirmedMonth recalcFrom recalcAll bAfterTerms
  let finalBook :=
    if previewKind = 0 then bAfterTerms
    else restateTerms confirmedMonth recalcFrom recalcAll bAfterTerms
  let finalOwed := currentOwed finalBook
  let tCols (t : Nat × Nat × Nat × Nat) : String := s!"{t.1}\t{t.2.1}\t{t.2.2.1}\t{t.2.2.2}"
  s!"0\t{curId}\t{opening}\t{apr1Bps}\t{rateChangeOff}\t{apr2Bps}\t{previewKind}\t{previewFromOff}\t{previewAprBps}\t{minPay}\t{includes}\t{confirmedOff}\t{todayOff}\t{tCols t1}\t{tCols t2}\t{tCols t3}\t{tCols t4}\t{missTot}\t{afterMissTot}\t{pmCount}\t{prevMonths}\t{prevDelta}\t{savedDelta}\t{finalOwed}"

def bookingVectors : List String :=
  let off (m d : Nat) : Nat := serialDay 2026 m d - epoch2026
  let z : Nat × Nat × Nat × Nat := (0, 0, 0, 0)
  let fixed : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × (Nat × Nat × Nat × Nat) × (Nat × Nat × Nat × Nat) × (Nat × Nat × Nat × Nat) × (Nat × Nat × Nat × Nat)) := [
    -- Odd input 1a (our fixed bug!): payment already made this month on or before Confirmed,
    -- followed by an extra payment later in the same month -> Missing MUST be 0!
    (0, 1620000, 740, 0, 0, 0, 0, 0, 62000, 0, off 5 15, off 5 25,
      (off 5 5, 1, 62000, 0), (off 5 20, 1, 10000, 0), z, z),
    -- Odd input 1b: two payments in the same month AFTER Confirmed -> interest booked ONCE (for first payment only):
    (0, 1620000, 740, 0, 0, 0, 0, 0, 62000, 0, off 4 30, off 5 25,
      (off 5 5, 1, 62000, 0), (off 5 20, 1, 10000, 0), z, z),
    -- Odd input 1c: payment already made this month with booked interest share already present -> Missing = 0:
    (0, 1620000, 740, 0, 0, 0, 0, 0, 62000, 0, off 4 30, off 5 25,
      (off 5 5, 1, 62000, 0), (off 5 5, 3, 9990, 0), (off 5 20, 1, 10000, 0), z),
    -- Odd input 2: Day 31 payments (Jan 31, Feb 28, Mar 31, May 31 — including a 2-month gap Mar 31 -> May 31!):
    (0, 1000000, 600, 0, 0, 0, 0, 0, 40000, 0, off 1 1, off 6 1,
      (off 1 31, 1, 40000, 0), (off 2 28, 1, 40000, 0), (off 3 31, 1, 40000, 0), (off 5 31, 1, 40000, 0)),
    -- Odd input 3: 0% interest loan (with payments & preview changing 0% -> 6%):
    (0, 1200000, 0, 0, 0, 0, 0, 0, 50000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 50000, 0), (off 3 10, 1, 50000, 0), z, z),
    (0, 1200000, 600, 0, 0, 1, 0, 0, 50000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 50000, 0), (off 2 10, 3, 6000, 0), (off 3 10, 1, 50000, 0), (off 3 10, 3, 5780, 0)),
    -- Odd input 4: Last payment (payoff & overpayment -> subsequent payment has 0 owed, 0 interest):
    (0, 50000, 740, 0, 0, 0, 0, 0, 62000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 62000, 0), (off 3 10, 1, 10000, 0), z, z),
    -- Odd input 5a: Rate starts in the middle of a month (Mar 15): payment Mar 10 uses old 6%, payment Mar 20 skips (same month), Apr 10 uses new 9%:
    (0, 1000000, 600, off 3 15, 900, 0, 0, 0, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 3 10, 1, 40000, 0), (off 4 10, 1, 40000, 0), z),
    -- Odd input 5b: Rate starts in the middle of a month (Mar 15): payment Mar 20 uses new 9%:
    (0, 1000000, 600, off 3 15, 900, 0, 0, 0, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 3 20, 1, 40000, 0), (off 4 20, 1, 40000, 0), z),
    -- Odd input 5c: Preview & saved RateChanged starting mid-month (Mar 15): Mar 10 booked share unchanged, Apr 10 share restated!
    (0, 1000000, 600, 0, 0, 2, off 3 15, 900, 40000, 0, off 1 1, off 5 1,
      (off 3 10, 1, 40000, 0), (off 3 10, 3, 5000, 0), (off 4 10, 1, 40000, 0), (off 4 10, 3, 4825, 0)),
    -- Odd input 5d: Preview & saved RateChanged starting mid-month (Mar 15): Mar 20 booked share IS restated AND cascades to Apr 20!
    (0, 1000000, 600, 0, 0, 2, off 3 15, 900, 40000, 0, off 1 1, off 5 1,
      (off 3 20, 1, 40000, 0), (off 3 20, 3, 5000, 0), (off 4 20, 1, 40000, 0), (off 4 20, 3, 4825, 0)),
    -- Odd input 6a: Loan in JPY (0 decimals, ¥2,000,000 at 3.5%, day 31 & mid-month rate change to 4.2%):
    (1, 2000000, 350, off 3 15, 420, 0, 0, 0, 60000, 0, off 1 1, off 5 1,
      (off 1 31, 1, 60000, 0), (off 2 28, 1, 60000, 0), (off 3 31, 1, 60000, 0), z),
    -- Odd input 6b: Loan in JPY with booked shares + RateWasWrong preview & save (3.5% -> 4.5%):
    (1, 2000000, 350, 0, 0, 1, 0, 450, 60000, 0, off 1 1, off 5 1,
      (off 2 15, 1, 60000, 0), (off 2 15, 3, 5833, 0), (off 3 15, 1, 60000, 0), (off 3 15, 3, 5675, 0)),
    -- Odd input 6c: Loan in KWD (3 decimals, 10,000.000 KWD at 5.25%, RateWasWrong -> 6.00%):
    (2, 10000000, 525, 0, 0, 1, 0, 600, 350000, 0, off 1 1, off 5 1,
      (off 2 15, 1, 350000, 0), (off 2 15, 3, 43750, 0), (off 3 15, 1, 350000, 0), (off 3 15, 3, 42410, 0)),
    -- Lender charge boundary: exact half of est (matches -> Missing=0) vs 1 below half (no match -> Missing=est):
    (0, 1000000, 600, 0, 0, 0, 0, 0, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 2 12, 2, 2500, 0), z, z),
    (0, 1000000, 600, 0, 0, 0, 0, 0, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 2 12, 2, 2499, 0), z, z),
    -- Lender charge boundary: exact double of est (matches) vs 1 above double (no match):
    (0, 1000000, 600, 0, 0, 0, 0, 0, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 2 12, 2, 10000, 0), z, z),
    (0, 1000000, 600, 0, 0, 0, 0, 0, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 2 12, 2, 10001, 0), z, z),
    -- Protected rows: cleared share (flag 1) and person-corrected share (flag 2) MUST stay untouched on RateWasWrong:
    (0, 1000000, 600, 0, 0, 1, 0, 900, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 2 10, 3, 5000, 1), (off 3 10, 1, 40000, 0), (off 3 10, 3, 4825, 0)),
    (0, 1000000, 600, 0, 0, 1, 0, 900, 40000, 0, off 1 1, off 5 1,
      (off 2 10, 1, 40000, 0), (off 2 10, 3, 5000, 2), (off 3 10, 1, 40000, 0), (off 3 10, 3, 4825, 0)),
    -- Taxes & insurance share (includes = 25000) + Anchor chooses regular payment over smaller extra payment:
    (0, 20000000, 600, 0, 0, 1, 0, 720, 150000, 30000, off 1 1, off 5 1,
      (off 2 5, 1, 20000, 0), (off 2 15, 1, 150000, 0), (off 2 15, 4, 30000, 0), (off 2 5, 3, 100000, 0)),
    -- New terms leave taxes and insurance as they were booked, also when they were another amount then:
    (0, 20000000, 600, 0, 0, 1, 0, 720, 150000, 30000, off 1 1, off 5 1,
      (off 2 15, 1, 150000, 0), (off 2 15, 4, 25000, 0), (off 2 15, 3, 100000, 0), (off 3 15, 1, 150000, 0)),
    (0, 20000000, 600, 0, 0, 2, off 2 1, 720, 150000, 40000, off 1 1, off 5 1,
      (off 2 15, 1, 120000, 0), (off 2 15, 4, 25000, 0), (off 2 15, 3, 100000, 0), z),
    -- Future payment after today is ignored by Missing:
    (0, 1000000, 600, 0, 0, 0, 0, 0, 40000, 0, off 1 1, off 3 15,
      (off 2 10, 1, 40000, 0), (off 4 10, 1, 40000, 0), z, z)
  ]
  let rands := (randoms 30304 55).map fun seed =>
    let part (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let curId := part 1 % 3
    let opening := ((part 2 % 3000) + 100) * 1000
    let apr1 := if part 3 % 6 = 0 then 0 else (part 3 % 1200) + 100
    let hasRC := part 4 % 3 == 0
    let rcOff := if hasRC then off 3 ((part 5 % 28) + 1) else 0
    let apr2 := if hasRC then (part 6 % 1200) + 100 else 0
    let pKind := if hasRC then 0 else part 7 % 3
    let pFrom := if pKind = 2 then off 3 ((part 8 % 25) + 1) else 0
    let pApr := if pKind = 0 then 0 else if apr1 = 500 then 750 else 500
    let minPay := max 1000 (opening / 30)
    let includes := if part 9 % 4 = 0 then minPay / 5 else 0
    let confOff := if part 10 % 4 = 0 then 0 else off 1 ((part 10 % 20) + 1)
    let todayOff := off 6 15
    let d1 := off 2 ((part 11 % 28) + 1)
    let d2 := off 3 ((part 12 % 31) + 1)
    let d3 := off 4 ((part 13 % 30) + 1)
    let a1 := minPay + (part 14 % 10000)
    let a2 := minPay + (part 15 % 10000)
    let hasShare := pKind != 0
    let s1Flags := if part 16 % 5 = 0 then 1 else if part 16 % 5 = 1 then 2 else 0
    let t1 := (d1, 1, a1, 0)
    let t2 := if hasShare then (d1, 3, max 1 (Amortize.interest apr1 120000 opening), s1Flags) else (d2, 1, a2, 0)
    let t3 := if hasShare then (d2, 1, a2, 0) else if part 17 % 3 = 0 then (d3, 1, a1, 0) else z
    let t4 := if hasShare then (d2, 3, max 1 (Amortize.interest apr1 120000 opening), 0) else z
    (curId, opening, apr1, rcOff, apr2, pKind, pFrom, pApr, minPay, includes, confOff, todayOff, t1, t2, t3, t4)
  (fixed ++ rands).map fun (c, op, a1, rco, a2, pk, pf, pa, mp, inc, co, td, t1, t2, t3, t4) =>
    bookingRow c op a1 rco a2 pk pf pa mp inc co td t1 t2 t3 t4

/-- Kind 1 (19 fields): Credit page `Answer` (Case, Percent, Pay) and `Payments` tallies
across 2 USD cards with 4 recent months each (Apr/May/Jun/Jul 2026, today = 2026-07-12).
Month code: 0=missed (or waiting on Jul 10), 1=paid on time, 2=paid +3d grace, 3=unsure. -/
def creditCaseCode : CreditCase → Nat
  | .nothing => 0
  | .low => 1
  | .high => 2
  | .unknown => 3
  | .needsRate => 4
  | .noLimits => 5

def monthCodeVerdict (isJul : Bool) (c : Nat) : Verdict :=
  match c with
  | 1 | 2 => .paid
  | 3 => .unsure
  | _ => if isJul then .waiting else .missed

def creditRow (c1Owed c1Lim c2Owed c2Lim : Nat)
    (a1 b1 c1 d1 a2 b2 c2 d2 : Nat) : String :=
  let owedSum := c1Owed + c2Owed
  let limSum := c1Lim + c2Lim
  let pay1 := Credit.pay c1Owed c1Lim
  let pay2 := Credit.pay c2Owed c2Lim
  let paySum := pay1 + pay2
  let above := (if 0 < pay1 then 1 else 0) + (if 0 < pay2 then 1 else 0)
  let (cs, pct, pay) :=
    if owedSum = 0 then (CreditCase.nothing, 0, 0)
    else creditPercentAndPay owedSum limSum paySum above
  let vs1 := [monthCodeVerdict true d1, monthCodeVerdict false c1, monthCodeVerdict false b1, monthCodeVerdict false a1]
  let vs2 := [monthCodeVerdict true d2, monthCodeVerdict false c2, monthCodeVerdict false b2, monthCodeVerdict false a2]
  let t1 := tallyCard vs1
  let t2 := tallyCard vs2
  let tall := tallyAll [t1, t2]
  s!"1\t{c1Owed}\t{c1Lim}\t{c2Owed}\t{c2Lim}\t{a1}\t{b1}\t{c1}\t{d1}\t{a2}\t{b2}\t{c2}\t{d2}\t{creditCaseCode cs}\t{pct}\t{pay}\t{tall.paid}\t{tall.judged}\t{tall.unsure}"

def creditVectors : List String :=
  let fixed : List (Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat × Nat) := [
    -- Both within 30% (Low), all verdicts exercised (paid, grace, missed, unsure, waiting):
    (20000,  100000, 15000,  100000, 1, 2, 0, 0, 3, 1, 1, 1),
    -- Exact 30% boundary (Low, pct=30, pay=0):
    (30000,  100000, 30000,  100000, 1, 1, 1, 0, 1, 1, 1, 0),
    -- One card over 30% (High, pay > 0):
    (45000,  100000, 10000,  100000, 0, 3, 1, 0, 2, 0, 3, 0),
    -- One card over limit (High, excess > 0):
    (120000, 100000, 50000,  100000, 0, 0, 0, 0, 1, 1, 1, 1),
    -- Both zero owed (Nothing):
    (0,      100000, 0,      100000, 1, 1, 1, 1, 1, 1, 1, 1),
    -- Odd limits where each card is <= 30% (cardPay = 0), testing Low cap at 30:
    (303,    1010,   303,    1010,   1, 2, 3, 0, 0, 1, 2, 1)
  ]
  let rands := (randoms 30305 24).map fun seed =>
    let part (k : Nat) := next (seed + 23 * k) / 2 ^ 20
    let l1 := ((part 1 % 500) + 10) * 1000
    let o1 := if part 2 % 6 = 0 then 0 else (part 2 % (l1 * 5 / 4))
    let l2 := ((part 3 % 500) + 10) * 1000
    let o2 := if part 4 % 6 = 0 then 0 else (part 4 % (l2 * 5 / 4))
    (o1, l1, o2, l2, part 5 % 4, part 6 % 4, part 7 % 4, part 8 % 2,
     part 9 % 4, part 10 % 4, part 11 % 4, part 12 % 2)
  (fixed ++ rands).map fun (o1, l1, o2, l2, a1, b1, c1, d1, a2, b2, c2, d2) =>
    creditRow o1 l1 o2 l2 a1 b1 c1 d1 a2 b2 c2 d2

/-- Kind 2 (26 fields): `reconcile.Holds`.
2, posOwed, opening, throughOff, matchAtOff, stmtBal, diffMinor,
(rAcct, rDayOff, rAmt, rClr, rClrAtOff, rChk) x 3, wantHolds -/
def recHoldsRow (posOwed : Bool) (opening : Int) (throughOff matchAtOff : Nat)
    (stmtBal diffMinor : Int)
    (r1 r2 r3 : Nat × Nat × Int × Bool × Nat × Bool) : String :=
  let mkR (t : Nat × Nat × Int × Bool × Nat × Bool) : RecRow :=
    { accountId := t.1, day := epoch2026 + t.2.1, amount := t.2.2.1,
      cleared := t.2.2.2.1, clearedAt := epoch2026 + t.2.2.2.2.1, isCheckpoint := t.2.2.2.2.2 }
  let holds := recHolds 1 opening posOwed (epoch2026 + throughOff) (epoch2026 + matchAtOff)
    stmtBal diffMinor [mkR r1, mkR r2, mkR r3]
  let rc (t : Nat × Nat × Int × Bool × Nat × Bool) : String :=
    s!"{t.1}\t{t.2.1}\t{t.2.2.1}\t{bool01 t.2.2.2.1}\t{t.2.2.2.2.1}\t{bool01 t.2.2.2.2.2}"
  s!"2\t{bool01 posOwed}\t{opening}\t{throughOff}\t{matchAtOff}\t{stmtBal}\t{diffMinor}\t{rc r1}\t{rc r2}\t{rc r3}\t{bool01 holds}"

def recHoldsVectors : List String :=
  let fixed : List (Bool × Int × Nat × Nat × Int × Int × (Nat × Nat × Int × Bool × Nat × Bool) × (Nat × Nat × Int × Bool × Nat × Bool) × (Nat × Nat × Int × Bool × Nat × Bool)) := [
    -- Exact match with other-account row, after-through row, and checkpoint row ignored:
    (false, -100000, 30, 31, -80000, 0,
      (1, 15, 20000, true, 20, false), (2, 15, 99999, true, 20, false), (1, 35, 50000, true, 30, false)),
    -- Later-cleared check (day <= through, ClearedAt > matchAt): still holds!
    (false, -100000, 30, 31, -80000, 0,
      (1, 15, 20000, true, 20, false), (1, 25, -15000, true, 40, false), (1, 10, 77777, false, 10, false)),
    -- Legacy cleared-at-now fallback (r2 has ClearedAt > matchAt, stmtBal includes r2): still holds via `now`!
    (false, -100000, 30, 31, -95000, 0,
      (1, 15, 20000, true, 20, false), (1, 25, -15000, true, 40, false), (1, 10, 5000, true, 10, true)),
    -- Accepted difference (diffMinor != 0):
    (false, -100000, 30, 31, -80500, -500,
      (1, 15, 20000, true, 20, false), (1, 10, 0, false, 10, false), (2, 10, 5000, true, 10, false)),
    -- Positive-owed liability sign convention (InflowSign < 0):
    (true, 100000, 30, 31, -80000, 0,
      (1, 15, -20000, true, 20, false), (1, 25, 15000, true, 40, false), (2, 15, 9999, true, 15, false)),
    -- Broken match (amount changed after reconcile):
    (false, -100000, 30, 31, -80000, 0,
      (1, 15, 25000, true, 20, false), (1, 25, -15000, true, 40, false), (2, 15, 9999, true, 15, false))
  ]
  let rands := (randoms 30306 34).map fun seed =>
    let part (k : Nat) := next (seed + 29 * k) / 2 ^ 20
    let posOwed := part 1 % 2 == 0
    let opening : Int := if posOwed then Int.ofNat (((part 2 % 200) + 10) * 1000) else -Int.ofNat (((part 2 % 200) + 10) * 1000)
    let throughOff := 30
    let matchAtOff := 35
    let r1 := (1, part 3 % 35, Int.ofNat ((part 4 % 40) * 1000) - 20000, part 5 % 3 != 0, part 6 % 50, part 7 % 8 == 0)
    let r2 := (if part 8 % 4 = 0 then 2 else 1, part 9 % 40, Int.ofNat ((part 10 % 40) * 1000) - 20000, part 11 % 3 != 0, part 12 % 50, part 13 % 8 == 0)
    let r3 := (1, part 14 % 30, Int.ofNat ((part 15 % 30) * 1000) - 15000, part 16 % 2 == 0, 45, false)
    -- Compute true `then` balance half the time so we get a balanced mix of true and false!
    let mkR (t : Nat × Nat × Int × Bool × Nat × Bool) : RecRow :=
      { accountId := t.1, day := epoch2026 + t.2.1, amount := t.2.2.1,
        cleared := t.2.2.2.1, clearedAt := epoch2026 + t.2.2.2.2.1, isCheckpoint := t.2.2.2.2.2 }
    let (th, _) := [mkR r1, mkR r2, mkR r3].foldl (recStep 1 (epoch2026 + throughOff) (epoch2026 + matchAtOff)) (opening, opening)
    let diff : Int := if part 17 % 3 = 0 then Int.ofNat (part 18 % 500) - 250 else 0
    let exactStmt := (if posOwed then -th else th) + diff
    let stmtBal := if part 19 % 2 = 0 then exactStmt else exactStmt + 100
    (posOwed, opening, throughOff, matchAtOff, stmtBal, diff, r1, r2, r3)
  (fixed ++ rands).map fun (po, op, th, ma, sb, df, r1, r2, r3) =>
    recHoldsRow po op th ma sb df r1 r2 r3

/-- Kind 3 (9 fields): `reconcile.Record` and `reconcile.Undo`.
3, initCount, stepDays, evOff, wantLen, wantFirstOff, wantLastOff, wantUndoOk, wantUndoPoppedOff -/
def recHistRow (initCount stepDays evOff : Nat) : String :=
  let hist := (List.range initCount).map fun i => 10 + i * stepDays
  let recd := recordHistory hist evOff
  let firstOff := recd.head?.getD 0
  let lastOff := recd.getLast?.getD 0
  let (uOk, uPop) := match undoHistory recd with
    | some (_, popped) => (true, popped)
    | none => (false, 0)
  s!"3\t{initCount}\t{stepDays}\t{evOff}\t{recd.length}\t{firstOff}\t{lastOff}\t{bool01 uOk}\t{uPop}"

def recHistVectors : List String :=
  let cases : List (Nat × Nat × Nat) := [
    (0,  30, 50),   -- empty -> 1 entry
    (3,  30, 100),  -- append newest
    (3,  30, 25),   -- insert earlier between existing
    (3,  30, 5),    -- insert before oldest
    (3,  30, 40),   -- duplicate through date
    (35, 10, 400),  -- reaches exact MaxHistory = 36
    (36, 10, 400),  -- exceeds MaxHistory = 36 -> drops oldest (10 -> 20)
    (36, 10, 5),    -- inserting before oldest when full drops the inserted oldest!
    (36, 10, 150)   -- inserting in middle when full drops oldest (10 -> 20)
  ]
  cases.map fun (c, s, e) => recHistRow c s e

/-! ### 4. `loan-pages-transfer.tsv` -/

/-- 31 fields: the loan as in `bookingRow`, three entries it has, the payment, and then the stated
balance before and after, and the interest and escrow entry of each month from February to April. -/
def transferRow (curId opening apr1Bps rateChangeOff apr2Bps minPay includes confirmedOff todayOff payOff payAmt : Nat)
    (t1 t2 t3 : Nat × Nat × Nat × Nat) : String :=
  let confirmedDay := if confirmedOff = 0 then 0 else epoch2026 + confirmedOff
  let confirmedMonth := if confirmedOff = 0 then 0 else off2026ToYM confirmedOff
  let rows : List BookRow :=
    ([ (1, t1), (2, t2), (3, t3) ].filterMap fun (idx, (d, k, a, f)) => mkBookRow idx d k a f)
  let b : LoanBook :=
    { opening := -(opening : Int), confirmedDay := confirmedDay, minPay := minPay, includes := includes,
      rateOn := fun d => if rateChangeOff > 0 && epoch2026 + rateChangeOff ≤ d then apr2Bps else apr1Bps,
      rows := rows }
  let pay : BookRow := { id := 9, day := epoch2026 + payOff, month := off2026ToYM payOff, kind := .payment,
                         stated := (payAmt : Int), cleared := false, isTransfer := true, byPerson := false }
  let (before, _, after) := savedTransferToLoan confirmedMonth b pay (epoch2026 + todayOff)
  let left := savedRows confirmedMonth b pay
  let share (k : PartKind) (m : Nat) : Int := shareStated left k (off2026ToYM (serialDay 2026 m 1 - epoch2026))
  let tCols (t : Nat × Nat × Nat × Nat) : String := s!"{t.1}\t{t.2.1}\t{t.2.2.1}\t{t.2.2.2}"
  s!"{curId}\t{opening}\t{apr1Bps}\t{rateChangeOff}\t{apr2Bps}\t{minPay}\t{includes}\t{confirmedOff}\t{todayOff}\t{payOff}\t{payAmt}\t{tCols t1}\t{tCols t2}\t{tCols t3}\t{before}\t{after}\t{share .interest 2}\t{share .interest 3}\t{share .interest 4}\t{share .included 2}\t{share .included 3}\t{share .included 4}"

def transferVectors : List String :=
  let off (m d : Nat) : Nat := serialDay 2026 m d - epoch2026
  let z : Nat × Nat × Nat × Nat := (0, 0, 0, 0)
  let today := off 4 28
  let fixed : List String := [
    -- First payment of the month: $16,200.00 at 7.4% bears $99.90.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 4 18) 62000 z z z,
    -- The same with escrow in it, and a payment too small to have any.
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 18) 62000 z z z,
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 18) 5000 z z z,
    -- In parts: the one that completes it brings the escrow, also when a part before it is entered later; one on
    -- top brings none, and what was booked before keeps its amount.
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 18) 31000 (off 4 3, 1, 31000, 0) (off 4 3, 3, 9990, 0) z,
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 18) 30999 (off 4 3, 1, 31000, 0) (off 4 3, 3, 9990, 0) z,
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 3) 31000 (off 4 18, 1, 31000, 0) (off 4 18, 3, 9990, 0) z,
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 20) 20000 (off 4 3, 1, 62000, 0) (off 4 3, 3, 9990, 0) (off 4 3, 4, 10000, 0),
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 20) 62000 (off 4 3, 1, 62000, 0) (off 4 3, 3, 9990, 0) (off 4 3, 4, 8000, 0),
    transferRow 0 1620000 740 0 0 62000 10000 0 today (off 4 3) 62000 (off 4 20, 1, 62000, 0) (off 4 20, 3, 9990, 0) (off 4 20, 4, 8000, 0),
    -- Second payment of a month whose interest is booked, on a later and on an earlier day.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 4 20) 20000 (off 4 10, 1, 62000, 0) (off 4 10, 3, 9990, 0) z,
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 4 5) 20000 (off 4 10, 1, 62000, 0) (off 4 10, 3, 9990, 0) (off 4 7, 2, 300000, 0),
    -- Second payment of a month from before interest was booked: still none.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 4 20) 20000 (off 4 10, 1, 62000, 0) z z,
    -- Paid for February after March was booked: March is worked out anew, or stays when corrected or cleared.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 2 15) 62000 (off 3 15, 1, 62000, 0) (off 3 15, 3, 9990, 0) z,
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 2 15) 62000 (off 3 15, 1, 62000, 0) (off 3 15, 3, 8500, 2) z,
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 2 15) 62000 (off 3 15, 1, 62000, 0) (off 3 15, 3, 9990, 1) z,
    -- A corrected share in the month itself.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 3 5) 20000 (off 3 15, 1, 62000, 0) (off 3 15, 3, 8500, 2) z,
    -- No rate; paid off; paid before the debt was confirmed; a day after today.
    transferRow 0 1620000 0 0 0 62000 0 0 today (off 4 18) 62000 z z z,
    transferRow 0 50000 740 0 0 62000 0 0 today (off 4 18) 62000 (off 3 15, 1, 62000, 0) z z,
    transferRow 0 1620000 740 0 0 62000 0 (off 4 20) today (off 4 18) 62000 z z z,
    transferRow 0 1620000 740 0 0 62000 0 0 (off 4 10) (off 4 18) 62000 z z z,
    -- The lender charged the interest already.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 4 18) 62000 (off 4 2, 2, 9912, 0) z z,
    -- Two months without a payment, and a rate that starts between them.
    transferRow 0 1620000 740 0 0 62000 0 0 today (off 4 18) 62000 (off 2 15, 1, 62000, 0) (off 2 15, 3, 9990, 0) z,
    transferRow 0 1620000 740 (off 4 1) 900 62000 0 0 today (off 4 18) 62000 (off 3 15, 1, 62000, 0) (off 3 15, 3, 9990, 0) z,
    transferRow 0 1620000 740 (off 3 1) 900 62000 0 0 today (off 2 18) 62000 (off 3 15, 1, 62000, 0) (off 3 15, 3, 12150, 0) z,
    -- No decimals, and three.
    transferRow 1 2000000 350 0 0 60000 0 0 today (off 4 18) 60000 z z z,
    transferRow 2 10000000 525 0 0 350000 50000 0 today (off 4 18) 350000 z z z ]
  let rands := (randoms 70707 60).map fun seed =>
    let part (k : Nat) := next (seed + 19 * k) / 2 ^ 20
    let opening := ((part 2 % 3000) + 100) * 1000
    let apr1 := if part 3 % 8 = 0 then 0 else (part 3 % 1200) + 100
    let rcOff := if part 4 % 3 = 0 then off 3 ((part 5 % 28) + 1) else 0
    let minPay := max 1000 (opening / 30)
    let includes := if part 9 % 3 = 0 then minPay / 5 else 0
    let confOff := if part 10 % 3 = 0 then off 2 ((part 10 % 28) + 1) else 0
    let d := off 3 ((part 12 % 31) + 1)
    let flags := if part 16 % 5 = 0 then 1 else if part 16 % 5 = 1 then 2 else 0
    let t2 := if part 17 % 4 = 0 then z else (d, 3, max 1 (Amortize.interest (max 100 apr1) 120000 opening), flags)
    let t3 := if includes > 0 then (d, 4, includes, 0) else if part 18 % 3 = 0 then (off 4 3, 2, max 1 (opening / 200), 0) else z
    let payOff := off (2 + part 11 % 3) ((part 13 % 28) + 1)
    let payAmt := if part 14 % 3 = 0 then minPay / 4 + 1 else minPay + (part 14 % 10000)
    transferRow (part 1 % 3) opening apr1 rcOff (if rcOff > 0 then (part 6 % 1200) + 100 else 0)
      minPay includes confOff today payOff payAmt (d, 1, minPay + (part 15 % 10000), 0) t2 t3
  fixed ++ rands

def main (args : List String) : IO Unit := do
  write args "loan-pages-terms.tsv" termsVectors
  write args "loan-pages-payments.tsv" paymentsVectors
  write args "loan-pages-booking.tsv" (bookingVectors ++ creditVectors ++ recHoldsVectors ++ recHistVectors)
  write args "loan-pages-transfer.tsv" transferVectors
