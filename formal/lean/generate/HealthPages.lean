/-
SPDX-License-Identifier: MIT

Writes formal/lean/vectors/health-pages.tsv for CashFlux.HealthPages: households with an average month and
their accounts, and what the Health page counts of them. Go test: internal/kernel/health/pages_model_test.go
(TestHealthPagesMatchTheProvedModel).

Columns: what comes in and goes out in a month; the accounts as `kind:amount:rated:payment:limit:counts`
(kind 0 cash, 1 locked cash, 2 invested, 3 card, 4 loan; the first one is rated cash); then for reserve
`why:cash:tenths:short`, for payments `why:month:percent:short:listed` and for cards
`why:owed:limits:percent:short`. Why is 0 when it counts, and short 0 when the figure is good.
-/
import CashFlux.HealthPages
import CashFlux.Testing

open CashFlux.Testing CashFlux.HealthPages

private def kindNumber : Kind → Nat
  | .cash => 0 | .locked => 1 | .invested => 2 | .card => 3 | .loan => 4

private def whyNumber : Why → Nat
  | .counted => 0 | .noRate => 1 | .noSpending => 2 | .noPayments => 3 | .noCards => 4 | .noLimits => 5

private def bit (b : Bool) : String := if b then "1" else "0"

private def row (income cost : Nat) (accounts : List Account) : String :=
  let shortBy (good : Bool) (n : Int) : Int := if good then 0 else n
  let has := cash accounts
  let month := payments accounts
  let debts := accounts.any isListed
  let o := owed accounts
  let l := limits accounts
  let rw_ := reserveWhy accounts cost
  let pw := paymentsWhy accounts
  let cw := cardsWhy accounts
  let reserve := if rw_ ≠ .counted then s!"{whyNumber rw_}:0:0:0" else
    s!"0:{has}:{tenths has cost}:{shortBy (decide (30 ≤ tenths has cost)) (CashFlux.Health.toReach has 300 cost)}"
  let pay := if pw ≠ .counted then s!"{whyNumber pw}:0:0:0:0" else
    let percent := if debts ∧ 0 < income then share month income 36 else 0
    let gap := if debts ∧ 0 < income then shortBy (decide (percent ≤ 36)) (CashFlux.Health.toStay month 36 income) else 0
    s!"0:{month}:{percent}:{gap}:{(accounts.filter isListed).length}"
  let cards := if cw ≠ .counted then s!"{whyNumber cw}:0:0:0:0" else
    s!"0:{o}:{l}:{used o l}:{shortBy (decide (used o l ≤ 30)) (CashFlux.Health.toStay o 30 l)}"
  "\t".intercalate [toString income, toString cost,
    ",".intercalate (accounts.map fun a =>
      s!"{kindNumber a.kind}:{a.amount}:{bit a.rated}:{a.payment}:{a.limit}:{bit a.counts}"),
    reserve, pay, cards]

private def has (n : Int) : Account := ⟨.cash, n, true, 0, 0, true⟩
private def card (n : Int) (pay limit : Nat) (rated : Bool := true) : Account := ⟨.card, n, rated, pay, limit, true⟩
private def loan (n : Int) (pay : Nat) (rated : Bool := true) : Account := ⟨.loan, n, rated, pay, 0, true⟩

