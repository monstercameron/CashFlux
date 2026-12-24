# Events

## Question and kind

What did it cost? A **register**.

## The answer

| State | Sentence |
| --- | --- |
| One going on | Nursery has cost **$3,656.50** so far. |
| Otherwise the next one, already booked | Wedding starts Mar 21, 2027. It has cost **$400** already. |
| The next one, nothing booked | Wedding starts Mar 21, 2027. Nothing is booked on it yet. |
| Otherwise the latest | Weekend away cost **$652.13**. |
| It brought in more than it cost | Garage sale brought in **$310**. |
| Something was planned, and some of it is left | … **$343.50** of the $4,000 planned are left. |
| It cost more than planned | … That is **$52.13** more than the $600 planned. |
| It cost just that | … That is exactly the $600 planned. |
| Planned, nothing booked yet | … $12,000 is planned for it. |
| The plan's currency has no exchange rate | … CHF 500 was planned, but CHF has no exchange rate. |
| Some amounts have no exchange rate | … That leaves out amounts in CHF, which have no exchange rate. |
| No events | No answer. The empty view explains events and offers "Add event". |

There is nothing on this page that needs attention.

## Phone

```
┌────────────────────────────────┐
│ CashFlux                     🔔│
│ Events             [Add event] │
│                                │
│ Nursery has cost $3,656.50     │
│ so far.                        │
│ ┌────────────────────────────┐ │
│ │ Nursery          −$3,656.50│ │
│ │ Since Oct 20, no end set,  │ │
│ │ 5 payments                 │ │
│ │ Paint first, then furniture│ │
│ │ 60 payments on its days:   │ │
│ │ choose              Edit   │ │
│ ├────────────────────────────┤ │
│ │ Weekend away       −$652.13│ │
│ │   Payments          Edit   │ │
│ └────────────────────────────┘ │
│ Home  Transactions  Add  …     │
└────────────────────────────────┘
```

Choosing, in the drawer:

```
┌────────────────────────────────┐
│ Payments of Nursery          ✕ │
│ Nursery costs $3,716.50 with   │
│ 6 payments.                    │
│ [Show in Transactions]         │
│ Tick what belongs to it        │
│ It runs for weeks beside your  │
│ usual spending, so only …      │
│ Also paid on its days 60       │
│                      [Tick all]│
│ ☑ Greenfield Market     −$60.00│
│   Dec 12 · Groceries · Checking│
│   Paid on one of its days.     │
│ ☐ …                 52 more ▾  │
│ Already part of it 5           │
│ ☑ Babylist             −$850.00│
│ [Save with 6 payments]         │
│ What you leave unticked is not │
│ asked about again. …           │
└────────────────────────────────┘
```

## Wide

The rail at the left, and the row's buttons at the right edge after the amount. The drawer slides in from the right; on a phone it comes from the bottom.

## Parts

| Part | Component | Data | Action |
| --- | --- | --- | --- |
| Head, answer | `design.Page` | `Page.Focus`, `Page.CanEdit` | opens `?open=new` |
| Picture | `design.Showpiece` with `design.LinePicture`: the cost as it grew day by day, and the plan as a level line behind it | `Course` | walks through the days; "Show its payments" opens `?choose=<id>`; the field "Event" picks another one, `?show=<id>` |
| List | `design.Rows`; a bar up to the plan in the rows that have one | `Page.Events`, `Row.Left`, `Row.Used` | |
| Choose | button in the row: "Choose payments" while some of its days wait for an answer, or "Payments" when none do. How many there are says the drawer: a number in the button took the room of the name at 768 | `Row.Proposed` | opens `?choose=<id>` |
| Payments | `design.Record` with `design.Rows` in groups: most likely, also paid on its days, already part of it, left out before | `Choosing`, `Cost` for what is ticked | `Choose`, one step of undo |
| Show in Transactions | link in the drawer | `Row.ID` | `/transactions?event=<id>` |
| Edit | button in the row | | opens `?open=<id>` |
| Form | `design.Drawer`, `design.Editor` | `Row.Draft`, `Row.Stamp` | `Add`, `Edit`, `Remove` |

## States

Loading: six lines. Failed: a message with "Try again", and what was loaded before stays. View-only: a line in the head, no buttons but "Payments". Changed by somebody else: the form stays as typed and says so. Event gone: the drawer says so.

The picture begins with the event of the answer, or the latest one with a payment. Without any payment there is no picture, and an event paid on a single day says so instead of drawing a line. A plan is optional: without one nothing is said about it, and an empty field is not a plan of zero.

Choosing: each payment says why it is offered (its name, its category, its days) and which other events it is part of. The kernel ticks what is most likely; the cost follows every tick. Payments do not move between the groups while they are ticked. When somebody changes a payment meanwhile, that one is named and stays open, and the rest is saved. A new event of more than two weeks, and one whose days were changed, lead to the choosing when something waits. View-only: the payments the event has, without ticks.

## What changed

- Add and edit are a drawer instead of a form in the page. The form keeps its input when saving fails.
- Delete is in the drawer and runs at once, with Undo, instead of asking first.
- An event no longer takes everything paid on its days. A short one does, a longer one asks (#725).
- "Show in Transactions" shows the event's transactions, not its days. The Transactions page has to read `?event=`; until it is rebuilt the link leads to its placeholder.
- An event without transactions shows no amount instead of $0.00.

## Addresses and keys

`/events`, `?open=new`, `?open=<event id>`, `?choose=<event id>`, `?show=<event id>` for the picture. Escape and Back close the form and ask first when something was typed.

## Copy

`internal/webui/pages/events/copy.go`.

## Missing

- `SurfaceOpts` cannot be asked before it closes, and cannot start in a given field: the drawer has no close button and handles Escape itself (GoWebFrameWidgets#195).
- `testkit` cannot start an app without a server's HTML: `webuitest` works around it (GoWebFrameWerks#211).
