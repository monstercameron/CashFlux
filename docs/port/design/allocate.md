# Allocate

Baseline: [pages/allocate.md](../pages/allocate.md). Issues: #341 (page), #342 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind

**I have this much free money. Where should it go?** A **plan**. The page opens with all that is free shared out already: the amount, a picture of where each part goes, one button that does it, and Undo. A person may type another amount, drag what one place gets, or just press the button. On a bad day nothing is free, and the page says why and what comes first when there is money again. Once a year they change how it is shared.

**Not merged with Goals, but the same money is never offered twice.** #341 asks whether this page and the payday split belong together. [Goals](goals.md) gives each goal its part of the month, with "Set aside". This page is about what is free after that: more for a goal, a debt, or savings. Both take the month's part and what is free from the same functions, so what one sets aside the other no longer offers (#570). While goals still need their part, this page says so and leads there.

**It does what it says.** Money for a goal is set aside at once, in the account it is in. Money for a debt or another account has to be transferred by a person: the page keeps a list of those transfers until they are entered. A line under the button says which of the two happens. The first version had a step to check before sharing out; the picture is that check now, and Undo is in the message.

## 2. The answer

From `Plan.Opening`, `Spendable` and `Short`. Keys start with `web.allocate.answer.`. Bold is `design.Figure`, Plain. One large sentence; what follows it is set like text.

| Case | Key | Sentence |
|---|---|---|
| No amount typed | `free` | You have **$34,440.49** free, and Rewards Credit Card comes first. |
| … and the chosen account holds less of it, second sentence | `partFree` | $23,837.56 of it is in Joint Checking. For the rest, choose another account. In another currency: This page shares out €340 from Reisekonto. |
| An amount was typed, and one place gets all | `one.debt`, `one.save`, `one.goal` | Put all **$500** towards Sapphire Card. / Put all **$500** into Rainy Day. / Set all **$500** aside for Trip. |
| The best place is where it is | `one.stay`, `one.stayPlain` | Leave the **$500** in Rainy Day, where it earns 4% a year. / … in Rainy Day. |
| An amount was typed, two places | `two` | Sapphire Card comes first with **$310** of $500, then Trip with $190. |
| … three or more | `many` | Sapphire Card comes first with **$310** of $500. {count} more places share the rest. |
| Something is left, second sentence | `rest` | $120 stays where it is. |
| Nothing can take it | `none` | Nothing needs the **$500** right now. Leave it where it is. |
| Less than nothing is free | `short.bills`, `.aside`, `.goals`, `.keep` | Nothing is free. Your bills need **$80** more than you have. / … need **$80** of what is set aside for goals. / Your goals still need **$80** more this month. / You are **$80** short of the cash you want to keep. |
| Nothing is free, or none of it is in the account | `nothing`, `elsewhere` | Nothing is free to share out right now. / You have **$900** free, but none of it is in Cash Wallet. |
| … second sentence | `later` | When there is money again, Sapphire Card comes first. |
| No account to share out from | `next.*` | Your next money does most on Sapphire Card, which costs you **22%** a year. |
| A rate is missing | `partial` | Places in CHF are left out for want of an exchange rate. |
| Every place is left out | `leftOut` | You left out every place. |
| The next step of Fix my finances has a question without an answer | `question` | One question in Fix my finances may still change this order. With the link "Answer it" → `/plan?open=<step>`. |
| No account, debt or goal | none | The empty view speaks (section 5). |

**The same free money everywhere.** `free` is the figure of Home, "You can spend". Goals gets it as `Opening.Spendable`, next to what it shares out itself, where its own part of the month is not taken off yet: the two differ by exactly what Home calls "goals still ask for". An account can hold less than all of it, and then the page names both amounts.

"Ask the assistant" → `/assistant?about=allocate` is in More: before there is a question it would stand in the way.

**Attention**, `Plan.Concern`, one at most: the first that applies. All amber.

