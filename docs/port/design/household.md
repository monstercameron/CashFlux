# Household

Baseline: [pages/household.md](../pages/household.md). Issues: #413 (page), #414 (phone). Shared parts: [KIT.md](../KIT.md). Kernel area `household`, not moved yet (#411).

## 1. Question and kind

**Who owes whom?** Asked every week, often on a phone with the bill still on the table. The second question, **who is here and what does each have?**, comes a few times a year. Kind: **settings**, but with two parts an index is too much, so there are two tabs: **People** and **Shared costs**.

Weekly: split a cost, mark a payment as paid. One press away from either tab. Yearly: add or remove a person, change a role, set a PIN. They are in a person's drawer or in "More".

**Out of "Set up"?** Yes. In the rail, Household should be the last entry of "Every day": the page answers a question people have every week, and who is in the household is a detail behind it. The bottom bar stays as it is.

**In whose currency?** A cost is settled in the currency it was paid in. Nothing is converted, so a missing or changed rate can neither hide a debt nor bring back a settled one (#611).

## 2. The answer

From `Page.Opening`, the same on both tabs. Always with names, never "you": several people use one device. Amounts are `design.AmountText`, with cents, because somebody is about to pay them.

| Case | Sentences |
|---|---|
| One payment settles it | Marcus owes Priya **$32**. That is for 3 shared costs since May 4. |
| Several | **3 payments** would make everyone even. The largest: Sam pays Priya **$120.50**. That is for 23 shared costs since Jan 5. |
| Even | Nobody owes anybody. The last cost was split on Jun 7. |
| Nothing split yet | Nobody owes anybody. No cost has been split yet. |
| One person | Only Marcus is here so far. Add the people you share money with to split costs. |
| Nobody | No answer. The empty view speaks (section 5). |

What the payments are for: the costs since everyone was last even, in each currency. It is left out when there is none, only a payment too many. On the people the quiet link "Settle up" leads to the payments (`?view=split`), for those who may edit.

**The showpiece** is this month so far, on the people: `design.BandsPicture` with what each person got above zero, what each spent below it, and what that leaves as the line, from `Page.Course`. It stands beside the list from 1024 px on and below it in narrower windows. A month in which nothing came in or went out has none.

"Largest" compares amounts of different currencies when it can; without a rate it is the first of the list. **Attention**: none. A debt between people who live together is not an alarm, and it is in ink.

## 3. Wireframes

360 px: the shared costs, splitting one, a person.

```
┌────────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐
│ CashFlux                    🔔 │ │ Split a cost           Close │ │ Priya                  Close │
│ Household           ⋯  [Split] │ │ Amount                       │ │                              │
│                                │ │ [ $110.00                  ] │ │ Priya has $61,200 and is     │
│ 2 payments would make everyone │ │ Paid by                      │ │ owed $92.                    │
│ even. The largest: Sam pays    │ │ (•) Marcus ( ) Priya ( ) Sam │ │ [Edit]  Transactions       ⋯ │
│ Priya $60.                     │ │ Shared by                    │ │                              │
│                                │ │ [x] Marcus [x] Priya [x] Sam │ │ Shared costs                 │
│  People   [Shared costs]       │ │ How                          │ │ Marcus pays Priya     $32.00 │
│ ┌ To settle ─────────────────┐ │ │ (•) Equally  ( ) By parts    │ │              [Mark as paid]  │
│ │ Sam pays Priya      $60.00 │ │ │                              │ │ Sam pays Priya        $60.00 │
│ │ Mark as paid  Other amount │ │ │ Marcus                $36.67 │ │              [Mark as paid]  │
│ │ Marcus pays Priya   $32.00 │ │ │ Priya                 $36.67 │ │ Money                        │
│ │ Mark as paid  Other amount │ │ │ Sam                   $36.66 │ │ Spent this month   $1,240.10 │
│ └────────────────────────────┘ │ │                              │ │ Spent last month   $1,902.55 │
│ ▸ How this adds up             │ │ ▸ What for, day              │ │ Came in this month $3,100.00 │
│ ┌ Costs and payments ────────┐ │ │                              │ │ Came in last month $3,100.00 │
│ │ June 2026                  │ │ │ [Split cost]          Cancel │ │ Theirs                       │
│ │ Groceries           $64.00 │ │ └──────────────────────────────┘ │ 3 accounts                 › │
│ │ Priya paid, Jun 7          │ │                                  │ 2 budgets                  › │
│ │ May 2026                   │ │                                  │ What Priya can do            │
│ │ Priya paid Marcus   $55.00 │ │                                  │ Change everything but the    │
│ │ May 26                     │ │                                  │ people. A PIN is set.        │
│ └────────────────────────────┘ │                                  └──────────────────────────────┘
```

From 56.25 rem. Shared costs: the history at the left, "To settle" and "How this adds up" at the right. In the markup "To settle" comes first, as on the phone. People stay one column.

```
│ Household                                                             ⋯   [Split a cost]   │
│ 2 payments would make everyone even. The largest: Sam pays Priya $60.                       │
│  [People]   Shared costs                                                                    │
│ ┌ Who has what ──────────────────────────────── $182,400.00 ────────────── Add person ──┐    │
│ │ Net worth today. It counts what the Net worth page counts.                            │    │
│ │ Marcus     Owner   New entries go to Marcus                               $43,950.00  │    │
│ │            Spent $2,010.40 and got $4,250.00 this month                               │    │
│ │ (Priya and Sam)                                                                       │    │
│ │ Shared     Accounts that belong to everyone                               $77,250.00  │    │
│ │ Without a person                                                                      │    │
│ │ 6 payments this month   Nobody is set, so they count for no one above   Choose  $212  │    │
│ └───────────────────────────────────────────────────────────────────────────────────────┘    │
```

## 4. Parts

`Page(area household.API) router.PageFunc`. One `design.Read` on `area.Page`. One `design.Drawer`; its `Key` is `open`, `edit`, `pay`, `pin` or `remove` with its value. Never a second drawer.

| Part | Component | Data | Action |
|---|---|---|---|
| Head | `design.Page`; `Main` "Split a cost", on narrow screens an icon with that name; `MainWhen` `CanSplit`; `MoreFn`: "Download as CSV", when there are costs | `Page.CanEdit`, `CanManage`, `CanSplit` | `?view=split&open=new`; `area.Export`, then `device.SaveFile` of Werks, "shared-costs.csv" |
| Tabs | `widgets.Tabs`, `Label` "Part of the page", `Value` tied to `view` | | `view=split`, or none |
| **People** | `design.Rows` with `Groups`: "Who has what", `Total` the household's net worth, `Note`, `More` "Add person" (`CanManage`) → `?open=new`, a row of its own at the end. A person: `Title`, `Href` `?open=<id>`, `Facts` role, only when somebody may do less than an owner, and "New entries go to {name}", `Note` the month in one sentence, `Total` net worth. Last row "Shared", without a link. Second group "Without a person", only when `Unassigned` is not nil | `Page.People`, `Page.Shared`, `Page.Worth`, `Page.Unassigned` | "Choose" links to `/transactions?member=none&from=&to=` |
| **To settle** | `design.Rows`, one row for a payment. With one person or none of them, the empty text of section 5 | `Page.Payments`, already the fewest | "Mark as paid": `area.Pay` at once, with Undo. "Other amount": `?pay=<id>` |
| How this adds up | `widgets.Panel`, `Collapsible`, closed. `design.Rows` `Plain`, a row for each person and currency: `Facts` "Paid $64", "Own part $87", "Gave $55", "Got $0", those of zero left out; `Reading` "is owed $32", "owes $32" or "even" | `Page.Balances` | |
| Costs and payments | `design.Rows`, a group for each month, newest first. A cost: what for (else "Shared cost"), `Detail` "Marcus paid, Jun 7", `Total` the cost. A payment: "Priya paid Marcus". 20, then "Show 20 more" | `Page.History`, `Page.Older` | `?open=<id>`; more: `View.History` + 20 |

**Drawers**

| Address | Contents | Data | Action |
|---|---|---|---|
| `open=<person>` | `design.Record`. Answer: net worth and what they owe or are owed. Sections: Shared costs (their payments, as in "To settle"), Money (`widgets.Descriptions` `Inline`), Theirs (`design.Rows` `Plain`, each with its number, linking to `/accounts`, `/budgets`, `/goals`, `/todo` with `member=<id>`), What they can do, their own fields | `area.Open(id)`, `.Person` | Main "Edit" (`CanManage`); "Transactions" `/transactions?member=<id>`; More: "Use for new entries", "Set a PIN" or "Change PIN", "Remove from household" |
| `open=<cost>` | `design.Record`. "Marcus paid $110 for Dinner with friends on May 24." Section "Everyone's part": `design.Rows` `Plain`, which adds up to the cost | `.Cost` | Main "Edit" `?edit=<id>`; "Remove" at once, Undo |
| `open=<payment>` | "Priya gave Marcus $55 on May 26." | `.Payment` | "Remove" at once, Undo |
| `view=split&open=new`, `edit=<cost>` | `design.Editor`. Amount (`AmountInput`, required), Paid by (`ChoiceInput`), Shared by (`ListInput`, everyone ticked), How (`ChoiceInput`: Equally, By parts), then for By parts a `NumberInput` "Parts for Priya" for each person ticked (`Hidden` otherwise, 1 at first). Below, the live result: a field with `Render` and without `Binding`, one line for each person, `aria-live` polite. `Fold` "What for, day": What for, Day (today), Currency (only with more than one) | `CostForm`; `Parts(draft)`, asked again 300 ms after the last change | `Split`, `EditCost`. `SaveLabel` "Split cost" or "Save changes" |
| `pay=<payment>` | `design.Editor`: Amount (what is owed), Day (today). More than what is owed is refused at the field | `Page.Payments` | `Pay`. "Save payment" |
| `open=new`, `edit=<person>` | `design.Editor`: Name (required), What they can do (`ChoiceInput` with `Description`: Owner, Can edit, Can look). `Fold` "More choices": account for new entries (`PickInput`, "Same as everyone"), how dates are written (`ChoiceInput`, "Same as everyone"), `CustomInputs` | `PersonForm(id)` | `AddPerson`, `EditPerson`. "Add person", "Save changes" |
| `pin=<person>` | `design.Editor`: New PIN (`FieldPassword`, autocomplete off), help "At least 4 characters, not a row like 1234." Changing one asks for the present PIN first, unless the person acting is an owner | `.Person.HasPIN`, `AsksPIN` | `SetPIN`, `Remove` is `ClearPIN` |
| `remove=<person>` | What is theirs, by name: accounts ("60% of Joint savings"), budgets, goals; the number of transactions and to-dos. Then `kit.RadioGroup` "Who gets them?": Everyone (shared), or a person. Nothing theirs: only a sentence | `Leaving(id)` | `RemovePerson`, "Remove Sam", at once with Undo, then the page. Blocked: see section 5 |

**At the table** (#414): Split, type 110, Split cost. Everyone is ticked, and "Paid by" is the person using the app, else the one used for new entries. Three presses and an amount.

## 5. States

- **Loading**: `design.Load`, `Lines` 6. Drawers wait for their data. While the parts are worked out again the old ones stay.
- **Nobody**: `widgets.EmptyState` "Who shares this money?" with "Add person"; no tabs, no main button. **One person**: no main button; the tab Shared costs says "Add somebody to share costs with", "Add person".
- **Nothing split**: To settle is left out; the history shows "Split a cost and everyone sees who owes whom." with "Split a cost". **Even**: To settle says "Nobody owes anybody."
- **View-only**: the line in the head; no buttons, no entries but "Download as CSV". Everything can be opened. **Can edit but not manage people**: splits costs and marks payments; "Edit", "Add person", "Remove from household" and PINs of others are absent, and "What they can do" ends with "Only an owner can change this."
- **Partial**: a net worth, spending or income without a rate is a `design.Total` that names the currency; the group's total too. Costs and payments never need a rate.
- **Failed**: each tab and drawer on its own, "Try again". A cost whose parts cannot be read is named by its what for and day, and nothing is added up without it.
- **Refused**: the last owner cannot be removed or given less: "Priya is the only owner. Make somebody else an owner first." Nobody can go with an open balance: the drawer lists the payments with "Mark as paid" and says "Settle up first. The open payments of Sam would have nobody to pay them." No remove button in either case. Parts that are all 0: at the first of them.
- **Conflict**: the forms keep what was typed, "Use mine" and "Use theirs". A payment that somebody else already marked: nothing is booked twice, "This was already paid." **Gone**: `design.Gone`, also for `pay=` when the debt has changed. **Somebody who left**: old costs keep the name, "Sam (left)", without a link.

## 6. What moved, merged or went away

| Before | Now |
|---|---|
| Headline: people, currency, period, five figures, two sentences | The answer says who owes whom. Net worth is the total of "Who has what"; the number of people can be seen. Total spending and income are on Reports |
| "Holds the largest share", "did most of the spending" | **Dropped**: wrong in several cases (#613), and a race nobody asked for |
| Tab By person, `/members` with the same three lists | **Merged** into the rows of People and the person's drawer |
| Bars and "share of household worth" | **Dropped**: 100% stood for the largest person. The amounts add up in the list |
| Income divided equally | **Dropped**, a made-up figure. "Came in" is what came in for that person |
| The period of the top bar | This month and the last. Other periods are on Reports and Transactions |
| "Group (shared)" for two things | "Shared" is accounts of everyone; spending nobody is set for is its own line with a way to settle it |
| "How roles & ownership work" | Each choice of role says what it allows, where it is chosen. Ownership is explained at the owner field of accounts, and in Help. "Roles are labels, no permissions" is **dropped**: the PIN form says what a PIN does and does not do |
| "What changes when a member leaves?" | The first half of `remove=`. Closing changes nothing |
| Colour of a person | **Dropped** from the form, kept in the data. It coloured an initial; `widgets.Avatar` picks its own |
| Weight; Select all, Clear | "Parts": two for a couple, one for a friend. The two buttons are **dropped**: everyone is ticked at first |
| Diagram of who owes whom; CSV of one unsaved split | The diagram is **dropped**, it repeated the list (#414 asks for sentences). "Download as CSV" of all costs and payments, with day, what for, from, to, amount, currency |
| Default member; Record a payment, whole amount only; menu entry "Split a bill" | "New entries go to {name}"; "Mark as paid" or "Other amount"; the main button here |

**New**: the list of costs and payments, changing and removing them, a day, other currencies, "How this adds up", Undo for everything but PINs.

## 7. Addresses and keys

`/household` (`/members` leads here) and `/household?view=split` (`/split` leads here). At most one of `open=<person, cost or payment>`, `open=new` (a person; with `view=split` a cost), `edit=<id>`, `pay=<payment>`, `pin=<person>`, `remove=<person>`. Another page may fill in a cost: `view=split&open=new&amount=110.00&currency=USD&title=Dinner&day=2026-12-22`. Changing the tab replaces the entry in the history, opening adds one.

`n` splits a cost. Escape and Back close a drawer, and ask first when something was typed. Focus: forms start in the first field, for a cost the amount with the number keypad; other drawers at their title. After "Mark as paid" the row goes and focus moves to the next row, else to the heading. The new answer is announced.

## 8. Copy

Keys start with `web.household.`; plural forms are one / other. Codes of the kernel (`household.problem.*`) are worded in `internal/i18n` with the texts of section 5.

| About | Key and text |
|---|---|
| page | `title` Household<br>`split` Split a cost<br>`add` Add person<br>`csv` Download as CSV<br>`tabs` Part of the page<br>`tab.people` People<br>`tab.split` Shared costs<br>`empty.title` Who shares this money?<br>`empty.text` Add the people of your household. Then you can split costs and see what each of you has. |
| answer | `answer.one` {from} owes {to} {amount}.<br>`answer.many` {count} payment would make everyone even. / {count} payments would make everyone even.<br>`answer.largest` The largest: {from} pays {to} {amount}.<br>`answer.since` That is for one shared cost, {day}. / That is for {count} shared costs since {day}.<br>`answer.for` That is for {count} shared cost. / That is for {count} shared costs.<br>`settleUp` Settle up<br>`answer.even` Nobody owes anybody.<br>`answer.last` The last cost was split on {day}.<br>`answer.none` No cost has been split yet.<br>`answer.alone` Only {name} is here so far. Add the people you share money with to split costs. |
| people | `people` Who has what<br>`people.note` Net worth today. It counts what the Net worth page counts.<br>`role.owner` Owner<br>`role.editor` Can edit<br>`role.viewer` Can look<br>`default` New entries go to {name}<br>`month` Spent {spent} and got {income} this month<br>`month.spent` Spent {spent} this month<br>`month.income` Got {income} this month<br>`shared` Shared<br>`shared.note` Accounts that belong to everyone<br>`nobody` Without a person<br>`nobody.count` {count} payment this month / {count} payments this month<br>`nobody.note` Nobody is set, so they count for no one above<br>`nobody.choose` Choose |
| to settle | `settle` To settle<br>`pays` {from} pays {to}<br>`paid` Mark as paid<br>`paid.done` Payment recorded<br>`paid.already` This was already paid.<br>`other` Other amount<br>`alone.title` Add somebody to share costs with<br>`alone.text` Costs are split between the people of the household. |
| adds up | `adds` How this adds up<br>`adds.paid` Paid {amount}<br>`adds.part` Own part {amount}<br>`adds.gave` Gave {amount}<br>`adds.got` Got {amount}<br>`adds.owes` owes {amount}<br>`adds.owed` is owed {amount}<br>`adds.even` even |
| history | `history` Costs and payments<br>`history.empty` Split a cost and everyone sees who owes whom.<br>`cost` Shared cost<br>`cost.by` {name} paid, {day}<br>`payment` {from} paid {to}<br>`more` Show {count} more<br>`left` {name} (left) |
| a cost | `cost.says` {name} paid {amount} for {what} on {day}.<br>`cost.saysPlain` {name} paid {amount} on {day}.<br>`parts` Everyone's part<br>`edit` Edit<br>`remove` Remove<br>`cost.removed` Cost removed<br>`payment.says` {from} gave {to} {amount} on {day}.<br>`payment.removed` Payment removed |
| cost form | `form.amount` Amount<br>`form.amount.help` Only for who owes whom. Your accounts and budgets do not change.<br>`form.payer` Paid by<br>`form.shared` Shared by<br>`form.how` How<br>`form.equal` Equally<br>`form.byParts` By parts<br>`form.partsOf` Parts for {name}<br>`form.result` What each one bears<br>`form.fold` What for, day<br>`form.what` What for<br>`form.day` Day<br>`form.currency` Currency<br>`form.split` Split cost<br>`form.done` Cost split<br>`form.save` Save changes<br>`form.saved` Changes saved<br>`edit.cost` Edit cost |
| payment form | `pay.title` {from} pays {to}<br>`pay.amount` Amount<br>`pay.day` Day<br>`pay.save` Save payment |
| one person | `person.has` {name} has {worth}.<br>`person.owes` {name} has {worth} and owes {amount}.<br>`person.owed` {name} has {worth} and is owed {amount}.<br>`person.several` {name} has {worth}. What is still to settle is below.<br>`money` Money<br>`money.spent` Spent this month<br>`money.spentLast` Spent last month<br>`money.income` Came in this month<br>`money.incomeLast` Came in last month<br>`money.spentPart` Spent last month, from {day}<br>`money.incomePart` Came in last month, from {day}<br>`theirs` Theirs<br>`theirs.accounts` {count} account / {count} accounts<br>`theirs.budgets` {count} budget / {count} budgets<br>`theirs.goals` {count} goal / {count} goals<br>`theirs.todos` {count} open to-do / {count} open to-dos<br>`transactions` Transactions<br>`makeDefault` Use for new entries<br>`makeDefault.done` New entries go to {name}<br>`can` What {name} can do<br>`can.owner` Change everything, also who is in the household.<br>`can.editor` Change everything but the people.<br>`can.viewer` See everything, change nothing but their own settings.<br>`can.limits` This prevents mistakes. It does not hide anything.<br>`can.pin` A PIN is set. It counts on this device only and does not protect the data; Settings has the lock for the app.<br>`can.onlyOwner` Only an owner can change this. |
| person form | `person.add` Add person<br>`person.added` {name} added<br>`person.edit` Edit {name}<br>`person.name` Name<br>`person.role` What they can do<br>`person.fold` More choices<br>`person.account` Account for new entries<br>`person.dates` How dates are written<br>`person.same` Same as everyone |
| PIN | `pin.set` Set a PIN<br>`pin.change` Change PIN<br>`pin.old` Present PIN<br>`pin.new` New PIN<br>`pin.help` At least 4 characters, not a row like 1234.<br>`pin.about` Asked for before somebody uses the app as {name} on this device. It does not protect the data; Settings has the lock for the app.<br>`pin.saved` PIN set<br>`pin.clear` Remove PIN<br>`pin.cleared` PIN removed |
| removing | `leave` Remove from household<br>`leave.title` Remove {name}<br>`leave.has` This belongs to {name}:<br>`leave.part` {percent}% of {account}<br>`leave.transactions` {count} transaction / {count} transactions<br>`leave.who` Who gets it?<br>`leave.shared` Everyone, as shared<br>`leave.nothing` Nothing belongs to {name}. Costs they shared stay in the list.<br>`leave.do` Remove {name}<br>`leave.done` {name} removed<br>`leave.settle` Settle up first. The open payments of {name} would have nobody to pay them.<br>`leave.owner` {name} is the only owner. Make somebody else an owner first. |

## 9. Missing

**`internal/kernel/household`.** Everything; the area has not been moved. Net worth, spending and income must be the figures of Net worth, Budgets and Reports, from the same pure packages (#613). `Total` is `kernel.Total`.

```go
Page(ctx context.Context, view View) (Page, error)               // View{History int}: how many entries; 0 is 20
Open(ctx context.Context, id string) (Details, error)            // exactly one of Person *PersonDetails, Cost *Cost, Payment *Payment; ErrNotFound otherwise
CostForm(ctx context.Context, id string) (CostForm, error)       // "" is a new one; Edit CostEdit, People []Choice, Currencies []string
Parts(ctx context.Context, draft CostDraft) ([]Part, error)      // what Split would book: Part{PersonID, Name string; Amount money.Money}; they add up
PersonForm(ctx context.Context, id string) (PersonForm, error)   // Edit PersonEdit, Accounts []Choice, DateStyles []string, Fields of the household
Leaving(ctx context.Context, personID string) (Leaving, error)   // Accounts []Holding{Name; Percent int}, Budgets, Goals []string, Transactions, Todos int, Heirs []Choice, Open []Debt, LastOwner bool
Export(ctx context.Context) ([]byte, error)                      // CSV of all costs and payments
Split(ctx context.Context, draft CostDraft) (kernel.Receipt, error); EditCost(ctx context.Context, edit CostEdit) (kernel.Receipt, error)
Pay(ctx context.Context, payment PaymentDraft) (kernel.Receipt, error)  // PaymentDraft{DebtID string; Amount *money.Money; Day time.Time}; nil and zero: all of it, today
RemoveEntry(ctx context.Context, id string) (kernel.Receipt, error)     // a cost or a payment
AddPerson(ctx context.Context, draft PersonDraft) (kernel.Receipt, error); EditPerson(ctx context.Context, edit PersonEdit) (kernel.Receipt, error)
RemovePerson(ctx context.Context, personID, heirID string) (kernel.Receipt, error) // "" is shared; one commit, every reference (#612)
UseForNew(ctx context.Context, personID string) (kernel.Receipt, error) // a CostEdit and PersonEdit are the draft and its Stamp
SetPIN(ctx context.Context, personID, present, pin string) error; ClearPIN(ctx context.Context, personID, present string) error // no Undo
type Page struct { Today time.Time; CanEdit, CanManage, CanSplit bool; Opening Opening
	People []Person; Shared, Worth kernel.Total; Unassigned *Unassigned // Count int, Amount kernel.Total, From, To time.Time
	Payments []Debt; Balances []Balance; History []Month; Older int }  // Month{First time.Time; Entries []Entry}
type Opening struct { Case Case; Count int; Largest Debt; Name string; LastSplit time.Time } // One, Several, Even, NoCosts, Alone, Nobody
type Person struct { ID, Name string; Role Role; Default bool; Worth, Spent, Income kernel.Total } // magnitudes for Spent and Income
type PersonDetails struct { Person; Stamp kernel.Stamp; Debts []Debt; SpentLast, IncomeLast kernel.Total; Accounts, Budgets, Goals, Todos int; Fields []Field; HasPIN, AsksPIN, LastOwner bool }
type Debt struct { ID, FromID, From, ToID, To string; Amount money.Money }
type Balance struct { PersonID, Name string; Left bool; Paid, Part, Gave, Got, Net money.Money } // one for each person and currency; Net = Paid − Part + Gave − Got
type CostDraft struct { ID, What, PayerID string; Day time.Time; Amount *money.Money; Currency string; SharedBy []string; ByParts bool; Parts map[string]*int }
```

- `Debt.ID` follows from who, whom, currency, and the entries the debt rests on. Two devices that mark it as paid book it once, and an old `?pay=` finds nothing.
- The kernel needs who is acting, for "Paid by", and a port for PINs, which are outside the dataset. Lean: parts add up to the cost; the net amounts of a currency add up to zero; the payments bring each to zero and are fewer than the people. Leftover cents as in the baseline.

**Shared parts and the shell**
- `EditorOpts.Final bool` and a message after a command without a changed record: a PIN has neither Undo nor a receipt.
- The shell: Household as the last entry of "Every day"; and "Who is using CashFlux?" with the PIN question, which today is in the top bar and belongs to no page.

**Other pages**: Transactions reads `member=none` (Budgets uses `category=none` the same way), Goals reads `member`. A transaction could offer "Split this" with the address of section 7. **Settings** links here for people and owns the app lock.

## 10. What building changed

- The interface is `internal/kernel/household/api.go`. Where it differs from section 9, it wins. It also has `Using` and `Use` for the shell's "Who is using CashFlux?".
- **To settle** is left out when nobody owes anything: the answer says so already. On wide screens it stands on the left and the history on the right, in the order in which they are read.
- Under the net worth list, spending that nobody is set for is a sentence, "Spent $212.65 this month", and not an amount in the column that adds up to the total.
- "Show older ones" in place of "Show 20 more", because the last press may bring fewer. Days are written without "on": "today" and "Jun 3" both fit.
- A cost of the earlier app that was split unevenly has a third way in its form, "As it was saved". It stays as it is until somebody chooses another one.
- A cost that cannot be read has a state of its own: the answer says that nobody can tell who owes whom, and the cost can be removed.
- What a role allows stands under the question and follows the choice, because the options of a form show no text of their own (GoWebFrameWidgets #227).
- `title` in the address, not `for`, as on the other pages. An empty day is today.
