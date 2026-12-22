# Events

## Question and kind

What did it cost? A **register**.

## The answer

| State | Sentence |
| --- | --- |
| One going on | New kitchen has cost **$2,931.25** so far. |
| Otherwise the next one, already booked | Wedding starts Mar 21, 2027. It has cost **$400** already. |
| The next one, nothing booked | Wedding starts Mar 21, 2027. Nothing is booked on it yet. |
| Otherwise the latest | Portugal trip cost **$840.40**. |
| It brought in more than it cost | Garage sale brought in **$310**. |
| Some amounts have no exchange rate | … That leaves out amounts in CHF, which have no exchange rate. |
| No events | No answer. The empty view explains events and offers "Add event". |

There is nothing on this page that needs attention.

## Phone

```
┌────────────────────────────────┐
│ CashFlux                     🔔│
│ Events             [Add event] │
│                                │
│ New kitchen has cost           │
│ $2,931.25 so far.              │
│ ┌────────────────────────────┐ │
│ │ New kitchen      −$2,931.25│ │
│ │ Since Dec 1, no end set,   │ │
│ │ 7 transactions             │ │
│ │ Cabinets first, then floor │ │
│ │   Transactions   Edit      │ │
│ ├────────────────────────────┤ │
│ │ Portugal trip      −$840.40│ │
│ └────────────────────────────┘ │
│ Home  Transactions  Add  …     │
└────────────────────────────────┘
```

## Wide

The rail at the left, and the row's buttons at the right edge after the amount. The form slides in from the right; on a phone it comes from the bottom.

## Parts

| Part | Component | Data | Action |
| --- | --- | --- | --- |
| Head, answer | `design.Page` | `Page.Focus`, `Page.CanEdit` | opens `?open=new` |
| List | `design.Rows` | `Page.Events` | |
| Transactions | link in the row | `Row.ID` | `/transactions?event=<id>` |
| Edit | button in the row | | opens `?open=<id>` |
| Form | `design.Drawer`, `design.Editor` | `Row.Draft`, `Row.Stamp` | `Add`, `Edit`, `Remove` |

## States

Loading: six lines. Failed: a message with "Try again", and what was loaded before stays. View-only: a line in the head, no buttons but "Transactions". Changed by somebody else: the form stays as typed and says so. Event gone: the drawer says so.

## What changed

- Add and edit are a drawer instead of a form in the page. The form keeps its input when saving fails.
- Delete is in the drawer and runs at once, with Undo, instead of asking first.
- "Transactions" shows the event's transactions, not its days. The Transactions page has to read `?event=`; until it is rebuilt the link leads to its placeholder.
- An event without transactions shows no amount instead of $0.00.

## Addresses and keys

`/events`, `?open=new`, `?open=<event id>`. Escape and Back close the form and ask first when something was typed.

## Copy

`internal/webui/pages/events/copy.go`.

## Missing

- `SurfaceOpts` cannot be asked before it closes, and cannot start in a given field: the drawer has no close button and handles Escape itself (GoWebFrameWidgets#195).
- `testkit` cannot start an app without a server's HTML: `webuitest` works around it (GoWebFrameWerks#211).
