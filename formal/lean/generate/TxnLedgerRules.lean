/-
SPDX-License-Identifier: MIT

Writes test vectors for CashFlux.TxnLedgerRules to formal/lean/vectors/txn-ledger-rules.tsv:
  kind 0: Calendar daySums (Total, In, Spent, Back) with MoneyBack, future-dated, transfers, missing rates, JPY/KWD
  kind 1: Refund offer eligibility (`LinkOffer` / `canRefundWith`) and refund cap (`Link`)
  kind 2: Purchase group totals (`Details` / `groupTotal`) across single and mixed currencies

Go test: internal/kernel/transactions/ledger_rules_model_test.go (TestLedgerRulesMatchTheProvedModel)
-/
import CashFlux.TxnLedgerRules
import CashFlux.Testing

open CashFlux.Testing CashFlux.TxnLedgerRules

private def boolNum (b : Bool) : String := if b then "1" else "0"

private def kindNum : EntryKind → String
  | .spent => "0"
  | .income => "1"
  | .moved => "2"
  | .other => "3"

private def fmtHit (h : Hit) : String :=
  s!"{kindNum h.kind}:{h.amount}:{boolNum h.future}:{boolNum h.noRate}"

private def fmtHits (hs : List Hit) : String :=
  ",".intercalate (hs.map fmtHit)

/-- Kind 0: Calendar day sums (Total, In, Spent, Back).
Format (8 cols):
0, curIdx(0=USD,1=JPY,2=KWD), hits(csv of kind:amt:future:noRate),
   wantTotal, wantIn, wantSpent, wantBack, wantHasMissing(0/1) -/
private def daySumVectors : List String :=
  let row (cur : Nat) (hs : List Hit) : String :=
    let tot := dayTotal hs
    let inc := dayIn hs
    let sp := daySpent hs
    let bk := dayBack hs
    let miss := hs.any fun h => h.noRate && !h.future && (h.kind == .spent || h.kind == .income)
    s!"0\t{cur}\t{fmtHits hs}\t{tot}\t{inc}\t{sp}\t{bk}\t{boolNum miss}"
  let edges : List String := [
    -- Ordinary spending + income on one day
    row 0 [⟨.spent, -5000, false, false⟩, ⟨.income, 12000, false, false⟩],
    -- Spending + smaller MoneyBack on same day -> net Spent
    row 0 [⟨.spent, -5000, false, false⟩, ⟨.spent, 2000, false, false⟩],
    -- Spending + larger MoneyBack on same day -> Spent=0, Back=net
    row 0 [⟨.spent, -5000, false, false⟩, ⟨.spent, 8000, false, false⟩],
    -- Exact cancel: Spending + equal MoneyBack -> Spent=0, Back=0
    row 0 [⟨.spent, -5000, false, false⟩, ⟨.spent, 5000, false, false⟩],
    -- Future-dated expense & income excluded from Total/In/Spent/Back
    row 0 [⟨.spent, -5000, true, false⟩, ⟨.income, 9000, true, false⟩],
    -- Mixed today + future-dated + missing-rate expense
    row 0 [⟨.spent, -4000, false, false⟩, ⟨.spent, -9999, true, false⟩, ⟨.spent, -2500, false, true⟩],
    -- Zero-decimal JPY large amounts with MoneyBack
    row 1 [⟨.spent, -10000000, false, false⟩, ⟨.spent, 12500000, false, false⟩, ⟨.income, 50000000, false, false⟩],
    -- Three-decimal KWD
    row 2 [⟨.spent, -125500, false, false⟩, ⟨.spent, 25500, false, false⟩, ⟨.income, 500000, false, false⟩]
  ]
  let rand := (randoms 1611 25).map fun s =>
    let step (k : Nat) : Nat := next (s + 37 * k) / 2 ^ 16
    let cur := step 1 % 3
    let n := (step 2 % 4) + 1
    let hs : List Hit := (List.range n).map fun i =>
      let k := step (10 + i) % 3
      let mag : Int := ((step (20 + i) % 100000 : Nat) : Int) + 1
      let fut := step (30 + i) % 6 == 0
      let nr := step (40 + i) % 7 == 0
      if k == 0 then ⟨.spent, -mag, fut, nr⟩
      else if k == 1 then ⟨.spent, mag, fut, nr⟩ -- MoneyBack!
      else ⟨.income, mag, fut, nr⟩
    row cur hs
  edges ++ rand

