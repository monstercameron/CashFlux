# Duplicates

Baseline: [pages/duplicates.md](../pages/duplicates.md). Issues: #489 (page), #490 (phone).

## 1. Question and kind

**Did we enter this twice, or did we really pay twice?** A **register**, usually with one to five rows. On an ordinary day somebody typed in a dinner, and the bank's file brought it again. On a bad day the balance is off and they hope that this is why. Both want the same three things: where each entry came from, what merging does to the balance, and a way to say "both are real".

**It stays a page (#489 asks).** The review inbox of Transactions asks one thing about one transaction: is this right? This page asks about two or more at once, and its answer changes a balance. It is not in the menu. The dialog on Transactions goes away: links lead to the group in question, and Back returns to the list as it was.

## 2. The answer

From `Page.Answer`. Names, counts and amounts are `design.Figure`, `Plain`; the double entry is a slip and not an error in red.

| `Case` | Sentences |
| --- | --- |
| `Likely`, one | **DoorDash Wingstop**, $38.49 on Jun 21, was probably entered twice. |
| `Likely`, several | **3** transactions were probably entered more than once. They make your balances **$124.20** too low. (`Extra.Off`: too high; `Even`: no second sentence) |
| … an exchange rate is missing | … That leaves out amounts in ISK, which have no exchange rate. / when nothing has a rate, in place of the second sentence: How much that changes your balances is not known, because ISK has no exchange rate. |
| `Unclear`, one | **Blue Bottle Coffee** is there twice on Jul 2. Both may be real. (three or more times: … is there 3 times on Jul 2. All of them may be real.) |
| `Unclear`, several | **2** transactions are there more than once. They may all be real. |
| `Settled` | Nothing looks entered twice. |
| `None` | No answer; the empty view speaks. |
| with `?document=` | the same, about that file, then: This is about June.csv only. |

"Too low" counts the groups under "Probably entered twice", up to today, over all accounts. No attention entries: the list is what needs a decision. Links under the answer: Transactions; with `?document=`, Back to June.csv and, when `Page.Others` is not 0, Show all duplicates.

## 3. Wireframes

```
PHONE, 360 px                          A GROUP (drawer from the bottom)       THREE ENTRIES, one real
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ CashFlux                         🔔│ │ DoorDash Wingstop                ✕ │ │ Corner Market                    ✕ │
│ Duplicates                         │ │ One was typed in, the other came   │ │ They came in different ways. Look  │
│ DoorDash Wingstop, $38.49 on       │ │ from June.csv. You owe $1,848.20   │ │ at each one. Everyday Checking     │
│ Jun 21, was probably entered twice.│ │ on Rewards Card now, and $1,809.71 │ │ holds $2,431.18 now, and $2,462.93 │
│ Transactions                       │ │ after merging.                     │ │ after merging.                     │
│ ┌────────────────────────────────┐ │ │ ┌────────────────────────────────┐ │ │                                    │
│ │ Probably entered twice  1      │ │ │ │⚠ You set this balance yourself │ │ │ Which ones are the same payment?   │
│ │ DoorDash Wingstop       −$38.49│ │ │ │  on Jul 1. Check it after      │ │ │ ☑ Entry 1                          │
│ │ 2 entries  Jun 21  Rewards Card│ │ │ │  merging.     [Update balance] │ │ │   Typed in                         │
│ │ One was typed in, the other    │ │ │ └────────────────────────────────┘ │ │ ☑ Entry 2                          │
│ │ came from June.csv.            │ │ │ The entries                        │ │   From June.csv                    │
│ │        [Compare]   Keep both   │ │ │ Entry 1                            │ │ ☐ Entry 3                          │
│ ├────────────────────────────────┤ │ │ Typed in                           │ │   From June.csv                    │
│ │ Might both be real  1          │ │ │ Entry 2                            │ │                                    │
│ │ Blue Bottle Coffee       −$5.00│ │ │ From June.csv                      │ │ Kept from both                     │
│ │ 2 entries  Jul 2  Checking     │ │ │                                    │ │ The entries say the same about     │
│ │ They come from the same file,  │ │ │ Which one is right?                │ │ everything.                        │
│ │ June.csv. A bank lists each    │ │ │ Category                           │ │                                    │
│ │ payment once.                  │ │ │ ◉ Dining             Entry 1       │ │                                    │
│ │        [Compare]   Keep both   │ │ │ ○ Groceries          Entry 2       │ │                                    │
│ ├────────────────────────────────┤ │ │ Kept from both                     │ │                                    │
│ │ › Kept as separate  4          │ │ │ 1 receipt            From entry 1  │ │                                    │
│ └────────────────────────────────┘ │ │ Tag work             From entry 2  │ │                                    │
│                                    │ ├────────────────────────────────────┤ ├────────────────────────────────────┤
│ Home  Transactions  Add  Budgets  …│ │ [Merge into one]  [Keep both]      │ │ [Merge 2 into one]  [Keep all 3]   │
└────────────────────────────────────┘ └────────────────────────────────────┘ └────────────────────────────────────┘

WIDE, 1280 px, a group open
┌ rail ────────┬──────────────────────────────────────────────────────────┬─────────────────────────────────────────┐
│ Home         │ Duplicates                                               │ DoorDash Wingstop                     ✕ │
│ Transactions │ DoorDash Wingstop, $38.49 on Jun 21, was probably        │ One was typed in, the other came from   │
│ …            │ entered twice.   Transactions                            │ June.csv. You owe $1,848.20 on Rewards  │
│              │ ┌──────────────────────────────────────────────────────┐ │ Card now, and $1,809.71 after merging.  │
│              │ │ Probably entered twice  1                            │ │ The entries                             │
│              │ │ DoorDash Wingstop      −$38.49  [Compare]  Keep both │ │ Entry 1            Typed in             │
│              │ │ 2 entries  Jun 21  Rewards Card                      │ │ Entry 2            From June.csv        │
│              │ │ One was typed in, the other came from June.csv.      │ │ …          [Merge into one]  [Keep both] │
└──────────────┴──────────────────────────────────────────────────────────┴─────────────────────────────────────────┘
```

A wide window adds the rail, the row's buttons beside the amount, and the list beside the drawer. Nothing is only there.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`, no `Main`, no `Scope`. `ViewOnly` | `CanEdit` | |
| List | `design.Rows` with `Groups` "Probably entered twice", "Might both be real", "Kept as separate"; an empty one is left out. `OnFold`: the last one starts `Folded`, kept until the page is left | `Likely`, `Unclear`, `Kept` | |
| Row | `Title` with `Href` `?open=<id>`; `Total` with `Signed`, tone `Good` for income; `Facts` number of entries, day, account; `Note` the reason (`why.*`) | `Group` | |
| Buttons of a row | "Compare" (`Outline`, the same as the title) and "Keep both" or "Keep all 3" (`Ghost`). In "Kept as separate": "Ask again" (`Ghost`) | `Entries` | `KeepApart`, `AskAgain` |
| A group | `design.Drawer`, inside it `design.Load` of `Compare`, and `design.Record` with `ActionsLast` (section 9) | `Comparison` | |
| Its answer | the reason, then what happens to the balance (`effect.*`), then a fund that gets money back. Announced when the ticks change it | `Why`, `Effect`, `Funds` | |
| Its attention | `Reopens`: opens a match again. `SetByHand`: the balance was typed in after these entries. Both `Watch` | `Reopens`, `SetByHand` | "See statement" → `/accounts?match=<account id>`; "Update balance" → `/accounts?confirm=<account id>` |
| The entries | `design.Rows`, `Plain`: "Entry 1", linked to `/transactions?open=<id>`; facts: source, statement it is ticked on. From three entries, the section is called "Which ones are the same payment?" and each has a `Row.Tick`; ticked at first are those of `Comparison.Suggested` | `Copies` | another `Compare` |
| Which one is right? | one `kit.RadioGroup` (`RadioStack`) for each question: `Legend` the field, `Label` the value, `Description` the entries that say so. `When` there are questions | `Questions`, chosen first: `Chosen` | goes with `Merge` |
| Kept from both | `design.Rows`, `Plain`: what it is, and from which entry. One sentence when there is nothing to carry over and nothing to choose | `Carried` | |
| Buttons | "Merge into one" and "Keep both". The first is primary in a `Likely` group, the second in an `Unclear` one. From three entries, "Merge 2 into one" and "Keep all 3"; merging is disabled below two ticks, and says so | `Likely` | `Merge`, `KeepApart` |

**No list of what is lost, because nothing is**: what only one entry knows is kept, and where they disagree the person has chosen. Notes that differ are both kept, one below the other.

**The drawer is the confirmation (#489 asks to keep one).** It states the balance before and after, and nothing merges from the list. The buttons run at once, with Undo for 8 seconds; after that Activity can undo it.

**Focus.** Opening gives it to the first entry. After merging or keeping, the drawer closes and the row's neighbour has it, or the heading of the next group, or the page's title.

## 5. States

- **Loading**: three lines; in the drawer six. **Failed**: `design.Load`, in the list and in the drawer apart.
- **Empty** (`None`): what counts as a copy, that transfers are not looked at, and "Go to transactions". With `?document=`: "Nothing in June.csv was entered twice", and "Show all duplicates" when there are others. **Settled**: the answer and the folded last group.
- **View-only**: no buttons, ticks or choices. Questions are shown as rows: "Category", "Dining in entry 1", "Groceries in entry 2". The balance after merging is not shown.
- **Conflict**: an entry was changed or a further copy came in. Nothing is merged; the message says so, the drawer shows the new state and keeps choices that still exist.
- **Gone**: the group was settled elsewhere. The drawer says "This is settled" and has "Close".
- **Partial**: the balance cannot be worked out: the drawer says by how much merging changes it instead. **Planned**: the entries are dated later than today: today's balance stays, and the drawer names the day and the change.

## 6. What changed

| Before | Now |
| --- | --- |
| "3 possible duplicate entries across 2 groups" and a hint; groups of one day change places | The sentence, and two groups by how likely it is, in a fixed order |
| Nothing about the balance, and no reason | The balance before and after for exactly the entries that are ticked; on the row, where they came from |
| Real look-alikes come back for ever | "Keep both" settles it; "Kept as separate" shows them and can ask again. A further copy brings the group back |
| "Keep this one", "First entry is kept" | Dropped: which record survives means nothing to a person. They choose the category or description that is right |
| "Differs on: category, note" | A choice for each field that differs, now also split, whom it was for, goal, holding, left out of reports and own fields |
| "Merge also keeps: …" | "Kept from both", with the entry it comes from, and now also links to an event, a bill, a refund, an order or a debt payment |
| "Delete duplicate", and a question before it and before merging | Deleting is dropped: it is a merge that loses the receipt. To delete an entry with all it has, open it in Transactions. In place of the question: the drawer, and Undo |
| Dialog on Transactions, and one limited to a statement | This page with `?open=` or `?document=`; it survives a reload |
| Line for each entry with account, date, category, tags, note, receipts | Only what differs or is carried over. All of it is one press away, on the entry |

`ReviewQueue`, named in #489, is not used: it collects decisions to save them together and takes values as text only, while here each decision runs at once with Undo, as on every register.

## 7. Addresses and keys

`/duplicates`, `?document=<id>` (groups with at least one entry from that file), `?open=<transaction id>`: **any** entry of a group opens it, so that a mark on a transaction can lead here without knowing the group. An id that is in no group shows "This is settled".

Links that lead here: Transactions, its mark on a row (`?open=<id>`) and its More menu; the review inbox (`?open=<id>`); Documents, after an import (`?document=<id>`); Home, "Worth checking" (`?open=<id>`). Arrows move between titles, Enter opens, Escape and Back close. `n` and `/` do nothing here. A radio group is one stop of the Tab key. The buttons at the bottom edge of the drawer come last in the markup too.

## 8. Copy

Keys start with `web.duplicates.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Duplicates<br>`list` Transactions that may be there twice<br>`link.transactions` Transactions<br>`link.file` Back to {file}<br>`link.all` Show all duplicates |
| answer | `answer.likely.one` {name}, {amount} on {day}, was probably entered {count} times. (`.two` … was probably entered twice.)<br>`answer.likely` {count} transactions were probably entered more than once.<br>`answer.low` They make your balances {amount} too low.<br>`answer.high` They make your balances {amount} too high.<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.noRate` How much that changes your balances is not known, because {currencies} has no exchange rate.<br>`answer.unclear.two` {name} is there twice on {day}. Both may be real.<br>`answer.unclear.one` {name} is there {count} times on {day}. All of them may be real.<br>`answer.unclear` {count} transactions are there more than once. They may all be real.<br>`answer.settled` Nothing looks entered twice.<br>`answer.file` This is about {file} only. |
| groups | `group.likely` Probably entered twice<br>`group.unclear` Might both be real<br>`group.kept` Kept as separate |
| row | `entries` {count} entry / {count} entries<br>`do.compare` Compare<br>`do.keep` Keep both<br>`do.keepAll` Keep all {count}<br>`do.ask` Ask again |
| why | `why.typedAndFile` One was typed in, the other came from {file}.<br>`why.twoFiles` One came from {file}, the other from {other}.<br>`why.billAndFile` One was added by a bill, the other came from {file}.<br>`why.billAndTyped` One was added by a bill, the other was typed in.<br>`why.assistant` One was added by the assistant.<br>`why.typed` They were typed in by hand.<br>`why.sameFile` They come from the same file, {file}. A bank lists each payment once.<br>`why.matched` They are part of the match with your {day} statement, so the bank knows each of them.<br>`why.bills` Each of them paid a bill of its own.<br>`why.mixed` They came in different ways. Look at each one.<br>`why.unknown` Nothing shows where they came from.<br>`file.unnamed` a file |
| effect | `effect.holds` {account} holds {before} now, and {after} after merging.<br>`effect.owes` You owe {before} on {account} now, and {after} after merging.<br>`effect.turns` {account} goes from {before} to {after}.<br>`effect.planned` Your balance today stays as it is. On {day}, {account} will be {change} higher. (`effect.plannedLow` … lower.)<br>`effect.unknown` The balance of {account} cannot be worked out. Merging makes it {change} higher. (`effect.unknownLow` … lower.)<br>`effect.fund` {fund} gets {amount} back. |
| attention | `reopens` These entries are part of the match with your {day} statement. Merging opens that match again.<br>`reopens.do` See statement<br>`byHand` You set this balance yourself on {day}. Check it after merging.<br>`byHand.do` Update balance |
| entries | `entries.title` The entries<br>`entries.which` Which ones are the same payment?<br>`entry` Entry {number}<br>`entry.tick` Entry {number} is the same payment<br>`from.file` From {file}<br>`from.typed` Typed in<br>`from.scan` From a scanned receipt<br>`from.bill` Added by a bill<br>`from.assistant` Added by the assistant<br>`from.unknown` Source not known<br>`ticked` Ticked on the {day} statement<br>`cleared` Ticked as cleared |
| choosing | `differ` Which one is right?<br>`differ.said` Entry {numbers} / Entries {numbers}<br>`differ.shown` {value} in entry {numbers}<br>`field.category` Category<br>`field.description` Description<br>`field.members` For<br>`field.goal` Paid from the goal<br>`field.holding` Paid out by<br>`field.bill` Pays<br>`field.reports` Counts in budgets and reports<br>`value.split` Split: {names}<br>`value.yes` Yes<br>`value.no` No |
| kept | `kept` Kept from both (`kept.all` Kept from all of them)<br>`kept.from` From entry {numbers} / From entries {numbers}<br>`kept.same` The entries say the same about everything.<br>`kept.receipts` {count} receipt / {count} receipts<br>`kept.tag` Tag {name}<br>`kept.note` Note: {text}<br>`kept.value` {field}: {value}<br>`kept.cleared` Ticked as cleared<br>`kept.event` Part of {name}<br>`kept.billPaid` Paid {name}<br>`kept.refund` Linked to a refund of {amount}<br>`kept.order` Part of an order<br>`kept.debt` Payment on {name} |
| buttons, messages | `do.merge` Merge into one<br>`do.mergeSome` Merge {count} into one<br>`do.mergeFew` Tick at least two entries to merge them.<br>`did.merge` Merged into one entry<br>`did.mergeRest` Merged into one entry. The rest stays as it is.<br>`did.keep` Kept as separate. Your balances stay the same.<br>`did.ask` Back in the list<br>`changed` One of these entries was changed just now. Look again before you merge. |
| nothing there | `empty.title` Nothing looks entered twice<br>`empty.text` Two transactions count as copies when their account, day, amount and payee are the same. Transfers are not looked at here.<br>`empty.do` Go to transactions<br>`empty.file` Nothing in {file} was entered twice<br>`settled.title` This is settled<br>`settled.text` The entries were merged, kept as separate, or changed.<br>`settled.do` Close |

## 9. Missing

**Kernel, `duplicates.API`** (#487), all of it. The rule for what is a copy stays that of the baseline, without balance corrections.

```go
type API interface {
	// Page returns what may be there twice, over the whole household, in a fixed order.
	Page(ctx context.Context, view View) (Page, error)
	// Compare returns the group a transaction is in and what merging does. TickedIDs are the entries to
	// merge; nil takes the suggested ones. kernel.ErrNotFound when the transaction is in no group.
	Compare(ctx context.Context, transactionID string, tickedIDs []string) (Comparison, error)
	// Merge makes one entry of several in one commit, moves every link, receipt and tag to it, gives
	// funds back what was taken twice, and reopens the match the entries were part of. The entries of
	// the group that are not named are kept as separate.
	Merge(ctx context.Context, m Merge) (kernel.Receipt, error)
	// KeepApart records that the entries are different payments. A further copy asks again.
	KeepApart(ctx context.Context, group []Entry) (kernel.Receipt, error)
	// AskAgain takes that back for the group of the transaction.
	AskAgain(ctx context.Context, transactionID string) (kernel.Receipt, error)
}
type View struct{ DocumentID string }
type Page struct { Today time.Time; CanEdit bool; File string; Others int; Answer Answer; Likely, Unclear, Kept []Group } // Others: groups the document leaves out
type Answer struct { Case Case; Count int; First Group; Extra Extra } // Case: likely unclear settled none
type Extra struct { Total kernel.Total; Off Off } // Total never negative; Off: low high even unknown
type Group struct {
	ID, Name, AccountID, Account string; Day time.Time; Amount money.Money
	Entries []Entry; Why Why; File, OtherFile string; Statement time.Time // what Why needs
}
type Entry struct { TransactionID string; Stamp kernel.Stamp }
type Comparison struct {
	Group; Likely, CanEdit bool; Copies []Copy; Suggested []string
	Effect Effect; Funds []Fund; Reopens, SetByHand time.Time; Questions []Question; Carried []Carried
}
type Copy struct { Entry; Source domain.TxnSource; File string; Cleared bool; Statement time.Time }
type Effect struct { Case EffectCase; Before, After, Change money.Money; Higher bool; From time.Time } // Case: holds owes turns planned unknown, or none below two ticks; owed amounts and Change are never negative
type Fund struct { GoalID, Name string; Back money.Money }
type Question struct { Field Field; Label string; Options []Option; Chosen string } // Label of an own field; Chosen is a transaction id
type Option struct { TransactionIDs []string; Value Value }
type Value struct { Text string; Names []string; Split bool; On *bool }
type Carried struct { Kind CarriedKind; Field Field; Label string; Value Value; Amount *money.Money; Count int; TransactionIDs []string }
type Merge struct { Group []Entry; TickedIDs []string; Right map[string]string } // field to the id of the entry that is right; conflict when the group is not complete any more
```

- `Likely` is one typed in, added by a bill or by the assistant and one from a file, or two files. `Unclear` is the rest, and always: all from one file, all ticked on a matched statement, each with a bill of its own.
- A person's "keep both" must count everywhere: the number and the mark on Transactions, the inbox, Home and the assistant. So which groups are open belongs in a pure package (`dedupe`), used by all of them.
- #579, #582 and #583 are fixed by `Merge`. #582 also needs the goals area; reopening a match needs a function shared with accounts.

**Shared parts.** `RecordOpts.ActionsLast bool`: the buttons come after the sections and stay at the bottom edge of the drawer. Here one decides after reading; above the sections, "Merge" would come before the choices it depends on.

**For the coordinator.** `document=<id>` in the table of address words. The rail marks Transactions as current on `/duplicates`. **Other pages:** `/transactions?open=<id>`, `/documents?open=<id>`, `/accounts?match=<account id>` and `/accounts?confirm=<account id>`, the last two as in the design of Accounts.

**Later, not in this design.** A dinner typed in on the 3rd and booked by the bank on the 5th, and a transfer entered twice, are not found, as today. **Widgets, Werks**: nothing.
