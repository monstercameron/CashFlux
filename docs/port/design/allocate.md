# Allocate

Baseline: [pages/allocate.md](../pages/allocate.md). Issues: #341 (page), #342 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind

**I have $500 more than I need. Where should it go?** A **plan**. On an ordinary day a person types an amount, reads one sentence, checks the list and shares it out. On a bad day the money does not reach and they want to know what comes first. Once a year they change how it is shared.

**Not merged with Goals, but the same money is never offered twice.** #341 asks whether this page and the payday split belong together. [Goals](goals.md) gives each goal its part of the month, with "Set aside". This page is about what is free after that: more for a goal, a debt, or savings. Both take the month's part and what is free from the same functions, so what one sets aside the other no longer offers (#570). While goals still need their part, this page says so and leads there.

**It does what it says.** Money for a goal is set aside at once, in the account it is in. Money for a debt or another account has to be transferred by a person: the page keeps a list of those transfers until they are entered. That is also why there is a step to check before sharing out.

## 2. The answer

From `Plan.Opening`. Keys start with `web.allocate.answer.` and are not repeated in section 8. Bold is `design.Figure`, Plain.

| Case | Key | Sentence |
|---|---|---|
| No amount yet; first comes a debt | `next.debt` | Your next money does most on Sapphire Card, which costs you **22%** a year. |
| … an account | `next.save` | Your next money does most in Rainy Day, where it earns **4%** a year. |
| … a goal, with or without a day | `next.goal`, `next.goalOpen` | Your next money does most for Trip, which needs **$900** more by Jun 30. / …, which needs **$900** more. |
| One place gets all | `one.debt`, `one.save`, `one.goal` | Put all **$500** towards Sapphire Card. / Put all **$500** into Rainy Day. / Set all **$500** aside for Trip. |
| The best place is where it is | `one.stay` | Leave the **$500** in Rainy Day, where it earns 4% a year. |
| Two places | `two` | Sapphire Card comes first with **$310** of $500, then Trip with $190. |
| Three or more | `many` | Sapphire Card comes first with **$310** of $500. {count} more places share the rest. |
| Something is left, second sentence | `rest` | $120 stays where it is. |
| Nothing can take it | `none` | Nothing needs the **$500** right now. Leave it where it is. |
| A rate is missing, second sentence | `partial` | That leaves out places in CHF, which have no exchange rate. |
| No account, debt or goal | none | The empty view speaks (section 5). |

With a member chosen the `next` cases end in `.member`: "Sam's next money does most on …". Quiet link under the answer: "Ask the assistant" → `/assistant?about=allocate`.

**Attention**, `Plan.Concern`, one at most: the first that applies. All amber.

| Kind | Text | Action |
|---|---|---|
| `Short`: nothing can be shared out | Everyday Checking has $380 free, $120 less than that. | "Use $380" fills in the amount |
| `Goals` | Your goals still need $350 this month. | "Set aside" → `/goals?open=aside` |
| `Spoken`: more than Home says you can spend | Bills and goals need $140 of this by Dec 31. | "Use $360" |
| `Keep` | You want to keep $500 in cash. This would leave $410. | "Use $410" |

## 3. Wireframes

360 px: the page, `?open=share`, `?open=<place>`.

```
┌────────────────────────────────┐ ┌──────────────────────────────┐ ┌──────────────────────────────┐
│ Allocate              More ▾   │ │ Share out $500               │ │ Sapphire Card                │
│                     Everyone ▾ │ │ Change an amount and the     │ │ It costs you 22% a year, more│
│ Sapphire Card comes first with │ │ others follow.               │ │ than any other place earns.  │
│ $310 of $500, then Trip with   │ │                              │ │ Leave it out   Open the debt │
│ $190.   Ask the assistant      │ │ Sapphire Card     [ 310.00 ] │ │                              │
│ ┌────────────────────────────┐ │ │ You transfer it from         │ │ What decides: 86 of 100      │
│ │ How much?                  │ │ │ Everyday Checking            │ │ Clears a debt     100 of 100 │
│ │ [ $500.00                ] │ │ │ Trip              [ 190.00 ] │ │ ██████████                   │
│ │ Use what is free, $1,412   │ │ │ Set aside in Everyday        │ │ Counts 4 times               │
│ │ Where is it now?           │ │ │ Checking                     │ │ Interest          100 of 100 │
│ │ [ Everyday Checking      ▾]│ │ │                              │ │ ██████████                   │
│ └────────────────────────────┘ │ │ Stays where it is      $0.00 │ │ Counts once                  │
│ ┌ Where it goes ─────────────┐ │ │                              │ │ Easy to get back    0 of 100 │
│ │ Sapphire Card      $310.00 │ │ │ CashFlux moves no money. A   │ │ ░░░░░░░░░░                   │
│ │ Costs you 22% a year       │ │ │ transfer stays on your list  │ │ Counts once                  │
│ │ Saves about $68 a year     │ │ │ until you enter it.          │ │                              │
│ │ Trip               $190.00 │ │ │                              │ │ If all $500 went there       │
│ │ Needs $900 more by Jun 30  │ │ │ [ Share out $500           ] │ │ Sapphire Card  $110 a year   │
│ └────────────────────────────┘ │ │ Cancel                       │ │ Rainy Day       $20 a year   │
│ [ Check and share out        ] │ └──────────────────────────────┘ │ Trip            No interest  │
│ ┌ Still to transfer ─────────┐ │                                  └──────────────────────────────┘
│ │ Car Loan           $200.00 │ │
│ │ from Everyday Checking     │ │
│ │        Enter transfer   ⋯  │ │
│ └────────────────────────────┘ │
│ Left out (2)                 ▸ │
│ How it is shared        Change │
└────────────────────────────────┘
```

