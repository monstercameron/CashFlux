# Setup

Baseline: [pages/setup.md](../pages/setup.md). Issues: #465 (page), #466 (phone). Shared parts: [KIT.md](../KIT.md). Kernel area `setup` (#463).

## 1. Question and kind

**What does CashFlux need to know before it can tell me what I can spend?** Kind: **settings**, one step at a time. It is used once, on a phone, by someone who has not decided yet whether to stay. So the first question already gives an answer, each step saves at once, and each can be skipped.

| Step | Asks | What comes of it |
|---|---|---|
| 1 Accounts | one amount: what is in the account you pay from | "Before your bills, you can spend **$2,431.18** until Dec 31." |
| 2 Bills | the largest bills | the figure sinks to what is really left |
| 3 Pay | how much comes in, and when | what comes in next |
| 4 Categories | which of 12 usual categories to start with | payments can be sorted from the first one on |
| 5 People | who shares the money | whose money it is |

**From nothing to an answer: one number typed, one button.** The currency is a field of the first account and no step of its own. The one of the region is chosen already and is called a guess. The first account is called what it is, "Checking". Bills come before pay, because bills change what can be spent this month and pay does not.

**Import first? No, second.** #465 asks it. One account with its balance takes ten seconds on a phone and gives Home its answer. A bank file is on a computer, needs an account to go into, and its rows say what was spent, not what is there. So a file is offered as soon as the first account stands.

**How an empty Home leads here.** While Home is empty (`Page.Empty`: no accounts, no transactions), its empty view should have one main button, **Set up CashFlux**, which opens `/setup`. "Look around with sample data" stays beside it. Home never sends anybody here by itself: Back would then bounce, and somebody who opened Home wants to see Home. After the last step, "Go to Home" leads back, and the answer there ("You can spend $951 until Dec 31") is the result of the setup; there is no page that says "all set". Someone who left halfway finds the same button while Home is empty, and `/setup` opens where they stopped. Help links here too. What Home has to change is in section 9.

## 2. The answer

It says what is known by now, or what is missing. `design.Opening` of the current step.

| Step | Nothing yet | Known |
|---|---|---|
| Accounts | What is in the account you pay from? That is enough for a first answer. | Before your bills, you can spend **$2,431.18** until Dec 31. With a card, a note: You have $2,431.18 in cash and savings and owe $612.40 on cards. |
| Bills | Add your largest bills, to see what is really left. | You can spend **$1,031.18** until Dec 31. Note: You have added 2 bills. Rent is next: $1,400, due Dec 28. |
| Pay | Say when you are paid next, to see what comes in. | The next **$2,150** arrives Friday. |
| Categories | Categories show where your money goes. Start with these, and untick what you do not need. | You have 12 categories. |
| People | Start with your own name. / So far it is only Maya. Add who shares the money with you. | 2 people share this household. |
| all done, no `view` | | You can spend **$1,031.18** until Dec 31. Note: Everything is set up. / That is enough to start. What you skipped can wait. |

**The figure is that of Home**, `dashboard.Spendable`, with a sentence for each of its states. While there are no bills it says "Before your bills", because it is more than the truth. Without an account that holds cash the page says what there is instead: "You owe **$223,240**."

