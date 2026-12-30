/-
SPDX-License-Identifier: MIT

Writes deterministic proved test vectors for CashFlux.SharedCosts:
- shared-costs-splits.tsv: transaction share splits (`tx`), household cost splits (`hh`),
  and receipt split proposals (`rc`).
- shared-costs-settle.tsv: settle balances + round-trip payments (`bal`) and household
  net-worth ownership splits (`worth`).
- shared-costs-reports.tsv: report list conservation + missing FX rates (`list`) and
  largest-N collapse (`largest`).
- shared-costs-tax.tsv: estimated tax (`tax`, row 15: safe-harbor threshold edges,
  refunds, withholding above tax, nothing earned, leap year, day 31, missing rates,
  large amounts) plus slice-8 health/credit-health primitives (`level`, `ctarget`, `months`).
-/
import CashFlux.SharedCosts
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Allocation CashFlux.Lookback CashFlux.Settle CashFlux.SharedCosts

private def bit (b : Bool) : Nat := if b then 1 else 0

private def fmtOptInt : Option Int → String
  | none => "N"
  | some v => toString v

private def fmtNats (xs : List Nat) : String :=
  ",".intercalate (xs.map toString)

private def fmtInts (xs : List Int) : String :=
  ",".intercalate (xs.map toString)

/-! ### 1. `shared-costs-splits.tsv` -/

/-- `tx` row: tx \t cur \t bookedSign \t whole \t shares(csv, N=empty) \t amounts \t rest \t over -/
private def txSplitRows : List String :=
  let mk (cur : String) (neg : Bool) (whole : Nat) (shares : List (Option Int)) : String :=
    let res := txCheckSplit whole shares
    let shStr := ",".intercalate (shares.map fmtOptInt)
    s!"tx\t{cur}\t{if neg then -1 else 1}\t{whole}\t{shStr}\t{fmtNats res.amounts}\t{res.rest}\t{res.over}"
  let edges : List String :=
    [ -- 33.33% three times (table 2 row 9: missing 0.01% stays in Rest!)
      mk "USD" true 10000 [some 3333, some 3333, some 3333],
      mk "USD" true 100 [some 3333, some 3333, some 3333],
      mk "USD" true 1 [some 3333, some 3333, some 3333],
      -- Exact 100.00%
      mk "USD" true 10000 [some 3333, some 3333, some 3334],
      mk "USD" false 100 [some 3333, some 3333, some 3334],
      mk "JPY" true 100 [some 3333, some 3333, some 3334],
      mk "KWD" true 100000 [some 3333, some 3333, some 3334],
      -- Over 100% (table 2 row 9)
      mk "USD" true 10000 [some 6000, some 6000],
      mk "USD" true 10000 [some 3334, some 3334, some 3334],
      mk "USD" true 10001 [some 5000, some 5001],
      mk "JPY" true 333 [some 7000, some 7000],
      mk "KWD" true 12345 [some 5000, some 5000, some 5000],
      -- Empty line gets exact rest
      mk "USD" true 10000 [some 3333, some 3333, none],
      mk "USD" true 100 [some 5000, none, some 2500],
      mk "JPY" true 7 [some 3333, none],
      mk "KWD" true 999999 [some 2500, none, some 2500],
      -- Negative and zero shares
      mk "USD" true 10000 [some (-500), some 5000, some 5000],
      mk "USD" true 10000 [some 0, some 10000],
      -- Large amounts (1e12 minor units)
      mk "USD" true 1000000000000 [some 3333, some 3333, some 3334],
      mk "USD" true 1000000000000 [some 6000, some 6000] ]
  let curs := #["USD", "JPY", "KWD"]
  let rand : List String := (randoms 1601 55).map fun s =>
    let cur := curs[s % 3]!
    let neg := (s / 3) % 4 != 0
    let whole : Nat := draw (next s) 24 + 1
    let k : Nat := (s / 12) % 3 + 2
    let mode := (s / 36) % 4
    let shares : List (Option Int) :=
      if mode = 0 then
        -- sums to 10000
        let a := (next (s + 1)) % 9000 + 1
        let b := if k = 2 then 10000 - a else (next (s + 2)) % (10000 - a)
        if k = 2 then [some (a : Int), some (b : Int)]
        else [some (a : Int), some (b : Int), some ((10000 - a - b) : Int)]
      else if mode = 1 then
        -- under 10000 with empty last line
        let a := (next (s + 1)) % 4500 + 1
        let b := (next (s + 2)) % 4500 + 1
        if k = 2 then [some (a : Int), none]
        else [some (a : Int), some (b : Int), none]
      else if mode = 2 then
        -- over 10000
        let a := (next (s + 1)) % 8000 + 4000
        let b := (next (s + 2)) % 8000 + 4000
        [some (a : Int), some (b : Int)]
      else
        -- under 10000 without empty line
        let a := (next (s + 1)) % 4500 + 1
        let b := (next (s + 2)) % 4500 + 1
        [some (a : Int), some (b : Int)]
    mk cur neg whole shares
  edges ++ rand

