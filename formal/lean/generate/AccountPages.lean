/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/account-pages.tsv for CashFlux.AccountPages:
  kind 0: an account beside a statement, then every open row ticked, the difference booked and the
          match finished
  kind 1: setting a balance, with corrections already on the account
  kind 2: a transfer between two accounts, shown before and booked after

A row is `day:amount:ticked:check:transfer`; days count from today. Go test:
internal/kernel/accounts/pages_model_test.go (TestAccountPagesMatchTheProvedModel).
-/
import CashFlux.AccountPages
import CashFlux.Testing

open CashFlux.Testing CashFlux.AccountPages

private def bit (b : Bool) : String := if b then "1" else "0"

private def show' (rows : List Row) : String :=
  if rows.isEmpty then "-" else
    ",".intercalate (rows.map fun r =>
      s!"{r.day}:{r.amount}:{bit r.ticked}:{bit r.check}:{bit r.transfer}")

private def line (cells : List Int) : String := "\t".intercalate (cells.map toString)

/-- How a kind of account stores money owed: 0 has money, 1 stores a debt above zero, 2 below. -/
private def owedOf (kind : Nat) : Bool := kind == 1

/-- `first` is the day after the last match; below -900 there was none. -/
private def statementRow (cur kind : Nat) (opening day first stated : Int) (rows : List Row) : String :=
  let o := owedOf kind
  let p := period o opening first day rows
  let keep := keepsCorrection o opening day stated rows
  let all := differenceIfAllFor o opening day stated rows
  let ticked := rows.map fun r => if isOpen day r then { r with ticked := true } else r
  let booked := if all = 0 then ticked else ticked ++ [adjustment o opening day stated ticked]
  let finished := finishFor o opening day stated booked
  let replaced : Int := if keep then 0 else ((rows.filter (isCheck day)).length : Int)
  -- The statement says the days up to its own. A later day keeps the balance that was said for it.
  let later := (heard o opening rows).filter fun s => decide (day < s.day)
  s!"0\t{cur}\t{kind}\t{opening}\t{day}\t{first}\t{stated}\t{show' rows}\t" ++ line [
    clearedFor o opening day stated rows, differenceFor o opening day stated rows,
    ((rows.filter (isOpen day)).length : Int), outstanding o day rows,
    ((rows.filter (isLater day)).length : Int), all,
    p.opening, p.inflow, p.outflow, p.transfers, p.corrections, p.closing,
    replaced,
    balance o opening (isBooked 0) (books o opening finished later)]

private def setRow (cur kind : Nat) (opening day target : Int) (rows : List Row) : String :=
  let o := owedOf kind
  let now := balance o opening (isBooked day) rows
  let after := books o opening rows (say ⟨day, target⟩ (heard o opening rows))
  let entry := ((after.filter fun r => r.check && r.day == day).map (·.amount)).sum
  s!"1\t{cur}\t{kind}\t{opening}\t{day}\t{target}\t{show' rows}\t" ++ line [
    now, target - now, CashFlux.Accounts.flip o entry,
    ((rows.filter fun r => r.check && r.day == day).length : Int), balance o opening (isBooked 0) after]

/-- `received` is 0 when nobody said what arrives. Between two currencies that is refused here,
because the household has no exchange rate. -/
private def transferRow (curF curT kindF kindT : Nat) (openF openT day amount fee received : Int)
    (rowsF rowsT : List Row) : String :=
  let ok := curF == curT || received ≠ 0
  let arrives := if curF == curT then amount else received
  let f := from' (owedOf kindF) openF 0 day amount fee (heard (owedOf kindF) openF rowsF) rowsF
  let t := to' (owedOf kindT) openT 0 day arrives (heard (owedOf kindT) openT rowsT) rowsT
  let booked (o : Bool) (opening moves : Int) (rows : List Row) : Int :=
    (side o opening 0 (heard o opening rows) rows [moved day moves]).after
  let head := s!"2\t{curF}\t{curT}\t{kindF}\t{kindT}\t{openF}\t{openT}\t{day}\t{amount}\t{fee}\t{received}\t{show' rowsF}\t{show' rowsT}\t"
  if !ok then head ++ line (List.replicate 9 0) else
  head ++ line [1, f.before, f.change, f.after, t.before, t.change, t.after,
    booked (owedOf kindF) openF (CashFlux.Accounts.leaving (owedOf kindF) (amount + fee)) rowsF,
    booked (owedOf kindT) openT (CashFlux.Accounts.arriving (owedOf kindT) arrives) rowsT]

