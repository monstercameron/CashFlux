# Budgets

## 1. Question and kind

**What can I still spend, and if something ran over, where does the money come from?** A **plan**. On an ordinary day people look at one budget and leave. On a bad day they move money. Once a month they plan the next one. Everything rarer starts from "More". New households start with the simple method; the others are in "More", "How you budget".

## 2. The answer

From `Page.Opening` (section 9). Keys start with `web.budgets.answer.`; these messages are not repeated in section 8. `{day}` is the last day in view, written by `design.Day`.

| Case | Key | Sentence |
|---|---|---|
| On track | `fine` | Your budgets are on track, with **$512** left until Mar 31. |
| One over | `over`, then `rest` | Groceries is **$38 over**. The other budgets have $474 left until Mar 31. |
| Several over | `overMany`, then `rest` | One: {count} budget is **{amount} over**. Other: {count} budgets are **{amount} over** together. |
| Nothing left | `spent` | Your budgets are used up until Mar 31. |
| Only saving budgets | `saving` | You have put aside **$250** of $400 this month. |
| Past | `past.fine`, `past.over` | In February you stayed **$213** inside your budgets. / February ended **$96 over**. |
| Future | `next.fits`, `next.over`, `next.plain` | April's plan uses **$3,720** of the $4,200 you expect. / April's plan is **$140 more** than you expect to come in. / April's plan comes to **$3,720**. |
| Zero-based, before all else | `toPlan.month`, `allPlanned`, `noIncome` | You still have **$480** to plan for March 2026. / All your income is planned. / Say what you earn, to see what is left to plan. |
| Other methods, added at the end | `toPlan` | **$480** of your income is not planned yet. |
| Envelope | `whole.envelopes` instead of `whole.left` | Your envelopes hold **$512** until Mar 31. |
| Flex | `flex.left`, `flex.over`, `flex.none` | You have **$312** left for everyday spending until Mar 31. / Everyday spending is **$58 over**. / Set an amount for everyday spending to see what is left. |
| A rate is missing | `partial`, `unknown` | That leaves out amounts in CHF, which have no exchange rate. / Add an exchange rate for CHF to see what is left. |
| The accounts do not cover what has to be paid (`Page.Short`), and the plan has something left | `plan.short`, `plan.aside`, each with `.member` | The plan has $483.13 left, but your accounts are **$2,265.80** short until Thursday. / The plan has $483.13 left, but what you have to pay until Thursday needs **$300** of the money you set aside for goals. |
| The bills are covered, but nothing is free to spend, and the plan has something left | `plan.goals`, `plan.keep`, `plan.spent`, each with `.member` | The plan has $483.13 left, but **$3,594.44** is missing until Thursday for goals and planned transfers. / … from what you want to keep. / The plan has $483.13 left, but everything you have is spoken for until Thursday. |
| The accounts do not cover what has to be paid, and the plan has nothing left or is over | the case above, then `short`, `aside`, each with `.member` | Your accounts are **$2,265.80** short until Thursday. |
| No budgets | none | The empty view speaks (section 5). |

Figures in bold are `design.Figure`, Bad when over, otherwise Plain. "Left" is what the budgets still allow after bills still to be paid. Home says what the accounts allow, so this page never says "You can spend". When Home has nothing to spend (`CashShort.For`: bills, money set aside, goals, what is to be kept, or simply all of it), this page says so in its first sentence, with Home's amount and day (`saving.Book.ToSpend`). When Home has something, but less than the plan, this page says nothing: Home speaks of the days up to the next pay, and the plan of the whole period. It then leaves out what is left a day and whether it lasts, does not offer to give out more income, and its first link leads to Bills, which begins with what is overdrawn and late, or to Home when the bills are covered. A period that is over or still to come says nothing about today's accounts. Attention is `Page.Concerns`: at most three, ranked by the kernel, worded in section 8.

## 3. Wireframes

Phone, 360 px: the page, one budget, moving money.

```
┌────────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐
│ Budgets            More ▾  [+] │ │ Groceries                    │ │ Move money to Groceries      │
│ ‹ March 2026 ›      Everyone ▾ │ │ $38 over, 9 days left.       │ │ Amount                       │
│ Groceries is $38 over. The     │ │ 14 payments instead of 9     │ │ [ $38.00                   ] │
│ other budgets have $474 left   │ │ in February.                 │ │ Take it from                 │
│ until Mar 31.                  │ │ [Move money]  Edit    More ▾ │ │ (•) Other budgets            │
│ ▌Groceries is $38 over, with   │ │                              │ │  [x] Health $38, keeps $32   │
│ ▌9 days left.     [Move money] │ │ This period                  │ │  [ ] Clothes $80 free        │
│ ▌Dining out will be about $42  │ │ ████████████████████│███████ │ │  [ ] Kids $60 free           │
│ ▌over by Mar 31.     [See why] │ │ $638 of $600       Day 22/31 │ │  Show 6 more                 │
│ Needs a look                   │ │ Set amount           $600.00 │ │ ( ) Groceries in April       │
│ Groceries            $38 over  │ │                              │ │ ( ) Nowhere, just allow more │
│ ████████████████████│████████  │ │ Where it went                │ │ For                          │
│ $638 of $600       Move money  │ │ Costco, Mar 14       $286.40 │ │ (•) March 2026 only          │
│ Dining out           $28 left  │ │ Aldi, yesterday      $241.15 │ │ ( ) March 2026 and every     │
│ ████████████████████│███░░░░░  │ │ Corner shop, Friday  $110.45 │ │     month after it           │
│ $172 of $200                   │ │ All 14 transactions          │ │                              │
│ On track                       │ │                              │ │ [Move $38]           Cancel  │
│ Clothes              $80 left  │ │ Earlier periods            ▸ │ │                              │
│ Phone & internet  $50 for bills│ │ Note                       ▸ │ │                              │
└────────────────────────────────┘ └──────────────────────────────┘ └──────────────────────────────┘
```