| Kind | Text | Action |
|---|---|---|
| `Short`: nothing can be shared out | Everyday Checking has $380 free, $120 less than that. | "Use $380" fills in the amount |
| `Goals`, left out where the answer says it | Your goals still need $350 this month. That is already kept back. | "Set aside" → `/goals?open=aside` |
| `Spoken`: more than Home says you can spend | Bills and goals need $140 of this by Dec 31. | "Use $360" |
| `Keep` | You want to keep $500 in cash. After bills and goals this would leave $410. | "Use $410" |

## 3. Wireframes

```
360 px                              from 56.25 rem
┌────────────────────────────────┐  Allocate                                                  More ▾
│ Allocate              More ▾   │  You have $1,412 free, and Sapphire Card comes first.
│ You have $1,412 free, and      │
│ Sapphire Card comes first.     │  ┌ How much? ──────── Where is it now? ──┐ ┌ Still to transfer ─────┐
│ ┌ How much? ─────────────────┐ │  │ [ 1412.00 ]       [ Everyday ▾ ]      │ │ Car Loan $200 Enter  ⋯ │
│ │ [ 1412.00                ] │ │  ├───────────────────────────────────────┤ ├ Left out (2)         ▸ ┤
│ │ [ Everyday Checking      ▾]│ │  │ All of $1,412 finds a place           │ ├ How it is shared ──────┤
│ └────────────────────────────┘ │  │ Sapphire Card  ───────●────  $1,000.00│ │ First    Your next step│
│ ┌ All of $1,412 finds a place┐ │  │ It costs you 22% a year.  − + Why     │ │ Split    A bit to each │
│ │ Sapphire Card   $1,000.00  │ │  │             ▄▄▄▄▄ Sapphire  $1,000.00 │ │ Change                 │
│ │ ────────●────  −  +   Why  │ │  │ Everyday ▐███▀▀▀▀▀ Trip       $312.00 │ └────────────────────────┘
│ │ Sapphire Card   $1,000.00  │ │  │ $1,412   ▐▀▀▀▀▀▀▀▀ Stays      $100.00 │
│ │ Trip              $312.00  │ │  ├───────────────────────────────────────┤
│ │ Stays where it is $100.00  │ │  │ [ Share out $1,412                  ] │
│ └────────────────────────────┘ │  │ You make the transfers yourself. …    │
│ [ Share out $1,412           ] │  │ ▸ All places in their order (7)       │
│ ▸ All places in their order (7)│  └───────────────────────────────────────┘
└────────────────────────────────┘
```

## 4. Parts

