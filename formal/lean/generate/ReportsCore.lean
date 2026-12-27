/-
SPDX-License-Identifier: MIT

Writes test vectors for internal/reports core money functions:
AllocatePer100Checked, Per100Checked, PositiveSavingsPer100, EstimateRunway,
MonthlyAveragesChecked, InvestmentPerformanceChecked, CostOfMoney, DeductibleTotals,
YearTax, RollUpByParentChecked, TrimTargets.
-/
import CashFlux.ReportsCore
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.ReportsCore

private def fmtPer100Row (r : Per100Row) : String :=
  s!"{r.categoryID}:{r.amountMinor}:{r.per100}:{r.tenths}"

private def fmtPer100Rows (rs : List Per100Row) : String :=
  ";".intercalate (rs.map fmtPer100Row)

private def fmtCatInputs (rs : List (String × Int)) : String :=
  ";".intercalate (rs.map fun (k, a) => s!"{k}:{a}")

/-- Kind 0: AllocatePer100Checked.
Format: 0 \t rows \t income \t expense \t n \t decimals \t cats \t hasSav \t savRow -/
private def allocPer100Vectors : List String :=
  let mk (rs : List (String × Int)) (inc exp : Int) (n dec : Nat) : String :=
    let res := allocatePer100 rs inc exp n dec
    s!"0\t{fmtCatInputs rs}\t{inc}\t{exp}\t{n}\t{dec}\t{fmtPer100Rows res.cats}\t{if res.hasSavings then 1 else 0}\t{fmtPer100Row res.savings}"
  let edges : List String :=
    [ mk [("a", 300), ("b", 300), ("c", 300)] 900 900 3 0,
      mk [("a", 300), ("b", 300), ("c", 300)] 900 900 3 1,
      mk [("a", 333), ("b", 333), ("c", 334)] 1500 1000 2 1,
      mk [("a", 333), ("b", 333), ("c", 334)] 1500 1000 2 0,
      mk [("a", 0), ("b", 500), ("c", 200)] 1000 700 2 1,
      mk [("a", 800), ("b", 600)] 1000 1400 2 1,
      mk [("a", 800), ("b", 600)] 1000 1400 2 0,
      mk [("a", 300)] 1000 700 2 1,
      mk [] 1000 0 3 1,
      mk [("a", 100)] 0 100 2 1,
      mk [("a", 100)] (-500) 100 2 1,
      mk [("a", -250), ("b", -250)] 1000 500 2 1 ]
  let rand : List String := (randoms 1201 120).map fun s =>
    let k := s % 5 + 1
    let rs : List (String × Int) := (List.range k).map fun i =>
      let si := next (s + i * 17 + 1)
      let mag : Int := (draw (next si) 18 : Nat)
      let amt := if si % 7 == 0 then 0 else if si % 5 == 0 then -mag else mag
      (s!"c{i}", amt)
    let tot := (rs.map fun p => absInt p.2).sum
    let inc : Int := match (s / 5) % 5 with
      | 0 => tot
      | 1 => tot + (draw (next (s + 3)) 16 : Nat) + 1
      | 2 => max 1 (tot / 2)
      | 3 => tot + 500
      | _ => 0
    let exp : Int := if (s / 11) % 4 == 0 then tot + 200 else tot
    let n := (s / 13) % 4 + 1
    let dec := (s / 17) % 2
    mk rs inc exp n dec
  edges ++ rand

/-- Kind 1: Per100Checked and PositiveSavingsPer100.
Format: 1 \t rows \t income \t expense \t n \t per100Rows \t savOk \t savWhole \t savTenths -/
private def per100Vectors : List String :=
  let mk (rs : List (String × Int)) (inc exp : Int) (n : Nat) : String :=
    let out := per100 rs inc n
    let (sok, sw, st) := match positiveSavingsPer100 inc exp with
      | none => (0, (0 : Int), (0 : Int))
      | some (w, t) => (1, w, t)
    s!"1\t{fmtCatInputs rs}\t{inc}\t{exp}\t{n}\t{fmtPer100Rows out}\t{sok}\t{sw}\t{st}"
  let edges : List String :=
    [ mk [("a", 500), ("b", 300), ("c", 200)] 1000 1000 2,
      mk [("a", 500), ("b", 0), ("c", 200)] 1000 700 2,
      mk [("a", 100)] 1000 0 1,
      mk [("a", 100)] 0 0 1,
      mk [("a", 100)] 1000 1200 1,
      mk [] 1000 200 2,
      mk [("a", 100)] 1000 200 0 ]
  let rand : List String := (randoms 1202 100).map fun s =>
    let k := s % 5 + 1
    let rs : List (String × Int) := (List.range k).map fun i =>
      let si := next (s + i * 19 + 3)
      let mag : Int := (draw (next si) 18 : Nat)
      (s!"k{i}", if si % 4 == 0 then -mag else mag)
    let inc : Int := if s % 9 == 0 then -(draw (next (s + 2)) 14 : Nat) else (draw (next (s + 2)) 20 : Nat)
    let exp : Int := (draw (next (s + 5)) 20 : Nat)
    let n := (s / 7) % 4
    mk rs inc exp n
  edges ++ rand