From 56.25 rem, beside the rail. An amount is changed in the budget's drawer, with "Edit". From 48 to 56.25 rem the rows look the same and the two panels come below the list.

```
 Budgets                                  ‹ March 2026 ›  Everyone ▾  More ▾   [Add budget]
 Groceries is $38 over. The other budgets have $474 left until Mar 31.
 ▌Groceries is $38 over, with 9 days left.                                      [Move money]
 ┌ Needs a look ──────────────────────────────────────────────┐ ┌ $480 is not planned yet ─────┐
 │ Groceries     $638 of $600    ████████│███  $38 over [Move]│ │ ██████████████▒▒▒░░          │
 │ Dining out    $172 of $200    ████████│█░░  $28 left       │ │ Budgets               $3,170 │
 │ On track                                                   │ │ Saving                  $550 │
 │ Clothes         $0 of $80     ░░░░░░░░│░░░  $80 left       │ │ Not planned             $480 │
 │ Saving up                                                  │ │ Income you count on   $4,200 │
 │ Holiday       $150 of $250    ██████░░░░░░  $100 to go     │ ├ No budget counts $85 ────────┤
 └────────────────────────────────────────────────────────────┘ │ Haircuts   $45 [Give it a …] │
```

## 4. Parts

`open`, `edit`, `cover` and `track` open the page's single `design.Drawer`; its `Key` is the parameter with its value. There is never a second drawer on top.

| Part | Component | Data | Action |
|---|---|---|---|
| Head | `design.Page`: `Scope` is `design.Period` and `design.MemberFilter`; `Main` "Add budget", `MainWhen` when `CanEdit` and there are budgets, `MoreFn` | `Page.Today`, `CanEdit`, `Members` | "Plan {month}" `?open=plan&month=<the next one>`, "Finish {month}" `?open=close`, "Change all amounts" `?open=adjust`, "Whole year" `?view=year&year=<the year in view>`, "How you budget" `?open=rules` |
| Budgets | `design.Rows` with four `Groups` by `Line.Standing` (needs a look, on track, saving up, no figures), in the kernel's order. A row: `Title` the budget, `Href` `?open=<id>`, `Detail` "$638 of $600", `Reading` "$38 over" in its `Tone`, `Meter` (`Percent` used, `Marker` from `Line.Elapsed`, `MarkerText` `row.marker`), `Note` for "Nearly used up", a pace or a missing rate | `Page.Budgets` | `Actions`: "Move money", only when over or short for bills. Amounts are changed in the drawer |
| Your plan | `design.Rows`, from what comes in to what is left of it, then what has arrived | `Income`, `CarriedIn`, `Planned`, `Saved`, `Unassigned`, `Received` | "Saving accounts" `?open=saving`, on the row "Saving" |
| No budget counts it | `design.Rows` with `Total`, left out when empty | `Unbudgeted`, `Untracked` | `none.only` under the name when only somebody else has a budget for it; "Give it a budget" `?track=<category>`; without a category "Sort them" links to `/transactions?category=none` |
| One budget | `design.Record` in a wide drawer (`widgets.WidthLg`). `Answer`: the reading, then the sentence for `Why.Reason`. `Sections`: "This period" (`kit.Meter`, then the parts of the amount in `design.Facts`), "Where it went" (`design.RecordTable` `Plain`: Shop / Latest / Amount, with `Section.Action` "All {count} transactions" linking to `/transactions?budget=<id>&from=<first>&to=<last day>`), "Still to pay" (`design.RecordTable` `Plain`: Bill / Due / Amount, with "Set aside for later"), "Earlier periods" (`design.RecordTable` `Plain`: Period / Spent / Limit / Left or over), and "Details" (`design.Facts`, with a category glyph before each counted category from `Why.CountIcons`). Below `ds.BelowMD` the three tables fall back to `design.Rows` `Plain`. | `Why(id, day)` with `CountIcons` | `Main` "Move money" when over or short for bills, else "Edit" `?edit=<id>`; the other one is in `Actions`. `More`: "Lower to what was spent" `Release` (when `CanRelease`), "Pause the target" or "Resume the target" `PauseTarget`, "Stop the monthly top-up" `StopStandingCover`, "Delete budget" `Remove` |
| Add, edit | `design.Editor` with `Reload`. Shown: category (`PickInput`; its last option "New category" shows a `TextInput`), amount (`AmountInput`; its help names the usual amount, with a button to take it), how often (`ChoiceInput`). In `Fold` "More choices": name; also count and tags (`ListInput`); limit or saving (`SwitchInput`); whose and, when adding, currency (`ChoiceInput`); carry over (`SwitchInput`), for how many periods (`NumberInput`) and since when (`DayInput`); target (`ChoiceInput`) with amount, day or goal; method; name in formulas; note; `CustomInputs` | `Choices`, `Usual`, `Why.Form` | `Add`, `Edit`, `StartCarryOver`. The caret starts at the category, when editing at the amount: open, "Edit", type, Enter is the way to change an amount. Afterwards the budget's drawer is back, with Undo in the message |
| Move money | Own body: `kit.CurrencyField`, `kit.RadioGroup` source, a `kit.Checkbox` per budget in `widgets.ShowMore` (`Limit` 3), `kit.RadioGroup` duration | `CoverOffer(ask)`, asked again on each change: it splits the amount and says what each keeps | Other budgets and next month: `Cover`. Nowhere: `Raise`. The caret starts in the amount, which holds what is missing. `?cover=all` lists the overspent budgets with a checkbox each instead of the amount. A saving budget offers only "Nowhere" |
| Give it a budget | `kit.RadioGroup`: its own (amount, prefilled) or inside another (`kit.Select`, and a checkbox to raise that by the usual amount) | `Usual`, `Choices` | `SavePlan` with `New`, or `Changes` with `AlsoCount` |
| Plan a month | `kit.Segmented` "Start with"; a sentence with the total; "Give out at most" `CalcField` with "Fit the rest"; per budget a `CalcField` and a `kit.Checkbox` "Keep"; last group "Not in a budget yet", each with a checkbox | `Proposal(ask)` | `SavePlan(Proposal.Plan)`. Changing an amount ticks "Keep"; another start only changes what is not kept |
| Finish a month | `widgets.Stepper`, `NonLinear`, `Vertical` on phones, steps with nothing to decide left out: Overspent, Left over, One-time additions, Next month | `Closing(day, member)`, `Leftover(member)` | `Cover`; `SetLeftoverRule`, then `MoveLeftover` or `SkipLeftover` (before the month has ended it only says what will happen); `CopyRaises`; a link to `?open=plan`. Each step runs at once, with Undo |
| Change all amounts | `kit.NumberField`, `kit.RadioGroup` duration, a sentence with before and after, a `kit.Disclosure` with each budget | `AdjustPreview` | `AdjustAll` with the stamps of the preview |
| How you budget | `kit.RadioGroup` method; `kit.RadioGroup` income with a `NumberField`, `CalcField` or `kit.MultiSelect` under the chosen one; `kit.Switch` leftover. Each change saves by itself | `Rules` | `SetMethod`, `SetIncome`, `SetPoolLeftover`; "Sort categories" `?open=categories` with flex; a link to `/settings` for week start and pay days |
| Saving accounts | A `CalcField` per account that saves when left; "Share {amount} equally" | `Page.Savings`, `Unassigned` | `SetMonthlySavings`, `SpreadSavings`, "Use for the goal too" `MatchGoal`; links to `/accounts` and `/goals` |
| Sort categories | A `kit.Select` per category: everyday, bill, now and then | `Classes` | `Classify` |
| Whole year | `widgets.MatrixTable` in place of the list and panels; on phones `ActivePeriod` shows one month at a time. A cell says what was spent, "$38 over", or the planned amount in months ahead. Two last rows: all budgets, and what bills and goals expect | `Year(year, member)` | `design.Period` with `Years`; `OnActivate` adds `open=<id>&month=<month>` and the year stays behind the drawer; "See spending by category" links to `/reports` |
| Flex | The list becomes three groups of `design.Rows`: "Everyday spending" (first a row with `Meter` and `Reading`, then where it went), "Bills" (paid, or expected), "Now and then" (set aside, spent). "Your plan" and "No budget counts it" are left out | `Page.Pool` | The first row and the group's `Action` "Change the amount" open `?open=everyday`, a `design.Editor` with one `AmountInput`: `SetFlexAmount` |