| Part | Component | Data | Action |
|---|---|---|---|
| Head | `design.Page`: `More` | | "Goals" `/goals`; "Ask the assistant"; "Studio" `/studio` |
| Amount | `widgets.Panel` without title: `kit.CurrencyField`, `kit.Select` "Where is it now?", left out with one source | `Plan.Amount`, `Sources`. Without `amount` in the address the field shows `Available` | 300 ms after typing the address changes; the old split stays until the new one is there. "Use $1,412 from Everyday Checking" goes back to all of it |
| Where it goes, the showpiece | `design.Showpiece` with `design.FlowPicture`: the money leaves its account, each stream as thick as its part, with name, amount and what it does. Up to seven places, the others as one end, then "Stays where it is" | `Plan.Places`, `Gets`, `Rest` | Pressing a place gives it the slider, `?try=<place>` |
| The slider in the picture | `design.WhatIf`, for the chosen place, at first the one that comes first: its reason in one sentence, what its part does, minus and plus | `Trial`: the kernel works out the whole split for every stop, so picture and amounts follow the hand and nothing is asked on the way | Letting go writes the amount to the address, `set=<place>=<amount>&…`. The places that were not chosen share the rest. "Share it again" forgets what was chosen; "Why it comes here" `?open=<place>` |
| Share out | `design.DockPart`: what stays where it is, and the primary button, which names the sum. Only with `CanEdit` and an amount. Under it one line: what is set aside at once, and what the person transfers | `Plan.CanShare` | `Share` with an id from `kernel.NewID` and `Plan.Stamp`. Then the address forgets the amount, and "Shared out $500" has Undo |
| All places in their order | `kit.Disclosure` with `design.Rows`, `Plain`: `Detail` the reason, `Total` its amount. Six rows, then a button for the others. The account the money is in is a place only when the money earns interest there, and has a row only while a part of the amount stays in it. While there is no picture the list stands open, under "What comes first" | `Plan.Places`, in the kernel's order | `Menu`: "Leave it out" `LeaveOut`. Below the list, when `Close`: "The first two are within $10 a year of each other. Either is fine." |
| One place | `design.Drawer`: the reason. "What decides", `design.Rows`, `Plain`: `Reading` the points, `Meter`, `Detail` how much it counts. "If all {amount} went there", when two places have a rate | `Place.Lines`, `Score`, `Plan.Compare` | "Change its amount"; "Leave it out"; "Open the account", "Open the goal", "Open the debt" (`/accounts`, `/goals`, `/debt`, each `?open=<id>`) |
| Still to transfer | `design.Rows`, `Title`, left out when empty, newest first | `Plan.Waiting` | "Enter transfer" → `/accounts?open=transfer&account=<from>&to=<id>&amount=<in the currency of to>`. `Menu`: "It is done" `Transferred`, "Take it off the list" `Forget`. A transfer entered in the app takes the row away by itself |
| Left out | `kit.Disclosure` with the number, `design.Rows`, `Plain`, `Detail` the reason | `Plan.LeftOut` | "Bring back" `LeaveOut(false)`; "Add its interest rate" `/accounts?edit=<id>`; "Add the exchange rate" `/settings?view=currencies` |
| How it is shared | `widgets.Panel` with `widgets.Descriptions`; rules that are not set are left out. The split is told as what it does: "Every place gets a part, and what comes first the most." / "Each place gets all it can take before the next one gets anything." / With "Your next step" first, when a place serves it: "Your next step gets all it can take first. The other places each get a part of what is left." / "… first, then each other place in turn." | `Plan.Rules`, `Place.InPlan` | `?open=rules` |
| `?open=rules`, `?open=points` | `design.Editor`: what comes first, how to split it, the most for one place, accounts never to take from; how safe and how easy to get back each kind of place is. Under the form the cash to keep → `/recurring?open=keep` | `Rules` | `SetRules`, `AddMix`, `RemoveMix` |

**In reach on a phone.** While somebody moves the slider, the button and "$300 stays where it is" stay in view above the bottom bar, also with many places and with text of 200 %. This is `design.DockOpts`; on a wide screen `design.DockPart` stands under the picture. While somebody types it rests at the end of the page.

