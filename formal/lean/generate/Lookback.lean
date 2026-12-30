/-
SPDX-License-Identifier: MIT

Writes test vectors for internal/lookback: Flow, Rows, Shares, OutOf, Largest, Changes, and
MostChanged.
-/
import CashFlux.Lookback
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.Lookback

private def fmtList (xs : List String) : String :=
  ";".intercalate xs

private def fmtIntList (xs : List Int) : String :=
  ",".intercalate (xs.map toString)

private def fmtKind : Kind → String
  | .nothing => "N"
  | .spent => "S"
  | .income => "I"
  | .moved => "M"

private def fmtRow (r : Row) : String :=
  s!"{r.key}:{r.noRate}:{r.amount}:{r.count}"

private def fmtRows (rs : List Row) : String :=
  fmtList (rs.map fmtRow)

private def fmtOptRow : Option Row → String
  | none => "-"
  | some r => fmtRow r

private def fmtChange (c : Change) : String :=
  s!"{c.row.key}:{c.row.noRate}:{c.row.amount}:{c.row.count}:{c.before}:{c.change}:{if c.isNew then 1 else 0}"

private def fmtOptChange : Option Change → String
  | none => "-"
  | some c => fmtChange c

/-- Kind 0: Flow and Rows (Out and In) over entries with multiple currencies, missing rates,
splits, transfers, and excluded transactions.
Format: 0 \t entries \t inAmt \t inCnt \t inNR \t outAmt \t outCnt \t outNR \t keptAmt \t keptCnt \t keptNR \t outRows \t inRows \t inEntries \t outEntries \t keptEntries
Each entry is: kind:own:value:noRate(0/1):curr:line1|line2
where each line is: ownLine=k1*w1+k2*w2 (with EUR converted at 11/10 via running difference). -/
private def fmtSplitEntry (e : SplitEntry) (ownLines : List Int) : String :=
  let linesStr := "|".intercalate ((e.lines.zip ownLines).map fun (ln, ownL) =>
    let partsStr := "+".intercalate (ln.parts.map fun (k, w) => s!"{k}*{w}")
    s!"{ownL}={partsStr}")
  s!"{fmtKind e.kind}:{e.own}:{e.value}:{if e.noRate then 1 else 0}:{e.currency}:{linesStr}"

private def flowRowVector (items : List (SplitEntry × List Int)) : String :=
  let entries := items.map Prod.fst
  let f := flow (entries.map SplitEntry.toFlowEntry)
  let rOut := rows .out entries
  let rIn := rows .inc entries
  let eStr := fmtList (items.map fun (e, ownLs) => fmtSplitEntry e ownLs)
  s!"0\t{eStr}\t{f.inSum.amount}\t{f.inSum.count}\t{",".intercalate f.inSum.noRate}\t{f.outSum.amount}\t{f.outSum.count}\t{",".intercalate f.outSum.noRate}\t{f.keptSum.amount}\t{f.keptSum.count}\t{",".intercalate f.keptSum.noRate}\t{fmtRows rOut}\t{fmtRows rIn}\t{f.inSum.entries}\t{f.outSum.entries}\t{f.keptSum.entries}"

