# Setup

Baseline: [pages/setup.md](../pages/setup.md). Issues: #465 (page), #466 (phone). Shared parts: [KIT.md](../KIT.md). Kernel area `setup`, not moved yet (#463).

## 1. Question and kind

**What does CashFlux need to know before it can tell me what I can spend?** Kind: **settings**, one step at a time. It is used once, on a phone, by someone who has not decided yet whether to stay. So each step asks one thing, saves at once, and can be skipped.

| Step | Asks | Because Home needs |
|---|---|---|
| 1 Currency | which currency to count in | the unit of every total |
| 2 Accounts | what is in the account you pay from | the money there is |
| 3 Pay | how much comes in, and when | what comes in |
| 4 Bills | the largest bills | what is spoken for |
| 5 People | who shares the money | whose money it is |

**Import first? No, second.** #465 asks it. One account with its balance takes ten seconds on a phone and gives Home its answer. A bank file is on a computer, needs an account to go into, and its rows say what was spent, not what is there. So a file is offered as soon as the first account stands.

**How an empty Home leads here.** While Home is empty (`Page.Empty`: no accounts, no transactions), its empty view has one main button, **Set up CashFlux**, which opens `/setup`. "Look around with sample data" stays beside it. Home never sends anybody here by itself: Back would then bounce, and somebody who opened Home wants to see Home. After the last step, "Go to Home" leads back, and the answer there ("You can spend $951 until Dec 31") is the result of the setup; there is no page that says "all set". Someone who left halfway finds the same button while Home is empty, and `/setup` opens where they stopped. Help links here too. What Home has to change is in section 9.

## 2. The answer

It says what is known by now, or what is missing. `design.Opening` of the current step, no links but the one below, no attention.

| Step | Nothing yet | Known |
|---|---|---|
| Currency | Choose the currency you count in. | You count in **US Dollar**. |
| Accounts | Add the account you pay from, to see what you have. | You have **$2,431.18** in cash and savings. / … and owe **$612.40** on cards. / Your accounts hold **$48,200.00**. / You owe **$223,240.00**. / Everyday Checking is overdrawn by **$86.20**. |
| Pay | Say when you are paid next, to see what comes in. | The next **$2,150.00** comes in Friday. |
| Bills | Add your largest bills, so that CashFlux keeps money back for them. | You have added 2 bills. Rent is next: **$1,400.00**, due Jan 1. |
| People | Start with your own name. / So far it is only Maya. Add who shares the money with you. | 2 people share this household. |
| all done, no `view` | | Everything is set up. Home says what you can spend. |

After the first account a link stands under the answer: "Import a file from your bank" → `/documents?open=new`.

## 3. Wireframes

Phone, 360 px: step 1; step 2 with the keypad open; step 2 after saving; step 4.

```
┌──────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐
│ CashFlux                   🔔│ │ Add the account you pay      │ │ CashFlux                   🔔│ │ CashFlux                   🔔│
│ Set up CashFlux Step 1 of 5 ▾│ │ from, to see what you have.  │ │ Set up CashFlux Step 2 of 5 ▾│ │ Set up CashFlux Step 4 of 5 ▾│
│                              │ │ Kind                         │ │ You have $2,431.18 in cash   │ │ Add your largest bills, so   │
│ Choose the currency you      │ │ [ Credit card              ▾]│ │ and savings and owe $612.40  │ │ that CashFlux keeps money    │
│ count in.                    │ │ Name                         │ │ on cards.                    │ │ back for them.               │
│                              │ │ [ Sapphire Card             ]│ │ Import a file from your bank │ │ What is it?                  │
│ Currency                     │ │ How much do you owe now?     │ │                              │ │ [ Rent                      ]│
│ [ US Dollar (USD)          ▾]│ │ [ $ 612.40|                 ]│ │ You own                      │ │ How much is it?              │
│ Weeks start on Sunday. You   │ │ ( ) It is in my favor        │ │ Everyday Checking  $2,431.18 │ │ [ $ 1,400                   ]│
│ can change both in Settings. │ ├──────────────────────────────┤ │ You owe                      │ │ When is it due next?         │
│                              │ │ [Add account]           Skip │ │ Sapphire Card        $612.40 │ │ [ Jan 1, 2027               ]│
│                              │ ├──────────────────────────────┤ │                              │ │ How often?                   │
│                              │ │   1       2       3          │ │ [Next]                       │ │ [ Every month              ▾]│
├──────────────────────────────┤ │   4       5       6          │ │ [Add another account]        │ ├──────────────────────────────┤
│ [Use this currency]     Skip │ │   7       8       9          │ │                              │ │ [Add bill]              Skip │
│ Home Transactions Add …      │ │   .       0       ⌫          │ │ Home Transactions Add …      │ │ Home Transactions Add …      │
└──────────────────────────────┘ └──────────────────────────────┘ └──────────────────────────────┘ └──────────────────────────────┘
```