/-- Kind 2: EstimateRunway.
Format: 2 \t balance \t burn \t months \t days \t sustainable -/
private def runwayVectors : List String :=
  let mk (bal burn : Int) : String :=
    let r := estimateRunway bal burn
    s!"2\t{bal}\t{burn}\t{r.months}\t{r.days}\t{if r.sustainable then 1 else 0}"
  let edges : List String :=
    [ mk 0 0, mk 1000 0, mk 1000 (-500), mk 0 1000, mk (-500) 1000,
      mk 1000 1000, mk 2999 3000, mk 10000 3000, mk (2 ^ 60) 3000, mk (2 ^ 62) (2 ^ 62 - 1) ]
  let rand : List String := (randoms 1203 100).map fun s =>
    let bMag : Int := (draw (next s) 40 : Nat)
    let bal := if s % 6 == 0 then -bMag else bMag
    let dMag : Int := (draw (next (s + 1)) 36 : Nat)
    let burn := if (s / 6) % 6 == 0 then -dMag else dMag
    mk bal burn
  edges ++ rand

/-- Kind 3: MonthlyAveragesChecked.
Format: 3 \t flows(inc:exp;...) \t avgInc \t avgExp \t active -/
private def monthlyAvgVectors : List String :=
  let mk (fs : List (Int × Int)) : String :=
    let (ai, ae, act) := monthlyAverages fs
    let fStr := ";".intercalate (fs.map fun (i, e) => s!"{i}:{e}")
    s!"3\t{fStr}\t{ai}\t{ae}\t{act}"
  let edges : List String :=
    [ mk [], mk [(0, 0), (0, 0)], mk [(100, 50)], mk [(0, 0), (100, 33), (200, 66)],
      mk [(-100, 50), (0, 0), (-50, 25)] ]
  let rand : List String := (randoms 1204 80).map fun s =>
    let k := s % 8 + 1
    let fs : List (Int × Int) := (List.range k).map fun i =>
      let si := next (s + i * 23 + 1)
      if si % 3 == 0 then (0, 0)
      else
        let im : Int := (draw (next (si + 1)) 20 : Nat)
        let em : Int := (draw (next (si + 2)) 20 : Nat)
        (if si % 7 == 0 then -im else im, if si % 11 == 0 then -em else em)
    mk fs
  edges ++ rand

/-- Kind 4: InvestmentPerformanceChecked (with EUR = 1.1 USD conversion).
Format: 4 \t openOwn \t openCur \t txns(isTr:own:cur;...) \t invested \t current \t gain \t bips -/
private def investPerfVectors : List String :=
  let conv (own : Int) (cur : String) : Int :=
    if cur == "EUR" then CashFlux.round (own * 11) 10 else own
  let mk (openOwn : Int) (openCur : String) (txns : List (Bool × Int × String)) : String :=
    let openBase := conv openOwn openCur
    let convTxns : List InvestTxn := txns.map fun (tr, own, cur) => (tr, conv own cur)
    let p := investPerf openBase convTxns
    let tStr := ";".intercalate (txns.map fun (tr, own, cur) => s!"{if tr then 1 else 0}:{own}:{cur}")
    s!"4\t{openOwn}\t{openCur}\t{tStr}\t{p.invested}\t{p.current}\t{p.gain}\t{p.returnBips}"
  let edges : List String :=
    [ mk 100000 "USD" [(true, 50000, "USD"), (false, 15000, "USD")],
      mk 100000 "EUR" [(true, 10000, "EUR"), (false, -5000, "USD")],
      mk 0 "USD" [(false, 5000, "USD")],
      mk (-1000) "USD" [(true, 500, "USD"), (false, 2000, "USD")],
      mk 10000 "USD" [] ]
  let rand : List String := (randoms 1205 80).map fun s =>
    let openCur := if s % 3 == 0 then "EUR" else "USD"
    let oMag : Int := (draw (next s) 22 : Nat)
    let openOwn := if s % 7 == 0 then -oMag else oMag
    let k := (s / 3) % 6
    let txns : List (Bool × Int × String) := (List.range k).map fun i =>
      let si := next (s + i * 29 + 3)
      let tr := si % 2 == 0
      let cur := if (si / 2) % 3 == 0 then "EUR" else "USD"
      let mag : Int := (draw (next (si + 1)) 20 : Nat)
      let own := if (si / 5) % 3 == 0 then -mag else mag
      (tr, own, cur)
    mk openOwn openCur txns
  edges ++ rand

