/-
SPDX-License-Identifier: MIT

Writes the Schedule C, tax-gathering, and deduction-rate vectors that
internal/schedulec/model_test.go and internal/taxgather/model_test.go compare against.
Run with `lake env lean --run generate/ScheduleC.lean <directory>`; tools/kernelgate does.
-/
import CashFlux.ScheduleC
import CashFlux.Testing

open CashFlux CashFlux.Testing CashFlux.ScheduleC

def bit (b : Bool) : Nat := if b then 1 else 0

def kindOfCode : Nat → EntryKind
  | 0 => .income
  | 1 => .expense
  | 2 => .transfer
  | 3 => .excluded
  | 4 => .checkpoint
  | _ => .outOfWindow

def codeOfKind : EntryKind → Nat
  | .income => 0
  | .expense => 1
  | .transfer => 2
  | .excluded => 3
  | .checkpoint => 4
  | .outOfWindow => 5

def mkSchedEntry (kind : EntryKind) (amount : Int) (ded : Bool) (lineKey : Nat) : Entry :=
  { kind := kind, amount := amount, deductible := ded, lineKey := lineKey,
    charitable := false, interest := false, hasReceipt := true }

def mkGatherEntry (kind : EntryKind) (amount : Int) (ded char intr rcpt : Bool) : Entry :=
  { kind := kind, amount := amount, deductible := ded, lineKey := 0,
    charitable := char, interest := intr, hasReceipt := rcpt }

def encodeSchedEntry (e : Entry) : String :=
  s!"{codeOfKind e.kind}:{e.amount}:{bit e.deductible}:{e.lineKey}"

def encodeGatherEntry (e : Entry) : String :=
  s!"{codeOfKind e.kind}:{e.amount}:{bit e.deductible}:{bit e.charitable}:{bit e.interest}:{bit e.hasReceipt}"

def encodeLinePairs (year : Nat) (es : List Entry) : String :=
  let pairs := (formSlots year).filterMap fun slot =>
    let amt := lineTotal year slot es
    if amt == 0 then none else some s!"{slot}:{amt}"
  ",".intercalate pairs

/-- schedc: year, entries (kind:amount:ded:lineKey), classifiedTotal, unassignedTotal,
totalDeductible, linePairs (slot:amount in form order) -/
def schedcRows : List String :=
  let edge : List (Nat × List Entry) :=
    [ (2026, [])
    , (2024, [mkSchedEntry .expense (-10000) true 8, mkSchedEntry .expense (-20000) true 9, mkSchedEntry .expense (-40000) true 22])
    , (2025, [mkSchedEntry .expense (-10000) true 8, mkSchedEntry .expense (-20000) true 9, mkSchedEntry .expense (-40000) true 22])
    , (2026, [mkSchedEntry .expense (-10000) true 8, mkSchedEntry .expense (-20000) true 9, mkSchedEntry .expense (-40000) true 22])
    , (2026, [mkSchedEntry .expense (-5000) true 0, mkSchedEntry .expense (-3000) true 24, mkSchedEntry .expense (-7000) false 11])
    , (2026, [mkSchedEntry .income 50000 true 11, mkSchedEntry .transfer (-9000) true 11, mkSchedEntry .excluded (-8000) true 11,
              mkSchedEntry .checkpoint (-7000) true 11, mkSchedEntry .outOfWindow (-6000) true 11, mkSchedEntry .expense (-1500) true 11])
    , (2026, [mkSchedEntry .expense 0 true 11, mkSchedEntry .expense (-2500) true 19, mkSchedEntry .expense (-1000) true 1])
    , (2024, [mkSchedEntry .expense (-12345) true 1, mkSchedEntry .expense (-67890) true 23, mkSchedEntry .expense (-111) true 0])
    , (2026, [mkSchedEntry .expense (-100000000000) true 11, mkSchedEntry .expense (-200000000000) true 16, mkSchedEntry .expense (-50000000000) true 0])
    ]
  let random : List (Nat × List Entry) :=
    (randoms 801 350).map fun seed =>
      let year : Nat :=
        match (seed / 8) % 4 with
        | 0 => 2024
        | 1 => 2025
        | 2 => 2026
        | _ => 2027
      let count : Nat := (seed / 32) % 8 + 1
      let es : List Entry :=
        (randoms (next seed) count).map fun s =>
          let kCode : Nat :=
            if s % 10 < 5 then 1
            else if s % 10 < 7 then 0
            else 2 + ((s / 16) % 4)
          let kind := kindOfCode kCode
          let mag : Int := ((draw (next s) 34 : Nat) : Int) + 1
          let amount : Int :=
            match kind with
            | .income => mag
            | .expense => -mag
            | _ => if (s / 64) % 2 == 0 then -mag else mag
          let ded : Bool := (s / 128) % 4 != 0
          let lineKey : Nat :=
            if (s / 256) % 6 == 0 then 0
            else if (s / 256) % 13 == 0 then 24
            else 1 + ((s / 512) % 23)
          mkSchedEntry kind amount ded lineKey
      (year, es)
  (edge ++ random).filterMap fun (year, es) =>
    let cls := classifiedTotal year es
    let un := unassignedTotal year es
    let tot := totalDeductions es
    if fits cls && fits un && fits tot then
      let enc := ",".intercalate (es.map encodeSchedEntry)
      some s!"schedc\t{year}\t{enc}\t{cls}\t{un}\t{tot}\t{encodeLinePairs year es}"
    else
      none