## 5. States

- **Loading**: `design.Load`, `Lines` 8. Another month keeps the old rows until the new ones are there. Drawers wait for their data (`DrawerOpts.Ready`).
- **Empty**: "Decide where your money goes" with "Plan from what you usually spend" (`?open=plan&start=usual`) and "Add budget". With a member chosen: "Ana has no budgets", "Show everyone".
- **Failed**: the list, a drawer and the year fail on their own, each with "Try again".
- **Read-only**: `CanEdit` false. No buttons, only "Whole year" in "More". `?open=<id>` stays readable, without "Edit" and "Move money"; the addresses of forms open `?open=<id>` or the page.
- **Conflict**: the form keeps what was typed and offers "Use mine" and "Use theirs" (`EditorOpts.Reload` reads `Why.Form` with its new stamp). Moving money, planning and changing all amounts read again, say so and keep what was chosen. **Gone**: `design.Gone`.
- **Partial**: `design.Total` names the currencies; a budget without figures is a row under "No figures" that links to `/settings?view=currencies`.
- **Future month**: "$600 planned", empty bar, no marker. **Past month**: "$20 left over", no marker. **First days of a period**: no projection.

## 6. What moved, merged or went away

| Before | Now |
|---|---|
| Summary, attention, cards, table and explain panel with the same facts | One answer, one list, one drawer |
| Cover, cover all, raise, fund from others, borrow from next period | **Merged** into "Move money" |
| Plan next month, build from past spending, 50/30/20, tracking several categories | **Merged** into "Plan a month": three starts and a last group |
| Leftover card and its settings, month close, copying additions | **Merged** into "Finish a month"; attention offers it when leftover is due |
| Method, income basis and its explanation, roll leftover forward | "How you budget", shown in "Your plan" |
| Savings per account | A figure in "Your plan", its drawer behind it |
| Coming up, recurring items by budget | Each budget lists its bills; step forward for later months. Bills no budget counts move to Bills & recurring |
| Categories and tags dialog, notes, linked goal, tasks, bills, amount per day, carried and added money, last month | Drawer and form. Last month became the last six periods; to-dos link to `/todo?budget=<id>` |
| Changing the amount in its row or card | "Edit" in the budget's drawer, with the caret in the amount. One place for errors, conflicts and Undo |
| Asking the AI why; link to `/smart` | "Ask the assistant" in the drawer, `/assistant?about=budget:<id>`. `/smart` is not linked |
| Delete asks first; restore points | Runs at once; Undo takes back all of it |
| Periods other than a month or a year | **Dropped.** Each budget keeps its own; the drawer lists earlier ones |
| Six sort orders, density, table view, search | **Dropped.** What needs a look comes first, the rest by name, in one compact row |
| Ratios, "use all" and formulas for shares | **Dropped.** The kernel splits; moving twice gives any split |
| Slider from lean to generous, 3 or 6 months, moving categories between needs and wants | **Dropped.** The usual amount leaves out spikes, and every amount can be typed |
| Copying another budget; notes per period; ticking "I want to change all" | **Dropped.** The form needs three fields; nothing showed those notes; preview and Undo replace the tick |
| Keys for search, planning and explaining | **Dropped** with their panels |