**What is kept.** While nothing saves the household (#695), the first question and the end say: "This version does not save yet: what you enter is gone when you reload or close the page." `Area.Kept` decides it, one line in `internal/webui/setup_area.go`.

After the first account a link stands under the answer: "Import a file from your bank" → `/documents?open=new`.

## 3. Wireframes

Phone, 360 px: step 1; step 1 after saving; step 2; step 2 after saving.

```
┌──────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐
│ Set up CashFlux              │ │ Set up CashFlux              │ │ Set up CashFlux              │ │ Set up CashFlux              │
│ Step 1 of 5 ▾                │ │ Step 1 of 5 ▾                │ │ Step 2 of 5 ▾                │ │ Step 2 of 5 ▾                │
│ What is in the account you   │ │ Before your bills, you can   │ │ Add your largest bills, to   │ │ You can spend $1,031.18      │
│ pay from? That is enough for │ │ spend $2,431.18 until Dec 31.│ │ see what is really left.     │ │ until Dec 31.                │
│ a first answer.              │ │ Import a file from your bank │ │ What is it?                  │ │ You have added 1 bill. Rent  │
│ Kind                         │ │                              │ │ [ Rent                      ]│ │ is next: $1,400, due Dec 28. │
│ [ Checking                 ▾]│ │ You own                      │ │ How much is it?              │ │                              │
│ How much is in it now?       │ │ Checking           $2,431.18 │ │ [ $ 1,400                   ]│ │ Rent               $1,400.00 │
│ [ $ 2,431.18|               ]│ │                              │ │ When is it due next?         │ │ Dec 28    Every month        │
│ ( ) It is overdrawn          │ │ [Next: your bills           ]│ │ [ 12/28/2026                ]│ │                              │
│ Currency                     │ │ [Add another account        ]│ │ How often?                   │ │ [Next: your pay             ]│
│ [ US Dollar (USD)          ▾]│ │                              │ │ [ Every month              ▾]│ │ [Add another bill           ]│
│ A guess from your region …   │ │                              │ │                              │ │                              │
│          Skip  [Add account] │ │                              │ │             Skip  [Add bill] │ │                              │
└──────────────────────────────┘ └──────────────────────────────┘ └──────────────────────────────┘ └──────────────────────────────┘
```

A wide window adds the rail and nothing else. The column stays as wide as a form, at the left, because there is still only one question.
```
│ rail │ Set up CashFlux                                   Step 1 of 5 ▾
│      │ Before your bills, you can spend $2,431.18 until Dec 31.
│      │ Import a file from your bank
│      │ (the same list)
│      │ [Next: your bills]  [Add another account]
```

## 4. Parts

`Page(area Area) router.PageFunc`; `Area` is in section 9. `design.Read` on `area.Page`, on `area.Accounts` and on `area.Spendable`.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Head | `design.Page`, title "Set up CashFlux", no `Main`. `Scope`: `widgets.Menu`, `Label` "Step 2 of 5", `Variant` `kit.Ghost`, an entry for each step: `Radio`, `Checked` on the open one, label "Accounts: done" or "Accounts"; then a `Separator` and "Leave setup" | `Page.Steps` | `?view=<step>`; "Leave setup" → `/`. It marks nothing as skipped |
| Body | `design.Load`, `Lines` 4, drawn anew for each `view` | `Page` | |
| A form | `design.Editor` on the page itself. Shown when the step has nothing yet, and with `?open=new` | | main button saves; the other one is "Skip" (`GiveUp`), or "Cancel" for one more |
| What was added | `design.Rows`, below it the way on, "Next: your bills" (`kit.Button`, the main button) and "Add another …" (`kit.Outline`) | see each step | `?view=<next step>`, `?view=<step>&open=new` |

**1 Accounts.** A `design.Editor` on an account, from `area.AccountForm` with an id from `kernel.NewID`.
- Kind: `ChoiceInput`, a list, from `Page.Kinds` with `design.KindOptions`, checking first. Name: only from the second account on; the first one takes the name of its kind.
- Currency: only while `CurrencyFixed` is not set. A list from `Page.Currencies`, as "US Dollar (USD)", starting at `Page.Currency`: the saved one, else the one of the region in the browser's languages. Then the help says "A guess from your region: choose another one here." Without a region nothing is chosen, never USD as a guess. The help also names the first day of the week, which is saved with it. `area.AddFirstAccount` saves the currency and then the account. Whoever skips the accounts is asked the same in the form for the first pay or bill, and `area.AddPay` and `area.AddBill` save it (#464). Once an amount, a limit or an exchange rate is saved, another currency means converting them (#619, #737), which Settings does. The first account then takes the main currency, the answer says "Your main currency is Euro.", and the link "Change the main currency" opens its form in Settings. The overview leads there too.
- Amount: `AmountInput` named `opening`, **required**. An empty field is not zero; who has nothing types 0. Its label follows the kind: "How much is in it now?", "What is it worth now?", "How much do you owe now?".
- One `SwitchInput`, off: "It is overdrawn" for cash and savings, "It is in my favor" for debts, `Hidden` for the rest.
- **The sign is never typed.** `Draft.Start` is the amount with `Owed`: `Kind.Owed`, turned round by the switch. `accounts.Add` stores a debt as negative, so a purchase raises it (#530). $612.40 owed on a card is stored as −612.40, a $50 purchase makes it −662.40. A minus is refused at the field (section 9), because "−612.40" on a card would else mean the opposite.
- After saving, the list repeats it in words that show the sign: groups "You own" and "You owe" from `accounts.Page` with `View{By: ByKind}`, `design.Rows`, `Total` at the edge, `Href` `/accounts?open=<id>`, and the answer says "owe". A wrong choice is seen at once, and Undo is there.

**3 Pay.** A `design.Editor` on `recurring.Draft`: "How much do you get?" (`AmountInput`, "What arrives in your account, after tax"), "When is the next one?" (`DayInput`, starts empty), "How often?" (`ChoiceInput`, `Page.PayRhythms`, every two weeks first), "Into which account?" (`ChoiceInput`, `Page.PaidInto`, `Hidden` with fewer than two), "What is it?" (`TextInput`, starts as "Paycheck"). Saves with `area.AddPay`, bills with `area.AddBill`. Rows: name, `Facts` day and rhythm, amount; `Href` `/recurring?open=<id>`.

**2 Bills.** As step 3, but with "What is it?" first ("Rent"), "How much is it?", "When is it due next?", "How often?" (`Page.BillRhythms`, every month first), "Paid from" (`Page.PaidFrom`, cards too, `Hidden` with fewer than two). The amount is typed without a sign.

**4 Categories.** Decided by the owner on Dec 23. The kernel has the set (`Page.Starters`): Salary and Other income; Housing, Utilities, Groceries, Eating out, Transport, Health, Insurance, Shopping, Entertainment and Travel. There is no "Other" for spending on purpose: a payment nobody is sure about stays without a category and is asked about. The form has a box to tick for each, all ticked, under "Income" and "Spending"; "Change the names" unfolds a field for each one that is ticked. The button says the real number, "Add 12 categories", and `area.AddCategories` adds them in one command with one Undo. Nothing is added without that press.
- Offered while the household has no category. Afterwards the step says how many there are, and "Add another category" opens the form on `/categories`.
- A household without categories that has transactions, budgets or rules is in use: it was brought along, came from another device or is kept that way. The step then counts as skipped, so nobody is asked. The menu still leads there, and so does "Start with a ready set" on the empty Categories page.
- The ids are the same on every device (`starter-…`), so a set that was added on two devices is there once after they are combined, under the names of one side. A category of the same name that somebody typed on the other device is another record: both stay, and Categories offers to merge them.

**5 People.** `TextInput` "Your name", from the second person on "Name", and "Add person" with `area.AddPerson`. While there is only one person the other button reads "It is just me" and does what "Skip" does. Rows: name → `/household?open=<id>`. The main button of this step is "Go to Home". The step is left out for a member who may not add people.

**No step left**, `/setup` without `view`: `design.Rows` in two groups. "What CashFlux knows" has one row for each step, `Reading` what is known ("US Dollar", "3 accounts", "Skipped"), `Href` the step; "Good to do next" has the first steps of Home that are still open (`Page.Ahead`). Main button "Go to Home". A household that has been here for years sees this and not a wizard.

**Skip** runs `Skip(step)` and opens the next step. It saves nothing of what stands in the fields (#622); if something was typed, the form asks first, like every form. A skipped step stays in the menu and can be done later. No message: nothing happened that needs one.

## 5. States

- **Loading**: head at once, four lines after 150 ms. The list of accounts fails on its own; the form still works. **Failed**: `design.Load` with "Try again".
- **Saving failed**: the form stays with everything in it. Every step is one command, so nothing is half saved. Pressing twice adds once (the id comes with the form).
- **Sample data** (`Page.Sample`), on every step: no form. The answer says "You are looking at a sample household." and what goes away with it. "Start with your own" runs `StartOwn` and opens step 1, with Undo; "Keep looking around" → `/`. The old wizard added the account to the sample household.
- **Read-only**: `EmptyState` "Somebody else sets this up", "Go to Home". No forms.
- **Partial**: an account whose currency has no rate cannot arise here. If there is one already, the answer is "That leaves out amounts in CHF, which have no exchange rate." **Conflict**: nothing is edited here, only added. If amounts were saved elsewhere while step 1 was open, another currency is refused with `setup.problem.currencyFixed` at the field, what was typed stays, and the answer names the main currency with the same link. **Offline**: everything works.

## 6. What moved, merged or went away

| Baseline | Now |
|---|---|
| ✓ and ○ line | The menu "Step 2 of 5", which also goes back. Not `widgets.Stepper`: it cannot be told which steps are done, and five titles fill half a phone (Widgets#218) |
| Currency | A field of what is entered first, an account, pay or a bill, preselected by region |
| First day of the week | Not asked. The one of the region is saved together with the currency, the field says so, and Settings changes it. A wrong one moves a weekly budget, no amount |
| Monthly income as one number | Step 3 asks for the pay itself, as a recurring item, because it also says when. **The number is no longer set here.** A saved one stays in force; it is changed and removed in Budgets, "How you budget". See section 9 |
| First account, six types | Step 1: all kinds, any number, overdrawn and in favor. An empty balance is no longer zero |
| Members | Step 5. Starts with the person themselves |
| Welcome card on every step, "You're all set!", "from the checklist in Help" | Dropped: the answer says what a step is for, and Home is the result |
| Always starts at step 1; no way back | Opens at the first open step; each step has an address |
| New: bills | Without them Home says that the rent can be spent |
| Setting `wizardDone` | Dropped, nothing reads it. `currencyConfirmed` keeps its key and meaning |

**The steps here are questions, not a score.** The four first steps that count (account, transaction, budget, goal) have one definition, on Home and Help (#615). An account counts while it is not archived, here and there (#738); when every account is archived, Home and Help say so and offer to bring one back or to add one. This page lists the open ones at its end and never says "3 of 5 done": currency, pay, bills, categories and people are choices, and somebody who lives alone is not behind.

## 7. Addresses and keys

`/setup` opens `Page.Next`. `view=accounts|bills|pay|categories|people` is a step (`view=currency` opens accounts), `open=new` the form for one more. "Next" and "Skip" navigate, so Back returns to the step before. An unknown `view` is as none. Links out: `/`, `/documents?open=new`, `/settings?view=currencies&open=base&back=setup` (Settings leads back to `/setup` after saving or closing), and `?open=<id>` on accounts, recurring and household; Back from there returns to the step.

`n` opens the form for one more, Enter saves. Focus: on arrival nothing takes it, so that no keyboard covers the first thing people see. After that it goes to the answer whenever something else is on the page: after saving, "Next", "Skip", "Add another" and the menu (`PageOpts.Step`). The amount brings the decimal keypad, the name capitals, the day the date picker.

## 8. Copy

In [copy.go](../../../internal/webui/pages/setup/copy.go), keys `web.setup.`. The kinds of account come from the shared list (`web.kind.`). The states of the figure are those of Home, in the words of Home where they mean the same.

## 9. Missing

**Saving** (#695, Kernel A): when it works, `setupArea.Kept` returns true.

**Other areas**
- **`accounts.Add` and `recurring.Draft`, money:** both still take a signed amount. `setupArea` refuses a minus and turns a bill round itself.
- **Budgets:** income from recurring items when no other basis is chosen and nothing came in last month. Until then a new household has to say its income in "How you budget" as well. Setup should not write both: they would disagree after the first raise. **Settings:** the command for another base currency (#619). **Currencies:** all of ISO 4217 are coming (DECISIONS, section 5).

**Home**, for its agent: `empty.add` "Add your first account" becomes `empty.setup` "Set up CashFlux" → `/setup`; "Getting started" waits until `Page.Empty` is false, since its first step says the same as the button. **Help**: "Go through them one by one" should read "Set up CashFlux", since these are other steps.

**Shared parts:** a form on the page whose buttons stay at the lower edge above the keyboard (`EditorOpts.InPage`).

**Widgets:** [#218](https://github.com/monstercameron/GoWebFrameWidgets/issues/218), `Stepper` cannot be told which steps are done and has no compact form. The matching of a statement in Accounts needs the first half. **Werks:** nothing.