/-- `hh` row: hh \t cur \t amount \t weights(csv) \t parts(csv) \t explained -/
private def hhSplitRows : List String :=
  let mk (cur : String) (amt : Nat) (ws : List Nat) : String :=
    let ps := householdDivide amt ws
    let exp := explains amt ws ps
    s!"hh\t{cur}\t{amt}\t{fmtNats ws}\t{fmtNats ps}\t{bit exp}"
  let edges : List String :=
    [ mk "USD" 100 [1, 1, 1],
      mk "USD" 2 [1, 1, 1],
      mk "JPY" 100 [1, 1, 1],
      mk "KWD" 10000 [1, 1, 1],
      mk "USD" 100 [1, 2, 4],
      mk "USD" 100 [1, 1, 4],
      mk "USD" 400 [0, 1, 3],
      mk "USD" 1000 [333, 333, 334],
      mk "KWD" 999999 [333, 333, 334],
      mk "JPY" 777 [1000, 1000, 1000],
      mk "USD" 1000000000000 [1, 2, 3],
      mk "USD" 100 [0, 1, 0] ]
  let curs := #["USD", "JPY", "KWD"]
  let rand : List String := (randoms 1602 45).map fun s =>
    let cur := curs[s % 3]!
    let amt : Nat := draw (next s) 22 + 10
    let w0 := (next (s + 1)) % 1001
    let w1 := (next (s + 2)) % 1000 + 1
    let w2 := (next (s + 3)) % 1001
    mk cur amt [w0, w1, w2]
  edges ++ rand

private def noteCode : ReceiptNote → Nat
  | .clean => 0
  | .overReceipt => 1
  | .underReceipt => 2
  | .unmatchedRemainder => 3