/-- gather: entries (kind:amount:ded:char:intr:rcpt), grossIncome, totalDeductions, netProfit,
charitableCount, charitableTotal, interestCount, interestTotal, gapCount, gapTotal -/
def gatherRows : List String :=
  let edge : List (List Entry) :=
    [ []
    , [mkGatherEntry .income 100000 false false false true]
    , [mkGatherEntry .expense (-40000) true false false false]
    , [mkGatherEntry .income 100000 false false false true, mkGatherEntry .expense (-100000) true false false true]
    , [mkGatherEntry .income 50000 false false false true, mkGatherEntry .expense (-80000) true false false false]
    , [mkGatherEntry .expense (-20000) true true true false, mkGatherEntry .expense (-10000) true true false true,
       mkGatherEntry .expense (-5000) false true false false, mkGatherEntry .expense (-3000) false false true false]
    , [mkGatherEntry .income 75000 false false false true,
       mkGatherEntry .transfer (-50000) true true true false,
       mkGatherEntry .excluded (-40000) true true true false,
       mkGatherEntry .checkpoint (-30000) true true true false,
       mkGatherEntry .outOfWindow (-20000) true true true false,
       mkGatherEntry .expense (-15000) true false false false]
    , [mkGatherEntry .income 900000000000 false false false true,
       mkGatherEntry .expense (-250000000000) true true false false]
    ]
  let random : List (List Entry) :=
    (randoms 802 350).map fun seed =>
      let count : Nat := (seed / 16) % 8 + 1
      (randoms (next seed) count).map fun s =>
        let kCode : Nat :=
          if s % 10 < 3 then 0
          else if s % 10 < 7 then 1
          else 2 + ((s / 16) % 4)
        let kind := kindOfCode kCode
        let mag : Int := ((draw (next s) 34 : Nat) : Int) + 1
        let amount : Int :=
          match kind with
          | .income => mag
          | .expense => -mag
          | _ => if (s / 64) % 2 == 0 then -mag else mag
        let ded : Bool := (s / 128) % 2 == 0
        let char : Bool := (s / 256) % 3 == 0
        let intr : Bool := (s / 512) % 4 == 0
        let rcpt : Bool := (s / 1024) % 2 == 0
        mkGatherEntry kind amount ded char intr rcpt
  (edge ++ random).filterMap fun es =>
    let gross := grossIncome es
    let ded := totalDeductions es
    let net := netProfit es
    let cTot := charitableTotal es
    let iTot := interestTotal es
    let gTot := gapTotal es
    if fits gross && fits ded && fits net && fits cTot && fits iTot && fits gTot then
      let enc := ",".intercalate (es.map encodeGatherEntry)
      some s!"gather\t{enc}\t{gross}\t{ded}\t{net}\t{charitableCount es}\t{cTot}\t{interestCount es}\t{iTot}\t{gapCount es}\t{gTot}"
    else
      none

/-- rate: amount, num, den, rateShare, mealsDeductible -/
def rateRows : List String :=
  let edge : List (Nat × Nat × Nat) :=
    [ (0, 50, 100)
    , (1, 50, 100)
    , (2, 50, 100)
    , (3, 50, 100)
    , (99, 50, 100)
    , (100, 50, 100)
    , (101, 50, 100)
    , (1000, 0, 100)
    , (1000, 100, 100)
    , (10000, 9235, 10000)
    , (12345, 153, 1000)
    , (999999999, 50, 100)
    , (100000000000, 9235, 10000)
    ]
  let random : List (Nat × Nat × Nat) :=
    (randoms 803 300).map fun seed =>
      let amount : Nat := draw (next seed) 38
      let den : Nat := draw (next (next seed)) 16 + 1
      let num : Nat := draw (next (next (next seed))) 16 % (den + 1)
      (amount, num, den)
  (edge ++ random).map fun (amount, num, den) =>
    s!"rate\t{amount}\t{num}\t{den}\t{rateShare amount num den}\t{mealsDeductible amount}"

/-- setax: net, seTaxBase, seTax -/
def seTaxRows : List String :=
  let edge : List Int :=
    [ -1000000, -100, -1, 0, 1, 2, 50, 99, 100, 101, 1000, 10000, 50000, 100000,
      1234567, 10000000, 100000000, 100000000000 ]
  let random : List Int :=
    (randoms 804 250).map fun seed =>
      let mag : Int := ((draw (next seed) 38 : Nat) : Int)
      if seed % 5 == 0 then -mag else mag
  (edge ++ random).map fun net =>
    s!"setax\t{net}\t{seTaxBase net}\t{seTax net}"

def allRows : List String :=
  schedcRows ++ gatherRows ++ rateRows ++ seTaxRows

def main (args : List String) : IO Unit :=
  write args "schedule-c.tsv" allRows