From 56.25 rem in two columns; from 48 to 56.25 rem in one, with amount and account side by side.

```
 Allocate                                                         Everyone ▾   More ▾
 Sapphire Card comes first with $310 of $500, then Trip with $190.   Ask the assistant
 ┌ How much? ───────────── Where is it now? ────────────┐ ┌ How it is shared ───────────┐
 │ [ $500.00 ]  [Use what is free, $1,412]  [Everyday ▾]│ │ First       Paying off debt │
 ├ Where it goes ───────────────────────────────────────┤ │ Split         A bit to each │
 │ Sapphire Card  Costs you 22% a year           $310.00│ │ Cash to keep           $500 │
 │                Saves about $68 a year                │ │ Change                      │
 │ Trip           Needs $900 more by Jun 30      $190.00│ ├ Still to transfer ──────────┤
 │                                 [Check and share out]│ │ Car Loan  $200.00  Enter  ⋯ │
 └──────────────────────────────────────────────────────┘ │ Left out (2)              ▸ │
```

## 4. Parts

| Part | Component | Data | Action |
|---|---|---|---|
| Head | `design.Page`: `Scope` `design.MemberFilter`; no `Main`, nothing can be shared out before the list was seen; `More` | `Plan.Members` | "How it is shared" `?open=rules`; "Goals" `/goals`; "Studio" `/studio` |
| Amount | `widgets.Panel` without title: `kit.CurrencyField` (reads sums, section 9), ghost `kit.Button` "Use what is free", `kit.Select` "Where is it now?", left out with one source | `Plan.Amount`, `Free`, `Sources`, `FromID` | 300 ms after typing `SetQuery("amount", …, router.WithReplace())`, the others at once. The old list stays until the new one is there |
| Where it goes | `design.Rows`, `Title`. `Title` the place; `Href` `?open=<place>`; `Detail` the reason; `Total` its amount, none without an amount; `Note` for `Effect` | `Plan.Places`, in the kernel's order | `Menu`: "Leave it out" `LeaveOut`. Below the list, when `Close`: "The first two are within $10 a year of each other. Either is fine." |
| Share out | `kit.Button`, primary, full width on phones, under the list. Only with `CanEdit` and an amount; disabled when `Short`, described by the attention text | `Plan.CanShare` | `?open=share` |
| Check, `?open=share` | `design.Drawer`: a sentence, `design.AmountRows` (asked for by Goals), "Stays where it is", one button that names the sum | `Plan` with `Ask.Fixed`, asked again when an amount changes | `Share` with an id from `kernel.NewID`, made when the drawer opens, and `Plan.Stamp`. Then drawer and amount are gone, "Shared out $500" with Undo, focus on "Still to transfer", else the page's title |
| One place | `design.Record`: `Answer` the reason. "What decides", `design.Rows`, `Plain`: `Reading` the points, `Meter`, `Detail` how much it counts. "If all {amount} went there", `design.Rows`, `Plain`, when two places have a rate | `Place.Lines`, `Score`, `Plan.Compare` | "Leave it out"; "Open the account", "Open the goal", "Open the debt" (`/accounts`, `/goals`, `/debt`, each `?open=<id>`) |
| Still to transfer | `design.Rows`, `Title`, left out when empty, newest first | `Plan.Waiting` | "Enter transfer" → `/accounts?open=transfer&account=<from>&to=<id>&amount=<in the currency of to>`. `Menu`: "It is done" `Transferred`, "Take it off the list" `Forget`. A transfer entered in the app takes the row away by itself |
| Left out | `kit.Disclosure` with the number, `design.Rows`, `Plain`, `Detail` the reason | `Plan.LeftOut` | "Bring back" `LeaveOut(false)`; "Add its interest rate" `/accounts?edit=<id>`; "Add the exchange rate" `/settings?view=currencies` |
| How it is shared | `widgets.Panel` with `widgets.Descriptions`, `Inline`; rules that are not set are left out. On phones only its title and "Change" | `Plan.Rules` | `?open=rules` |
| `?open=rules` | `design.Drawer`: `kit.RadioGroup` "What comes first": five mixes, then saved ones, the one that fits says why in its `Description`; `kit.RadioGroup` "How to split it"; `kit.CurrencyField` "No place gets more than"; `kit.MultiSelect` "Never take money from"; the cash to keep with "Change" → `/recurring?open=keep`; `kit.Disclosure` "Fine-tune": per criterion a `kit.Slider` (0 to 10, `Step` 0.5) and a `kit.NumberField` on the same signal, then a name with "Save as my own", and "Remove" for a saved one | `Rules` | `SetRules` through `Command.Queue`: a slider on `OnChange`, a field when it is left. Each says "Changes saved" with Undo, but not the sliders, which have "Back to {mix}". `SaveMix`, `RemoveMix` |