/-- Kind 5: CostOfMoney (EUR = 1.1 USD).
Format: 5 \t items(isInt:own:cur;...) \t feeTotal \t feeCount \t intTotal \t intCount \t sortedItems(amt:isInt;...) -/
private def costOfMoneyVectors : List String :=
  let conv (own : Int) (cur : String) : Int :=
    if cur == "EUR" then CashFlux.round (own * 11) 10 else own
  let mk (items : List (Bool × Int × String)) : String :=
    let charges := items.map fun (isInt, own, cur) => (isInt, conv own cur)
    let m := costOfMoney charges
    let inStr := ";".intercalate (items.map fun (isInt, own, cur) => s!"{if isInt then 1 else 0}:{own}:{cur}")
    let outStr := ";".intercalate (m.items.map fun c => s!"{c.amount}:{if c.interest then 1 else 0}")
    s!"5\t{inStr}\t{m.feeTotal}\t{m.feeCount}\t{m.interestTotal}\t{m.interestCount}\t{outStr}"
  let edges : List String :=
    [ mk [],
      mk [(false, -3500, "USD"), (true, -1200, "EUR"), (false, -3500, "USD")] ]
  let rand : List String := (randoms 1206 70).map fun s =>
    let k := s % 7
    let items := (List.range k).map fun i =>
      let si := next (s + i * 13 + 7)
      let isInt := si % 2 == 0
      let cur := if (si / 2) % 3 == 0 then "EUR" else "USD"
      let mag : Int := (draw (next (si + 1)) 18 : Nat) + 1
      (isInt, -mag, cur)
    mk items
  edges ++ rand

/-- Kind 6: DeductibleTotals (EUR = 1.1 USD).
Format: 6 \t dedCats \t txns(cid:own:cur;...) \t rows(cid:amt;...) \t total -/
private def deductibleVectors : List String :=
  let conv (own : Int) (cur : String) : Int :=
    if cur == "EUR" then CashFlux.round (own * 11) 10 else own
  let mk (deds : List String) (items : List (String × Int × String)) : String :=
    let contribs := items.map fun (cid, own, cur) => (cid, absInt (conv own cur))
    let (rs, tot) := deductibleTotals deds contribs
    let inStr := ";".intercalate (items.map fun (cid, own, cur) => s!"{cid}:{own}:{cur}")
    let outStr := ";".intercalate (rs.map fun r => s!"{r.categoryID}:{r.amount}")
    s!"6\t{",".intercalate deds}\t{inStr}\t{outStr}\t{tot}"
  let cats := #["charity", "medical", "office", "food", "fun"]
  let edges : List String :=
    [ mk ["charity", "medical"] [],
      mk ["charity", "medical"] [("charity", -5000, "USD"), ("medical", -2000, "EUR"), ("food", -9000, "USD")] ]
  let rand : List String := (randoms 1207 70).map fun s =>
    let k := s % 7
    let items := (List.range k).map fun i =>
      let si := next (s + i * 31 + 5)
      let cid := cats[si % 5]!
      let cur := if (si / 5) % 3 == 0 then "EUR" else "USD"
      let mag : Int := (draw (next (si + 1)) 18 : Nat) + 1
      (cid, -mag, cur)
    mk ["charity", "medical", "office"] items
  edges ++ rand

/-- Kind 7: YearTax (EUR = 1.1 USD, CHF/JPY missing).
Format: 7 \t items(isInc:cid:own:cur;...) \t rows(cid:inc:exp:net;...) \t totInc \t totExp \t netInc \t missing -/
private def yearTaxVectors : List String :=
  let conv (own : Int) (cur : String) : Int :=
    if cur == "EUR" then CashFlux.round (own * 11) 10 else own
  let mk (items : List (Bool × String × Int × String)) : String :=
    let postings : List TaxPosting := items.map fun (isInc, cid, own, cur) =>
      let nr := cur == "CHF" || cur == "JPY"
      let amt := if nr then 0 else absInt (conv own cur)
      ⟨isInc, cid, amt, nr, cur⟩
    let s := yearTax postings
    let inStr := ";".intercalate (items.map fun (isInc, cid, own, cur) =>
      s!"{if isInc then 1 else 0}:{cid}:{own}:{cur}")
    let outStr := ";".intercalate (s.rows.map fun r => s!"{r.categoryID}:{r.income}:{r.expense}:{r.net}")
    s!"7\t{inStr}\t{outStr}\t{s.totalIncome}\t{s.totalExpense}\t{s.netIncome}\t{",".intercalate s.missing}"
  let cats := #["salary", "food", "rent", "freelance"]
  let curs := #["USD", "EUR", "CHF", "JPY"]
  let edges : List String :=
    [ mk [],
      mk [(true, "salary", 300000, "USD"), (false, "rent", -120000, "USD"),
          (false, "food", -10000, "EUR"), (false, "food", -500, "CHF"), (true, "freelance", 800, "JPY")] ]
  let rand : List String := (randoms 1208 80).map fun s =>
    let k := s % 7 + 1
    let items := (List.range k).map fun i =>
      let si := next (s + i * 37 + 1)
      let isInc := si % 3 == 0
      let cid := cats[(si / 3) % 4]!
      let cur := curs[(si / 13) % 4]!
      let mag : Int := (draw (next (si + 1)) 18 : Nat) + 1
      let own := if isInc then mag else -mag
      (isInc, cid, own, cur)
    mk items
  edges ++ rand