Baseline defects: amounts and days are checked at their fields, category and budget are added together, bringing the plan down rounds the percentage down, a share that leaves out an account says so, missing currencies are named, and every text is in `Copy`.

## 7. Addresses and keys

The words of the design language. `/budgets` with `month=2026-04`, `member=<id>`, `view=year` with `year=2026` (left out, the current one), and at most one of `open=<id>` (a budget), `open=new` (with `category=<id>`), `open=plan` (plans the month in view; with `start=usual|split`), `open=close|adjust|rules|saving|categories|everyday`, `edit=<id>`, `cover=<id>`, `cover=all`, `track=<category id>`. Opening uses `Navigate` with the whole address, so Back closes a drawer and month, year and member stay. With `view=year`, `month` only says which month the drawer shows.

`n` adds, `[` and `]` change the month, only while no drawer is open and no field has the caret. In the list the arrow keys move and Enter opens. Escape closes the drawer; focus returns to what opened it, or to the page title if that is gone. "Move money" announces a new split once typing stops.

## 8. Copy

`internal/webui/pages/budgets/copy.go`. Keys start with `web.budgets.`; a second key that starts with a dot has the same beginning.

| Part | Messages |
|---|---|
| Page | `title` Budgets<br>`add` Add budget<br>`empty.title` Decide where your money goes<br>`empty.text` A budget says how much you want to spend on something. Start from what you spent in recent months, or add one yourself.<br>`empty.plan` Plan from what you usually spend<br>`empty.member` {name} has no budgets<br>`everyone` Show everyone<br>`list` Budgets<br>`more.plan` Plan {month}<br>`more.close` Finish {month}<br>`more.adjust` Change all amounts<br>`more.year` Whole year<br>`more.rules` How you budget |
| Attention | `alert.over` One: {budget} is {amount} over, with {count} day left. Other: {budget} is {amount} over, with {count} days left.<br>`alert.over.last` {budget} is {amount} over. Its last day is today.<br>`alert.over.past` {budget} ended {amount} over.<br>`alert.many` One: {count} budget is {amount} over. Other: {count} budgets are {amount} over together.<br>`alert.pace` {budget} will be about {amount} over by {day}.<br>`alert.bills` {budget} needs {amount} more for bills due by {day}.<br>`alert.plan` Your budgets give out {amount} more than comes in.<br>`alert.income` {amount} of the income you count on has not come in yet.<br>`alert.funds` Saving for yearly bills needs {amount} more a month than is left.<br>`alert.leftover` {month} left {amount} in your budgets.<br>`alert.rate` One: {count} budget cannot be worked out without an exchange rate for {currencies}. Other: {count} budgets cannot be worked out without an exchange rate for {currencies}.<br>Buttons: `alert.see` See why (`?open=<id>`), `.replan` Change the plan (`?open=plan`), `.lower` Lower this month (`?open=adjust`; for income that is late, when no cut is enough: `plan.accounts` Saving accounts, or Change the plan when nothing is saved), `.goals` See goals (`/goals`), `.decide` Decide what happens to it (`?open=close&month=<that month>`), `.rate` Add rate (`/settings?view=currencies`); over and bills use `row.move` (`?cover=<id>` or `all`) |
| List | `group.look` Needs a look<br>`group.track` On track<br>`group.saving` Saving up<br>`group.unknown` No figures<br>`row.over` {amount} over<br>`row.left` {amount} left<br>`row.used` All used<br>`row.bills` {amount} for bills<br>`row.billsShort` {amount} short for bills<br>`row.toGo` {amount} to go<br>`row.reached` Reached<br>`row.ended` {amount} left over<br>`row.short` {amount} short<br>`row.planned` {amount} planned<br>`row.near` Nearly used up<br>`row.pace` About {amount} over by {day} at this pace<br>`row.rate` Needs an exchange rate for {currencies}<br>`row.of` {spent} of {limit}; `.week` … this week; `.twoWeeks` … these two weeks; `.half` … this half month; `.quarter` … this quarter; `.year` … this year<br>`row.envelope` {spent} spent, {amount} in the envelope<br>`row.marker` Day {day} of {days}<br>`row.move` Move money |
| No budget | `none.title` No budget counts this (the sum stands beside it, with the currencies it leaves out)<br>`none.category` Without a category<br>`none.give` Give it a budget<br>`none.sort` Sort them<br>`none.only` Only {people} has a budget for this (one or more: Only {people} have budgets for this)<br>`track.title` Give {category} a budget<br>`track.new` A budget of its own<br>`track.in` Count it in another budget<br>`track.raise` Raise that budget by {amount}<br>`track.save` Save budget<br>`track.saved` {category} has a budget now |
| Your plan | `plan.title` Your plan (when a missing rate leaves open whether it fits)<br>`plan.free` {amount} is not planned yet<br>`plan.full` All your income is planned<br>`plan.over` The plan is {amount} more than your income<br>`plan.noIncome` Say what you earn to see if the plan fits<br>`plan.label` Where the income goes<br>`plan.budgets` Budgets<br>`plan.saving` Saving<br>`plan.rest` Not planned<br>`plan.tooMuch` Over your income<br>`plan.income` Income you count on<br>`plan.received` Come in so far<br>`plan.carried` Left from last month<br>`plan.average` One: From last month. Other: The average of the last {count} months<br>`plan.fixed` The amount you set<br>`plan.change` Change<br>`plan.allocate` Decide what gets it<br>`plan.accounts` Saving accounts |
| One budget | `open.days` One: {reading}, {count} day left. Other: {reading}, {count} days left<br>`open.perDay` {amount} a day until {day}<br>`why.one-shop` {shop} got {amount}, most of what is over.<br>`why.more-often` {count} payments instead of {before} in {period}.<br>`why.pricier` Payments were {amount} on average, up from {before}.<br>`why.too-fast` At this pace it will be about {amount} over by {day}.<br>`why.no-single-cause` One: It comes from {count} payment. Other: It adds up from {count} payments, with no single cause.<br>`open.shops` Where it went<br>`open.shop` {shop}, {day}<br>`open.all` One: The transaction. Other: All {count} transactions<br>`open.bills` Still to pay<br>`open.bill` {bill}, {day}<br>`open.setAside` {bill}, set aside for later<br>`open.now` This period<br>`open.base` Set amount<br>`open.carried` From {period}<br>`open.raised` Added this period<br>`open.earlier` Earlier periods<br>`open.standing` Other budgets top this up every month<br>`open.goal` Saves for {goal}<br>`open.target` Target<br>`open.paused` Paused until {day}<br>`open.note` Note<br>`open.tasks` One: {count} open to-do. Other: {count} open to-dos<br>`open.ask` Ask the assistant<br>`open.edit` Edit<br>`open.release` Lower to what was spent<br>`open.released` {budget} lowered to {amount}<br>`open.pause` Pause the target<br>`open.pausedNow` Target paused<br>`open.resume` Resume the target<br>`open.resumed` Target resumed<br>`open.stop` Stop the monthly top-up<br>`open.stopped` Monthly top-up stopped |
| Form | `form.add` Add budget<br>`form.edit` Edit budget<br>`form.category` What is it for?<br>`form.new` New category<br>`form.newName` Name of the new category<br>`form.amount` Amount<br>`form.usual` You usually spend about {amount}<br>`form.use` Use {amount}<br>`form.from` Counts from {month} on. Earlier months keep theirs.<br>`form.period` Starts again<br>`period.weekly` Every week; `.biweekly` Every two weeks; `.semimonthly` Twice a month; `.monthly` Every month; `.quarterly` Every three months; `.yearly` Every year<br>`form.more` More choices<br>`form.name` Name<br>`form.nameHelp` Leave it empty to use the category's name.<br>`form.also` Also count<br>`form.tags` Tags<br>`form.saving` This is an amount to save, not a limit<br>`form.owner` Whose<br>`form.shared` Everyone's<br>`form.currency` Currency<br>`form.carry` Carry over what is left<br>`form.carryMax` At most this many periods<br>`form.carryFrom` Carry over since<br>`form.target` Target<br>`target.none` None; `.refill-up-to` Fill up to; `.set-aside` Set aside each month; `.by-date` Reach by a day<br>`form.targetAmount` Target amount<br>`form.targetDate` Reach it by<br>`form.goal` For the goal<br>`form.method` Method<br>`form.methodSame` Same as the household<br>`form.formula` Name in formulas<br>`form.note` Note<br>`form.save` Save budget<br>`form.added` Budget added<br>`form.addedWith` Budget and category "{category}" added<br>`form.saved` Budget saved<br>`form.remove` Delete budget<br>`form.removed` Budget deleted. Its transactions stay. |
| Move money | `move.title` Move money to {budget}<br>`move.all` Move money to overspent budgets<br>`move.amount` Amount<br>`move.from` Take it from<br>`move.others` Other budgets<br>`move.next` {budget} in {month}<br>`move.new` Nowhere, just allow more<br>`move.free` {amount} free<br>`move.gives` {amount}, keeps {left}<br>`move.kept` {amount} is kept for its bills<br>`move.short` The chosen budgets can give {amount} less than that. Choose more, or lower the amount.<br>`move.nothing` No other budget has money free<br>`move.for` For<br>`move.once` {month} only<br>`move.always` {month} and every month after it<br>`move.more` Show {count} more<br>`move.less` Show fewer<br>`move.save` Move {amount}<br>`move.saveNew` Allow {amount} more<br>`move.done` Moved {amount} to {budget}<br>`move.doneAll` One: Moved {amount} to {count} budget. Other: Moved {amount} to {count} budgets<br>`move.doneNew` {budget} may spend {amount} more |
| Plan a month | `next.title` Plan {month}<br>`next.start` Start with<br>`next.now` Today's amounts<br>`next.usual` What you usually spend<br>`next.split` 50/30/20<br>`next.splitHelp` Half for needs, 30% for wants, 20% for saving<br>`next.gives` This gives out {amount} of {income}<br>`next.over` This is {amount} more than your income<br>`next.total` This gives out {amount}<br>`next.max` Give out at most<br>`next.fit` Fit the rest<br>`next.noFit` The amounts you keep already come to {amount}<br>`next.keep` Keep<br>`next.keepFor` Keep the amount for {budget}<br>`next.row` {spent} spent in {month}, now {amount}<br>`next.missing` Not in a budget yet<br>`next.include` Add a budget for {category}<br>`next.empty` There is no spending to plan from yet<br>`next.save` Save the plan<br>`next.saved` One: {month} is planned, {count} budget changed. Other: {month} is planned, {count} budgets changed |
| Finish a month | `close.nothing` Nothing is left to decide for {month}.<br>`close.toDecide` One: {count} thing left to decide. Other: {count} things left to decide.<br>`close.income` In {month} {amount} came in, and you counted on {income}.<br>`close.over` Overspent<br>`close.moveAll` Move all<br>`close.by` {amount} over<br>`close.left` Left over<br>`close.leftText` Your budgets have {amount} left.<br>`close.lessOver` The {amount} over is already taken off. (some budgets are over)<br>`close.added` {amount} of it was added this month from nowhere, so it is not passed on. (an amount was raised, and nothing was lowered for it)<br>`close.pool` It is added to the income of the next month. (what is left goes to the income)<br>`close.poolRest` The rest is added to the income of the next month. (some of it stays in budgets, or was added from nowhere)<br>`close.stays` It stays in them for the next month. (every budget carries over)<br>`close.staysPart` The budgets that carry over keep {amount}. (only some carry over)<br>`close.staysLess` The budgets that carry over start the next month {amount} lower. (those that carry over are over together)<br>`close.wait` You can move it when {month} has ended. (the month still runs)<br>`close.waitRest` You can move the rest when {month} has ended. (the same, while the month still runs)<br>`close.goal` Give it to a goal<br>`close.noGoal` No goal<br>`close.leftLess` {goal} can take {amount} of it now.<br>`close.leftMonthly` Only monthly budgets can move what is left.<br>`close.leftNone` {goal} cannot take more now.<br>`close.move` Move {amount} to {goal}<br>`close.moved` Set aside for the goal<br>`close.skip` Leave it<br>`close.skipped` Left as it is<br>`close.raises` One-time additions<br>`close.raisesText` Allow the same again in {month}?<br>`close.copy` One: Repeat {count} addition. Other: Repeat {count} additions<br>`close.copied` Additions repeated<br>`close.next` Next month |
| All amounts | `all.title` Change all amounts<br>`all.percent` Change by<br>`all.help` 5 is 5% more, -10 is 10% less<br>`all.result` One: {count} budget goes from {before} to {after}. Other: {count} budgets go from {before} to {after} together<br>`all.mixed` One: {count} budget changes. Other: {count} budgets change, in different currencies<br>`all.each` Each budget<br>`all.row` {before} becomes {after}<br>`all.left` Left out: {budgets}<br>`all.always` From {month} on<br>`all.save` Change amounts<br>`all.done` One: {count} amount changed. Other: {count} amounts changed |
| How you budget | `rules.title` How you budget<br>`rules.method` Method<br>`method.simple` Limits: only for what you want to watch<br>`method.zero-based` Plan everything: all income goes somewhere<br>`method.envelope` Envelopes: what is left stays in its envelope<br>`method.flex` One amount: for all everyday spending<br>`rules.income` Income you count on<br>`income.all` Everything that came in<br>`income.paychecks` Only payments of at least<br>`income.categories` Only these categories<br>`income.fixed` A fixed amount a month<br>`income.months` Average over months<br>`rules.leftover` Add what last month left to this month's income<br>`rules.saved` Changes saved<br>`rules.settings` Week start and pay days |
| Saving | `save.title` Saving each month<br>`save.account` {account} ({currency})<br>`save.unread` Type an amount, such as 250.00<br>`save.goal` For {goal}<br>`save.reached` {goal} is reached<br>`save.match` Use {amount} for the goal too<br>`save.matched` Goal updated<br>`save.saved` {account} gets {amount} a month<br>`save.share` Share {amount} equally<br>`save.shared` {amount} shared<br>`save.accounts` Accounts<br>`save.goals` Goals<br>`save.empty` Add a savings account to plan what it gets |
| Flex | `flex.everyday` Everyday spending<br>`flex.where` Where it went<br>`flex.bills` Bills<br>`flex.paid` Paid<br>`flex.expected` {amount} expected<br>`flex.irregular` Now and then<br>`flex.aside` {amount} a month set aside<br>`flex.spent` {amount} spent<br>`flex.change` Change the amount<br>`flex.title` Everyday spending each month<br>`flex.amount` Amount<br>`flex.help` Leave it empty to set no amount.<br>`flex.save` Save amount<br>`flex.saved` Everyday amount saved<br>`classes.title` Sort categories<br>`class.flex` Everyday; `.fixed` Bill; `.non-monthly` Now and then<br>`classes.save` Save categories<br>`classes.saved` Categories saved |
| Year | `year.title` Budgets in {year}<br>`year.sum` Year<br>`year.total` All budgets<br>`year.expected` Expected by bills and goals<br>`year.help` A month shows what was spent, or by how much it was over. Months ahead show the plan.<br>`year.over` {amount} over<br>`year.left` Left out for want of an exchange rate: {budgets}<br>`year.missing` What bills and goals expect leaves out amounts in {currencies}, which have no exchange rate.<br>`year.month` Back to the month<br>`year.reports` See spending by category |