Slider thumbs, rows and buttons are 44 px under a coarse pointer (`ds.Touch()`). The answer stands above the field, so it is seen while the keyboard is open.

## 5. States

- **Loading**: `design.Load`, `Lines` 5. The amount can be typed at once.
- **Empty**: "Add a place for your money" with "Add account" (`/accounts?open=new`) and "Add goal" (`/goals?open=new`). With a member: "Sam has no accounts or goals here", "Show everyone". All left out: "You left out every place.", and "Left out" is open.
- **No amount**: the list in its order, with reasons, without amounts. **Not an amount, or below zero**: message at the field, the last list stays.
- **Failed**: the list says so, with "Try again". The amount stays.
- **Read-only**: amounts can be tried out; no buttons that change anything. `?open=rules` and `?open=share` open the page.
- **Conflict**: `Share` finds another split than the one that was seen: "Something changed. Check the amounts again.", with typed amounts kept. The rules are read again, the field with the caret keeps its value. **Gone**: `design.Gone`.
- **Partial**: a place without an exchange rate is under "Left out", and the answer names the currency.

## 6. What moved, merged or went away

| Before | Now |
|---|---|
| "You earned … this month" with "Not now" | "Use what is free": after bills, after what goals need this month and after what was shared out. The payday split is "Set aside" on Goals |
| Allocatable, Held back, Destinations, Kept back | The answer and "Stays where it is" |
| Emergency buffer; cash floor in "What I'll remember" | **Merged** into the one amount to keep, set on Bills (also used by Planning), and compared with the cash there is (#567). To hold more back, type less |
| "Never suggest drawing from" | "Never take money from"; now it counts |
| Weighted; Fill to target | "A bit to each"; "One after the other" |
| Profiles, saved ones, weights, cap | "What comes first", "Fine-tune", "No place gets more than". Changed weights and left out places are remembered |
| Score, bar and chips on every row | The reason in words; the points are in the place's drawer |
| "What another dollar earns", in its own order | "Saves about $68 a year" on the row; the comparison is in the drawer |
| "Why this order?", Explain with AI | The answer and the reasons, without a key; "Ask the assistant" for more |
| Applying: "saved" of a goal goes up | Sets money aside, never more than is free (#570, #566) |
| Applying: earmarks shown nowhere | "Still to transfer". Old ones appear there too and can be taken off |
| Undo restores the whole data set | Undo of this one change (#572) |
| Suggested profile; suggested buffer; what a surplus does to debt | "Fits you" in the rules; help of an emergency fund on Goals; Debt |
| Plan metrics | Studio. The `alloc_*` figures stay, from the kernel |
| Property and vehicles as places | **Dropped**: nobody puts $500 into a house |
| Stability and access from 0 to 100, typed per account | **Dropped**, as in the design of Accounts. The kind of account decides |

## 7. Addresses and keys

`/allocate` with `amount=500.00` and `account=<where it is>` (the amount is in that account's currency, without one in the household's), `member=<id>`, and one of `open=<place>`, `open=share`, `open=rules`. A place is `goal:<id>` or `account:<id>`. Opening uses `Navigate`, so Back closes and keeps the rest. Old links work.

`n` puts the caret into the amount; the page never moves it by itself. In the list the arrow keys move and Enter opens. In the check, Enter goes to the next amount, and from the last to the button. Escape closes, focus returns to what opened the drawer. The new answer is announced once typing stops; the list is not.

## 8. Copy

`internal/webui/pages/allocate/copy.go`. Keys start with `web.allocate.`; plural forms are written one / other.

| Part | Messages |
|---|---|
| Page | `title` Allocate<br>`ask` Ask the assistant<br>`more.goals` Goals<br>`more.studio` Studio<br>`empty.title` Add a place for your money<br>`empty.text` Add an account or a goal to see where new money does most.<br>`empty.account` Add account<br>`empty.goal` Add goal<br>`empty.member` {name} has no accounts or goals here<br>`everyone` Show everyone |
| Attention | `need.short` {account} has {free} free, {missing} less than that.<br>`need.goals` Your goals still need {amount} this month.<br>`need.spoken` Bills and goals need {amount} of this by {day}.<br>`need.keep` You want to keep {keep} in cash. This would leave {left}.<br>`act.use` Use {amount}<br>`act.aside` Set aside |
| Amount | `amount` How much?<br>`amount.wrong` Enter an amount above zero.<br>`free` Use what is free, {amount}<br>`from` Where is it now?<br>`from.option` {account}, {amount} free |
| Reasons, effects | `why.debt` Costs you {rate} a year<br>`why.save` Earns {rate} a year<br>`why.plain` No interest known<br>`why.goal` Needs {amount} more by {day}<br>`why.goalOpen` Needs {amount} more<br>`effect.saves` Saves about {amount} a year<br>`effect.earns` Earns about {amount} a year<br>`effect.paysOff` Pays it off<br>`effect.reaches` Reaches the goal<br>`effect.most` As much as you allow for one place |
| List | `list` Where it goes<br>`list.close` The first two are within {amount} a year of each other. Either is fine.<br>`list.out` Leave it out<br>`list.none` You left out every place.<br>`check` Check and share out |
| Check | `share.title` Share out {amount}<br>`share.text` Change an amount and the others follow.<br>`share.field` Amount for {place}<br>`share.aside` Set aside in {account}<br>`share.move` You transfer it from {account}<br>`share.stay` Stays in {account}<br>`share.most` It can take {amount} at most<br>`share.over` That is {amount} more than you share out.<br>`share.rest` Stays where it is<br>`share.note` CashFlux moves no money. A transfer stays on your list until you enter it.<br>`share.cancel` Cancel<br>`share.done` Shared out {amount}<br>`share.changed` Something changed. Check the amounts again. |
| One place | `place.debt` It costs you {rate} a year.<br>`place.debtMost` It costs you {rate} a year, more than any other place earns.<br>`place.save` Money here earns {rate} a year.<br>`place.goal` It needs {amount} more by {day}, {monthly} a month.<br>`place.goalOpen` It needs {amount} more.<br>`place.plain` CashFlux does not know what money here earns.<br>`place.account` Open the account<br>`place.toGoal` Open the goal<br>`place.toDebt` Open the debt<br>`place.score` What decides: {points} of 100<br>`place.points` {points} of 100<br>`place.counts` Counts once / Counts {weight} times<br>`place.countsNot` Does not count<br>`place.compare` If all {amount} went there<br>`place.yearly` {amount} a year<br>`place.noInterest` No interest |
| Still to transfer | `wait` Still to transfer<br>`wait.from` from {account}, since {day}<br>`wait.since` since {day}<br>`wait.enter` Enter transfer<br>`wait.done` It is done<br>`wait.doneSaid` Transfer to {place} done<br>`wait.drop` Take it off the list<br>`wait.dropped` {place} taken off the list |
| Left out | `out` Left out ({count})<br>`out.chosen` You left it out<br>`out.locked` Locked until {day}<br>`out.noInterest` It has no interest rate yet<br>`out.noRate` No exchange rate for {currency}<br>`out.back` Bring back<br>`out.addInterest` Add its interest rate<br>`out.addRate` Add the exchange rate<br>`out.done` {place} left out<br>`out.backDone` {place} is back |
| How it is shared | `rules` How it is shared<br>`rules.change` Change<br>`rules.saved` Changes saved<br>`rules.first` What comes first<br>`mix.balanced` A bit of everything; `.returns` The most interest; `.safety` Safe and easy to get back; `.debt` Paying off debt; `.goals` Finishing goals; `.own` Your own mix<br>`fits.debt` Fits you: you owe money at {rate} a year<br>`fits.cash` Fits you: your cash covers less than {count} month / … {count} months<br>`fits.goals` Fits you: a goal is nearly reached / {count} goals are nearly reached<br>`rules.split` How to split it<br>`split.each` A bit to each<br>`split.eachHelp` What comes first gets the most.<br>`split.order` One after the other<br>`split.orderHelp` Each gets all it can take before the next.<br>`rules.most` No place gets more than<br>`rules.mostHelp` Leave it empty for no limit.<br>`rules.never` Never take money from<br>`rules.keep` Cash to keep |
| Fine-tune | `fine` Fine-tune<br>`fine.help` The higher, the more it counts.<br>`by.interest` Interest; `.safe` Safe; `.access` Easy to get back; `.debt` Clears a debt; `.goal` Close to a goal<br>`fine.back` Back to {mix}<br>`fine.name` Name<br>`fine.save` Save as my own<br>`fine.nameMissing` Give it a name.<br>`fine.saved` {mix} saved<br>`fine.remove` Remove {mix}<br>`fine.removed` {mix} removed |

## 9. Missing

**Shared parts**, most needed first: `design.AmountRows` (asked for by Goals) and `design.Record` (in KIT); `func EvaluateAmount(currency string) func(string) (int64, bool)`, the sums of `AmountInput` for a `kit.CurrencyField` outside a form. **Widgets, Werks**: nothing found that is missing. Not tried in code.

**Kernel**, `internal/kernel/allocation`. All take a `context.Context` first and return an `error` last; commands return a `kernel.Receipt`.

```go
Plan(Ask) Plan; Rules() RulesForm                                  // RulesForm: Rules, Mixes, Sources, Fits (mix and reason), Keep
Share(Share); LeaveOut(placeID string, out bool); SetRules(Rules)  // Share: ErrConflict when the split is no longer the one that was seen
SaveMix(Mix); RemoveMix(id string, seen kernel.Stamp); Transferred(id string, seen kernel.Stamp); Forget(id string, seen kernel.Stamp)

type Ask struct { Amount *money.Money; FromID, MemberID string; Fixed map[string]money.Money }
type Share struct { ID string; Ask Ask; Seen kernel.Stamp } // the question and the stamp, never the split
type Plan struct {
	CanEdit, CanShare, Close bool; Stamp kernel.Stamp; Members []Choice; Sources []Source; FromID string // Source: ID, Name, Free
	Amount, Free, Rest money.Money; Gap, Over *money.Money // Gap: a year's interest between the first two. Over: Fixed is more than Amount
	Opening Opening; Concern *Concern; Places []Place; Compare []Yearly; LeftOut []LeftOut; Waiting []Waiting; Rules Rules
}
type Place struct { ID, RecordID, Name string; Kind Kind; Does Does; Reason Reason; Effect Effect; Fixed bool // Does: SetAside, Transfer, Stay
	RateHundredths, Score int; Lines []Line; Lacks, Monthly, Gets, Arrives, Most, Yearly *money.Money; Day time.Time } // Line: Criterion, Points, WeightTenths
type Waiting struct { ID, PlaceID, Name, FromID, FromName string; Amount, Arrives money.Money; Since time.Time; Stamp kernel.Stamp }
type Rules struct { MixID string; Weights Weights; Split Split; Most *money.Money; NeverFromIDs []string; Stamp kernel.Stamp }
```

Rules it has to hold, for Lean and tests (#339, #340):

- All shares and `Rest` add up to the amount, to the cent. No share is below zero, above what the place can take, or above "No place gets more than". What a full place cannot take goes to the others.
- A debt can take what is owed, a goal its target less all that is set aside. A higher rate never comes after a lower one when all else is equal: no cap at 15%. Savings use their yield (APY), else the expected return. Safe and easy to get back by kind, proposed: cash and savings 100, 100; investments 40, 70; debts 100, 0; goals 80, 60.
- Free in an account, a goal's part of the month and entries with day and account are those of Goals; `Plan.Free` is no more than Home's "You can spend". What still has to be transferred is not free, also for Home.
- `Share` sets money aside as Goals does, and writes a waiting record (`domain.Earmark` with `FromID`) for the rest. A reaction closes it when a transfer to that place of at least that amount is added. TLA+: the same `Share` twice changes nothing, Undo gives back exactly what it changed.
- `alloc_amount` is what was last shared out, `alloc_reserve` the cash to keep, `alloc_allocatable` what is free, `alloc_max_per` the limit, `alloc_destination_count` the places in the list.

**Other pages**: Accounts reads `amount` in `?open=transfer` (also asked for by Credit); `/assistant` reads `about=allocate`. The cash floor of `internal/standing` joins the one amount to keep of Bills and Planning; protected accounts stay there for "What to do next", and only this page changes them.