private def fixed : List String := [
  row 300000 200000 [has 600000],                                          -- three months to the cent
  row 300000 200000 [has 599999],                                          -- 2.9 months, a cent short
  row 300000 200000 [has 0], row 300000 0 [has 5000], row 0 200000 [has 5000, loan (-9000) 100],
  row 300000 200000 [has (-100)], row 300000 200000 [has (-100), ⟨.cash, 70, false, 0, 0, true⟩],
  row 300000 200000 [has 100, ⟨.cash, 9999, true, 0, 0, false⟩, ⟨.locked, 5000, true, 0, 0, true⟩, ⟨.invested, 7000, true, 0, 0, true⟩],
  row 300000 200000 [has 100, ⟨.cash, 70, false, 0, 0, true⟩],
  row 300000 200000 [has (-100), ⟨.cash, 0, false, 0, 0, true⟩],           -- nothing needs no rate
  row 300000 200000 [has (-100), ⟨.cash, 70, false, 0, 0, false⟩],         -- left out, so its currency does not matter
  row 300000 200000 [has 1, loan (-500000) 108000],                        -- 36% to the cent
  row 300000 200000 [has 1, loan (-500000) 108001],                        -- a cent more reads 37%
  row 300000 200000 [has 1, loan (-500000) 107900],                        -- 35.97% reads 35%
  row 300000 200000 [has 1, loan (-500000) 0], row 300000 200000 [has 1, loan (-500000) 0, card (-1) 1 0],
  row 300000 200000 [has 1, loan (-90) 5000 false],                        -- a payment nobody can convert
  row 300000 200000 [has 1, loan 0 5000 false],                            -- nothing is owed, so there is none
  row 300000 200000 [has 1, loan (-90) 5000 false, loan (-7) 300], row 300000 200000 [has 1, loan 0 5000],
  row 300000 200000 [has 1, card (-30000) 100 100000], row 300000 200000 [has 1, card (-30001) 100 100000],
  row 300000 200000 [has 1, card (-1) 1 100000], row 300000 200000 [has 1, card (-100001) 1 100000],
  row 300000 200000 [has 1, card (-99999) 1 100000],
  row 300000 200000 [has 1, card 5000 0 100000, card (-40000) 100 100000], -- an overpaid card lends nothing
  row 300000 200000 [has 1, card (-5000) 100 0], row 300000 200000 [has 1, card 0 0 90000 false],
  row 300000 200000 [has 1, card 0 0 90000 false, card (-5000) 100 0],
  row 300000 200000 [has 1, card 0 0 0 false], row 300000 200000 [has 1, card (-50) 0 0 false],
  row 300000 200000 [has 1, ⟨.card, -5000, true, 100, 20000, false⟩],      -- left out of net worth, and still a debt
  row 7 3 [has 9], row 7 3 [has 8],
  row 40000000000 30000000000 [has 90000000001, loan (-90000000000) 14400000001]]

private def pick (s k : Nat) : Nat := next (s + 7919 * k) / 2 ^ 16

private def random : List String := (randoms 1671 90).map fun s =>
  let top := if pick s 1 % 6 == 0 then 30000000000 else 400000
  let income := if pick s 2 % 9 == 0 then 0 else pick s 3 % top + 1
  let cost := if income ≠ 0 && pick s 4 % 9 == 0 then 0 else pick s 5 % top + 1
  let first := has ((pick s 6 % (5 * top) : Nat) - (if pick s 7 % 5 == 0 then 3 * top else 0 : Nat))
  row income cost (first :: (List.range (pick s 8 % 6)).map fun i =>
    let k := 20 + 10 * i
    let rated := pick s (k + 1) % 6 != 0
    let size : Int := (pick s (k + 2) % top : Nat)
    let pay := if pick s (k + 3) % 4 == 0 then 0 else pick s (k + 4) % (top / 6 + 1) + 1
    let limit := if pick s (k + 5) % 4 == 0 then 0 else pick s (k + 6) % (3 * top) + 1
    let counts := pick s (k + 7) % 6 != 0
    let turned := pick s (k + 8) % 6 == 0
    match pick s k % 6 with
    | 0 => ⟨.cash, if turned then -size else size, rated, 0, 0, counts⟩
    | 1 => ⟨.locked, size, rated, 0, 0, counts⟩
    | 2 => ⟨.invested, size, rated, 0, 0, counts⟩
    | 3 => ⟨.loan, if turned then 0 else -size, rated, pay, 0, counts⟩
    | _ => ⟨.card, if turned then size else -size, rated, pay, limit, counts⟩)

def main (args : List String) : IO Unit := write args "health-pages.tsv" (fixed ++ random)
