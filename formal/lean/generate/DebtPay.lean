/-
SPDX-License-Identifier: MIT

Writes test vectors for debt payment allocation and period aggregation
(internal/debtpay, Allocate and Aggregate).
-/
import CashFlux.DebtPay
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.DebtPay

/-- Amortized + card + statement + aggregate test vectors.
Format:
kind(0=amort,1=card,2=stmt), payment, balance, aprBps, sPrin, sInt, sFees, sEscrow,
wantPrin, wantInt, wantFees, wantEscrow, wantOverpay,
aggCash, aggPrin, aggInt, aggFees (for a 2-payment period combining this + card payment). -/
def debtPayVectors : List String :=
  let tieEdges : List (Nat × Nat × Nat) :=
    [ (10000, 10000, 600),
      (10000, 1000, 60),    -- 60000 / 120000 = 0.5 -> tie to even (0)
      (10000, 3000, 60),    -- 180000 / 120000 = 1.5 -> tie to even (2)
      (10000, 5000, 60),    -- 300000 / 120000 = 2.5 -> tie to even (2)
      (10000, 7000, 60),    -- 420000 / 120000 = 3.5 -> tie to even (4)
      (500, 1000000, 2400), -- interest > payment -> capped at payment
      (50000, 10000, 0),    -- zero APR + overpayment
      (25000, 0, 1200) ]    -- zero balance -> full overpayment
  let tieRows := tieEdges.map fun (p, b, r) =>
    let a := allocateAmortized p b r
    let c := allocateCard p b
    let agg := aggregate [a, c]
    s!"0\t{p}\t{b}\t{r}\t0\t0\t0\t0\t{a.principal}\t{a.interest}\t{a.fees}\t{a.escrow}\t{a.overpayment}\t{agg.cashPaid}\t{agg.principal}\t{agg.interest}\t{agg.fees}"
  let randomRows := (randoms 501 1500).map fun s =>
    let kind := s % 3
    let payment := draw (next s) 28 + 1
    let balance := draw (next (s + 1)) 30
    let aprBps := if (s / 7) % 8 = 0 then 0 else draw (next (s + 2)) 13
    if kind = 0 then
      let a := allocateAmortized payment balance aprBps
      let c := allocateCard payment balance
      let agg := aggregate [a, c]
      s!"0\t{payment}\t{balance}\t{aprBps}\t0\t0\t0\t0\t{a.principal}\t{a.interest}\t{a.fees}\t{a.escrow}\t{a.overpayment}\t{agg.cashPaid}\t{agg.principal}\t{agg.interest}\t{agg.fees}"
    else if kind = 1 then
      let a := allocateCard payment balance
      let agg := aggregate [a]
      s!"1\t{payment}\t{balance}\t0\t0\t0\t0\t0\t{a.principal}\t{a.interest}\t{a.fees}\t{a.escrow}\t{a.overpayment}\t{agg.cashPaid}\t{agg.principal}\t{agg.interest}\t{agg.fees}"
    else
      let sp := next (s + 3) % (payment + 1)
      let rem1 := payment - sp
      let si := next (s + 4) % (rem1 + 1)
      let rem2 := rem1 - si
      let sf := next (s + 5) % (rem2 + 1)
      let se := rem2 - sf
      let a := allocateStatement payment balance sp si sf se
      let b2 := allocateCard payment balance
      let agg := aggregate [a, b2]
      s!"2\t{payment}\t{balance}\t0\t{sp}\t{si}\t{sf}\t{se}\t{a.principal}\t{a.interest}\t{a.fees}\t{a.escrow}\t{a.overpayment}\t{agg.cashPaid}\t{agg.principal}\t{agg.interest}\t{agg.fees}"
  tieRows ++ randomRows

def main (args : List String) : IO Unit := do
  write args "debt-pay.tsv" debtPayVectors