A wide window adds the rail and nothing else. The column stays as wide as a form, at the left, because there is still only one question.
```
│ rail │ Set up CashFlux   Step 2 of 5 ▾
│      │ You have $2,431.18 in cash and savings and owe $612.40 on cards.
│      │ Import a file from your bank
│      │ (the same list)
│      │ [Next]  [Add another account]
```

## 4. Parts

`Page(area setup.API, do Commands) router.PageFunc`; `Commands` is in section 9. `design.Read` on `area.Page`, `design.Read` on `do.Accounts` for step 2.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Head | `design.Page`, title "Set up CashFlux", no `Main`. `Scope`: `widgets.Menu`, `Label` "Step 2 of 5", `Variant` `kit.Ghost`, an entry for each step: `Radio`, `Checked` on the open one, label "Accounts: done" or "Accounts"; then a `Separator` and "Leave setup" | `Page.Steps` | `?view=<step>`; "Leave setup" → `/`. It marks nothing as skipped |
| Body | `design.Load`, `Lines` 4, drawn anew for each `view` | `Page` | |
| A form | `design.Editor` on the page itself, `InPage` (section 9): its two buttons stay at the lower edge, above the keyboard. Shown when the step has nothing yet, and with `?open=new` | | main button saves; the other one is "Skip", or "Cancel" with `open=new` |
| What was added | `design.Rows`, below it "Next" (`kit.Button`, the main button) and "Add another …" (`kit.Outline`) | see each step | `?view=<next step>`, `?view=<step>&open=new` |

**1 Currency.** One `design.ChoiceInput`, a list, from `Page.Currencies`, names from `currency.Lookup`, as "US Dollar (USD)". It starts at `Page.Currency`: the saved one, else the one of the region in the browser's languages; without a region nothing is chosen, never USD as a guess. Help: "Weeks start on Sunday. You can change both in Settings." with `Page.WeekStart`. "Use this currency" runs `SetCurrency` and goes to step 2. With `CurrencyFixed` there is no field, only the answer, "Change it in Settings" (`/settings?view=currencies`) and "Next": once amounts are saved another currency needs exchange rates (#619), and Settings asks for them.

