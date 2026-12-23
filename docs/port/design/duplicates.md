# Duplicates

Baseline: [pages/duplicates.md](../pages/duplicates.md). Issues: #489 (page), #490 (phone).

## 1. Question and kind

**Did we enter this twice, or did we really pay twice?** A **register**, usually with one to five rows. On an ordinary day somebody typed in a dinner, and the bank's file brought it again. On a bad day the balance is off and they hope that this is why. Both want the same three things: where each entry came from, what merging does to the balance, and a way to say "both are real".

**It stays a page (#489 asks).** The review inbox of Transactions asks one thing about one transaction: is this right? This page asks about two or more at once, and its answer changes a balance. It is not in the menu. The dialog on Transactions goes away: links lead to the group in question, and Back returns to the list as it was.

## 2. The answer

From `Page.Answer`. The first sentence is the lead, one sentence with one figure; the others are notes under it.

| `Case` | Lead, then notes |
| --- | --- |
| `Likely`, one | **DoorDash Wingstop** was probably entered twice. |
| `Likely`, several | 4 probable duplicates make your balances **$12,518.49** too low. (`Extra.Off`: too high; `Even` and `Unknown`: **4** payments were probably entered more than once.) |
| … an exchange rate is missing | Amounts in JPY are left out, because there is no exchange rate for them. / when nothing has a rate: How much that changes your balances is not known, because JPY has no exchange rate. |
| `Unclear`, one | **Blue Bottle Coffee** is there twice. Both may be real. |
| `Unclear`, several | **2** payments are there more than once. They may all be real. |
| `Settled` | Nothing looks entered twice. |
| `None` | No answer; the empty view speaks. |
| with `?document=` | the same, about that file, then: This is about June.csv only. |

## 3. The showpiece: one pair at a time

```
WIDE, 1280 px
┌ rail ───┬───────────────────────────────────────────────────────┬──────────────────────────────────┐
│         │ 4 probable duplicates make your balances $12,518.49 too low.                             │
│         │ ┌───────────────────────────────────────────────────┐ │ Probably entered twice  4        │
│         │ │ DoorDash Wingstop, $38.49                 4 of 9  │ │ Halden Design payroll   $2,940.00│
│         │ ├───────────────────────────────────────────────────┤ │ DoorDash Wingstop         −$38.49│
│         │ │ Same account, amount and name, on the same day.   │ │ Open now  Jun 21  Rewards Card   │
│         │ │ One was typed in, the other came from June.csv.   │ │ Might both be real  5            │
│         │ │              Entry 1           Entry 2            │ │ …                                │
│         │ │ Came from    [Typed in]        [From June.csv]    │ │ › Kept as separate  1            │
│         │ │ Amount       $38.49            $38.49             │ │                                  │
│         │ │ Category     (■ Dining)        (□ Groceries)      │ │                                  │
│         │ │ Tag          [work]            Nothing            │ │                                  │
│         │ │ After merging                                     │ │                                  │
│         │ │ You owe $1,848.20 on Rewards Card now, and        │ │                                  │
│         │ │ $1,809.71 after merging. What only some of them    │ │                                  │
│         │ │ know is kept as well: tag work, 1 receipt.        │ │                                  │
│         │ │ (Merge into one M) (Keep both K)  Decide later S  │ │                                  │
└─────────┴─┴───────────────────────────────────────────────────┴─┴──────────────────────────────────┘
```

On a phone the card comes first and the list below it; the table keeps its columns, because beside each other is the point.

- **There is no drawer.** `?open=<any entry>` puts that group on the card; without it the first one that waits is there. The list is quiet and only a way to choose.
- **What is the same is quiet, what differs is lit.** A lit value is a badge. Where only one value can stay it is a button, and the chosen one is pressed; the kernel's choice is pressed at first. A side that says nothing says "Nothing".
- **Why** comes first: what the entries share, then where each came from. The name is not mentioned for the kinds that are found whatever it is (bills under another name, transfers).
- **After merging** says before anything happens: each balance now and after, money a goal gets back, and what the entry that stays has. Matches that open again and balances set by hand are warnings above.
- **Deciding** is one press or one key, `M`, `K`, `S`, written on the buttons. A held key decides once, and no key works while one card gives way to the next, so that no press meant for one pair decides another. Nothing is ever merged without it.
- **The next one slides in** from the right and takes the focus. **Undo** in the message takes the decision back, and the group comes back from the other side. When the last one is decided, the focus goes to the answer.
- Three or more entries: "Which ones are the same payment?" with a tick for each comes first, and the table is about the ticked ones.

## 4. Parts

| Part | Component | Data and action |
| --- | --- | --- |
| Card | `widgets.Panel`, raised, with `Motion` left or right; "4 of 9" as its badge | `Compare`; `Page.Likely` and `Page.Unclear` in their order |
| Comparison | `widgets.Table`, ruled. Cells: `widgets.Badge`, `kit.Button` with `Pressed`, `kit.Link` to the entry | `Copies`, `Lines`, `Questions`, `Carried`, `Shared` |
| After merging | sentences, read out when ticks change them: the balances, then what is kept | `Effects`, `Funds`, `Carried`, `Shared` |
| To check afterwards, under them | `widgets.Alert`, each with its account | `Reopens` → `/accounts?match=<account id>`; `SetByHand` → `/accounts?confirm=<account id>` |
| Buttons | the first is primary in a `Likely` group, the second in an `Unclear` one. In a kept group "Ask again" | `Merge`, `KeepApart`, `AskAgain` |
| List | `design.Rows` in groups, 20 at a time ("Show 20 more of 25"); the last group starts folded | `Page` |

## 5. States

- **Loading**: lines in the shape of the card. **Failed**: `design.Load`, for the page and for the card apart.
- **Empty** (`None`): what counts as a copy, and "Go to transactions". With `?document=`: "Nothing in June.csv was entered twice", and "Show all duplicates". **Settled**: the answer and the folded last list, no card.
- **View-only**: no buttons but "Decide later", no ticks, no choices, nothing about merging.
- **Conflict**: nothing is merged; the card says so, shows the new state and keeps choices that still exist.
- **Gone**: the address names a group that was settled elsewhere. "This is settled", and "Go on".
- **Planned** entries: today's balance stays; the card names the day and the change. **Unknown** balance: by how much merging changes it.

## 6. What changed

| Before | Now |
| --- | --- |
| "3 possible duplicate entries across 2 groups" and a hint; groups of one day change places | One sentence, one pair at a time, and the list in a fixed order by how likely it is |
| Nothing about the balance, and no reason | The balance before and after for exactly the entries that are ticked; first of all, why they may be one |
| Real look-alikes come back for ever | "Keep both" settles it; "Kept as separate" shows them and can ask again. A further copy brings the group back |
| "Keep this one", "First entry is kept" | Dropped: which record survives means nothing to a person. They choose the category or description that is right |
| "Differs on: category, note" | A choice for each field that differs, now also split, whom it was for, goal, holding, left out of reports and own fields |
| "Merge also keeps: …" | "What only one of them has is kept as well: …" and "What both have stays: …", now also a match with a statement and links to an event, a bill, a refund, an order or a debt payment |
| "Delete duplicate", and a question before it and before merging | Deleting is dropped: it is a merge that loses the receipt. To delete an entry with all it has, open it in Transactions. In place of the question: the card says beforehand what happens, and Undo |
| Dialog on Transactions, and one limited to a statement | This page with `?open=` or `?document=`; it survives a reload |
| Line for each entry with account, date, category, tags, note, receipts | The entries side by side, with what differs lit. All of an entry is one press away |

`ReviewQueue`, named in #489, is not used: it collects decisions to save them together and takes values as text only, while here each decision runs at once with Undo, as on every register.

## 7. Addresses and keys

`/duplicates`, `?document=<id>` (groups with at least one entry from that file), `?open=<transaction id>`: **any** entry of a group opens it, so that a mark on a transaction can lead here without knowing the group. Links that lead here: Transactions, its mark on a row and its More menu; the review inbox; Imports, after an import (`?document=<id>`); Home, "Worth checking". `M`, `K` and `S` do nothing while somebody types in a field. In the list, arrows walk from title to title.

## 8. Copy

`internal/webui/pages/duplicates/copy.go`, keys `web.duplicates.`.

## 9. Missing

**Decided on Dec 22 with Kernel J:** a bill and the bank's entry for it are probably one payment when they have the same name and the first paid a due date. With two names the pair is asked about once: the title names both, and keeping both also keeps CashFlux from asking about these two names again. The card says so before the decision, and Undo takes it back. A due date that was moved does not count yet.

**Swipe:** `design.Swipe` (`swipe.go`). To the right merges, to the left keeps the entries apart; 96 pixels decide, less puts the card back (#490). After each decision the next card stands right below the bar at the top.

**On a phone** the name of each detail stands above its two values, because a third column pushed the second entry off the card. With letters of twice the size the notices are still squeezed (GoWebFrameWidgets#274).

**Other pages:** `/transactions?open=<id>`, `/documents?open=<id>`, `/accounts?match=<account id>` and `/accounts?confirm=<account id>`.