/-- `rc` row: rc \t targetCur \t targetCat \t targetAmt \t items(cat:cur:amt;...) \t ok \t splits(cat:amt;...) \t rem \t matched \t note -/
private def receiptRows : List String :=
  let mk (cur cat : String) (amt : Int) (items : List ReceiptLine) : String :=
    let inStr := ";".intercalate (items.map fun it => s!"{it.cat}:{it.cur}:{it.amount}")
    match receiptPropose items amt cur cat with
    | none => s!"rc\t{cur}\t{cat}\t{amt}\t{inStr}\t0\t\t0\t0\t0"
    | some p =>
      let spStr := ";".intercalate (p.splits.map fun (c, a) => s!"{c}:{a}")
      s!"rc\t{cur}\t{cat}\t{amt}\t{inStr}\t1\t{spStr}\t{p.remainder}\t{p.matched}\t{noteCode p.note}"
  let edges : List String :=
    [ -- Clean exact match
      mk "USD" "other" (-1000) [⟨"food", "USD", 600⟩, ⟨"home", "USD", 400⟩],
      -- Tax/shipping shortfall (underReceipt)
      mk "USD" "other" (-1080) [⟨"food", "USD", 600⟩, ⟨"home", "USD", 400⟩],
      -- Overstated receipt -> opposite-sign remainder + overReceipt note (table 2 row 9)
      mk "USD" "other" (-800) [⟨"food", "USD", 600⟩, ⟨"home", "USD", 400⟩],
      -- Discount inside matched category + opposite-sign remainder when unmatched discount
      mk "USD" "other" (-700) [⟨"food", "USD", 900⟩, ⟨"", "USD", -200⟩],
      -- Discount wiping a category to <= 0 (dropped)
      mk "USD" "other" (-500) [⟨"food", "USD", 300⟩, ⟨"food", "USD", -300⟩, ⟨"home", "USD", 400⟩],
      -- Negative statement lines (lineSign = -1)
      mk "USD" "other" (-1000) [⟨"food", "USD", -600⟩, ⟨"home", "USD", -350⟩],
      -- Income target (positive)
      mk "USD" "other" 1500 [⟨"bonus", "USD", 1000⟩, ⟨"tip", "USD", 500⟩],
      -- Zero target with matched line -> opposite-sign remainder + overReceipt note
      mk "USD" "other" 0 [⟨"food", "USD", 200⟩],
      -- Currency mismatch -> rejected
      mk "USD" "other" (-1000) [⟨"food", "EUR", 600⟩, ⟨"home", "USD", 400⟩],
      -- Empty items -> rejected
      mk "USD" "other" (-1000) [],
      -- All unmatched -> rejected
      mk "USD" "other" (-1000) [⟨"", "USD", 600⟩, ⟨"other", "USD", 400⟩],
      -- JPY and KWD
      mk "JPY" "other" (-1500) [⟨"food", "JPY", 900⟩, ⟨"home", "JPY", 500⟩],
      mk "KWD" "other" (-12345) [⟨"food", "KWD", 7000⟩, ⟨"home", "KWD", 4000⟩],
      -- Large amount
      mk "USD" "other" (-1000000000000) [⟨"food", "USD", 600000000000⟩, ⟨"home", "USD", 399999999999⟩] ]
  let cats := #["food", "home", "books", "", "other"]
  let curs := #["USD", "JPY", "KWD"]
  let rand : List String := (randoms 1603 80).map fun s =>
    let cur := curs[s % 3]!
    let mag : Int := (draw (next s) 18 : Nat) + 1
    let tgtAmt := if (s / 3) % 5 == 0 then mag else -mag
    let k := (s / 15) % 5 + 1
    let items : List ReceiptLine := (List.range k).map fun i =>
      let si := next (s + i * 17 + 1)
      let cat := cats[si % 5]!
      let lineCur := if (si / 5) % 12 == 0 then "EUR" else cur
      let lmag : Int := (draw (next (si + 1)) 17 : Nat) + 1
      let lamt := if (si / 7) % 6 == 0 then -lmag else lmag
      ⟨cat, lineCur, lamt⟩
    mk cur "other" tgtAmt items
  edges ++ rand

/-! ### 2. `shared-costs-settle.tsv` -/