private def flowRowsVectors : List String :=
  let keys := #["food", "rent", "travel", "salary", "gift"]
  let currencies := #["USD", "EUR", "CHF", "JPY"]
  let edges : List (List (SplitEntry × List Int)) :=
    [ [],
      [ (⟨.income, 300000, 300000, false, "USD", [⟨300000, [("salary", 1)]⟩]⟩, [300000]),
        (⟨.spent, -10000, -10000, false, "USD", [⟨-6000, [("food", 2), ("travel", 1)]⟩, ⟨-4000, [("rent", 1)]⟩]⟩, [-6000, -4000]),
        (⟨.spent, -700, 0, true, "CHF", [⟨0, [("food", 1)]⟩]⟩, [-700]),
        (⟨.income, 500, 0, true, "JPY", [⟨0, [("gift", 1)]⟩]⟩, [500]),
        (⟨.moved, -50000, -50000, false, "USD", [⟨-50000, [("", 1)]⟩]⟩, [-50000]),
        (⟨.nothing, -1200, -1200, false, "USD", [⟨-1200, [("food", 1)]⟩]⟩, [-1200]),
        (⟨.income, 0, 0, false, "USD", [⟨0, [("food", 1)]⟩]⟩, [0]) ],
      -- Unlinked money back (#922): lowers spending on its own day and is never income.
      [ (⟨.income, 500000, 500000, false, "USD", [⟨500000, [("salary", 1)]⟩]⟩, [500000]),
        (⟨.spent, -10000, -10000, false, "USD", [⟨-10000, [("food", 1)]⟩]⟩, [-10000]),
        (⟨.spent, 3500, 3500, false, "USD", [⟨3500, [("food", 1)]⟩]⟩, [3500]) ],
      -- More money back than spent (negative outSum and negative category row) + unrated money back.
      [ (⟨.spent, -2000, -2000, false, "USD", [⟨-2000, [("food", 1)]⟩]⟩, [-2000]),
        (⟨.spent, 5000, 5000, false, "USD", [⟨3000, [("food", 1)]⟩, ⟨2000, [("travel", 1)]⟩]⟩, [3000, 2000]),
        (⟨.spent, 1500, 0, true, "CHF", [⟨0, [("food", 1)]⟩]⟩, [1500]) ] ]
  let rand : List (List (SplitEntry × List Int)) := (randoms 1101 120).map fun s =>
    let n := s % 6 + 1
    (List.range n).map fun i =>
      let si := next (s + i * 17 + 3)
      let kind := match si % 6 with
        | 0 => Kind.nothing
        | 1 => Kind.moved
        | 2 => Kind.income
        | 3 => Kind.income
        | _ => Kind.spent
      let curIdx := (si / 7) % 4
      let curr := currencies[curIdx]!
      let noRate := curIdx ≥ 2
      let mag : Int := (draw (next (si + 1)) 20 : Nat)
      let own := match kind with
        | .spent =>
          let m := if mag == 0 then 1 else mag
          if (si / 11) % 4 == 0 then m else -m
        | .income => mag
        | .moved => -mag
        | .nothing => -mag
      let conv (x : Int) : Int := if curIdx == 1 then CashFlux.round (x * 11) 10 else x
      let val := if noRate then 0 else conv own
      let split := (si / 29) % 3 == 0 && !noRate && own ≠ 0
      if split then
        let own1 := own / 3
        let own2 := own - own1
        let v1 := conv own1
        let v2 := conv own - v1
        let k1 := keys[(si / 31) % 5]!
        let k2 := keys[(si / 37) % 5]!
        let k3 := keys[(si / 41) % 5]!
        let w1 := (si / 43) % 5 + 1
        let w2 := (si / 47) % 5 + 1
        (⟨kind, own, val, noRate, curr, [⟨v1, [(k1, w1), (k2, w2)]⟩, ⟨v2, [(k3, 1)]⟩]⟩, [own1, own2])
      else
        let k1 := keys[(si / 31) % 5]!
        (⟨kind, own, val, noRate, curr, [⟨val, [(k1, 1)]⟩]⟩, [own])
  (edges ++ rand).map flowRowVector

/-- Kind 1: Shares.
Format: 1 \t rows \t whole \t result("-" for none, else comma-separated ints) -/
private def sharesVectors : List String :=
  let mk (rs : List Row) (whole : Int) : String :=
    let res := match shares rs whole with
      | none => "-"
      | some xs => fmtIntList xs
    s!"1\t{fmtRows rs}\t{whole}\t{res}"
  let edges : List String :=
    [ mk [] 100,
      mk [⟨"a", "", 2, 1⟩, ⟨"b", "", 1, 1⟩, ⟨"", "CHF", 9, 1⟩] 100,
      mk [⟨"a", "", 1, 1⟩, ⟨"b", "", 1, 1⟩, ⟨"c", "", 1, 1⟩] 100,
      mk [⟨"a", "", 2, 1⟩, ⟨"b", "", -1, 1⟩] 100,
      mk [⟨"a", "", 0, 1⟩, ⟨"", "CHF", 50, 1⟩] 100,
      mk [⟨"a", "", 300, 2⟩, ⟨"b", "", 200, 1⟩] 0,
      mk [⟨"a", "", 300, 2⟩, ⟨"b", "", 200, 1⟩] (-100),
      mk [⟨"a", "", 1, 1⟩, ⟨"b", "", 1, 1⟩, ⟨"c", "", 1, 1⟩] 10000 ]
  let rand : List String := (randoms 1102 150).map fun s =>
    let n := s % 5 + 1
    let rs : List Row := (List.range n).map fun i =>
      let si := next (s + i * 13 + 5)
      let isNR := si % 6 == 0
      let nr := if isNR then (if (si / 6) % 2 == 0 then "CHF" else "JPY") else ""
      let key := if isNR then "" else s!"k{i}"
      let mag : Int := (draw (next (si + 2)) 20 : Nat)
      let amt := if !isNR && si % 11 == 0 then -mag else mag
      ⟨key, nr, amt, i + 1⟩
    let whole : Int := match (s / 7) % 4 with
      | 0 => 100
      | 1 => 10000
      | 2 => 0
      | _ => -100
    mk rs whole
  edges ++ rand

/-- Kind 2: OutOf.
Format: 2 \t whole \t total \t parts \t result -/
private def outOfVectors : List String :=
  let mk (whole : Int) (total : Nat) (parts : List Int) : String :=
    s!"2\t{whole}\t{total}\t{fmtIntList parts}\t{fmtIntList (outOf whole total parts)}"
  let edges : List String :=
    [ mk 10000 1000 [500, 300, 200],
      mk 10000 600 [800, -200],
      mk 10000 3 [1, 1, 1],
      mk 100 3 [1, 1, 1],
      mk 0 500 [200, 300],
      mk (-100) 500 [200, 300],
      mk 10000 100 [0, 150, -50, 0] ]
  let rand : List String := (randoms 1103 150).map fun s =>
    let total : Nat := draw (next s) 22 + 1
    let n := (s / 3) % 5 + 1
    let prefixParts : List Int := (List.range n).map fun i =>
      let si := next (s + i * 19 + 7)
      let mag : Int := (draw (next (si + 1)) 20 : Nat)
      if si % 3 == 0 then -mag else mag
    let lastPart : Int := (total : Int) - prefixParts.sum
    let parts := prefixParts ++ [lastPart]
    let whole : Int := match (s / 11) % 4 with
      | 0 => 100
      | 1 => 10000
      | 2 => 1000
      | _ => -100
    mk whole total parts
  edges ++ rand

/-- Kind 3: Largest.
Format: 3 \t most \t rows \t kept \t rest -/
private def largestVectors : List String :=
  let mk (most : Nat) (rs : List Row) : String :=
    let (kept, rest) := largest rs most
    s!"3\t{most}\t{fmtRows rs}\t{fmtRows kept}\t{fmtOptRow rest}"
  let edges : List String :=
    [ mk 0 [],
      mk 0 [⟨"a", "", 500, 2⟩, ⟨"b", "", 300, 1⟩, ⟨"", "CHF", 700, 1⟩],
      mk 2 [⟨"a", "", 500, 2⟩, ⟨"b", "", 300, 1⟩, ⟨"c", "", 200, 3⟩, ⟨"d", "", 100, 1⟩, ⟨"", "CHF", 700, 1⟩],
      mk 5 [⟨"a", "", 500, 2⟩, ⟨"b", "", 300, 1⟩] ]
  let rand : List String := (randoms 1104 120).map fun s =>
    let most := s % 6
    let nRated := (s / 7) % 8
    let nNR := (s / 13) % 3
    let rated : List Row := (List.range nRated).map fun i =>
      let si := next (s + i * 11 + 2)
      let amt : Int := (draw (next si) 20 : Nat)
      ⟨s!"r{i}", "", amt, i % 4 + 1⟩
    let unrated : List Row := (List.range nNR).map fun i =>
      let si := next (s + i * 23 + 9)
      let amt : Int := (draw (next si) 16 : Nat)
      let nr := if i == 0 then "CHF" else "JPY"
      ⟨"", nr, amt, 1⟩
    mk most (rated ++ unrated)
  edges ++ rand

/-- Kind 4: Changes and MostChanged (grow & fell).
Format: 4 \t now \t before \t changes \t mostGrew \t mostFell -/
private def changesVectors : List String :=
  let mk (now before : List Row) : String :=
    let cs := changes now before
    let grew := mostChanged cs false
    let fell := mostChanged cs true
    s!"4\t{fmtRows now}\t{fmtRows before}\t{fmtList (cs.map fmtChange)}\t{fmtOptChange grew}\t{fmtOptChange fell}"
  let edges : List String :=
    [ mk [] [],
      mk [⟨"food", "", 900, 2⟩, ⟨"new", "", 50, 1⟩, ⟨"same", "", 10, 1⟩]
         [⟨"gone", "", 700, 1⟩, ⟨"food", "", 600, 1⟩, ⟨"same", "", 10, 1⟩],
      mk [⟨"a", "", 500, 1⟩, ⟨"", "CHF", 900, 1⟩]
         [⟨"a", "", 500, 1⟩, ⟨"", "CHF", 100, 1⟩],
      mk [⟨"a", "", 300, 1⟩, ⟨"b", "", 300, 1⟩]
         [⟨"a", "", 100, 1⟩, ⟨"b", "", 100, 1⟩] ]
  let rand : List String := (randoms 1105 120).map fun s =>
    let allKeys := #[("a", ""), ("b", ""), ("c", ""), ("d", ""), ("", "CHF")]
    let build (seed : Nat) : List Row :=
      (List.range 5).filterMap fun i =>
        let si := next (seed + i * 29 + 3)
        if si % 3 == 0 then none
        else
          let (k, nr) := allKeys[i]!
          let mag : Int := (draw (next (si + 1)) 20 : Nat)
          let amt := if nr == "" && si % 9 == 0 then -mag else mag
          some ⟨k, nr, amt, si % 4 + 1⟩
    mk (build s) (build (next (s + 99)))
  edges ++ rand

def main (args : List String) : IO Unit := do
  write args "lookback.tsv" (flowRowsVectors ++ sharesVectors ++ outOfVectors ++ largestVectors ++ changesVectors)