## 9. Missing

**Shared parts** are those of [KIT.md](../KIT.md), with its names and shapes. Most needed first: `Period` with `Years`; `Rows` with `Groups`, `Href`, `Reading` and `Meter`; `Record`; `EditorOpts.Equal` (today the editor **panics** on `budgets.Draft`, which has slices and a map) and `Reload`; `AmountInput`, `PickInput`, `ChoiceInput`, `ListInput`, `SwitchInput`, `NumberInput`, `CustomInputs`, `Fold`; `PageOpts.MoreFn`; `MemberFilter`. Two small things are not in it yet:

```go
// PeriodDays is the first and last day of what Period shows, for budgets.View, so that no page works out dates.
func PeriodDays(rc *router.Context, today time.Time) (from, to time.Time)
// PlotValue is an amount as the number a chart draws, for charts.ShareBar. Never for text or sums.
func PlotValue(amount money.Money) float64
```

Both exist now. While building, two more turned out to be missing. `CalcField` in section 4 is `AmountField`:

```go
// AmountField is AmountInput outside a form: it shows the currency, reads sums, and keeps what cannot be read.
type AmountFieldOpts struct {
	kit.Common
	Label    kit.Text
	Value    *rx.Signal[*money.Money] // nil is an empty field
	Currency rx.Getter[string]
	Error    kit.Text // what the kernel refused; empty shows none
	OnChange func(*money.Money) // when the field is left or Enter is pressed
}
func AmountField(ctx context.Context, o AmountFieldOpts) h.Node
// Beside puts aside next to main from 56.25 rem, where the rail is always there, and below it on narrower screens.
func Beside(ctx context.Context, main, aside func(context.Context) h.Node) h.Node
```