/-- `bal` row: bal \t cur \t entries(isPay:payer:b1=a1,b2=a2;...) \t balances(p:paid:part:gave:got:net;...) \t payments(from>to:amt,...) -/
private def settleRows : List String :=
  let mk (cur : String) (entries : List PaidEntry) : String :=
    let inStr := ";".intercalate (entries.map fun e =>
      let pts := ",".intercalate (e.parts.map fun (b, a) => s!"{b}={a}")
      s!"{bit e.isPayment}:{e.payer}:{pts}")
    let ps := peopleOf entries
    -- Sort participant IDs ascending to match settle.Balances lexicographic sort for "p0".."p4"
    let psSorted := Settle.sorted (fun a b => decide (a < b)) ps
    let bals := psSorted.map fun p =>
      let pd := personPaid p entries
      let pt := personPart p entries
      let gv := personGave p entries
      let gt := personGot p entries
      let nt := personNet p entries
      (p, pd, pt, gv, gt, nt)
    let balStr := ";".intercalate (bals.map fun (p, pd, pt, gv, gt, nt) => s!"{p}:{pd}:{pt}:{gv}:{gt}:{nt}")
    let nets := bals.map fun x => x.2.2.2.2.2
    let pays := Settle.payments nets
    let idOf (idx : Nat) : Nat := psSorted.getD idx 0
    let payStr := ",".intercalate (pays.map fun (f, t, a) => s!"{idOf f}>{idOf t}:{a}")
    s!"bal\t{cur}\t{inStr}\t{balStr}\t{payStr}"
  let edges : List String :=
    [ mk "USD" [⟨0, [(0, 34), (1, 33), (2, 33)], false⟩, ⟨1, [(0, 10)], false⟩, ⟨2, [(0, 33)], true⟩],
      mk "JPY" [⟨0, [(0, 500), (1, 500)], false⟩, ⟨1, [(0, 500)], true⟩],
      mk "KWD" [⟨0, [(0, 334), (1, 333), (2, 333)], false⟩, ⟨1, [(0, 100), (2, 100)], false⟩],
      mk "USD" [⟨0, [(1, 1000000000000)], false⟩, ⟨1, [(2, 500000000000)], false⟩],
      mk "USD" [⟨0, [(0, 0), (1, 0)], false⟩] ]
  let curs := #["USD", "JPY", "KWD"]
  let rand : List String := (randoms 1604 80).map fun s =>
    let cur := curs[s % 3]!
    let k := (s / 3) % 5 + 1
    let entries : List PaidEntry := (List.range k).map fun i =>
      let si := next (s + i * 29 + 1)
      let isPay := (si % 4 == 0)
      let payer := (si / 4) % 4
      if isPay then
        let to := (payer + 1 + (si / 16) % 3) % 4
        let amt := draw (next (si + 1)) 16 + 1
        ⟨payer, [(to, amt)], true⟩
      else
        let amt := draw (next (si + 1)) 16 + 3
        let parts := allocate amt [1, 1, 1]
        let p0 := (si / 16) % 4
        let p1 := (p0 + 1) % 4
        let p2 := (p0 + 2) % 4
        ⟨payer, [(p0, parts.getD 0 0), (p1, parts.getD 1 0), (p2, parts.getD 2 0)], false⟩
    mk cur entries
  edges ++ rand

/-- `worth` row: worth \t accts(worth:noRate:cur:ownAct:ownId:sh1=act=pct,...;...) \t total \t shared \t m1 \t m2 \t missing -/
private def worthRows : List String :=
  let mk (accts : List WorthAccount) : String :=
    let inStr := ";".intercalate (accts.map fun a =>
      let shStr := ",".intercalate (a.shares.map fun (id, act, pct) => s!"{id}={bit act}={pct}")
      s!"{a.worth}:{bit a.noRate}:{a.currency}:{bit a.ownerActive}:{a.ownerId}:{shStr}")
    let tot := ((accts.filter fun a => !a.noRate).map (·.worth)).sum
    let lines := accts.flatMap WorthAccount.attributed
    let sumFor (id : Nat) : Int := ((lines.filter fun p => p.1 == id).map Prod.snd).sum
    let miss := accts.foldl (fun acc a => if a.noRate then insertSorted a.currency acc else acc) []
    s!"worth\t{inStr}\t{tot}\t{sumFor 0}\t{sumFor 1}\t{sumFor 2}\t{",".intercalate miss}"
  let edges : List String :=
    [ mk [⟨10000, false, "USD", true, 1, []⟩, ⟨-3000, false, "USD", true, 2, []⟩],
      mk [⟨10001, false, "USD", true, 1, [(1, true, 50), (2, true, 50)]⟩],
      mk [⟨10000, false, "USD", true, 1, [(1, true, 40), (2, true, 30)]⟩],
      mk [⟨10000, false, "USD", true, 1, [(1, true, 50), (3, false, 50)]⟩],
      mk [⟨5000, true, "BHD", true, 1, [(1, true, 50), (2, true, 50)]⟩, ⟨2000, false, "USD", false, 3, []⟩] ]
  let rand : List String := (randoms 1605 30).map fun s =>
    let a1w : Int := (draw (next s) 18 : Nat)
    let a2w : Int := -((draw (next (s + 1)) 16 : Nat) : Int)
    let p1 : Int := ((s / 3) % 70 + 1 : Nat)
    let p2 : Int := ((s / 7) % (100 - p1.natAbs) : Nat)
    let p3 : Int := 100 - p1 - p2
    let nr := (s % 5 == 0)
    let sh := if p3 > 0 then [(1, true, p1), (2, true, p2), (3, false, p3)] else [(1, true, p1), (2, true, p2)]
    mk [⟨a1w, false, "USD", true, 1, sh⟩,
        ⟨a2w, nr, if nr then "CHF" else "USD", true, 2, []⟩]
  edges ++ rand

