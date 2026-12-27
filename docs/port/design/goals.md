# Goals

Baseline: [pages/goals.md](../pages/goals.md). Issues: #329 (page), #330 (phone), #326 (today).

## 1. Question and kind
**What do our goals need from us this month, and will we get there in time?** A **plan**. On an ordinary day, usually after a paycheck, people come to set money aside: one button, one list, one press. On a bad day a goal will not make it, and they move its day, change its amount or let it wait. A few times a year they add a goal, change the order or finish one; that is in "More" and in the goal's drawer.

**One word, one place.** Today a goal has money that is "saved", "earmarked", "reserved" or "set aside", and the same dollar can be two of them (#587). From now on money is **set aside**, and every amount says where it is: in one of our accounts, where it is no longer free, or not tied to an account. Nothing else adds to a goal.

## 2. The answer
`Page.Opening.Case` picks the sentence, the page compares nothing. Bold is `design.Figure`. "This month" means what goals with a day, or with an amount a month, still ask for; it is the figure Home takes off as "Set aside for goals", from the same function.

| Case | Sentence |
| --- | --- |
| `Open` | Set aside **$650** this month to keep to your plan. |
| `Partly` | Set aside **$350** more this month to keep to your plan. |
| `Done` | Your goals have what they need this month. You have set aside **$650**. |
| `Opening.Debts` above zero, added / `Done` with nothing set aside | Paying off debts takes another $708.65. / Your goals ask for **$708.65** this month, to pay off debts. |
| `Lacking`, amber | Your goals need **$186** more this month than the $240 that is left after bills. |
| `NoPlan`: no goal has a day or an amount a month | You have set aside **$4,200** of the $13,000 your goals need. |
| `Paused` / `Reached` / `OtherKinds` (no goal is about money) | All your goals that are not reached yet are paused. / All your goals are reached. / 2 of 3 goals are done. |
| A rate is missing, added / nothing has a rate | That leaves out amounts in CHF, which have no exchange rate. / Add an exchange rate for CHF to see what your goals need. |
| With `?account=` | Your goals have set aside **$6,000** in Rainy Day, which holds $5,200. / Your goals have set aside **$2,000** in Rainy Day, and $3,200 is free. |
| Empty | No answer. The empty view speaks (section 5). |

**Attention**, from `Page.Concerns`, worst first, three at most:

| Kind | Text | Action |
| --- | --- | --- |
| `Late`, red | New laptop was meant for Dec 15 and is $320 short. | With `Concern.NewDay`: "Move to Jan 31", `SetDay` at once, with Undo. Without: "Choose a new day", `?edit=<id>` |
| `Overbooked`, red | Your goals have set aside $6,000 in Rainy Day, which holds $5,200. | Put it right: `?account=<id>` |
| `Behind`, amber | Kitchen needs $900 a month, and $410 is left for it. | See choices: `?open=<id>` |
| `NoRate`, amber | There is no exchange rate for CHF, so 1 goal is not counted. | Add rate: `/settings?view=currencies` |

## 3. Wireframes
Phone, 360 px: the page; `?open=aside`; `?open=<id>`.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ Goals     More ▾   [Set aside] │ │ Set aside this month           │ │ Japan trip                     │
│ Set aside $650 this month to   │ │ $1,180 is free after bills.    │ │ Japan trip has $3,200 of       │
│ keep to your plan.             │ │                                │ │ $5,000. On track for Jun 1,    │
│ ▌New laptop was meant for      │ │ Japan trip          [ 300.00 ] │ │ 2027, with $300 a month.       │
│ ▌Dec 15 and is $320 short.     │ │ In Rainy Day Savings           │ │ [Set aside]   Edit    More ▾   │
│ ▌              [Move to Jan 31]│ │ Car insurance       [ 150.00 ] │ │                                │
│ Needs a look                   │ │ In Everyday Checking           │ │ Set aside so far               │
│ New laptop          $320 short │ │ Emergency fund      [ 200.00 ] │ │  ──line to today, then lighter │
│ ███████████████░░░░            │ │ In Rainy Day Savings           │ │ Where it is                    │
│ $1,180 of $1,500 by Dec 15     │ │ New laptop          [        ] │ │ Rainy Day Savings    $2,000.00 │
│ On track                       │ │ $320 to go                     │ │ Not tied to an                 │
│ Japan trip     $300 this month │ │                                │ │ account              $1,200.00 │
│ ████████████│░░░░░░            │ │ [x] Add $6.37 of round-ups to  │ │               Say where it is  │
│ $3,200 of $5,000 by Jun 1, 2027│ │     Japan trip                 │ │ Another amount each month      │
│ Car insurance  $150 this month │ │                                │ │ [ 400.00 ]                     │
│ ████████░░░│░░░░░░░            │ │                                │ │ Reached in April 2027, 1 month │
│ $420 of $1,020 by Apr 15, 2027 │ │                                │ │ sooner.     [Use this amount]  │
│ Without a day                  │ │                                │ │ What was set aside           ▸ │
│ Emergency fund $200 this month │ │                                │ │ Details                      ▸ │
│ Reached (2)                  ▸ │ │ [Set aside $656.37]    Cancel  │ │                                │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```

From 56.25 rem, beside the rail. One list, no side panel; the drawer comes from the right and the list stays visible.

```
 Goals                                         Whose money [Everyone ▾]   More ▾   [Set aside]
 Set aside $650 this month to keep to your plan.
 ▌New laptop was meant for Dec 15 and is $320 short.                        [Move to Jan 31]
 ┌ Needs a look ─────────────────────────────────────────────────────────────────────────────┐
 │ New laptop       $1,180 of $1,500 by Dec 15          ███████████████░░░░        $320 short │
 │ On track                                                                                   │
 │ Japan trip       $3,200 of $5,000 by Jun 1, 2027     ████████████│░░░░░░   $300 this month │
 │ Car insurance    $420 of $1,020 by Apr 15, 2027      ████████░░░│░░░░░░░   $150 this month │
```

## 4. Parts
One `design.Drawer`; its `Key` is the parameter with its value. No drawer on top of another.

| Part | Component | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`: `Main` "Set aside", `MainWhen` `CanEdit` and a goal takes money; `design.MemberFilter`; `MoreFn` | `Page.CanEdit`, `CanSetAside`, `Members` | `?open=aside`. More: Add goal `?open=new`, Order of goals `?open=order` (two goals or more), Money by account `?by=account`, Round-ups `?open=roundups`, Show finished goals (`Checked`) `?archived=1`. Viewers see only the third and the last |
| Goals | `design.Rows` with `Groups` by `Row.Standing`: needs a look, on track, without a day, paused, reached (folded; with `archived=1` also finished). `Title`, `Href` `?open=<id>`; `Detail` "$3,200 of $5,000 by Jun 1, 2027"; `Reading` with `Tone`; `Meter` (`Percent`, `Marker` from `Row.Expected`). One line per goal, order from the kernel | `Page.Groups` | Only for goals that are not about money: "Mark done" `SetDone`, "Check in" `CheckIn` |
| Money by account, `?by=account` or `?account=<id>` | The same `Rows`: a group per account, `Total` set aside there, `Note` "$3,200 free" or, in red, "$800 more than it holds"; a row is a goal with its amount. Last group "Not tied to an account". Above it "Back to goals" | `Page.Accounts` | "Take out" `?take=<goal>&account=<id>`; in the last group "Say where it is" `?locate=<goal>` |
| Set aside this month, `?open=aside` | Own body: a sentence, `design.AmountRows` (section 9), a `kit.Checkbox` for round-ups, one button that names the sum. Goals stand in their order; `Detail` is the account, `Note` "Gets less: nothing more is free in Everyday Checking" | `Proposal(ask)`, asked again when an amount changes. It never offers money that bills need until the end of the month, more than an account has free, or more than a goal lacks | `SetAsideAll(Proposal.Plan)`: all or nothing. Closes, message with Undo |
| One goal, `?open=<id>` | `design.Record`, below | `Goal(id)` | |
| Set aside for one goal, `?aside=<id>` | `design.Editor`: Amount (`AmountInput`, `Help` with "Use $300" for this month and "Use $1,800" for all that is missing); "Where is it?" (`ChoiceInput`, grouped by kind of account, each with what is free; last "Not in CashFlux"); `SwitchInput` "Move it there from another account", then "From". `Fold`: day. Under the fields, for a move: "Everyday Checking: $2,431.18 becomes $2,131.18" | `Goal.Places`, `PreviewSetAside` | `SetAside`: only set aside, or with "From" a transfer and the setting aside in one commit |
| Take out, `?take=<id>`; say where it is, `?locate=<id>` | `design.Editor`: Amount, account. `locate` starts with all of it and says "The goal keeps the same amount." | `Goal.Places`, `Loose` | `TakeOut`; `Locate`, which ties the money to the account in one commit |
| Add, edit, `?open=new`, `?edit=<id>` | `design.Editor`. Shown: What is it for? (`PickInput` with `Free`; ideas from `Choices.Ideas` fill in the empty fields), How much do you need? (`AmountInput`; for an emergency fund the help says what three and six months cost, each with "Use"), By when? (`DayInput`, may stay empty). Below: "That is $300 a month." `Fold` "More choices": what it gets each month (empty: what the day asks for), usual account, how it is measured, whose, growth a year (`PercentInput`), currency (new only), take spending in a category out of it (`PickInput`), fill it up again after use (`SwitchInput`), note, `CustomInputs`. Measured by steps, once or check-ins, the form shows a count and rhythm instead of amounts | `Choices`, `Goal.Form`, `Outcome(draft)` | `Add`, `Edit`. After adding, the goal's drawer opens, where "Set aside" records what is there already |
| Pause, `?pause=<id>` | `design.Editor`: "Start again on" (`DayInput`). Below: "Reached in August 2027 instead of May 2027." | `Outcome` | `Pause` |
| Order of goals, `?open=order` | Own body: a sentence, then `design.Rows`, `Plain`: `Detail` "$1,800 to go, $300 a month", `Reading` "May 2027", `Note` "Was July 2027" for each goal whose month changes, `Actions` "Up", "Down" | `Order(ids)`: every goal's finish for that order. This is also the comparison: all goals under each other, on a phone as well | "Save order" `SetOrder` |
| Round-ups, `?open=roundups` | `kit.Switch`, `kit.Select` goal, `kit.MultiSelect` accounts (none: all); "$6.37 since Dec 1". Each change saves by itself | `RoundUps` | `SetRoundUps` |

**One goal**, `?open=<id>`, in this order.
1. `Answer`: "Japan trip has **$3,200** of $5,000." and one sentence for its `Standing` (copy `open.*`); then its own concern with its action.
   When purchases took money out of it this month (`Row.Later`, #753): "It is on track for Jun 1, 2027: $300 this month, then $380 a month, because $400 was spent."
2. `Main` "Set aside"; for a reached goal "Finish goal"; "Mark done", "Check in" for the others. Beside it "Edit". `More`: Take out, Pause or Resume (`Resume`), Finish goal, Add photo or Remove photo, Add to-do (`/todo?open=new&goal=<id>`), Ask the assistant (`/assistant?about=goal:<id>`), Remove goal (`Remove`). A finished goal has only "Open again" (`Reopen`) and Remove goal. A goal that Bills & recurring made for a yearly bill has "See the bill" (`/recurring?open=<id>`) instead of "Edit", and cannot be removed here. All run at once, with Undo.
3. The photo, `design.Photo`, wide, if there is one. It is also small on the goal's way, behind the name, with its place kept while it loads; there it has no words of its own, because the name is beside it. In the drawer they are `PhotoText`, or "Photo for Japan trip". A photo that cannot be read leaves no hole on the page, and one line with a link to its file in the drawer. `More`: Add a photo or Change photo (`?photo=<id>`, `design.PickFiles`, `AddPhoto`, `SetPhotoText`), Remove photo (`SetPhoto` with nothing; the file stays). A photo is made smaller first: a JPEG with at most 1,280 pixels on its longer side, upright, without its EXIF data. Photos only come from the files of the household.
4. "Set aside so far": `design.Trend`; `Past`, `Expected` to the finish, `Other` the amounts that would reach it in time. Titled with its message: "Reached in May 2027 at $300 a month".
5. "Where it is": `design.Rows`, `Plain`; an account links to `/accounts?open=<id>`.
6. "Another amount each month": `kit.CurrencyField`, the sentence of `Outcome`, "Use this amount" (`SetPlan`). Not for paused or reached goals.
7. "Steps": `design.Rows` with `Tick`, for a goal measured by steps; otherwise the link "3 open to-dos" to `/todo?goal=<id>`.
8. `kit.Disclosure` "What was set aside": the last 12 entries with day, account and amount, also round-ups and what was spent from it; `Menu` "Take back" (`TakeBack`). Above it "4 of the last 6 months had what they needed."
9. `kit.Disclosure` "Details": `widgets.Descriptions`, `Inline`, only what is filled in: whose, amount a month, usual account, category, growth, budgets that save for it (`/budgets?open=<id>`), own fields, note.

**A goal that pays off a debt** (#734). The kernel works out what is paid off from the entries of the debt, and nothing is set aside for the goal.
- `Row.Asks`, for editors only: a quiet list under the picture, and "One question" first in the drawer: "Is this goal there to pay off Car Loan?" with "Yes" and "No" (`AnswerDebt`, with Undo). The drawer says that money set aside for it is free again. The message names the amount.
- `Row.Pays`: "$3,200 of $5,000 is paid off." `Main` is "Record a payment", the transfer form of Accounts with the debt filled in. "The debt" links to it and says what is owed. "Paid off so far" and "What was paid" take the place of the two parts about setting aside; "Where it is", "Take out" and growth are left out. `?aside=`, `?take=` and `?locate=` show the goal.
- `?open=aside`: such goals have no amount to fill in. A sentence under the form says why.
- The form offers the debts of `Choices.Debts` beside the accounts, as "Pay off Car Loan".

## 5. States
- **Loading**: `design.Load`, `Lines` 7. Drawers wait for `Ready`.
- **Empty**: "What are you saving for?" with "Add goal", and three quiet links that fill in the form: Emergency fund, Trip, Yearly bill. No main button. With a member: "Maya has no goals", "Show everyone". With an account: "No goal has money in Rainy Day", "Show all goals".
- **Failed**: list and drawer fail on their own, with "Try again".
- **Read-only**: views and drawers can be read; no main button, no buttons in rows. Addresses of forms show the goal, or the page.
- **Conflict**: forms keep what was typed and offer "Use mine" and "Use theirs". "Set aside this month" reads the proposal again, says "Something changed meanwhile. Look at the amounts again." and keeps the amounts that were typed.
- **Partial**: a goal without a rate stands under "Needs a look" with "Needs an exchange rate for CHF"; it is in no sum, and the answer says so.

## 6. What moved, merged or went away
| Before | Now |
| --- | --- |
| Log saved, set aside, "Set aside $670 from Savings", payday card, next paycheck, round-up card | **Merged** into "Set aside", for all goals at once or for one. A person approves every amount |
| "Also debit" an account | "Move it there from another account": a real transfer (#586) |
| Glance: headline, badge, health bar, four figures, fair share; badge, reason and urgency on each card | One answer, and groups with one figure per goal |
| Sinking funds as a list of their own | Goals like the others: "Fill it up again after use" and a category. They no longer fill themselves (#585) |
| Earmarks tab, overbooked warnings | "Money by account" and attention |
| Compare, funding order, priority, what the order costs | **Merged** into "Order of goals". Until somebody saves an order, the old priority decides |
| Slider, 25% less and more, 75 to 125% scenarios, trajectory, interest line, growth forecast, best guesses from an account's rate | **Merged** into one finish month and "Another amount each month". Growth counts only if the goal names it, and the drawer says so (#591) |
| Emergency fund buttons | Help of the amount in the form |
| Contribution history, undo last, reset to zero | "What was set aside"; "Take back" on every entry; "Take out" for all of it |
| Archive, achieved | "Finish goal" also frees the money (#592). A reached goal that keeps its money, such as an emergency fund, just stays under "Reached" |
| Move the day; pause; details, photo, notes, steps, linked accounts and budgets, own fields | Attention; "Pause" with a day; the goal's drawer. Several linked accounts: the places where money is, plus one usual account |
| Budgets linked in the goal's form | Shown here, chosen in the budget ("For the goal"), so that one page owns it |
| Review reminder | **Moved** to To-do: a repeating to-do about the goal |
| Filter, seven sort orders, density | **Dropped.** What needs a look comes first, then by day |
| Templates, copy a goal, "Japan trip 3000 by June" | Ideas in the first field. **Dropped**: copying and the typed line; the form has three fields |
| Choosing an amount in many accounts, split evenly or by balance | **Dropped.** The proposal spreads it; by hand it is one account at a time |
| Round-ups weekly or monthly | **Dropped.** They wait in the list until money is set aside |
| Pledges of members; messages at 25, 50 and 75%; suggestions, AI sentence | **Dropped.** Nobody can enter a pledge; stored ones stay in the data. "{goal} is reached" stays, and "Ask the assistant" |

## 7. Addresses and keys
`/goals` with `member=<id>`, `by=account`, `account=<id>` (used by Accounts), `archived=1`, and one drawer: `open=<id>`, `open=new|aside|order|roundups`, `edit`, `aside`, `take`, `locate`, `pause`, `attach`, each with a goal's id; `aside` and `take` also with `account=<id>`. The drawers `edit`, `aside`, `take`, `locate`, `pause` and `attach` lead back to `?open=<id>`. A finished goal opens without `archived=1`.

`n` opens "Set aside", or "Add goal" when there is none. Arrows move between names, Enter opens, Escape closes, focus returns to what opened the drawer. "Set aside this month" starts in the first amount; Enter goes to the next one, and from the last to the button. "Up" and "Down" keep the focus on the goal that moves, and its new place is announced. New sentences under a field are announced once typing stops.

## 8. Copy
`internal/webui/pages/goals/copy.go`. Keys start with `web.goals.`; plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Goals<br>`aside` Set aside<br>`add` Add goal<br>`order` Order of goals<br>`byAccount` Money by account<br>`roundups` Round-ups<br>`finished.show` Show finished goals<br>`list` Goals<br>`empty.title` What are you saving for?<br>`empty.text` Say how much you need and by when. CashFlux tells you what to set aside each month.<br>`empty.emergency` Emergency fund<br>`empty.trip` Trip<br>`empty.bill` Yearly bill<br>`empty.member` {name} has no goals<br>`empty.account` No goal has money in {account}<br>`everyone` Show everyone<br>`all` Show all goals<br>`back` Back to goals |
| answer | `answer.open` Set aside {amount} this month. After all goals, you can spend {spendable}.<br>`answer.partly` Set aside {amount} more this month. After all goals, you can spend {spendable}.<br>`answer.done` Your goals have what they need this month. You have set aside {amount}.<br>`answer.lacking` Your goals need {amount} more this month than the {free} that is left after bills.<br>`answer.noPlan` You have set aside {amount} of the {target} your goals need.<br>`answer.paused` All your goals that are not reached yet are paused.<br>`answer.reached` All your goals are reached.<br>`answer.others` {done} of {count} goal is done. / {done} of {count} goals are done.<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.noRate` Add an exchange rate for {currencies} to see what your goals need.<br>`answer.account` Your goals have set aside {amount} in {account}, and {free} is free.<br>`answer.account.over` Your goals have set aside {amount} in {account}, which holds {balance}. |
| answer for a member | `answer.open.member` Set aside {amount} this month to keep to {member}'s plan.<br>`answer.partly.member` Set aside {amount} more this month to keep to {member}'s plan.<br>`answer.done.member` {member}'s goals have what they need this month, with {amount} set aside.<br>`answer.lacking.member` {member}'s goals need {amount} more this month than is free.<br>`answer.noPlan.member` {member} has set aside {amount} of {target}.<br>`answer.paused.member` All of {member}'s goals that are not reached yet are paused.<br>`answer.reached.member` All of {member}'s goals are reached. |
| attention | `need.late` {goal} was meant for {day} and is {amount} short.<br>`need.over` Your goals have set aside {amount} in {account}, which holds {balance}.<br>`need.behind` {goal} needs {amount} a month, and {free} is left for it.<br>`need.rate` There is no exchange rate for {currencies}, so {count} goal is not counted. / …, so {count} goals are not counted.<br>`act.move` Move to {day}<br>`act.moved` {goal} moved to {day}<br>`act.day` Choose a new day<br>`act.right` Put it right<br>`act.see` See choices<br>`act.rate` Add rate |
| list | `group.look` Needs a look<br>`group.track` On track<br>`group.noDay` Without a day<br>`group.paused` Paused<br>`group.reached` Reached<br>`group.finished` Finished<br>`row.of` {amount} of {target}<br>`row.by` {amount} of {target} by {day}<br>`row.month` {amount} this month<br>`row.done` Done this month<br>`row.short` {amount} short<br>`row.lacks` {amount} short a month<br>`row.toGo` {amount} to go<br>`row.until` Until {day}<br>`row.reached` Reached<br>`row.finished` Finished {day}<br>`row.rate` Needs an exchange rate for {currencies}<br>`row.marker` Planned for today: {percent}%<br>`row.steps` {done} of {count} step / {done} of {count} steps<br>`row.checks` {done} of {count} check-in / {done} of {count} check-ins<br>`row.streak` {count} in a row<br>`row.notDone` Not done yet<br>`row.isDone` Done<br>`done` Mark done<br>`done.saved` {goal} is done<br>`check` Check in<br>`check.saved` Checked in |
| money by account | `place.free` {amount} free<br>`place.over` {amount} more than it holds<br>`place.loose` Not tied to an account<br>`place.outside` Not in CashFlux<br>`take` Take out<br>`locate` Say where it is |
| set aside this month | `month.title` Set aside this month<br>`month.free` {amount} is free after bills.<br>`month.lacking` {amount} is free after bills, {lacking} less than your goals need. The last ones get less.<br>`month.nothing` Your goals have what they need this month. You can still add more.<br>`month.none` Nothing is free after bills.<br>`month.field` Amount for {goal}<br>`month.in` In {account}<br>`month.less` Gets less: nothing more is free in {account}<br>`month.noAccount` Add a checking or savings account first<br>`month.roundups` Add {amount} of round-ups to {goal}<br>`month.save` Set aside {amount}<br>`month.done` {amount} set aside<br>`month.changed` Something changed meanwhile. Look at the amounts again. |
| one goal | `open.has` {goal} has {amount} of {target}.<br>`open.track` On track for {day}, with {amount} a month.<br>`open.finish` With {amount} a month it is reached in {month}.<br>`open.noPlan` {amount} to go. Say what it gets each month to see when it is reached.<br>`open.behind` It needs {amount} a month to be ready by {day}, and {free} is left for it.<br>`open.late` It was meant for {day} and is {amount} short.<br>`open.paused` Paused until {day}. After that it needs {amount} a month.<br>`open.reached` It has what it needs.<br>`open.over` It has {amount} more than it needs.<br>`open.growth` This counts {percent}% growth in a whole year.<br>`open.finished` Finished {day}.<br>`edit` Edit<br>`pause` Pause<br>`resume` Resume<br>`resumed` {goal} resumed<br>`finish` Finish goal<br>`finish.done` {goal} finished<br>`finish.freed` {goal} finished. {amount} is free again.<br>`reopen` Open again<br>`reopened` {goal} is open again<br>`photo.add` Add a photo<br>`photo.change` Change photo<br>`photo.of` Photo for {goal}<br>`photo.drop` Choose a photo<br>`photo.saved` Photo saved<br>`photo.words` What does it show?<br>`photo.gone` The photo of this goal can't be shown here.<br>`photo.remove` Remove photo<br>`photo.removed` Photo removed. The file stays in Files.<br>`open.bill` This saves for {bill}.<br>`open.toBill` See the bill<br>`todo` Add to-do<br>`ask` Ask the assistant<br>`remove` Remove goal<br>`removed` {goal} removed<br>`removed.freed` {goal} removed. {amount} is free again. |
| its sections | `past` Set aside so far<br>`past.finish` Reached in {month} at {amount} a month<br>`past.plan` What it takes to be in time<br>`where` Where it is<br>`try` Another amount each month<br>`try.sooner` Reached in {month}, {count} month sooner. / …, {count} months sooner.<br>`try.later` Reached in {month}, {count} month later. / …, {count} months later.<br>`try.same` Reached in {month}, as now.<br>`try.month` Reached in {month}.<br>`try.never` That is not enough to get there.<br>`try.wanted` With that, it would be reached in {month}.<br>`try.tooMuch` A usual month leaves {amount} less for it.<br>`try.use` Use this amount<br>`try.used` {goal} gets {amount} a month<br>`steps` Steps<br>`steps.open` {count} open to-do / {count} open to-dos<br>`log` What was set aside<br>`log.months` {done} of the last {count} months had what they needed.<br>`log.entry` {day}, {account}<br>`log.roundups` {day}, round-ups<br>`log.used` {day}, spent on {payee}<br>`log.back` Take back<br>`log.backDone` {amount} taken back<br>`details` Details<br>`details.budgets` Budgets that save for it |
| set aside, take out | `aside.title` Set aside for {goal}<br>`aside.amount` Amount<br>`aside.month` {amount} is planned this month, {rest} is missing in all.<br>`aside.use` Use {amount}<br>`aside.where` Where is it?<br>`aside.option` {account}, {amount} free<br>`aside.move` Move it there from another account<br>`aside.from` From<br>`aside.day` Day<br>`aside.after` {account}: {before} becomes {after}<br>`aside.save` Set aside<br>`aside.done` {amount} set aside for {goal}<br>`aside.reached` {amount} set aside. {goal} is reached.<br>`aside.entry` Set aside for {goal}<br>`take.title` Take money out of {goal}<br>`take.from` From which account?<br>`take.save` Take out<br>`take.done` {amount} is free again<br>`locate.title` Where is the money for {goal}?<br>`locate.text` The goal keeps the same amount. In that account it is no longer free.<br>`locate.save` Save<br>`locate.done` {amount} is now set aside in {account} |
| form | `form.new` Add goal<br>`form.edit` Edit goal<br>`form.name` What is it for?<br>`form.target` How much do you need?<br>`form.day` By when?<br>`form.dayHelp` Leave it empty if there is no day.<br>`form.month` That is {amount} a month.<br>`form.basics` You need about {amount} a month for bills and food. Three months are {three}, six are {six}.<br>`form.use` Use {amount}<br>`form.gets` What it gets each month<br>`form.getsHelp` Leave it empty to set aside what the day asks for.<br>`form.account` Usual account<br>`form.measure` How is it measured?<br>`measure.money` An amount of money<br>`measure.steps` Steps<br>`measure.once` Done or not<br>`measure.checks` Check-ins<br>`form.count` How many check-ins?<br>`form.rhythm` How often?<br>`rhythm.weekly` Every week; `.biweekly` Every two weeks; `.monthly` Every month; `.quarterly` Every three months; `.yearly` Every year<br>`form.owner` Whose<br>`form.shared` Everyone's<br>`form.growth` Growth in a whole year (%)<br>`form.growthHelp` Leave it empty for money that earns nothing.<br>`form.growthRisk` Growth is a risk over so short a time: it can also be a loss. (in place of the help, while `Outcome.GrowthRisky`)<br>`form.currency` Currency<br>`form.category` Take spending in this category out of it<br>`form.refill` Fill it up again after use<br>`form.note` Note<br>`form.more` More choices<br>`form.save` Save goal<br>`form.added` Goal added<br>`form.saved` Goal saved<br>`idea.emergency` Emergency fund; `.trip` Trip; `.car` Car; `.repairs` Car repairs; `.bill` Yearly bill; `.wedding` Wedding; `.baby` Baby; `.home` Home down payment; `.move` Moving |
| pause, order | `pause.title` Pause {goal}<br>`pause.day` Start again on<br>`pause.cost` Reached in {month} instead of {before}.<br>`pause.save` Pause<br>`pause.done` {goal} paused until {day}<br>`order.text` The first goal gets its amount for the month first, then the next.<br>`order.row` {amount} to go, {month} a month<br>`order.never` No end in sight<br>`order.was` Was {month}<br>`order.up` Up<br>`order.down` Down<br>`order.place` {goal} is now {place} of {count}<br>`order.save` Save order<br>`order.saved` Order saved |
| round-ups | `round.on` Round up what we spend<br>`round.text` Each purchase counts up to the next whole amount. The change waits here until you set it aside.<br>`round.goal` For<br>`round.accounts` From these accounts<br>`round.all` All accounts<br>`round.jar` {amount} since {day}<br>`round.saved` Round-ups saved |

## 9. As built
Where this differs from the sections above, this holds. The interface is `internal/kernel/goals/api.go` and `views.go`; the wording is in `internal/webui/pages/goals/copy*.go`.

| Above | Built | Why |
| --- | --- | --- |
| `by=account` | `group=account` | One word for it on every page (DECISIONS.md) |
| `account=<id>` in the drawers `aside` and `take` | `in=<id>` | `account` already filters the page behind them |
| `AmountRows` | A `design.Editor` with one `AmountInput` for each goal | Errors at the field, the caret and the warning before something is lost come with it |
| Buttons "Use $300" beside an amount | The month's amount is filled in, and the help says how much is missing in all | One thing less to read |
| "Fill it up again after use" | A category means just that | Money that is spent is money the goal needs again |
| Steps with a tick | Steps lead to To-do | To-dos are ticked in one place |
| Own fields under "Details" | Only in the form | To follow |
| Accounts grouped by kind in "Where is it?" | The usual account first, then the ones with most free | The likely answer is on top |
| Photo | To follow | Needs `kernel.Files` and the shared file picker. The interface has `SetPhoto` |
| "Something changed meanwhile" of its own | The sentence every form has for that | |
| The list of all goals comes first | A picture comes first: every goal about money as a way on one line of time, eight at most. The list holds the others | One look says who is behind |
| One notice for each goal that is behind | One notice when several goals want the same money; the row of a goal says the rest | The same thing stood there twice |
| The answer says what to set aside | It also says what can be spent after all goals, which is Home's figure (#712). Where the goals are not taken off yet it says "left after bills", and a notice calls the monthly amount "what a usual month leaves" | One figure has one name on both pages, and the other two say what they are |

**The picture** (`design.WaysPicture`). A way runs from the day a goal was added to its day and is inked as far as it is. In equal steps the ink reaches the line of today, so one line shows for all goals who is behind and who is ahead. The knob is the month it is reached in as things go; the stretch beyond its day is red. A goal without a day leads to its knob. When a usual month does not leave an amount, the words name both months: the one it would be if the money were there, and the one the knob stands at. One whose beginning is not known starts at the line of today, and the words below the picture speak of equal steps only when a goal has them.

Pressing a goal opens its amount a month below it. The kernel has worked out up to 60 amounts (`Trial`), so while one is dragged the knob follows, and so do those of the goals that share the money. "Use this amount" saves it. The address keeps both: `try=<goal>&with=<amount in the smallest unit>`. A reached goal is stamped once on each device.

## 10. Rules
Each needs a test and, where amounts are worked out, a proof. The interface says them in full.
- **The month's part** is what was missing on the first of the month divided by the months left, less what was set aside since (#591). Home and Budgets take it from the same function, and money that is already set aside is not free on Home (#584).
- **`Standing`** has one definition, also for Home, notifications and the assistant. Only "on track" counts as on track (#590).
- **Free** is the balance less what all goals set aside there and less the account's bills until the end of the month. A purchase in a goal's category takes out exactly what it gives back when it is deleted (#582).
- What was logged as saved becomes "not tied to an account". Nothing is guessed. Reminders to review become repeating to-dos.
- A paycheck is shared out once: Allocate and this page read the same month's part (#570). What to do with money beyond that is Allocate's question.
- The monthly round-up in Workflows (#519) and round-ups here never count the same purchase: only one of the two can be on. Old books with both on: the ones here count, and the workflow rests.

**Other pages** provide `/todo?goal=<id>`, `/todo?open=new&goal=<id>`, `/assistant?about=goal:<id>`, and in Budgets "For the goal" as the only place that links a budget to a goal.
