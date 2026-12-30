/-
SPDX-License-Identifier: MIT

Writes test vectors for internal/repay (within-day order and loan interest ahead) and
internal/kernelread/dues (bill-triggered workflow stopping when a debt is paid off).
-/
import CashFlux.DaysAhead
import CashFlux.Testing

open CashFlux.Testing CashFlux.DaysAhead

/-- Kind 0 (same-day order): `0\towed\tautoAsk\txfer\tmanAsk\tautoPaid\tmanPaid\tendOwed` -/
def sameDayLines : List String :=
  let fixed : List (Nat × Nat × Nat × Nat) :=
    [(100, 60, 50, 70), (100, 0, 50, 70), (100, 100, 50, 70), (50, 80, 30, 40), (300, 80, 100, 80)]
  let rand := (randoms 101 120).map fun seed =>
    let s1 := next seed
    let s2 := next s1
    let s3 := next s2
    let owed := draw seed 20 + 1
    let autoAsk := draw s1 15 + 1
    let xfer := draw s2 15 + 1
    let manAsk := draw s3 15 + 1
    (owed, autoAsk, xfer, manAsk)
  (fixed ++ rand).map fun (owed, autoAsk, xfer, manAsk) =>
    let r := sameDay owed autoAsk xfer manAsk
    s!"0\t{owed}\t{autoAsk}\t{xfer}\t{manAsk}\t{r.autoPaid}\t{r.manPaid}\t{r.owed}"

/-- Kind 1 (loan interest ahead, 3 months):
`1\towed\trate\tm1:x1:b1:a1 m2:x2:b2:a2 m3:x3:b3:a3\tp1 p2 p3\ti1 i2 i3\tendOwed` -/
def loanLines : List String :=
  let row (owed rate : Nat) (ms : List LoanMonth) : String :=
    let (steps, last) := loanRun rate ⟨owed, 0⟩ ms
    let inp := ms.map fun m => s!"{m.month}:{m.xferBefore}:{m.billAsk}:{if m.autopost then 1 else 0}"
    let paid := steps.map fun st => toString st.billPaid
    let intr := steps.map fun st => toString st.interestFirst
    s!"1\t{owed}\t{rate}\t{" ".intercalate inp}\t{" ".intercalate paid}\t{" ".intercalate intr}\t{last.owed}"
  let fixed : List String :=
    [ row 100000 600 [⟨1, 0, 50000, false⟩, ⟨2, 20000, 50000, false⟩, ⟨3, 0, 50000, false⟩],
      row 100000 600 [⟨1, 30000, 40000, true⟩, ⟨2, 0, 40000, true⟩, ⟨3, 0, 40000, true⟩],
      row 50000 1200 [⟨1, 0, 20000, false⟩, ⟨3, 0, 20000, false⟩, ⟨4, 10000, 20000, false⟩] ]
  let rand := (randoms 103 120).map fun seed => Id.run do
    let mut s := next seed
    let owed := (draw seed 20 + 50) * 100
    let rate := if seed % 6 = 0 then 0 else (s / 2 ^ 20 % 1800) + 100
    let ask := (draw (next s) 15 + 5) * 100
    let auto := s / 2 ^ 27 % 2 = 0
    let mut ms : List LoanMonth := []
    let mut m := 0
    for _ in [0 : 3] do
      s := next s
      let gap := if s / 2 ^ 24 % 4 = 0 then 2 else 1
      m := m + gap
      let s1 := next s
      let xfer := if s1 / 2 ^ 25 % 3 = 0 then (draw s1 12 + 1) * 100 else 0
      ms := ms ++ [⟨m, xfer, ask, auto⟩]
      s := s1
    return row owed rate ms
  fixed ++ rand

/-- Kind 2 (workflow stop in `dues.Book.started`, 5 months):
`2\towed\tautoAsk\twfAmt\tschedAmt\twfMonths\tbillAmounts` -/
def workflowLines : List String :=
  let row (owed autoAsk wfAmt schedAmt : Nat) : String :=
    let (kept, bills) := startedDebt owed autoAsk wfAmt schedAmt 5
    let wfMonths := kept.filterMap fun mv => mv.bill.map Prod.snd
    let wfText := " ".intercalate (wfMonths.map toString)
    let billText := " ".intercalate (bills.map toString)
    s!"2\t{owed}\t{autoAsk}\t{wfAmt}\t{schedAmt}\t{wfText}\t{billText}"
  let fixed : List String :=
    [ row 18000 5000 5000 0,
      row 30000 8000 10000 0,
      row 30000 8000 4000 5000,
      row 5000 8000 5000 5000 ]
  let rand := (randoms 107 100).map fun seed =>
    let s1 := next seed
    let s2 := next s1
    let s3 := next s2
    let owed := (draw seed 18 + 1) * 100
    let autoAsk := (draw s1 10 + 1) * 100
    let wfAmt := (draw s2 10 + 1) * 100
    let schedAmt := if s3 / 2 ^ 25 % 2 = 0 then (draw s3 10 + 1) * 100 else 0
    row owed autoAsk wfAmt schedAmt
  fixed ++ rand

def main (args : List String) : IO Unit :=
  write args "days-ahead.tsv" (sameDayLines ++ loanLines ++ workflowLines)