/-! ### 3. `shared-costs-reports.tsv` -/

/-- `list` row: list \t rows(key:noRate:amt:before;...) \t rated(key:amt;...) \t total \t missing -/
private def reportListRows : List String :=
  let mk (rows : List RepRow) : String :=
    let res := buildReportList rows
    let inStr := ";".intercalate (rows.map fun r => s!"{r.key}:{r.noRate}:{r.amount}:{r.before}")
    let outStr := ";".intercalate (res.rated.map fun (k, a) => s!"{k}:{a}")
    s!"list\t{inStr}\t{outStr}\t{res.total}\t{",".intercalate res.missing}"
  let edges : List String :=
    [ mk [],
      mk [⟨"food", "", 5000, 0⟩, ⟨"rent", "", 120000, 0⟩],
      mk [⟨"food", "", 5000, 0⟩, ⟨"", "JPY", 900, 0⟩, ⟨"", "BHD", 400, 0⟩],
      mk [⟨"food", "", 5000, 0⟩, ⟨"rent", "", 0, 0⟩, ⟨"", "CHF", 0, 0⟩] ]
  let cats := #["food", "rent", "fun", "travel"]
  let unrated := #["BHD", "CHF", "JPY"]
  let rand : List String := (randoms 1606 40).map fun s =>
    let k := s % 4 + 1
    let ratedRows : List RepRow := (List.range k).map fun i =>
      let si := next (s + i * 19 + 1)
      let amt : Int := (draw (next (si + 1)) 18 : Nat) + 1
      ⟨cats[i % 4]!, "", amt, 0⟩
    let extra : List RepRow :=
      if (s / 5) % 2 == 0 then [⟨"", unrated[(s / 11) % 3]!, ((draw (next (s + 9)) 14 : Nat) + 1 : Int), 0⟩]
      else []
    mk (ratedRows ++ extra)
  edges ++ rand

/-- `largest` row: largest \t most \t items(amt:pct;...) \t out(amt:pct;...) \t sumAmt \t sumPct -/
private def largestRows : List String :=
  let mk (most : Nat) (items : List (Int × Nat)) : String :=
    let out := collapseLargest items most
    let fmt := fun xs => ";".intercalate (xs.map fun (a, p) => s!"{a}:{p}")
    s!"largest\t{most}\t{fmt items}\t{fmt out}\t{(items.map Prod.fst).sum}\t{(items.map Prod.snd).sum}"
  let edges : List String :=
    [ mk 3 [(500, 50), (300, 30), (200, 20)],
      mk 2 [(500, 50), (300, 30), (150, 15), (50, 5)],
      mk 1 [(1000, 70), (200, 20), (100, 10)] ]
  let rand : List String := (randoms 1607 30).map fun s =>
    let most := s % 4 + 1
    let k := (s / 4) % 7 + 1
    let amts : List Nat := (List.range k).map fun i => draw (next (s + i * 13 + 1)) 14 + 1
    let pcts := allocate 100 amts
    let items := (amts.zip pcts).map fun (a, p) => ((a : Int), p)
    mk most items
  edges ++ rand

/-! ### 4. `shared-costs-tax.tsv` -/

private def fmtOptNat : Option Nat → String
  | none => "N"
  | some v => toString v

/-- `tax` row (row 15 of table 2):
tax \t year \t month \t day \t income \t ded \t rateBps \t lastTax \t lastInc \t separate \t sent \t
  wantYearTax \t wantEnough \t wantSafePct \t wantSafe \t wantTarget \t wantPayment \t wantDueShare \t wantNow \t wantDue -/