private def pick (seed k : Nat) : Nat := next (seed + 7919 * k) / 2 ^ 16

/-- An amount that is not zero, small or large. -/
private def amountOf (seed k : Nat) : Int :=
  let size : Int := (pick seed k % (if pick seed (k + 1) % 5 == 0 then 90000000000 else 90000) : Nat)
  if pick seed (k + 2) % 2 == 0 then size + 1 else -(size + 1)

/-- Up to six rows around `day`. Those before `first` are ticked, as a finished match leaves them. -/
private def rowsOf (seed : Nat) (first : Int) (checks : Bool) : List Row :=
  (List.range (pick seed 1 % 7)).map fun i =>
    let k := 100 + 20 * i
    let day : Int := (pick seed k % 45 : Nat) - 38
    let check := checks && pick seed (k + 1) % 4 == 0
    let transfer := !check && pick seed (k + 2) % 4 == 0
    let ticked := !check && (decide (day < first) || pick seed (k + 3) % 2 == 0)
    ⟨day, amountOf seed (k + 4), ticked, check, transfer⟩

private def statements : List String :=
  let plain (d a : Int) (t : Bool) : Row := ⟨d, a, t, false, false⟩
  let edges := [
    statementRow 0 0 0 0 (-1000) 0 [],
    statementRow 0 0 10000 (-1) (-1000) 9600 [plain (-2) (-400) false, plain 0 (-1000) false],
    -- a correction on the very day of the statement, and one the day after
    statementRow 1 0 5000 (-3) (-1000) 4200 [plain (-5) (-800) true, ⟨-3, -300, false, true, false⟩, ⟨-2, 700, false, true, false⟩],
    -- a debt stored above zero: a purchase raises it, a payment lowers it
    statementRow 0 1 60000 (-2) (-20) (-65000) [plain (-10) 8000 false, ⟨-6, -3000, false, false, true⟩, plain (-2) 1 false],
    statementRow 2 2 (-600000) (-2) (-20) (-650000) [plain (-10) (-80000) false, ⟨-6, 30000, false, false, true⟩],
    -- a statement one day after the last match (single-day period: first == day)
    statementRow 0 0 10000 (-4) (-4) 8300 [plain (-5) (-1000) true, plain (-4) (-700) false],
    -- an overpaid card, and a row on the last day of a February
    statementRow 0 1 (-2500) (-107) (-1000) 2500 [plain (-107) (-100) false, plain (-106) 9 false],
    -- Start.Now $500 + older imports (+$1,000, -$700) + checkpoint -$300; statement agrees at $500
    statementRow 0 0 50000 0 (-1000) 50000 [plain (-8) 100000 false, plain (-5) (-70000) false, ⟨0, -30000, false, true, false⟩],
    -- debt stored positive-owed with checkpoint agreeing with statement at -$500
    statementRow 0 1 50000 0 (-1000) (-50000) [plain (-4) 20000 false, plain (-2) (-5000) false, ⟨0, -15000, false, true, false⟩],
    -- the largest amounts a form takes
    statementRow 2 0 100000000000000 (-1) (-1000) (-100000000000000) [plain (-1) 100000000000000 true, plain (-1) (-99999999999999) false]]
  let random := (randoms 1641 60).map fun s =>
    let day : Int := -((pick s 2 % 20 : Nat) : Int)
    let first : Int := if pick s 3 % 2 == 0 then -1000 else day - ((pick s 4 % 18 : Nat) : Int)
    let rows := rowsOf s first true
    let kind := pick s 5 % 3
    let opening := amountOf s 6
    -- one in three statements is just what the books say
    let stated := if pick s 9 % 3 == 0 then balance (owedOf kind) opening (isPlain day) rows else amountOf s 10
    statementRow (pick s 13 % 3) kind opening day first stated rows
  edges ++ random