**2 Accounts.** A `design.Editor` on `accounts.Draft`, from `do.NewAccount` with an id from `kernel.NewID`.
- Kind: `ChoiceInput`, a list, from `Page.Kinds`, all kinds in the one order of KIT, checking first. Name: `TextInput`, required, "Everyday Checking".
- Amount: `AmountInput` named `opening`, **required**. An empty field is not zero; who has nothing types 0. Its label follows the kind: "How much is in it now?", "What is it worth now?", "How much do you owe now?".
- One `SwitchInput`, off: "It is overdrawn" for cash and savings, "It is in my favor" for debts, `Hidden` for the rest.
- **The sign is never typed.** `Draft.Start` is the amount with `Owed`: `Kind.Owed`, turned round by the switch. `accounts.Add` stores a debt as negative, so a purchase raises it (#530). $612.40 owed on a card is stored as −612.40, a $50 purchase makes it −662.40. A minus is refused at the field (section 9), because "−612.40" on a card would else mean the opposite.
- After saving, the list repeats it in words that show the sign: groups "You own" and "You owe" from `accounts.Page` with `View{By: ByKind}`, `design.Rows`, `Total` at the edge, `Href` `/accounts?open=<id>`, and the answer says "owe". A wrong choice is seen at once, and Undo is there.

**3 Pay.** A `design.Editor` on `recurring.Draft`: "How much do you get?" (`AmountInput`, "What arrives in your account, after tax"), "When is the next one?" (`DayInput`, starts empty), "How often?" (`ChoiceInput`, `Page.PayRhythms`, every two weeks first), "Into which account?" (`ChoiceInput`, `Page.PaidInto`, `Hidden` with fewer than two), "What is it?" (`TextInput`, starts as "Paycheck"). Saves with `do.AddRecurring`. Rows: name, `Facts` day and rhythm, amount; `Href` `/recurring?open=<id>`.

**4 Bills.** The same with "What is it?" first ("Rent"), "How much is it?", "When is it due next?", "How often?" (`Page.BillRhythms`, every month first), "Paid from" (`Page.PaidFrom`, cards too, `Hidden` with fewer than two). The amount is typed without a sign and saved without `ComesIn`; step 3 sets it.

**5 People.** `TextInput` "Your name", from the second person on "Name", and "Add person" with `do.AddPerson`. While there is only one person the other button reads "It is just me" and does what "Skip" does. Rows: name → `/household?open=<id>`. The main button of this step is "Go to Home". The step is left out for a member who may not add people.

**No step left**, `/setup` without `view`: `design.Rows`, one for each step, `Reading` what is known ("US Dollar", "3 accounts", "Skipped"), `Href` the step; main button "Go to Home". A household that has been here for years sees this and not a wizard.

**Skip** runs `Skip(step)` and opens the next step. It saves nothing of what stands in the fields (#622); if something was typed, the form asks first, like every form. A skipped step stays in the menu and can be done later. No message: nothing happened that needs one.

## 5. States

- **Loading**: head at once, four lines after 150 ms. The list of accounts fails on its own; the form still works. **Failed**: `design.Load` with "Try again".
- **Saving failed**: the form stays with everything in it. Every step is one command, so nothing is half saved. Pressing twice adds once (the id comes with the form).
- **Sample data** (`Page.Sample`), on every step: no form. `widgets.EmptyState` "You are looking at sample data", "Start with your own" runs `StartOwn` and opens step 1, with Undo; "Keep looking around" → `/`. The old wizard added the account to the sample household.
- **Read-only**: `EmptyState` "Somebody else sets this up", "Go to Home". No forms.
- **Partial**: an account whose currency has no rate cannot arise here. If there is one already, the answer is "That leaves out amounts in CHF, which have no exchange rate." **Conflict**: nothing is edited here, only added. If amounts were saved elsewhere while step 1 was open, `SetCurrency` refuses with `setup.problem.currencyFixed` at the field. **Offline**: everything works.

## 6. What moved, merged or went away

| Baseline | Now |
|---|---|
| ✓ and ○ line | The menu "Step 2 of 5", which also goes back. Not `widgets.Stepper`: it cannot be told which steps are done, and five titles fill half a phone (Widgets#218) |
| Currency | Step 1, preselected by region. "Done" also counts for a household that has accounts |
| First day of the week | Not asked. The one of the region is saved together with the currency, the field says so, and Settings changes it. A wrong one moves a weekly budget, no amount |
| Monthly income as one number | Step 3 asks for the pay itself, as a recurring item, because it also says when. **The number is no longer set here.** A saved one stays in force; it is changed and removed in Budgets, "How you budget". See section 9 |
| First account, six types | Step 2: all kinds, any number, overdrawn and in favor. An empty balance is no longer zero |
| Members | Step 5. Starts with the person themselves |
| Welcome card on every step, "You're all set!", "from the checklist in Help" | Dropped: the answer says what a step is for, and Home is the result |
| Always starts at step 1; no way back | Opens at the first open step; each step has an address |
| New: bills | Without them Home says that the rent can be spent |
| Setting `wizardDone` | Dropped, nothing reads it. `currencyConfirmed` keeps its key and meaning |

**The steps here are questions, not a score.** The four first steps that count (account, transaction, budget, goal) have one definition, on Home and Help (#615). This page never says "3 of 5 done": currency, pay, bills and people are choices, and somebody who lives alone is not behind.

## 7. Addresses and keys

`/setup` opens `Page.Next`. `view=currency|accounts|pay|bills|people` is a step, `open=new` the form for one more. "Next" and "Skip" navigate, so Back returns to the step before. An unknown `view` is as none. Links out: `/`, `/documents?open=new`, `/settings?view=currencies`, and `?open=<id>` on accounts, recurring and household; Back from there returns to the step.

`n` opens the form for one more, Enter saves, `Esc` cancels `open=new`. Focus: on arrival nothing takes it, so that no keyboard covers the first thing people see. After "Next", "Skip" and the menu it goes to the answer, after saving to "Next", after "Add another" into the first field. The amount brings the decimal keypad, the name capitals, the day the date picker.

## 8. Copy

Keys start with `web.setup.`. Plural forms are written one / other. The kinds of account come from the shared list (section 9).

| About | Key and text |
|---|---|
| page, names of steps | `title` Set up CashFlux<br>`step` Step {place} of {count}<br>`step.none` Steps<br>`step.done` {step}: done<br>`leave` Leave setup<br>`next` Next<br>`skip` Skip<br>`cancel` Cancel<br>`home` Go to Home<br>`currency` Currency<br>`accounts` Accounts<br>`pay` Pay<br>`bills` Bills<br>`people` People |
| currency | `currency.ask` Choose the currency you count in.<br>`currency.known` You count in {currency}.<br>`currency.option` {name} ({code})<br>`currency.sunday` Weeks start on Sunday. You can change both in Settings.<br>`currency.monday` Weeks start on Monday. You can change both in Settings.<br>`currency.saturday` Weeks start on Saturday. You can change both in Settings.<br>`currency.save` Use this currency<br>`currency.saved` Currency saved<br>`currency.change` Change it in Settings |
| accounts | `accounts.ask` Add the account you pay from, to see what you have.<br>`accounts.cash` You have {cash} in cash and savings.<br>`accounts.cards` You have {cash} in cash and savings and owe {cards} on cards.<br>`accounts.owned` Your accounts hold {amount}.<br>`accounts.owed` You owe {amount}.<br>`accounts.overdrawn` {account} is overdrawn by {amount}.<br>`accounts.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`accounts.file` Import a file from your bank<br>`accounts.kind` Kind<br>`accounts.name` Name<br>`accounts.namePh` Everyday Checking<br>`accounts.have` How much is in it now?<br>`accounts.worth` What is it worth now?<br>`accounts.owe` How much do you owe now?<br>`accounts.overdrawnSwitch` It is overdrawn<br>`accounts.favorSwitch` It is in my favor<br>`accounts.own` You own<br>`accounts.owing` You owe<br>`accounts.save` Add account<br>`accounts.saved` Account added<br>`accounts.more` Add another account |
| pay | `pay.ask` Say when you are paid next, to see what comes in.<br>`pay.known` The next {amount} comes in {day}.<br>`pay.amount` How much do you get?<br>`pay.amountHelp` What arrives in your account, after tax<br>`pay.day` When is the next one?<br>`pay.often` How often?<br>`pay.into` Into which account?<br>`pay.name` What is it?<br>`pay.standard` Paycheck<br>`pay.save` Add pay<br>`pay.saved` Pay added<br>`pay.more` Add other income |
| bills | `bills.ask` Add your largest bills, so that CashFlux keeps money back for them.<br>`bills.known` You have added {count} bill. {bill} is next: {amount}, due {day}. / You have added {count} bills. {bill} is next: {amount}, due {day}.<br>`bills.name` What is it?<br>`bills.namePh` Rent<br>`bills.amount` How much is it?<br>`bills.day` When is it due next?<br>`bills.often` How often?<br>`bills.from` Paid from<br>`bills.save` Add bill<br>`bills.saved` Bill added<br>`bills.more` Add another bill |
| how often, as in Bills & recurring | `often.weekly` Every week<br>`often.biweekly` Every two weeks<br>`often.every-4-weeks` Every four weeks<br>`often.semimonthly` Twice a month<br>`often.monthly` Every month<br>`often.quarterly` Every quarter<br>`often.twice-a-year` Twice a year<br>`often.yearly` Every year |
| people | `people.ask` Start with your own name.<br>`people.one` So far it is only {name}. Add who shares the money with you.<br>`people.known` {count} person shares this household. / {count} people share this household.<br>`people.yours` Your name<br>`people.name` Name<br>`people.alone` It is just me<br>`people.save` Add person<br>`people.saved` {name} added<br>`people.more` Add another person |
| overview | `all` Everything is set up. Home says what you can spend.<br>`all.accounts` {count} account / {count} accounts<br>`all.pay` {count} income / {count} incomes<br>`all.bills` {count} bill / {count} bills<br>`all.people` {count} person / {count} people<br>`all.skipped` Skipped |
| other states | `sample.title` You are looking at sample data<br>`sample.text` Start with your own and the sample household goes away, with anything you added to it.<br>`sample.own` Start with your own<br>`sample.stay` Keep looking around<br>`sample.gone` Sample data removed<br>`viewer.title` Somebody else sets this up<br>`viewer.text` Your access is view-only. Ask the owner of this household to add what is missing. |

## 9. Missing

**Kernel, `internal/kernel/setup`** (#463), most needed first. It knows the steps and the currency; adding things is left to their own areas, so that an account is added in one way only.
```go
type API interface {
	Page(ctx context.Context, view View) (Page, error)
	// SetCurrency sets the currency and the first day of the week of a household without amounts, in one commit.
	SetCurrency(ctx context.Context, code string, weekStart prefs.WeekStart) (kernel.Receipt, error)
	Skip(ctx context.Context, step Step) (kernel.Receipt, error)
	// StartOwn removes the sample household. LoadSample brings it, and refuses when there are records. Home needs it too.
	StartOwn(ctx context.Context) (kernel.Receipt, error)
	LoadSample(ctx context.Context) (kernel.Receipt, error)
}
type View struct{ Languages []string } // of the browser, from device.PreferredLanguages
type Page struct {
	Today time.Time; CanEdit, Sample bool
	Steps []StepState // those this member can do, in order: Step Step; Done, Skipped bool; Count int
	Next  Step        // the first that is neither done nor skipped; Accounts while there is none, even if skipped; "" when nothing is left
	Currency string; CurrencyFixed bool; Currencies []string; WeekStart prefs.WeekStart // saved, else by region; Currency "" when unknown
	People []Person; Kinds []Kind // Person: ID, Name string; Kind: Type domain.AccountType; Kind accountkind.Kind; Owed, CanTurn bool
	PayRhythms, BillRhythms []domain.RecurringCadence; PaidInto, PaidFrom []Choice // AccountID, Name, Currency string
	Pay, Bills []Regular // soonest first: ID, Name string; Amount money.Money (above zero); Next time.Time; Every domain.RecurringCadence
}
```
- **Done** here means answered: currency confirmed, or any account; an account in use; any income; any bill; two people. The skipped steps go into one setting, `cashflux:setup:skipped`, which needs its line in `internal/atrest/catalogue.go`. The sample household needs a port, since it lives in `internal/store`. `StartOwn` is also the "Start with an empty household" of Settings while the sample is loaded.

**Other areas**
```go
type Commands struct { // wired in pages.go
	Accounts     func(context.Context) (accounts.Page, error)
	NewAccount   func(ctx context.Context, accountID string) (accounts.Form, error)
	AddAccount   func(context.Context, accounts.Draft) (kernel.Receipt, error)
	AddRecurring func(context.Context, recurring.Draft) (kernel.Receipt, error)
	AddPerson    func(context.Context, household.PersonDraft) (kernel.Receipt, error) // the first person is an owner
}
```
- **`accounts.Add`, money:** refuse a `Start.Amount` below zero, with `ProblemNegative` at `opening`. `Start` is "typed without a sign", but today −612.40 with `Owed` on a card is stored as +612.40: the bank owes the person, $1,224.80 from the truth. The form of Accounts has the same field.
- **`recurring.Draft`, money:** `Amount` above zero with `ComesIn bool`, as the design of Bills & recurring asks, and a minus is refused. Otherwise each page turns the sign itself, and a typed "−1400" becomes income.
- **Budgets:** income from recurring items when no other basis is chosen and nothing came in last month. Until then a new household has to say its income in "How you budget" as well. Setup should not write both: they would disagree after the first raise. **Settings:** the command for another base currency (#619). **Currencies:** the app knows 10. Somebody paid in Swedish kronor or złoty cannot start.

**Home**, for its agent: `empty.add` "Add your first account" becomes `empty.setup` "Set up CashFlux" → `/setup`; "Getting started" waits until `Page.Empty` is false, since its first step says the same as the button. **Help**: "Go through them one by one" should read "Set up CashFlux", since these are other steps.

**Shared parts**
```go
// EditorOpts, for a form that is the page and not in a drawer: no closing, the buttons stay at the lower edge.
InPage bool
GiveUpLabel kit.Text; GiveUp func() // instead of "Cancel" and Close, when the person gives up
// PageOpts: when it changes, the focus goes to the answer. Matching a statement needs it too.
Step rx.Getter[string]
// KindOptions names the kinds of account, in the one order, for every picker and filter.
func KindOptions(ctx context.Context, types []domain.AccountType) []kit.Option
```

**Widgets:** [#218](https://github.com/monstercameron/GoWebFrameWidgets/issues/218), `Stepper` cannot be told which steps are done and has no compact form. The matching of a statement in Accounts needs the first half. **Werks:** nothing.