private def taxRows : List String :=
  let daysInYear (y : Nat) : Nat := if y = 2024 then 366 else 365
  let dayOfYear (y m d : Nat) : Nat :=
    let mdays := if y = 2024
      then [0, 31, 60, 91, 121, 152, 182, 213, 244, 274, 305, 335]
      else [0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334]
    mdays.getD (m - 1) 0 + d
  let paymentOf (m d : Nat) : Nat :=
    if m < 4 || (m = 4 && d ≤ 15) then 1
    else if m < 6 || (m = 6 && d ≤ 15) then 2
    else if m < 9 || (m = 9 && d ≤ 15) then 3
    else 4
  let mk (y m d : Nat) (inc ded : Int) (rateBps : Nat) (lastTax lastInc : Option Nat)
      (sep : Bool) (sent : Nat) : String :=
    let days := daysInYear y
    let passed := dayOfYear y m d
    let pay := paymentOf m d
    let r := taxEstimate inc ded days passed rateBps lastTax lastInc sep pay sent
    s!"tax\t{y}\t{m}\t{d}\t{inc}\t{ded}\t{rateBps}\t{fmtOptNat lastTax}\t{fmtOptNat lastInc}\t{bit sep}\t{sent}\t{r.yearTax}\t{r.enough}\t{r.safePercent}\t{fmtOptNat r.safe}\t{r.target}\t{pay}\t{r.dueShare}\t{r.esttaxNow}\t{r.reportDue}"
  let edges : List String :=
    [ -- Safe-harbor threshold edge (joint/single: $150,000 = 15_000_000)
      mk 2026 3 18 1000000 2500 2500 (some 100000) (some 14999999) false 10000,
      mk 2026 3 18 1000000 2500 2500 (some 100000) (some 15000000) false 10000,
      mk 2026 3 18 1000000 2500 2500 (some 100000) (some 15000001) false 10000,
      -- Safe-harbor threshold edge (separate: $75,000 = 7_500_000)
      mk 2026 3 18 1000000 2500 2500 (some 100000) (some 7499999) true 10000,
      mk 2026 3 18 1000000 2500 2500 (some 100000) (some 7500000) true 10000,
      mk 2026 3 18 1000000 2500 2500 (some 100000) (some 7500001) true 10000,
      -- Nothing earned (income = 0)
      mk 2026 3 18 0 0 2500 (some 100000) (some 15000000) false 0,
      mk 2026 3 18 0 50000 2500 none none false 25000,
      -- Deductions exceed income (net loss) and exact break-even
      mk 2026 3 18 50000 80000 3000 none none false 10000,
      mk 2026 3 18 50000 50000 3000 none none false 0,
      -- One cent above break-even
      mk 2026 3 18 50001 50000 3000 none none false 0,
      -- Withholding / sent above the tax (overpayment -> esttax.Now < 0, report.Due = 0)
      mk 2026 3 18 1000000 0 2500 none none false 5000000,
      mk 2026 12 31 1000000 0 2500 none none false 225000,
      mk 2026 12 31 1000000 0 2500 none none false 225001,
      mk 2026 12 31 1000000 0 2500 none none false 224999,
      -- Day 31 boundaries & all 4 payment quarters
      mk 2026 1 31 500000 10000 2250 (some 800000) (some 20000000) false 50000,
      mk 2026 5 31 1500000 100000 2400 (some 500000) (some 10000000) false 100000,
      mk 2026 7 31 2500000 200000 3200 none none false 250000,
      mk 2026 10 31 4000000 500000 3500 (some 900000) (some 16000000) false 700000,
      -- Leap year 2024 (366 days) including Feb 29 and Dec 31
      mk 2024 2 29 600000 0 2500 none none false 0,
      mk 2024 12 31 12000000 2000000 3000 (some 2500000) (some 15000001) false 1000000,
      -- LastTax = 0 (owed nothing last year -> safe = 0, target = 0)
      mk 2026 3 18 5000000 0 3000 (some 0) (some 5000000) false 0,
      -- Large amount ($100M)
      mk 2026 12 31 10000000000 500000000 3700 (some 2000000000) (some 5000000000) false 500000000 ]
  let dates := #[(2026, 1, 1), (2026, 1, 31), (2026, 3, 18), (2026, 4, 15), (2026, 4, 16),
                 (2026, 6, 15), (2026, 6, 16), (2026, 9, 15), (2026, 9, 16), (2026, 12, 31),
                 (2024, 2, 29), (2024, 12, 31), (2025, 12, 31)]
  let rand : List String := (randoms 1608 45).map fun s =>
    let (y, m, d) := dates[s % 13]!
    let inc : Int := if (s / 13) % 7 == 0 then 0 else (draw (next s) 26 : Nat)
    let ded : Int := (draw (next (s + 1)) 24 : Nat)
    let rate := (next (s + 2)) % 9900 + 50
    let hasLT := (s / 26) % 3 != 0
    let lt := if hasLT then some (draw (next (s + 3)) 22) else none
    let sep := (s / 52) % 2 == 0
    let li := if !hasLT then none
      else if (s / 104) % 3 == 0 then some (if sep then 7500000 else 15000000)
      else if (s / 104) % 3 == 1 then some (if sep then 7500001 else 15000001)
      else some (draw (next (s + 4)) 25)
    let sent := draw (next (s + 5)) 22
    mk y m d inc ded rate lt li sep sent
  edges ++ rand