**Kernel**, `internal/kernel/budgets`, most needed first. All queries take a `context.Context` and return an `error` too.

```go
// Page: Today time.Time; CanEdit bool; Members []Choice (ID and Name, for MemberFilter); Opening Opening; Concerns []Concern
type Opening struct { Case Case; BudgetID, Budget string; Basis IncomeKind; Count, Months int; Amount, Left, Of kernel.Total }
type Concern struct { Kind ConcernKind; BudgetID, Budget string; Count, DaysLeft, Hundredths int; Amount money.Money; Day time.Time; Missing []string }
// Line: Stamp kernel.Stamp; Standing Standing; By money.Money (over, short or to go; never negative); Elapsed (percent of the days gone, 0 for none), Day, Days, DaysLeft int; OwnerName string
// Bill: Due time.Time. Pool: Everyday []Untracked. Why: Form Form; Earlier []PastPeriod; Goal *Choice; OpenTasks int; CanRelease bool; Counts []string
CoverOffer(CoverAsk) CoverOffer // ask: Day, MemberID, To map[string]money.Money (nil: all overspent), FromIDs []string (nil: the kernel picks), FromNext bool
type CoverOffer struct { Sources []Source; Moves []Move; Total, Short kernel.Total } // Source: ID, Name, Chosen, Free, Kept, Gives, After. Moves go to Cover
Proposal(PlanAsk) Proposal // ask: Day, MemberID, Start, Kept map[string]money.Money, IncludeIDs []string, Max *money.Money
type Proposal struct { Rows []ProposalRow; Total, Income, Kept kernel.Total; Unassigned *money.Money; Plan Plan } // Plan goes to SavePlan, stamps included
Choices() Choices; Usual(UsualAsk) *money.Money // what the form offers; the usual amount for categories, tags and a period
AdjustPreview(Adjustment) AdjustPreview; Closing(day time.Time, memberID string) Closing; Classes() []CategoryClass
Rules() Rules; SetIncome(Income) kernel.Receipt; SetPoolLeftover(on bool) kernel.Receipt
// Pool: Standing Standing; By money.Money; Percent, Elapsed, Day, Days int, as in Line, for its first row
// Month: By money.Money, by how much a month went over, for "$38 over" in the year
// Untracked: OnlyFor []string, who has a budget of their own for the category when somebody else spent the money
```