**One quiet question** (`Debts.AnswerDebt`, which Goals keeps), between the button and the list, one pair at a time and only for people who may answer: "Is the goal “Pay off Marcus’s car loan” there to pay off Marcus’s Car Loan?" with Yes and No. Yes makes both one place, with Undo; No is remembered. Until somebody answers, the goal is under "Left out" with "It may be the same as Marcus’s Car Loan", and only the debt gets money (#734). The drawer of a debt names the goal that pays it off, with its part a month and its day.

**Motion.** The streams draw themselves once when the page opens and glide when an amount changes; both belong to `FlowPicture`, and with reduced motion everything is at its end at once. The page adds none.

**Decided by the coordinator: a slider for the chosen place, and not a bar whose borders are dragged**, as the table of showpieces has it: with eighteen places, as in the example household, most borders lie closer together than a finger is wide. One slider for the chosen place does the same with 44 px, with keys, and with minus and plus.

**An overdrawn account** comes first in "Your next step in Fix my finances", with what it still lacks after the transfers that are waiting (`Place.Overdrawn`), so a decision never covers the same overdraft twice. Its reason is "It is overdrawn by $1,820.", its effect "Covers the overdraft". What only brings it back to zero earns nothing.

## 5. States

- **Loading**: `design.Load`, `Lines` 5. The amount can be typed at once.
- **Empty**: "Add a place for your money" with "Add account" (`/accounts?open=new`) and "Add goal" (`/goals?open=new`). With a member: "Sam has no accounts or goals here", "Show everyone". All left out: "You left out every place.", and "Left out" is open and stands in the place of the list. Nothing to share out from: "Add a cash or savings account to share out money from it." in place of the amount.
- **No amount**: all that is free. **Nothing free**: the answer says why, the list stands open in its order, without amounts, and an amount can still be typed. **Not an amount, or below zero**: message at the field, the last split stays. **Chosen amounts that no longer fit**, after a smaller amount: "The amounts you chose no longer fit." with "Share it again".
- **Failed**: the list says so, with "Try again". The amount stays.
- **Read-only**: amounts can be typed and dragged; no buttons that change anything. `?open=rules` and `?open=points` open the page.
- **Conflict**: `Share` finds another split than the one that was seen: "Something changed. Look at the amounts again.", with typed amounts kept. The rules keep what was typed and say that somebody else changed them. **Gone**: `design.Gone`.
- **Partial**: a place without an exchange rate is under "Left out", and the answer names the currency.

## 6. What moved, merged or went away

| Before | Now |
|---|---|
| "You earned … this month" with "Not now" | All that is free, on opening: after bills, after what goals need this month and after what was shared out. The payday split is "Set aside" on Goals |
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

`/allocate` with `amount=500.00` (none: all that is free) and `account=<where it is>`, whose currency the amount is in; `set=<place>=<amount>&…`, itself encoded, for the amounts that were chosen; `try=<place>` for the one with the slider; and one of `open=<place>`, `open=rules`, `open=points`. A place is `goal:<id>` or `account:<id>`. Drawers open with a step in the history, so Back closes them and keeps the rest. Amounts change without one. Old links work.

In the list the arrow keys move and Enter opens. The slider takes the arrow keys, Home and End. Escape closes, focus returns to what opened the drawer.

## 8. Copy

[copy.go](../../../internal/webui/pages/allocate/copy.go). Keys start with `web.allocate.`.

## 9. Missing

**Shared parts**: none today. A bar whose borders are dragged is not there; section 4 says why the page does without. **Widgets**: what was missing is released (Widgets #241, #247, #248).

**Kernel**: the interface is [api.go](../../../internal/kernel/allocation/api.go). It has `Sources` beside `Plan`, because the address holds the amount as text and only the account says in which currency it is.

Rules it has to hold, for Lean and tests (#339, #340):

- All shares and `Rest` add up to the amount, to the cent. No share is below zero, above what the place can take, or above "No place gets more than". What a full place cannot take goes to the others.
- A debt can take what is owed, a goal its target less all that is set aside. A higher rate never comes after a lower one when all else is equal: no cap at 15%. Savings use their yield (APY), else the expected return. Safe and easy to get back by kind, at first: cash and savings 100, 100; investments 40, 70; debts 100, 0; goals 80, 60. They are shown and can be changed.
- Free in an account, a goal's part of the month and entries with day and account are those of Goals; `Plan.Available` is no more than Home's "You can spend". What still has to be transferred is not free, also for Home.
- `Share` sets money aside as Goals does, and writes a waiting record (`domain.Earmark` with `FromID`) for the rest. A reaction closes it when a transfer to that place of at least that amount is added. TLA+: the same `Share` twice changes nothing, Undo gives back exactly what it changed.
- The `alloc_*` figures of Studio keep the meaning they have. A figure with a new meaning gets a new name.
- Until a household chooses its own order, the step Fix my finances stands on comes first (`MixPlan`), and `Place.InPlan` says so.

**Other pages**: Accounts reads `amount` in `?open=transfer` (also asked for by Credit); `/assistant` reads `about=allocate`. The cash floor of `internal/standing` joins the one amount to keep of Bills and Planning; protected accounts stay there for "What to do next", and only this page changes them.