private def balances : List String :=
  let check (d a : Int) : Row := ⟨d, a, false, true, false⟩
  let plain (d a : Int) : Row := ⟨d, a, false, false, false⟩
  let edges := [
    setRow 0 0 10000 0 10000 [],                                    -- already right
    setRow 0 0 10000 0 9000 [check (-3) (-1000)],                   -- right because of a correction
    setRow 0 0 10000 0 10000 [check (-3) (-1000)],                  -- the correction is not needed any more
    setRow 0 1 60000 0 (-55000) [plain (-2) 1000, check (-1) 500],  -- a debt stored above zero
    setRow 0 1 60000 0 2000 [],                                     -- a card that was paid too much
    setRow 1 2 (-60000) (-4) 0 [plain (-4) 100, plain (-3) (-300)], -- a debt that is gone, seen on an earlier day
    setRow 2 0 0 (-9) 500000 [check (-2) 7, check (-20) (-9), plain (-1) (-1500)], -- corrections before and after the day
    setRow 0 0 0 0 100000000000000 [], setRow 0 1 0 0 (-100000000000000) []]
  let random := (randoms 1642 45).map fun s =>
    let day : Int := -((pick s 2 % 25 : Nat) : Int)
    setRow (pick s 3 % 3) (pick s 4 % 3) (amountOf s 5) day (amountOf s 8) (rowsOf s (-1000) true)
  edges ++ random

private def transfers : List String :=
  let plain (d a : Int) : Row := ⟨d, a, false, false, false⟩
  let edges := [
    transferRow 0 0 0 0 10000 0 0 2500 0 0 [] [],
    -- a day to come: what happens until then is in both balances
    transferRow 0 0 0 1 10000 60000 5 2500 300 0 [plain 3 (-7000), plain 5 1, plain 6 (-9)] [plain 5 2000, plain 6 50],
    -- a cash advance from one card to another, paid too much
    transferRow 0 0 1 2 1000 (-1000) (-3) 5000 0 0 [] [],
    transferRow 1 2 0 0 500000 0 0 100000 500 208500 [] [],
    transferRow 2 1 0 1 500000 90000 (-1) 1 0 480 [] [plain 0 7],
    transferRow 0 1 0 0 10000 0 0 2500 0 0 [] [],                   -- no rate and no amount received
    transferRow 0 0 0 0 0 0 0 100000000000000 100000000000000 0 [] []]
  let random := (randoms 1643 45).map fun s =>
    let day : Int := (pick s 2 % 20 : Nat) - 10
    let curF := pick s 3 % 3
    let curT := if pick s 4 % 2 == 0 then curF else pick s 5 % 3
    let received : Int := if pick s 6 % 5 == 0 then 0 else (pick s 7 % 900000 : Nat) + 1
    let fee : Int := if pick s 8 % 2 == 0 then 0 else (pick s 9 % 900 : Nat)
    transferRow curF curT (pick s 10 % 3) (pick s 11 % 3) (amountOf s 12) (amountOf s 15) day
      ((amountOf s 18).natAbs) fee received (rowsOf s (-1000) true) (rowsOf (s + 5) (-1000) true)
  edges ++ random

def main (args : List String) : IO Unit :=
  write args "account-pages.tsv" (statements ++ balances ++ transfers)