- `Case` has one value per key in section 2, `ConcernKind` one per `alert` message. `Standing` is one of over, short for bills, heading over, near, fine, all used, for bills, saving, reached, ended, fell short, planned, unknown. `Page.Budgets` is sorted by group, then worst first (the largest amount that is missing) or by name.
- `Opening.Left` counts a budget that runs past the view with its share of the days. `Concern.Hundredths` is the change that fits the income received, rounded down. `Add` with an empty `Name` takes the main category's.

**Widgets**: `PeriodPicker` cannot be one line with the month in words (GoWebFrameWidgets#198); `design.Period` stands in. `MatrixTable` cells have no tone and no second line (GoWebFrameWidgets#199); the words "$38 over" do until v0.17.0 is in use. It also has no place for totals and sorts by text (GoWebFrameWidgets#219): sorting is off, and the sum of the year is left out until then. Its cells do not stand under their month when a budget has a long name (GoWebFrameWidgets#231). It clips vertically at `--fw-size-panel-tall`, uses wide 9.375rem columns, draws a circled cross for danger, keeps danger detail text grey, and does not scroll the current period into sight (GoWebFrameWidgets#327); `design.FullMatrix` wraps it until those options exist.

**Other pages**: `/transactions` has to read `budget` (its categories and tags) with `from` and `to`, and `category=none`; `/assistant` has to read `about=budget:<id>`. `/recurring` has to name each item's budget and the bills that have none.

## 10. Built so far

Everything in section 4 is built.

What differs, and why:

- **The answer** of a running month is about all budgets together (`Page.Whole`): "You have **$428** left to spend until Mar 31.", then what that is a day after the bills still to come, and whether it lasts at the pace so far. What went over stands below it, with "Move money". Without `Whole` the sentences of section 2 stay.
- **The list** is the picture of the page. Its first bar is all budgets together and stays apart, then comes a clickable bar for each spending budget with its category glyph (`Line.Icon`): the limit and the day of its period are marked, and what goes over runs past the limit. Under the name stands what was spent of the limit, and each note on its own short line ("$450.00, less $244.80 over in November", year only when not this year). Amounts in one row use `FullAmount`. Money pours over when it moves. Budgets that save up and those without figures stay rows below it.
- **No budget counts this** shows the five largest rows and "Show {count} more" (total in head stays that of all). A row says why: a budget that counts only its owner's spending, one that starts later or saves up, or a goal that paid. Its button settles it: "Count everyone’s spending" changes that budget at once, "Open the budget" leads to one that starts later, and "Make a budget" is for the rest.
- **Income that is not planned yet** is said with the answer for every method, with "Decide what gets it" under it. "Your plan" is a list like its neighbour, so that their heads and rows line up; on wide windows it sits beside "No budget counts this" (`design.BesideAsideFirst`: list as main, plan aside), and on phones before the list. Without either one the other takes the full width.
- **Since when a budget carries money over** stands in its details instead of its form. "Forget what was carried in" in "More" starts it afresh from the period in view. Any other first period is left out until somebody misses it.
- **The one amount** counts for the month in view only, or from that month on. Under the figure stands what is usual when a month has its own.
- **Count it in a budget that exists** is the first choice of the form that "Make a budget" opens. The fields of a new budget then go, and a sentence says what changes. The amount stays as it is: raising it is a step of its own in "Edit".
- **A new category** is typed into "What is it for?" instead of being an option of its own. The usual amount is a sentence under the form, and is filled in when the form opens from "Make a budget".
- **Move money** is a normal form. Sentences say what each budget gives and keeps, and exactly those are saved.
- **Plan a month**: an amount that is typed is kept, so there is no box to tick. Lowering the total happens as soon as "Give out at most" is filled in, without "Fit the rest". "Also give a budget to" chooses the categories without one.
- **Finish a month** is one short list instead of steps: what is decided leaves it. Its last part leads to the plan of the next month.
- **How you budget**: the method and the leftover save at once. The income has a button, because its fields only make sense together.
- **A whole year** is the other half of a switch beside the month, not an entry of the menu.
- **Panels follow one strategy**: title, one sentence in `design.RecordAnswer` size saying where things stand, cleanly divided sections, and Cancel + main button pinned at the bottom for forms (`StickyActions`). `ListInput` takes the full width with a prompt, drops "Select visible", and shows "Clear all" only while something is chosen.
  - **Plan a month** uses `RecordAnswer`, `Budget | Amount` column heads, compact "$630 in Nov, now $400" lines, and a sticky footer repeating the total beside Cancel and Save.
  - **Finish a month** states how many things are left to decide, shows "Overspent" with its total (`Closing.OverTotal`) and "Move all" when more than one budget is over, and lays out name, overage, and "Move money" on one line in wide drawers. What is left over is the sum that Budgets shows, with what is over already taken off, and exactly that counts as income of the next month (`Closing.Left`, `Stays`, `Goes`; see "What a month hands on to the next one" in [DECISIONS.md](../DECISIONS.md)).
  - **Saving each month** opens with "You put aside ... a month." and unassigned income, keeps "Share ... equally" with that sentence, uses `MoneyField` rows (`Account | A month`) with currency signs beside each box, and ends with flush-left `Accounts` and `Goals` text links.
  - **Move money** names the budget in the title ("Move money to Groceries"), opens with what is missing, shows gives/left (or free/kept for bills) inline beside each checkbox with unfree budgets disabled, explains the tiny minimum left in each budget when depleted, summarizes covered or missing in one line, and labels the button with the exact amount it will move ("Move $452.08").
  - **Sort categories** opens with what sorting is for and lists categories without a panel card in tree order (`CategoryClass.ParentID`, `Icon`), indented under parents with category glyphs and inline selects.
  - **How you budget** states the current method at the top, splits each method option into name + description, and separates the auto-saving method section from the button-saved income form.
  - **Add / Edit** places the usual spending hint and "Use ..." directly below Amount, groups "More choices" by what it counts, whose, carrying over, target, and more options, shows fields only when relevant, and adds help text for carry limit, targets, and formula name.
  - **One budget** labels carry-over directly ("Overspent in November"), shows the earlier-period average (`Why.EarlierAverage`) in the "Earlier periods" heading, and keeps "More" left-aligned on phones instead of centered full-width.
  - **Change all amounts** opens with what budgets come to now (or monthly planned total when periods differ) and updates live while typing.

## What each method changes

- **Plan everything** opens with the income that still has no job. The links under it plan the month and lead to Allocate. In "Plan a month", "Give the rest to" gives one budget what the other amounts leave (`PlanAsk.RestID`), so that the plan comes to all the income. That row shows its amount to read, not to type.
- **Envelope**: what is left, or missing, stays in every envelope for the next period, in the list, the sentences, "Move money" and every other page. Choosing the method starts the envelopes with the money of the current period; a budget that carried over before keeps what is in it. The form does not ask whether to carry over. An envelope cannot borrow from its next period.
- **One amount** shows no budgets, so it does not offer to add one, to plan or finish a month, to change all amounts, to see the year or to add leftovers to the income, and has no concerns about them. Without an amount the answer has the link to set it.
