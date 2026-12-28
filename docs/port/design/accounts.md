# Accounts

## 1. Question and kind

**What do we have, and is that still true?** On an ordinary day people come to type in what the bank app says. On a bad day a card was refused, and they want to know which account is short and what can cover it. A **register**.

Every week they update balances (the main button), look into one account (press its name) and move money (first in "More", and a button on every account). Once a month they match an account with its statement, in three steps. Once a year they add, edit, archive, or sort out groups, banks and spare money, all in "More".

Net worth, its trend and its causes belong to `/networth`; this page never says "net worth". **Loans and Credit (asked in #311)** do not become views of an account: the account states the facts of one debt (rate, limit used, next payment) and links to `/debt?open=<id>`, where the plan is. The addresses `/loans` and `/credit` should lead to `/debt`.

## 2. The answer

`Page.Opening.Case` picks the first sentence; `Old`, `Counted` and `MostlyOld` the second. With `?member=` the `.member` form is used: "Maya has …".

| State | Sentences |
| --- | --- |
| Normal | You have **$12,929.18** in cash and savings and owe **$1,848** on cards. 3 of 9 balances need confirming. |
| Good | You have **$12,929.18** in cash and savings. Every balance is up to date. |
| Overdrawn | Everyday Checking is overdrawn by **$86.20**. You have $10,498 in cash and savings elsewhere. |
| More than half are old | You have **$12,929.18** in cash and savings and owe **$1,848** on cards. 7 of 9 balances need confirming, so the real amounts may be different. |
| No cash accounts | Your accounts hold **$48,200**. / You owe **$223,240**. |
| Partial, cannot know | … That leaves out amounts in ISK, which have no exchange rate. / … The balance of Girokonto cannot be worked out. When nothing has a rate, only: Add an exchange rate for ISK to see what you have. |
| Empty | No answer. The empty view starts the first account. |

**Attention**, from `Page.Concerns`: the kernel picks them, worst first, three at most. Old balances are not among them: the note under the answer counts them, the picture draws them striped and names up to three, and the main button "Update balances" goes through them.

| Kind | Text | Action |
| --- | --- | --- |
| `Overdrawn`, red | Move at least $86.20 into Everyday Checking to cover it. | Move money: `?open=transfer&to=<id>` |
| `OverLimit`, red | Sapphire Card is $120 over its limit of $5,000. | Pay: the same |
| `WillRunShort`, amber | Everyday Checking may be short by $140 on Jan 3, after Rent. | Move money: the same |
| `NoRate`, amber | There is no exchange rate for ISK, so 1 account is not counted. | Add rate: `/settings?view=currencies` |
| `Overbooked`, amber | Goals have set aside $6,000 in Rainy Day, which holds $5,200. | Review goals: `/goals?account=<id>` |
| `Unfinished`, amber | You started matching Everyday Checking with its Nov 30 statement. | Continue: `?match=<id>` |
| `Spare`, amber | Everyday Checking holds $1,150 more than you want to keep there. | Review: `?open=spare` |

## 3. Wireframes

Phone, 360 px: the page; `?open=confirm`, where the keypad covers the lower half; `?match=<id>`, step 2.
```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                     🔔│ │ Update balances                │ │ Match with a statement         │
│ Accounts                 More ˅│ │ Type what your bank shows now. │ │ ✓ Statement  ② Tick   3 Finish │
│ [ Update balances ]            │ │                                │ │                                │
│ You have $12,929.18 in cash    │ │ First Bank                     │ │ $86.20 still to explain. The   │
│ and savings and owe $1,848 on  │ │ Rainy Day Savings              │ │ statement has more than you    │
│ cards. 3 of 9 balances need    │ │ $9,310.00 on Nov 2             │ │ ticked.                        │
│ confirming.                    │ │ ┌──────────────┐               │ │ ┌────────────────────────────┐ │
│ ( Kind | Bank | My groups )    │ │ │ 9,420        │ [   Save    ] │ │ │ ☑ Paycheck       +$2,150.00│ │
│ ┌────────────────────────────┐ │ │ └──────────────┘               │ │ │   Nov 14                   │ │
│ │ You own         $371,129.18│ │ │ Sapphire Card                  │ │ │ ☑ Rent           −$1,400.00│ │
│ │ ˅ Cash and savings         │ │ │ You owed $612.40 on Nov 9      │ │ │   Nov 1                    │ │
│ │                  $12,929.18│ │ │ ( You owe | In your favor )    │ │ │ ☐ Refund, shoes     +$86.20│ │
│ │   $11,741.18 and €1,100.00 │ │ │ ┌──────────────┐               │ │ │   Nov 28                   │ │
│ │ Everyday Checking $2,431.18│ │ │ │              │ [Still right] │ │ │ ☐ Corner Market     −$31.75│ │
│ │ First Bank  Confirmed today│ │ │ └──────────────┘               │ │ │   Nov 30                   │ │
│ │ Rainy Day Savings $9,310.00│ │ │ Homestead Bank                 │ │ └────────────────────────────┘ │
│ │ First Bank                 │ │ │ ✓ Mortgage: now $213,480.00    │ │ 2 later transactions left out  │
│ │ ⚠ Last confirmed Nov 2     │ │ │                                │ │ › How the balance adds up      │
│ │                            │ │ │ › Confirmed lately (6)         │ │   Start over                   │
│ └────────────────────────────┘ │ │                                │ │                                │
│ Home  Transactions  Add  …     │ │ All are still right     [Done] │ │ Back      [It does not add up] │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```

Wide, from 56.25 rem: by kind, the two sides stand next to each other as in a ledger; by bank and by group there is one column. Drawers come from the right and the list stays visible.
```
│ Accounts                             Whose money [Everyone ˅]   More ˅   [Update balances] │
│ You have $12,929.18 in cash and savings and owe $1,848 on cards. 3 of 9 balances need …    │
│ ( Kind | Bank | My groups )                                       Find an account [      ] │
│ ┌ You own ──────────────────── $371,129.18 ┐  ┌ You owe ──────────────────── $225,088.00 ┐ │
│ │ ˅ Cash and savings            $12,929.18 │  │ ˅ Cards                        $1,848.00 │ │
│ │ Everyday Checking              $2,431.18 │  │ Sapphire Card                    $612.40 │ │
│ │ First Bank   Confirmed today             │  │ First Bank   ⚠ Last confirmed Nov 9      │ │
```

**Subtotals over several currencies.** `Group.Total` is in the household's currency, `Group.Parts` are the amounts as held, shown as `Group.Note`.

| Accounts in the group | Amount at the edge | Line under the heading |
| --- | --- | --- |
| One currency | $2,516.18, or €1,100.00 | none, or "about $1,188" |
| Several, all with a rate | $12,929.18 | $11,741.18 and €1,100.00 (three or more: with commas) |
| Some without a rate | $11,741.18 | $11,741.18 and ISK 84,000; then the note of `design.Total` |
| None with a rate | none, never $0 | ISK 84,000, no exchange rate |

A row shows its own currency; `Row.InBase` adds the fact "about $1,188". Under "You owe" debts have no minus, in the other two views they do; `Row.Amount` has the right sign already. **The side follows the balance, not the kind**, as on Net worth and Home: an overpaid card is under "You own" in the group "Cards", with the fact "In your favor"; an overdrawn account is under "You owe" in the group "Cash and savings", with the fact "Overdrawn". The kinds have one order on both sides: Cash and savings, Investments, Property and vehicles, Other, Cards, Loans. An account left out by choice is not in the totals and says so: "Not in the totals".

**Old balances.** Facts of a row: the bank (by bank: the kind), the owner if it is one person's, and one about trust: its worst concern ("Overdrawn", "Over its limit", "May run short"), else "Confirmed today". An old balance says "Not confirmed since Nov 2" or "Never confirmed" on a line of its own, in amber, so that nobody takes it for one from yesterday. No row has a button: "Update balances" goes through all of them, and pressing a row opens the account with its own "Update balance". Three buttons that do what the main one does made the page restless and the rows twice as high.

**On a phone** the ways to group are in "More" and the search field is there from ten accounts on. It stands on the page and not behind a button, which would take the same room.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`; `Main` "Update balances", `MainWhen` may edit and has accounts; `design.MemberFilter` in `Scope`, with two members or more | `Page` | `?open=confirm`, `?member=` |
| More | Move money, Add account, Groups, Banks, Spare money, Show archived accounts (`Checked`); viewers see only the last | `CanEdit`, `CanTransfer` | `?open=transfer`, `new`, `groups`, `banks`, `spare`; `?archived=1` |
| View | `kit.Segmented`: Kind, Bank, My groups (only if there are any). `kit.SearchField`, `Debounce` 200 ms, only from ten accounts (`CanSearch`) | `Page.By` | `?view=`, `?q=` |
| Lists | `design.Rows` with `Groups` and `OnFold`, one panel per side, archived accounts in a last one; `Row.Href` opens the account, `Facts` as above, `Total` at the edge; own groups have `Action` "Edit" | `Side`, `Group`, `Row`, `Page.Archived` | `?open=<id>`, `SetFolded`, `?open=groups&group=<id>` |

**One account**, `?open=<id>`: `design.Drawer` with `design.Record` on `Account`, in this order.
1. "Everyday Checking holds **$2,431.18**." or "You owe **$612.40** on Sapphire Card."; "Last confirmed Nov 9."; then its own concerns with their actions.
2. Main "Update balance". Beside it "Move money" (debts "Pay", investments "Holdings", `/investments?account=<id>`) and "Transactions" (`/transactions?account=<id>`). "More": Match with a statement (`CanMatch`), Edit details, Use for my new transactions, Use for everyone's new transactions (both `Checked`; `SetMemberDefault`, `SetHouseholdDefault`), Attach document, Sign-in details (`/settings?view=vault&account=<id>`), Archive or Restore (`SetArchived`), Delete account (`Remove`, only if `CanRemove`). All run at once, with Undo.
3. `design.Trend`, titled with its message: "Lowest point ahead: $410 on Jan 2, after Rent". `Past`; for cash also the next 90 days as `Expected`. `kit.Segmented` 90 days, 12 months, All (`?days=90|365|all`). Below: "In $4,300 and out $3,870 this month", or "Up $640 this month" for things with a value.
4. "Coming up": three rows, one that is past in red as "Was due Mar 3", "All bills" (`/recurring?account=<id>`), and "2 charges here look like bills". "Set aside": goals with amounts, to `/goals?open=<id>`.
5. "Details", `widgets.Descriptions` `Inline`, only what is filled in: bank with website and phone, kind, owner or shares, limit used "28% of $5,000", rate, minimum payment, payment day, statement day, yield, locked until, matched through, left out of net worth, own fields, who inherits it, notes. Debts: "See how to pay it off".
6. "Documents", `design.Rows`, `Plain`: "Added Mar 3", "Runs out Mar 3, 2027", in red "Ran out" once that is past; the title opens the file (`/artifacts?open=<id>`), Remove with Undo, "Attach document" below. Without one there is no heading, only the entry under "More". `?attach=<id>`: `widgets.FileDrop` for a PDF or picture, label, "Runs out on". Within 30 days of that day there is a to-do, added on saving or when the page opens.

**Update balances**, `?open=confirm` for all old ones, `?confirm=<id>` for one. `Checks` is read together with the page, so the caret and the keypad come with the press.
- Grouped by bank, since a bank app shows its accounts together. Old ones first, the rest under `kit.Disclosure` "Confirmed lately". Order and place are fixed on opening, the amounts stay live. A row `CheckedToday` reads "✓ Rainy Day Savings: now $9,420.00"; Undo opens it again.
- Each row is an `h.Form` with a `kit.CurrencyField` (`Draft` starts empty) and one submit button. `CalcField` would bring up letters instead of the keypad. Empty, the button is "Still right" (`ConfirmBalances`); with something typed it is "Save" (`SetBalance`, `Shown` from the row). Every row saves by itself, so going to the bank app and back loses nothing.
- Then focus moves to the next open row, and after the last to "Done". A debt has `kit.Segmented` "You owe / In your favor" (`Owed`), so nobody types a minus. "All are still right" confirms every old row that is still empty, in one command.
- With one id: that row, "On" (`kit.DateField`, today, not later), and from `PreviewBalance` "CashFlux adds a correction of +$110.00". Things with a value are asked "What is it worth now?". From Home or from a row this is an amount and Go, nothing else.

**Match with a statement**, `?match=<id>`: `widgets.Stepper` with `NoActions`, buttons fixed at the bottom edge. `Reconciliation(ctx, id, nil)`; `Resumed` starts at step 2.

| Step | Shows | Buttons |
| --- | --- | --- |
| 1 Statement | "Last day" (`kit.DateField`) and "Balance on that day" (`kit.CurrencyField`, debts with owe or favor). "Matched through Oct 31." `kit.Disclosure` "Past statements": day, balance, "off by $4.10"; the latest has "Reopen" (`ReopenReconciliation`). | "Next": `KeepStatement`; from here on everything is kept, so closing never asks. Goes to step 3 if it matches already. |
| 2 Tick | Status sentence, `aria-live` polite. `widgets.List`, `SelectMultiple`, of `Ticked` and `Open` by day, amount in `Trailing`; each tick is `SetCleared` through `Command.Queue`. "Tick all 14: that makes it match", when `DifferenceIfAll` is zero. `kit.Disclosure` "How the balance adds up" with `Period`. "Start over": `CancelReconciliation`, with Undo. | "Back"; "Next" as the main button once it matches, before that "It does not add up" (`kit.Outline`). |
| 3 Result | "Everyday Checking matches the statement of Nov 30." Otherwise "The statement has $86.20 more than you ticked." and three rows, each with its button. | "Finish" (`FinishReconciliation`). Otherwise "Add transaction" (`/transactions?open=new&account=<id>`), "Add correction" (`AdjustToStatement`; then it matches), "Finish anyway" (`Accepted`). |

**Transfer**, `?open=transfer&account=<from>&to=<id>`: `design.Editor`. From and To (`ChoiceInput`, grouped by kind, each with its balance), Amount (`AmountInput` in the currency of From), Day. "Arrives as" only between currencies, filled in at the saved rate, required without one. Switch "This pays the bill due Dec 28", on when `TransferForm.Bill` is there. In `Fold` "More choices": bank fee, note, repeat. Under the fields, from `PreviewTransfer`: "Everyday Checking: $2,431.18 becomes $1,931.18" for both sides; `Shown` goes along.

**Account form**, `?open=new`, `?edit=<id>`: `design.Editor` on `Form`. Name; Kind (grouped); "How much is in it now?" or "How much do you owe now?" (new only); Bank (`PickInput`; a name that is not in the list is taken as typed); Whose (two members or more); for debts limit, rate (`PercentInput`), minimum payment, payment day (`NumberInput`). In `Fold` "More choices": currency, shares, statement day, lender, yield or growth, locked until, starting balance (`?edit=` only), "I owe this money" (kind Other), leave out of net worth, confirm it every … days, never remind me, who inherits it, notes, own fields (`CustomInputs`). `CurrencyFixed` and `KindFixed` disable a field and say why in its help.

**Smaller drawers.** `?open=groups` and `?open=banks`: `design.Rows`, `Plain`, with the number of accounts, "Edit" (`&group=<id>`, `&bank=<id>`) and "Add"; both show the form in the same drawer. A group: name, `ListInput` of `Choices` ("now in Family"), `AddGroup`, `EditGroup`, `RemoveGroup`. A bank: name, website, phone, note, `AddInstitution`, `EditInstitution`, `RemoveInstitution`. `?open=spare`: `Sweeps.Suggestions`, each "Move $1,150" (`ApproveSweep`) and "Not this time" (`DismissSweep`); `Rules`, each with its `Problem` and "Remove rule"; "Add rule" shows the form of `AddSweepRule` in the same drawer.

## 5. States

- **Loading:** nine lines. **Failed:** `design.Load` says so with "Try again"; the chart, coming up and documents of an account fail one by one.
- **Empty:** "Start with the account you use most", with "Add account"; no main button in the head. Nothing found: "No account is called "xyz"", "Clear search". A member without accounts: "Jonas has no accounts yet", "Show everyone".
- **Read-only:** the line in the head. Views, search, folding and links stay. An account has no main button and no "More".
- **Conflict:** a balance keeps what was typed: "This changed meanwhile and is now $9,512.40. Save again to use yours." Forms: "Use mine", "Use theirs". **Partial:** see sections 2 and 3. An account that cannot be worked out shows "Unknown" and no amount.

## 6. What moved, merged or went away

| Today | Now |
| --- | --- |
| Net worth, change this month, six-month line, debt compared with assets, money by how quickly it can be used, idle cash | `/networth`; idle cash `/allocate`. Assets and debts are the totals of the two sides, fresh balances the second sentence |
| Contradiction warnings, spent goal money, low balance ahead, sweep cards | Attention and "Spare money" |
| All, assets, debts; type filter; eight sort orders | The kinds. Inside a group: the person's own order, else largest first. By due day: `/recurring`; by rate: `/debt`; by age: "Update balances" |
| Old accounts folded away, set the balance, mark updated, mark all updated | One drawer, "Update balances" |
| Services, "Add service" | `/recurring`, whose items carry the service mark. Existing accounts of the kind "utilities" stay under "Other" and can be edited; no new ones |
| Row badges, shared and primary marks, credit used, details in the row | The account's drawer; a row has facts and one warning |
| "Investigate cleared", "Save and finish later" while reconciling | Ticked rows stay in the list; everything is kept without asking |
| Sign-in details; exchange rates in the menu; sample data; dialogs opened by other pages | The vault in Settings, beside the passcode it needs, linked from the account; Settings, linked where a rate is missing; Home; addresses |
| Dropped: "How these numbers are calculated", the formula name of an account | Totals stand above what they add up; formulas and their names belong to Studio |
| Dropped: "easy to access" and "low risk" from 0 to 100, snooze until a day, bank colour, copy an account, category of a correction | Nobody can say what 60 means, and the kind says enough; "confirm it every … days" and "never" remain; no list shows the colour; a correction is not spending, and its row in Transactions can still get a category. Stored values stay |

## 7. Addresses and keys

`/accounts` with `view=kind|bank|group`, `member`, `q`, `archived=1`, and one drawer at a time: `open=<id>` (with `days`), `open=new|confirm|transfer|spare`, `open=groups` (with `group=<id>`), `open=banks` (with `bank=<id>`), `confirm=<id>`, `match=<id>`, `settle=<id>`, `edit=<id>`, `attach=<id>`. **One address for all old balances is better than many `?confirm=<id>`, so Home should link to `?open=confirm`**; `?confirm=<id>` is for a link about one account. The source of a transfer is `account`, because `from` means a day. Without `view`: the one used last, else own groups, else kind. After `edit` and `attach` the account opens again; other drawers close. **Keys:** `/` searches, `n` updates balances. ↑ ↓ move between names, ← → fold a group, Enter opens, Escape closes and returns focus to what opened the drawer. Step 2: arrows move, Space ticks, Ctrl+A ticks all. Forms start in their first field, a new step at its status sentence.

## 8. Copy

| About | Key, after `web.accounts.`, and text; plural forms are written one / other |
| --- | --- |
| page | `title` Accounts<br>`update.all` Update balances<br>`transfer` Move money<br>`add` Add account<br>`groups` Groups<br>`banks` Banks<br>`spare` Spare money<br>`archived.show` Show archived accounts<br>`archived` Archived<br>`view` Group by<br>`view.kind` Kind<br>`view.bank` Bank<br>`view.group` My groups<br>`find` Find an account<br>`find.none` No account is called "{text}"<br>`find.clear` Clear search<br>`empty.title` Start with the account you use most<br>`empty.text` Give it a name and what is in it today. You can add the others later.<br>`member.none` {member} has no accounts yet<br>`member.all` Show everyone |
| answer | `answer.cash` You have {cash} in cash and savings.<br>`answer.cards` You have {cash} in cash and savings and owe {cards} on cards.<br>`answer.cash.old` When last confirmed, you had {cash} in cash and savings.<br>`answer.cards.old` When last confirmed, you had {cash} in cash and savings and owed {cards} on cards.<br>`answer.overdrawn` {account} is overdrawn by {amount}.<br>`answer.elsewhere` You have {cash} in cash and savings elsewhere.<br>`answer.owned` Your accounts hold {amount}.<br>`answer.owed` You owe {amount}.<br>`answer.current` Every balance is up to date.<br>`answer.check` {count} of {total} balances needs confirming. / {count} of {total} balances need confirming.<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.unknown` The balance of {accounts} cannot be worked out.<br>`answer.noRate` Add an exchange rate for {currencies} to see what you have.<br>`answer.cash.member` {member} has {cash} in cash and savings.<br>`answer.cards.member` {member} has {cash} in cash and savings and owes {cards} on cards.<br>`answer.cash.old.member` When last confirmed, {member} had {cash} in cash and savings.<br>`answer.cards.old.member` When last confirmed, {member} had {cash} in cash and savings and owed {cards} on cards.<br>`answer.owned.member` The accounts of {member} hold {amount}.<br>`answer.owed.member` {member} owes {amount}. |
| attention | `need.overdrawn` Move at least {amount} into {account} to cover it.<br>`need.overLimit` {account} is {amount} over its limit of {limit}.<br>`need.short` {account} may be short by {amount} on {day}, after {cause}.<br>`need.rate` There is no exchange rate for {currencies}, so {count} account is not counted. / …, so {count} accounts are not counted.<br>`need.goals` Goals have set aside {amount} in {account}, which holds {balance}.<br>`need.match` You started matching {account} with its {day} statement.<br>`need.spare` {account} holds {amount} more than you want to keep there.<br>`act.rate` Add rate<br>`act.goals` Review goals<br>`act.continue` Continue<br>`act.review` Review |
| lists | `own` You own<br>`owe` You owe<br>`group.none` Not in a group<br>`bank.none` No bank named<br>`kind.cash` Cash and savings<br>`kind.invested` Investments<br>`kind.property` Property and vehicles<br>`kind.other` Other<br>`kind.cards` Cards<br>`kind.loans` Loans<br>`parts.two` {first} and {second}<br>`parts.noRate` {amounts}, no exchange rate<br>`about` about {amount}<br>`checked` Confirmed {day}<br>`checked.old` Last confirmed {day}<br>`checked.never` Never confirmed<br>`fact.overdrawn` Overdrawn<br>`fact.overLimit` Over its limit<br>`fact.short` May run short<br>`fact.goals` Less than goals set aside<br>`fact.favor` In your favor<br>`fact.leftOut` Not in the totals<br>`unknown` Unknown<br>`type.checking` Checking<br>`type.debit` Debit card<br>`type.savings` Savings<br>`type.cash` Cash<br>`type.credit_card` Credit card<br>`type.line_of_credit` Line of credit<br>`type.loan` Loan<br>`type.personal_loan` Personal loan<br>`type.mortgage` Mortgage<br>`type.utilities` Bill<br>`type.investment` Investments<br>`type.retirement` Retirement<br>`type.crypto` Crypto<br>`type.property` Property<br>`type.vehicle` Vehicle<br>`type.other` Other |
| one account | `holds` {account} holds {amount}.<br>`owes` You owe {amount} on {account}.<br>`last` Last confirmed {day}.<br>`update` Update balance<br>`pay` Pay<br>`holdings` Holdings<br>`transactions` Transactions<br>`match` Match with a statement<br>`edit` Edit details<br>`default.mine` Use for my new transactions<br>`default.all` Use for everyone's new transactions<br>`attach` Attach document<br>`signIn` Sign-in details<br>`archive` Archive<br>`restore` Restore<br>`remove` Delete account<br>`flow` In {in} and out {out} this month<br>`change.up` Up {amount} this month<br>`change.down` Down {amount} this month<br>`change.none` No change this month<br>`chart.low` Lowest point ahead: {amount} on {day}, after {cause}<br>`chart.past` Balance since {day}<br>`days.90` 90 days<br>`days.365` 12 months<br>`days.all` All |
| its sections | `soon` Coming up<br>`soon.all` All bills<br>`soon.late` Was due {day}<br>`soon.found` {count} charge here looks like a bill / {count} charges here look like bills<br>`aside` Set aside<br>`aside.waits` Waits to be transferred<br>`details` Details<br>`details.limit` {percent}% of {limit}<br>`details.matched` Matched through<br>`details.used` Limit used<br>`details.payoff` See how to pay it off<br>`files` Documents<br>`file.added` Added {day}<br>`file.until` Runs out {day}<br>`file.over` Ran out {day}<br>`file.remove` Remove<br>`file.label` What is it?<br>`file.expires` Runs out on<br>`file.expiresHelp` We add a to-do before this day.<br>`file.save` Attach document<br>`file.saved` Document attached<br>`file.removed` Document removed. Other details are labelled as in the form |
| update | `check.text` Type what your bank shows now.<br>`check.had` {amount} on {day}<br>`check.owed` You owed {amount} on {day}<br>`check.never` {amount}, never confirmed<br>`check.field` Balance of {account} in {currency}<br>`check.worth` What is {account} worth now, in {currency}?<br>`check.owe` You owe<br>`check.day` On<br>`check.save` Save<br>`check.right` Still right<br>`check.allRight` All are still right<br>`check.done` Done<br>`check.now` {account}: now {amount}<br>`check.lately` Confirmed lately ({count})<br>`check.correction` CashFlux adds a correction of {amount}.<br>`check.same` Nothing changes.<br>`check.entry` Balance correction<br>`check.meanwhile` This changed meanwhile and is now {amount}. Save again to use yours.<br>`check.saved` {account} updated<br>`check.confirmed` {count} balance confirmed / {count} balances confirmed |
| match | `match.one` Statement<br>`match.two` Tick<br>`match.three` Result<br>`match.day` Last day<br>`match.balance` Balance on that day<br>`match.through` Matched through {day}.<br>`match.past` Past statements<br>`match.off` off by {amount}<br>`match.reopen` Reopen<br>`match.more` {amount} still to explain. The statement has more than you ticked.<br>`match.less` {amount} still to explain. The statement has less than you ticked.<br>`match.ok` {account} matches the statement of {day}.<br>`match.all` Tick all {count}: that makes it match<br>`match.later` {count} later transaction left out / {count} later transactions left out<br>`match.sums` How the balance adds up<br>`match.before` Before<br>`match.in` Money in<br>`match.out` Money out<br>`match.transfers` Transfers<br>`match.corrections` Corrections<br>`match.after` After<br>`match.restart` Start over<br>`match.next` Next<br>`match.back` Back<br>`match.gap` It does not add up<br>`match.finish` Finish<br>`match.add` Add transaction<br>`match.addText` Something on the statement is not in CashFlux.<br>`match.correct` Add correction<br>`match.correctText` Book {amount} so that it matches.<br>`match.entry` Statement correction, {day}<br>`match.accept` Finish anyway<br>`match.acceptText` Keep a note that {amount} is unexplained.<br>`match.done` {account} matched through {day}<br>`match.reopened` Statement reopened<br>`match.restarted` Ticks and corrections taken back<br>`match.corrected` Correction added |
| transfer | `move.from` From<br>`move.to` To<br>`move.amount` Amount<br>`move.day` Day<br>`move.received` Arrives as<br>`move.bill` This pays the bill due {day}<br>`move.fee` Bank fee<br>`move.note` Note<br>`move.repeat` Repeat<br>`move.never` Never<br>`move.weekly` Every week<br>`move.biweekly` Every two weeks<br>`move.monthly` Every month<br>`move.quarterly` Every quarter<br>`move.yearly` Every year<br>`move.after` {account}: {before} becomes {after}<br>`move.debt` {account}: you owe {after} instead of {before}<br>`move.entry` Transfer<br>`move.done` Money moved |
| account form | `form.new` Add account<br>`form.edit` Edit details<br>`form.name` Name<br>`form.kind` Kind<br>`form.have` How much is in it now?<br>`form.owe` How much do you owe now?<br>`form.bank` Bank<br>`form.whose` Whose<br>`form.everyone` Everyone's<br>`form.limit` Credit limit<br>`form.rate` Interest per year (%)<br>`form.minimum` Minimum payment<br>`form.due` Payment day<br>`form.closes` Statement day<br>`form.lender` Lender<br>`form.currency` Currency<br>`form.shares` Shares (%)<br>`form.start` Starting balance<br>`form.yield` Interest earned per year (%)<br>`form.growth` Expected growth per year (%)<br>`form.locked` Locked until<br>`form.debt` I owe this money<br>`form.uncounted` Leave out of net worth<br>`form.every` Confirm it every … days<br>`form.never` Never remind me to confirm it<br>`form.heir` Who inherits it<br>`form.notes` Notes<br>`form.save` Save account<br>`added` Account added<br>`saved` Account saved<br>`archive.done` Account archived<br>`restore.done` Account restored<br>`remove.done` Account deleted<br>`default.set` Used for new transactions<br>`default.off` No longer used for new transactions |
| groups, banks | `entry.edit` Edit<br>`entry.accounts` {count} account / {count} accounts<br>`group.add` Add group<br>`group.name` Name<br>`group.accounts` Accounts<br>`group.elsewhere` now in {group}<br>`group.save` Save group<br>`group.saved` Group saved<br>`group.remove` Remove group<br>`group.removed` Group removed. Its accounts are still here.<br>`bank.add` Add bank<br>`bank.name` Name<br>`bank.site` Website<br>`bank.phone` Support phone<br>`bank.note` Note<br>`bank.save` Save bank<br>`bank.saved` Bank saved<br>`bank.remove` Remove bank<br>`bank.removed` Bank removed. Its accounts keep the name. |
| spare money | `spare.text` {from} holds {balance}. You keep {keep}, and {reserved} is set aside or waits to be transferred.<br>`spare.move` Move {amount}<br>`spare.skip` Not this time<br>`spare.weekly` Keep {keep} in {from} and move the rest to {to} every week<br>`spare.biweekly` … every two weeks<br>`spare.monthly` … every month<br>`spare.quarterly` … every quarter<br>`spare.from` Account<br>`spare.keep` Keep in it<br>`spare.to` Move the rest to<br>`spare.often` How often<br>`spare.add` Add rule<br>`spare.remove` Remove rule<br>`spare.moved` {amount} moved to {to}<br>`spare.skipped` Skipped until next time<br>`spare.added` Rule added<br>`spare.removed` Rule removed |

## 9. Missing

**Kernel, `accounts.API`**, most needed first. The commands named above are committed (d3f08889). Every query also returns an `error`.
```go
Page(ctx context.Context, view View) Page // View{By Grouping; MemberID, Search string; Archived bool}; By "" is the saved one
Checks(ctx context.Context) Checks        // for Update balances; all accounts in use, by bank, oldest first
Account(ctx context.Context, accountID string, days int) Account // days of history, 0 for all of it
TransferForm(ctx context.Context, fromID, toID string) TransferForm
AttachDocument(ctx, accountID string, d Document) kernel.Receipt; RemoveDocument(ctx, accountID, artifactID string) kernel.Receipt
SetFolded(ctx, groupID string, folded bool) kernel.Receipt; SetGrouping(ctx, by Grouping) kernel.Receipt // both EditOwn
type Page struct { Today time.Time; CanEdit, CanTransfer, CanSearch, HasGroups bool; Accounts int; By Grouping; Members []Owner; Opening Opening; Concerns []Concern; Sides []Side; Archived []Row }
type Opening struct { Case Case; Cash, Cards, Owned, Owed kernel.Total; Account string; Short money.Money; Old, Counted int; MostlyOld bool; Unknown []string }
type Side struct { Kind SideKind; Total kernel.Total; Groups []Group } // own and owe, by the sign of each balance; a single one by bank and by group
type Group struct { ID, Name string; Kind Kind; Total *kernel.Total; Parts []money.Money; Folded bool; Rows []Row }
type Row struct { ID, Name, Bank, Owner string; Type domain.AccountType; Amount, InBase *money.Money; Checked time.Time; Old, InFavor, LeftOut bool; Worst ConcernKind }
type Concern struct { Kind ConcernKind; AccountID, Account, Cause string; Amount, Limit, Balance money.Money; Day time.Time; Count int; Missing []string }
type Check struct { AccountID, Name string; Checked time.Time; Old, CheckedToday, Owed, Valued bool; Shown, Amount money.Money } // Checks{Banks []Bank{Name; Rows []Check}}
type Account struct { Row; Form Form; Concerns []Concern; CanMatch, CanTransfer, CanRemove, Archived, Mine, Everyones bool; Past, Ahead []DayBalance /* Day, Amount */; Low *Concern; In, Out money.Money; Change *money.Money; LimitUsed *int; Matched time.Time; Soon []Due; Found int; Aside []Reserved; Documents []DocumentRow }
type TransferForm struct { From, To []TransferChoice; Bill *BillDue; Rated bool } // TransferChoice{AccountID, Name, Bank string; Kind Kind; Balance money.Money}
```

- `Reconciliation.Ticked []StatementRow` and `BookedIDs []string`: what this unfinished match has done, also after a reload. Without them a wrong tick cannot be taken back and "Start over" cannot work.
- `Owed bool` in `BalanceUpdate`, `Statement` and `Draft`: the amount is what is owed, typed without a sign.
- `RemoveInstitution` must write the bank's name on its accounts as text, as the baseline does. Today it only clears `InstitutionID`, and an account linked by `SetInstitution` ends up without a bank.
- `Transfer.Repeat domain.RecurringCadence`, saved as a recurring transfer in the same step. The baseline has it, the committed `Transfer` does not. `Page`, `/` and `/networth` share the definitions of cash, own, owe and the kinds ([KIT.md](../KIT.md), "One meaning on every page"), and all leave out future transactions, as `Balance` does.

**Shared parts** are those of [KIT.md](../KIT.md): `MemberFilter`, `MoreFn`, `Rows` with `Groups`, `Record`, `Trend`, the inputs, `Fold`, `Command.Queue`. Still missing: `RowsOpts.Total rx.Getter[*kernel.Total]`, the total beside the panel's title ("You own $371,129.18"), and `Section.When rx.Getter[bool]`, so that an account without bills or goals has no empty heading. `PickInput` must take a text that is not among its options (a new bank), and `Trend` needs a table of its numbers for people who cannot see the line.

**Other pages:** `account` as a filter on Transactions, Bills & recurring, Goals and Investments; `/debt?open=<account id>`; `/settings?view=currencies` and `?view=vault`.

**Widgets:** filed [#203](https://github.com/monstercameron/GoWebFrameWidgets/issues/203) a tone for the metadata of a row, and [#204](https://github.com/monstercameron/GoWebFrameWidgets/issues/204) folding the optional fields of a form. Open already: #202 the title of a row as a link, #195 a drawer that can be asked before it closes. Werks: nothing.

## 10. Built so far

The answer, what needs a look, the picture, the accounts by kind, bank or group, one account with its balance over time and what came in and went out, its form, updating balances in a round, transfers, matching a statement, sweeping spare money, search and the accounts of one member.

**The picture** (`design.HeldPicture`) shows what is owned against what is owed as two bars of one scale, each made of its accounts, from `Page.Own` and `Page.Owe`. Its title names the largest one: "The House is 71% of what you own". Pointing at a part or a row lights up both, choosing a part opens the account. Accounts without a rate, and those left out by choice, are named below it. It follows the member and not the search, and is not there for a single account.

**The small line** at each account is its balance over the last half year, one a week, from `Row.Past`. The drawer has the same with days and numbers.

**Documents** go to the store for files of the device, not into the record. The page adds the to-dos of documents that run out when it opens, as the page before did, so somebody who never opens it is not reminded.

**Old debts** (#530), `?settle=<id>`. Earlier versions stored some debts as a positive number. The app corrects them by itself, and only where the entries do not show how they were meant does this page ask.
- A line under the answer names the debts, "CashFlux cannot tell for sure what you owe on Old Card.", with "Decide" (viewers: "Look"). It comes before the other concerns, because the figures of the page depend on it. Without a question the page says nothing about it.
- The drawer says why it asks, lists the entries in question without a sign ("Written as money out"), and has a button for each answer the kernel allows, with the balance now and after it. None is chosen beforehand. With one answer it says why there is no other. With none it says what has to be put right first, and leads to the statements or the transactions.
- "Count them as now" is only true while the debt has not been corrected. For an entry that came later the same answer reads "Count them as before", because it turns the entry around.
- A dialog names the debt and the new balance once more. Its title already says "for good": with large letters the text scrolls, and "This cannot be undone" can be out of sight at first. There is no Undo: the kernel refuses it. A copy of the household is stored first, and without one nothing changes. The way back is that copy in Settings, which brings the question back too; `TestTheCopyIsTheWayBack` goes there and back.
- The copy is always one of "Before debts were corrected", also for an entry that came late. The app replaces the copies it makes for late entries by itself, and this one is the only way to change one's mind. It also stays when the change is refused.
- Afterwards the focus goes to the answer of the page, because the button "Decide" leaves with the question.
