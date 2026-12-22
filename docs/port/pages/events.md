# Events: what the page does today

Route `/events`. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design.

## Purpose

An event is a trip or a project with a first and a last day. The page says what each one cost.

## What the page depends on

Events, their links to transactions, transactions, categories and exchange rates. No period, member or search. No route parameters.

## Sections, top to bottom

1. **Heading** with "Add event".
2. **Add form**, opened in place: name, first day (today), last day (optional), note.
3. **List**, latest first: name, days or "open-ended", note, number of transactions, net amount in the household's currency, and which currencies are left out for want of a rate.
4. **Empty**: a line of explanation and "Add event".

## Actions

| Action | Rules |
| --- | --- |
| Add | Needs a name and a first day; the last day may not be before the first. Tags every transaction dated within the event, both end days included, except transfers. Says how many. |
| Edit | In place of the row. Days that are newly covered are tagged; nothing is untagged. Refused when somebody else changed the event meanwhile. |
| Delete | Asks first. The transactions stay. |
| View transactions | Opens the ledger with the event's days as the date filter. |

Tagging a single transaction happens on the Transactions page. Members who may only look see no add, edit or delete.

## Problems found

- The last day was not counted, dates were saved without checks, and a total without an exchange rate looked complete. Fixed in the kernel before this page was rebuilt.
- Income dated within an event was tagged too, so a trip in the week of payday "earned" money. Fixed: income is not tagged by itself, though it can be by hand. Refunds still count.
- "View transactions" filters by the event's days, not by the event, so it shows transactions that were taken out and misses those added by hand.