/-- Kind 8: RollUpByParentChecked.
Fixed hierarchy: groceries->food, dining->food, coffee->dining->food, flights->travel, other->"" (root).
Format: 8 \t rows(cid:amt:prior:hasDelta:priorZero;...) \t out(cid:amt:prior:deltaPct:hasDelta:priorZero;...) -/
private def rollupVectors : List String :=
  let rootOf (id : String) : String :=
    match id with
    | "groceries" | "dining" | "coffee" => "food"
    | "flights" | "hotels" => "travel"
    | other => other
  let mk (rs : List SpendRow) : String :=
    let out := rollUpByParent rootOf rs
    let inStr := ";".intercalate (rs.map fun r =>
      s!"{r.categoryID}:{r.amount}:{r.prior}:{if r.hasDelta then 1 else 0}:{if r.priorZero then 1 else 0}")
    let outStr := ";".intercalate (out.map fun r =>
      s!"{r.categoryID}:{r.amount}:{r.prior}:{r.deltaPct}:{if r.hasDelta then 1 else 0}:{if r.priorZero then 1 else 0}")
    s!"8\t{inStr}\t{outStr}"
  let cids := #["groceries", "dining", "coffee", "flights", "hotels", "rent", ""]
  let edges : List String :=
    [ mk [],
      mk [⟨"groceries", 500, 400, 0, true, false⟩, ⟨"coffee", 300, 0, 0, false, true⟩,
          ⟨"flights", 1000, 0, 0, false, true⟩, ⟨"rent", 0, 0, 0, false, false⟩] ]
  let rand : List String := (randoms 1209 80).map fun s =>
    let k := s % 7 + 1
    let rs := (List.range k).map fun i =>
      let si := next (s + i * 41 + 3)
      let cid := cids[si % 7]!
      let amt : Int := (draw (next (si + 1)) 18 : Nat)
      let prior : Int := if (si / 7) % 3 == 0 then 0 else (draw (next (si + 2)) 18 : Nat)
      let hd := prior > 0
      let pz := prior == 0 && (si / 11) % 2 == 0
      ⟨cid, amt, prior, 0, hd, pz⟩
    mk rs
  edges ++ rand

/-- Kind 9: TrimTargets.
Format: 9 \t minMonthly \t n \t trends(cid=v1,v2,...;...) \t out(cid:med:avg:save;...) -/
private def trimVectors : List String :=
  let mk (minM : Int) (n : Nat) (ts : List (String × List Int)) : String :=
    let out := trimTargets ts minM n
    let inStr := ";".intercalate (ts.map fun (cid, vs) =>
      s!"{cid}={",".intercalate (vs.map toString)}")
    let outStr := ";".intercalate (out.map fun t =>
      s!"{t.categoryID}:{t.medianMinor}:{t.recentAvgMinor}:{t.monthlySaveMinor}")
    s!"9\t{minM}\t{n}\t{inStr}\t{outStr}"
  let edges : List String :=
    [ mk 1000 3 [],
      mk 1000 3 [("short", [100, 200, 300]), ("flat", [5000, 5000, 5000, 5000, 5000]),
                 ("creep", [2000, 2000, 2000, 4000, 5000, 6000]),
                 ("zeroMed", [0, 0, 0, 0, 5000, 5000, 5000])] ]
  let rand : List String := (randoms 1210 80).map fun s =>
    let minM : Int := (draw (next s) 14 : Nat)
    let n := (s / 3) % 5
    let k := (s / 7) % 5 + 1
    let ts := (List.range k).map fun i =>
      let si := next (s + i * 43 + 9)
      let len := si % 6 + 3
      let vs := (List.range len).map fun j =>
        let sj := next (si + j * 11 + 2)
        ((draw (next sj) 16 : Nat) : Int)
      (s!"t{i}", vs)
    mk minM n ts
  edges ++ rand

def main (args : List String) : IO Unit := do
  write args "reports_core.tsv"
    (allocPer100Vectors ++ per100Vectors ++ runwayVectors ++ monthlyAvgVectors ++
     investPerfVectors ++ costOfMoneyVectors ++ deductibleVectors ++ yearTaxVectors ++
     rollupVectors ++ trimVectors)