/-- Slice-8 health/credit-health rows: `level`, `ctarget`, `months`. -/
private def miscHealthRows : List String :=
  let levels : List String :=
    let keys : List (Nat × LevelKey) :=
      [(0, .savings), (1, .emergency), (2, .debt), (3, .budget), (4, .utilization), (5, .nwTrend)]
    let vals : List (Int × Int × Int × Bool) :=
      [(-50, 0, 0, false), (0, 0, 1, false), (15, 2, 3, true), (30, 3, 4, false),
       (60, 5, 5, false), (120, 7, 5, true)]
    keys.flatMap fun (kid, k) =>
      vals.map fun (v, h, l, z) =>
        let (atV, goodV) := healthLevel k v h l z
        s!"level\t{kid}\t{v}\t{h}\t{l}\t{bit z}\t{atV}\t{goodV}"
  let ctargets : List String :=
    let pairs : List (Nat × Nat × Nat) :=
      [(0, 10000, 30), (3000, 10000, 30), (3001, 10000, 30), (9999, 10000, 10),
       (100000, 10000, 30), (333, 999, 30), (1, 3, 30), (1000000000000, 1000000000000, 10)]
    let rands := (randoms 1609 30).map fun s =>
      let lim := draw (next s) 26 + 1
      let owed := draw (next (s + 1)) 27
      let pct := if s % 2 == 0 then 30 else 10
      (owed, lim, pct)
    (pairs ++ rands).map fun (o, l, p) =>
      s!"ctarget\t{o}\t{l}\t{p}\t{creditTarget o l p}"
  let months : List String :=
    let pairs : List (Int × Int × Int × Int × Int × Int) :=
      [(2025, 1, 31, 2025, 2, 28), (2025, 1, 31, 2025, 3, 31), (2024, 2, 29, 2025, 2, 28),
       (2024, 2, 29, 2025, 3, 1), (2020, 6, 15, 2026, 6, 14), (2020, 6, 15, 2026, 6, 15),
       (2026, 3, 18, 2026, 3, 18), (2019, 12, 31, 2026, 1, 1)]
    pairs.map fun (y1, m1, d1, y2, m2, d2) =>
      s!"months\t{y1}\t{m1}\t{d1}\t{y2}\t{m2}\t{d2}\t{monthsBetween y1 m1 d1 y2 m2 d2}"
  levels ++ ctargets ++ months

def main (args : List String) : IO Unit := do
  write args "shared-costs-splits.tsv" (txSplitRows ++ hhSplitRows ++ receiptRows)
  write args "shared-costs-settle.tsv" (settleRows ++ worthRows)
  write args "shared-costs-reports.tsv" (reportListRows ++ largestRows)
  write args "shared-costs-tax.tsv" (taxRows ++ miscHealthRows)