/-- Kind 1: Refund offer eligibility + link capping.
Format (11 cols):
1, curIdx(0=USD,1=JPY,2=KWD), origAmt(<0), priorRefund(>=0), candRefund(>0),
   dayDelta(cand - orig), sameCur(0/1), alreadyLinked(0/1),
   wantOffer(0/1), wantLinkOk(0/1), wantCapAmt -/
private def refundVectors : List String :=
  let row (cur : Nat) (orig prior cand dayDelta : Int) (sameCur linked : Bool) : String :=
    let off := canOfferRefund orig prior cand 0 dayDelta sameCur linked
    let cap := linkRefundCap orig prior cand sameCur linked
    let (ok, amt) := match cap with | none => (false, 0) | some a => (true, a)
    s!"1\t{cur}\t{orig}\t{prior}\t{cand}\t{dayDelta}\t{boolNum sameCur}\t{boolNum linked}\t{boolNum off}\t{boolNum ok}\t{amt}"
  let edges : List String := [
    -- Exact full refund same day
    row 0 (-10000) 0 10000 0 true false,
    -- Partial refund 1 day later, then second refund fitting remainder
    row 0 (-10000) 4000 6000 1 true false,
    -- Over-refund by 1 cent: NOT offered by LinkOffer, but Link caps to 6000!
    row 0 (-10000) 4000 6001 1 true false,
    -- Already fully refunded: neither offered nor linkable
    row 0 (-10000) 10000 1 2 true false,
    -- Refund dated BEFORE purchase (-1 day): NOT offered
    row 0 (-10000) 0 5000 (-1) true false,
    -- Different currency: neither offered nor linkable
    row 0 (-10000) 0 5000 1 false false,
    -- Candidate already linked as refund to another purchase: neither offered nor linkable
    row 0 (-10000) 0 5000 1 true true,
    -- Zero-decimal JPY large purchase
    row 1 (-5000000) 1234567 3765433 5 true false,
    -- Three-decimal KWD
    row 2 (-250000) 100000 150001 3 true false
  ]
  let rand := (randoms 1612 25).map fun s =>
    let step (k : Nat) : Nat := next (s + 47 * k) / 2 ^ 16
    let cur := step 1 % 3
    let mag : Int := ((step 2 % 100000 : Nat) : Int) + 10
    let prior : Int := if step 3 % 3 == 0 then 0 else ((step 4 % (mag.toNat + 1) : Nat) : Int)
    let cand : Int := ((step 5 % (mag.toNat + 500) : Nat) : Int) + 1
    let dd : Int := ((step 6 % 15 : Nat) : Int) - 2
    let sameCur := step 7 % 6 != 0
    let linked := step 8 % 6 == 0
    row cur (-mag) prior cand dd sameCur linked
  edges ++ rand

/-- Kind 2: Purchase group totals (`groupTotal`).
Format (4 cols):
2, items(csv of curIdx:amt), wantHasTotal(0/1), wantTotal -/
private def groupVectors : List String :=
  let row (items : List (Nat × Int)) : String :=
    let itemsStr := ",".intercalate (items.map fun p => s!"{p.1}:{p.2}")
    match groupTotal items with
    | none => s!"2\t{itemsStr}\t0\t0"
    | some tot => s!"2\t{itemsStr}\t1\t{tot}"
  let edges : List String := [
    row [(0, -5000), (0, -3000)],
    row [(0, -5000), (0, 2000)],
    row [(0, -5000), (1, -3000)], -- mixed USD + JPY -> nil!
    row [(1, -100000), (1, -250000), (1, -50000)], -- JPY
    row [(2, -125500), (2, -74500)], -- KWD
    row [(2, -100000), (0, -50000)] -- mixed KWD + USD -> nil!
  ]
  let rand := (randoms 1613 15).map fun s =>
    let step (k : Nat) : Nat := next (s + 61 * k) / 2 ^ 16
    let c0 := step 1 % 3
    let mixed := step 2 % 3 == 0
    let n := (step 3 % 3) + 2
    let items := (List.range n).map fun i =>
      let c := if mixed && i == n - 1 then (c0 + 1) % 3 else c0
      let amt : Int := -(((step (10 + i) % 50000 : Nat) : Int) + 1)
      (c, amt)
    row items
  edges ++ rand

def main (args : List String) : IO Unit :=
  write args "txn-ledger-rules.tsv" (daySumVectors ++ refundVectors ++ groupVectors)
