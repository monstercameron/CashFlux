# Activity: what the page does today

Route `/activity`, in the menu under Setup. No parameters. Code: `internal/screens/activity.go`. Logic:
`internal/activityview`, `internal/auditlog`, `internal/auditundo`, `internal/auditimpact`. The log is
written by `internal/app/auditview.go` from what `internal/app/undo_capture.go` collects.

Everything here was read from the code. Nothing was run or tried in a browser.

## What it is for

A list of recent changes to the household's data, newest first: what, when, by whom. The newest one can be
undone. The other changes say whether a snapshot from before them exists.

## Where the entries come from

- About every four seconds, when the app saves, all records written since the last time are compared with
  their state before (`persist_records.go:398`, `undo_capture.go:127`). The whole difference becomes **one**
  entry. Deleting and some other actions ask for this at once (`auditview.CaptureNow`).
- **Not recorded**: the order of dashboard tiles, the log itself, transfer receipts, alerts, wins already
  seen, the health trend and settings of the smart engine (`undo.go`, `capturedSkipCollections`,
  `derivedKVKeys`). Undo and redo are not recorded either.
- **Action**: deleted when deletions are at least as many as additions and as updates, else added when
  additions are at least as many as updates, else updated (`auditview.go:132`).
- **Kind**: the kind of record with the most changes. With as many of two kinds, chance decides.
- **Text**: "Added a transaction", "Updated an account", "Deleted 3 transaction records", "Updated settings"
  (`auditview.go:203`). Never the name of the record. The sample household has texts written by hand.
- **Fields**: only for an update of exactly one record; before and after, by name of the field, at most 8
  (`auditview.go:330`). Ids become names, days are written "Jan 2, 2006", texts end after 60 bytes.
- **Secrets**: whatever follows `sk-` or `Bearer ` becomes `[REDACTED]` (`auditlog.go`, `Redact`).
- **Who**: `user`, `assistant` (its approved changes), `rule` (rules applied to existing transactions) or
  `import` (files). Workflows, bills booked by themselves, and sync are `user`.
- **Kept**: in memory 500. In the dataset without a limit until it is loaded again, then 200
  (`dataset.go:92`, `sqlitestore.go:310`). Deleting all data or loading the sample empties the log.

## What decides what is shown

- The latest 50 entries (`activity.go:417`), then the filter. Order: by time, entries without a time last.
- **Filter by type**: All changes, Transactions, Accounts, Budgets, Goals, Tasks, Categories, Members. Kept
  until the app is closed. Entries of any other kind only show under All changes.
- **With an empty log** the page makes a list up from transactions (by their day) and to-dos (by the day they
  are due), as "Added" by "You" (`activityview/activity.go:123`).
- The period, "Viewing as" and the role change nothing.

## From top to bottom

1. **The record**: "newest first · every change is undoable in order"; **Changes on record**, the number of
   entries before the filter, 50 at most; chips **Shown** (after the filter), **By you** and **By others**
   (only when there are others; everything that is not `user` counts as others), and **Undo available: Yes**;
   a sentence: "Most recently: {text, 90 bytes} — {who}, {day}."
2. **What changed**, with the filter. Entries under their day, "Undated" for those without one. A row has:
   - action and kind ("Updated · transaction"), marked for additions and deletions;
   - the text;
   - up to 5 changed fields, "category Groceries → Dining out", then "+3 more changes";
   - "Can be rolled back to the snapshot from {day} — which also reverses {n} later changes.", or, when there
     are fields but no snapshot, that nothing can be rolled back;
   - "Recalculated: account balance · net worth · …", worked out from kind, action and fields;
   - who: You, System, AI assistant, Rule, Import, or the name in the entry;
   - on the first row, **Undo this change**.

## Actions

| Action | What it does |
| --- | --- |
| Filter by type | Narrows the 50 entries. |
| Undo this change | Same as Ctrl+Z: reverses the newest step of this session, whatever the row says. Refused when a record has changed since; then a message says it failed. No question first, no message when it worked. Undo steps are lost on reload. |

Redo exists as Ctrl+Shift+Z and in the command palette, not on this page. Snapshots are taken before imports,
applied rules, bulk changes, covering all budgets and an allocation; the last 5 are kept. They are restored
under Settings, Data ("Safety checkpoints"), not here, and there is no link.

## States

- **Loading**: none of its own; "not ready" when no dataset is open.
- **Empty**, or nothing for the filter: "No changes recorded yet — start by adding a transaction." The
  sentence above: "Nothing on record yet — changes appear here as you work."
- **Failed**: a log that cannot be read looks empty; only the console says so (`audit_ops.go:44`).
- **Undo no longer possible**: the button is missing. Nothing says why.

## Who leads here

"Updated 4 min ago" in the top bar, the assistant's receipts ("View in Activity"), an import that has
finished, the preflight in Documents, the undo bar of Transactions, and the command palette. All open the page
without saying which change is meant. A transaction's own **History** panel reads the same log for one
transaction, without the limit, for 7, 30 or 90 days or all time, with the time of day
(`txn_history_panel.go:91`).

## Expected results

What the code gives for a fixed list, for the tests of the kernel (#435). The rules of order, filter, made-up
entries and snapshots are already checked by `go test ./internal/activityview ./internal/auditlog
./internal/auditundo ./internal/auditimpact`; what is written into the log has no native test.

| Change, all on 2026-12-21, UTC | Entry today | Right |
| --- | --- | --- |
| 14:00 one payment added, Whole Foods −$84.20 | Added, transaction, "Added a transaction", You | names Whole Foods, the amount and the member |
| 14:05 its amount becomes −$62.00 | `amount {"Amount":-8420,…} → {"Amount":-6200,…}` | −$84.20, now −$62.00 (#593) |
| 14:10 two payments and one account changed within a second | Updated, transaction, "Updated 2 transaction records" | one entry for each command |
| 14:20 rules file 12 payments | Updated, transaction, "Updated 12 transaction records · by a rule", Rule | the same, one entry |
| 14:30 the assistant adds a budget | "Added a budget · via assistant", AI assistant | the same, with the member who approved it |
| 14:40 a file adds 30 payments | "Added 30 transaction records · from an import", Import | the same, with the file |
| 14:50 another device adds a payment | part of this device's next entry, You | an entry of its own, with its member (#594) |
| 15:00 the newest change is undone | nothing is added; the entry stays as it was | an entry, and the undone one says so (#597) |
| 2026-12-22 02:00, which is 9 PM on Dec 21 in New York | under December 22 | under December 21 (#597) |

## Defects

- #593 Amounts are shown as raw data, in cents. **Money.**
- #594 With a filter, on a second press, or after a sync, Undo reverses another change than its row. **Money.**
- #595 New entries replace old ones after a reload, and the order and the limits go wrong.
- #596 "Also reverses {n} later changes" leaves out the changes between the snapshot and the entry.
- #597 Made-up entries, "You" for every member, days of UTC, a filter that says "No changes" too early, and
  "every change is undoable in order", which ends with the session.

Confusing: "Changes on record: 50" is the limit of the page and not a count. "Recalculated" lists nearly the
same figures for every payment. Each row explains snapshots, which few people use.
