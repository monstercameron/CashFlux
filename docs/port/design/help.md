# Help

Baseline: [pages/help.md](../pages/help.md). Issues: #449 (page), #450 (phone). Defects this page settles for its part: #614, #615.

## 1. Question and kind
**How do I do this, or what went wrong?** A **settings** page: an index beside sections. People come with one question and want to leave with a link to the right place. On an ordinary day that is "how do I import from my bank"; on a bad one "this figure is wrong" or "I deleted something".

So the page is a list of real questions with short answers, a search over them, and in each answer a link that opens the place itself. It explains what a button cannot: it is not a tour of the pages. An answer has at most three sentences.

**Help and About stay two pages.** Help answers "how do I"; About says what CashFlux is, what happens to people's data, and which version this is. A promise about data stands once, on About, and Help links to it: today the two disagree (#614). `/privacy` leads to About already.

## 2. The answer
Help knows one thing about the household: whether its first steps are done. The kernel's `Page.Steps` picks the sentence.

| State | Sentence |
|---|---|
| Nothing done | Add an account to see what you can spend. |
| Some steps open | 2 of 4 steps are done. Next, set a budget. |
| Accounts, but every one archived (#738) | Every account is archived. The step "Add an account" is open, and below the steps is "Bring one back" → `/accounts?archived=1` instead of "Set up CashFlux" |
| All done; hidden on Home; view-only; sample data | What do you need help with? |
| Not known yet, or not readable | No sentence. The page starts with the search field. |

The sentence has no link: the first steps right below have them.

"Everything is set up" would be an answer nobody asked for, so the page asks instead. Nothing here needs attention.

## 3. Wireframes
```
360 px, /help                         360 px, /help?view=money&open=currency
┌────────────────────────────────┐    ┌────────────────────────────────┐
│ Help                           │    │ ‹ Help                         │
│ 2 of 4 steps are done.         │    │ Accounts and transactions      │
│ Next, set a budget.            │    │ ┌────────────────────────────┐ │
│ [Search help                 ] │    │ │ How do I bring in trans-   │ │
│ First steps                    │    │ │ actions from my bank?    ⌄ │ │
│ ┌────────────────────────────┐ │    │ ├────────────────────────────┤ │
│ │ Add an account        Done │ │    │ │ Why does a total leave     │ │
│ │ Add a transaction     Done │ │    │ │ something out?           ⌃ │ │
│ │ Set a budget             › │ │    │ │ An amount in another       │ │
│ │ Set a goal               › │ │    │ │ currency needs an exchange │ │
│ └────────────────────────────┘ │    │ │ rate before it can …       │ │
│ ┌────────────────────────────┐ │    │ │ Exchange rates             │ │
│ │ Getting started          › │ │    │ └────────────────────────────┘ │
│ │ Accounts and transactions› │ │    │                                │
│ │ …                          │ │    │                                │
└────────────────────────────────┘    └────────────────────────────────┘
```
The index, the way back to it and the order on a phone are those of `design.PageOpts.Topics`, the same as in Settings. From 768 px both stand beside each other, "Getting started" is open, and the first steps are its first part:
```
│ Help                                                                                         │
│ 2 of 4 steps are done. Next, set a budget.                                                   │
│ [Search help                                                                               ] │
│▌Getting started             Getting started                                                  │
│ Accounts and transactions   First steps                                                      │
│ Budgets, bills and goals    ┌───────────────────────────────────────────────────────────────┐│
│ Household and devices       │ Add an account                                           Done ││
│ Your data                   │ …                                                             ││
│ Keyboard                    ├───────────────────────────────────────────────────────────────┤│
│ Report a problem            │ Where do I begin?                                           ⌄ ││
└──────────────────────────────────────────────────────────────────────────────────────────────┘
```
While searching, the results take the place of the section, on every width; on a phone they take the place of the index:
```
│ [import                    ✕ ] │
│ 2 answers for "import"         │
│ │ How do I bring in …  Accounts and transactions ⌄ │
│ │ How do I make a backup? …          Your data   ⌄ │
```

## 4. Parts
`Page(area help.API) router.PageFunc`. One `design.Read(ctx, area.Page)`. The questions are a table in `topics.go`: section, id, copy keys, links. Tests walk it.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`, title "Help"; no `Main`, no `Scope`, no `More`, no `ViewOnly`: there is nothing to do here that a viewer may not | | |
| Answer | `design.Opening` | `Page.Steps`, `Page.Next` | section 2 |
| Search | `kit.SearchField` "Search help", in `Topics.Above`. `design.Filters` switches `/` off while the address has an `open`, which here is an answer and not a drawer | | `?q=`, 250 ms after typing rests |
| Index and section | `design.PageOpts.Topics` | | `?view=` |
| Questions | `widgets.Panel` without a title, in it `widgets.Accordion`: `Flush`, `Multiple`, `HeadingLevel: 3`, `Marker: MarkerChevron`, `ExpandedIDs` from the address, an ID for each question. They open at once, without movement, until GoWebFrameWerks#238 is fixed: an answer that is open from the start could stay unseen | `topics.go` | opening sets `?open=<question>`, closing takes it out |
| An answer | `h.P(ds.Prose, kit.Msg(key).Node(ctx))` as on About, then its links as `kit.Link`, one below the other on a phone. To GitHub with `External` | | the page it is about |
| First steps, above the questions of "Getting started"; on a phone also below the search, unless they were put away on Home | `design.Rows`, title "First steps", four rows: an open step has `Href`, a done one `Reading` "Done", the same words as on Home. Left out in the states without a sentence, but shown when they are only hidden on Home. Below it, while there is no account, a link "Set up CashFlux" → `/setup` | `Page.Steps` | the addresses in section 7 |
| Results | heading (`h2`, `aria-live` polite) and one `widgets.Accordion`; under each answer a link to its section, "More: Your data", because a `Badge` beside the question leaves it no room with large letters on a phone; a single result is open. Drawn again only when the list of ids changes | `area.Find` | |
| No result | `widgets.EmptyState`, `Compact`, `Actions` | | Clear search; Report a problem → `?view=report` |
| Keyboard | groups by where a key works, each a `widgets.Panel` with a `widgets.Descriptions` `Inline`: what it does, and `kit.Kbd` with a spoken `Label` | `design.Shortcuts()` and the lists of section 7 | |
| Report a problem | two accordion questions like the others, then the link "About this version" → `/about` | | |

**Phone.** Index first, section second, questions as accordions (#450). "Keyboard" is left out of the index and the results when no fine pointer is there (`observers.MatchMedia(ctx, "(any-pointer: fine)")`); its address still works, for tablets with a keyboard. Every heading and link is at least 44 px high under a finger. **Wide** adds the index beside the section and nothing else; a line stays at most 70 characters.

## 5. States
- **Loading:** index, search and questions are there at once, since they are text. The answer and "First steps" appear when known, without skeletons: most households are done with them. **Failed:** the same page without the two. In "Getting started" the alert of `design.Load` says that the household could not be read, with "Try again"; that part alone waits. People come here when something is broken, so nothing else may depend on data.
- **Empty:** never. **No result:** above. **Partial, conflict:** not possible.
- **View-only:** no answer and no "First steps". The questions stay, and `role` explains why buttons are missing.
- **Offline:** all works but the links to GitHub, and the answers with such a link say that it needs a connection.
- **Unknown `view` or `open`:** the first section, nothing open. `?open=` alone finds its section by itself.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| "4 of 6", "Setup steps done" | The answer, only while a step is open |
| Checklist of six steps | "First steps", the four of Home. Currency, first day of the week and members are choices with a sensible start: Setup, which has the steps about facts, and the question `someone`. One definition for Home and Help (#615) |
| Open the guided setup | "Set up CashFlux" |
| "You're all set up — nice work" | Dropped: praise, and no answer |
| Chips "?", "Ctrl+K", "Works offline" | Section Keyboard; question `offline` |
| What's new, link to the changelog, what CashFlux is, version in the head | About, which has the version and the changelog but no summary of what is new. Help keeps the version where a problem is reported, with a link. The notice after an update should lead to `/about` |
| Getting started, Bringing in your data | `begin`, `import` |
| Budgets, goals & reports | `budget`, `over`, `goal`; which page answers what: `pages` |
| The Smart layer | `assistant`, what it sees. What it can change is added with the AI service (9d). The rest is explained where it is switched |
| Keyboard shortcuts, and the list behind "?" | Section Keyboard. "?" opens `/help?view=keys` instead of a layer of its own |
| Your privacy | `where` with a link to About; `passcode`, `backup` |
| Support & feedback | Report a problem, now also for security problems |
| Works offline | `offline`, with what does need a connection |
| All topics open at once | One section at a time, questions closed |
| `internal/help`, twelve unused questions | Deleted. Their subjects live on, rewritten; the wrong claims go |
| New | Search; an address for each question; `whose`, which Household leaves to Help; `balance`, `twice`, `currency`, `undo`, `bill`: what goes wrong most |

## 7. Addresses and keys
`/help` with `view=money|plan|household|data|keys|report` (without it "Getting started"), `open=<question>` and `q`. **Every question has a fixed id, so that other pages can link to it**: `/help?open=currency`. Choosing a section adds to the history. Opening a question and searching replace the entry: Back leaves the page, it does not close one answer after the other. Choosing a section ends a search. `/help` was the only old address and stays.

Focus: choosing a section moves it to the section's title; opening a question leaves it on the question. A link from another page opens the question, scrolls it to the top and puts the focus on it. In the search it stays in the field, and the number of answers is announced. After "Clear search" it goes to the field.

`/` goes to the search. There is no `n`.

Links of the first steps, as on Home: `/accounts?open=new`, `/transactions?open=new`, `/budgets?open=new`, `/goals?open=new`.

What Keyboard lists, only keys that work. **On most pages** what `design.Shortcuts()` has: `Ctrl+K`, `/`, `n`, `g`, `?`, `Esc`. **In a list** `↑` `↓` Move; `Enter` Open; `←` `→` Fold or unfold a group. **In a list you can select from** `Space` Select; `Shift+↑` `Shift+↓` Select several. **On a page with a month** `[` `]`. **On a transaction in the list** `c` `e` `r`. **On Duplicates** `M` `K` `S`. A page that gets keys of its own adds them to `keys.go`.

## 8. Copy
Keys start with `web.help.`. A question is `<id>.q`, its answer `<id>.a`, words people may type instead `<id>.words` (not shown). Page names are those of the menu. "Rests on" names what decides whether the text is right. **An answer says what the app does today, not what is planned**: each was compared on 22 December 2026 with the page it speaks about. Those marked **not yet** speak of something that is missing (9d).

| About | Key and text |
|---|---|
| page | `title` Help<br>`search` Search help<br>`topics` Topics<br>`start` Getting started<br>`money` Accounts and transactions<br>`plan` Budgets, bills and goals<br>`household` Household and devices<br>`data` Your data<br>`keys` Keyboard<br>`report` Report a problem |
| answer | `answer.none` Add an account to see what you can spend.<br>`answer.done` {count} of {all} steps is done. / {count} of {all} steps are done.<br>`answer.next.account` Next, add an account.<br>`answer.next.transaction` Next, add a transaction.<br>`answer.next.budget` Next, set a budget.<br>`answer.next.goal` Next, set a goal. |
| first steps | `steps` First steps<br>`step.account` Add an account<br>`step.transaction` Add a transaction<br>`step.budget` Set a budget<br>`step.goal` Set a goal<br>`step.done` Done<br>`steps.guide` Set up CashFlux |
| results | `found` {count} answer for "{text}" / {count} answers for "{text}"<br>`instead` Showing results for "{text}", when a misspelled word was read as another one<br>`none` Nothing here about "{text}"<br>`none.text` Check the spelling, or try a single word, such as "budget" or "import".<br>`none.clear` Clear search |
| keyboard | `keys.<where>`, `key.<what>` and `name.<sign>` in `copy.go` |
| version | `version` CashFlux {version}<br>`about` About this version |

| Id | Question | Answer, then its links | Rests on |
|---|---|---|---|
| **start** `begin` | Where do I begin? | Add the account you pay from, with today's balance. Then add what you spend, or bring in a file from your bank. A budget and a goal can wait until you have seen a month. → Set up CashFlux `/setup`; Import a file `/documents?open=new` | Accounts, Setup, Imports |
| `spend` | How does CashFlux know what I can spend? | It takes the money in your checking, savings and cash accounts. It subtracts the bills you still have to pay, the money for your goals, and what you want to keep back. Home shows the sum. → How this adds up `/?open=sum` | Home |
| `pages` | Which page shows what? | Home is about today. Budgets is about this month, Reports about where the money went, Net worth about what you own and owe, and Planning about what comes next. → Home, Budgets, Reports, Net worth, Planning | Home, Budgets, Net worth, Planning, Reports |
| `sample` | How do I get rid of the sample data? | Under "Set up CashFlux", choose "Start with your own". The sample household goes away, with anything you added to it. → Set up CashFlux `/setup` | Setup |
| **money** `import` | How do I bring in transactions from my bank? | On your bank's website, look for "Download" or "Export" and take OFX or QFX if you can, else CSV. Then choose "Import a file" here. What is already here is not added again, and you are asked about lines that are not clear. → Import a file `/documents?open=new` | Imports |
| `balance` | An account shows the wrong balance. What now? | Open Accounts, choose "Update balances" and type what your bank says. If you want to find the difference, open the account and choose "Match with a statement". → Update balances `/accounts?open=confirm` | Accounts |
| `move` | How do I record a card payment, or money moved between my accounts? | Choose "Move money" for both, so that neither counts as spending. Otherwise a card payment counts twice: once when you bought something and once when you paid the card. → Move money `/accounts?open=transfer` | Accounts |
| `twice` | The same payment is there twice. | Open it under Duplicates. You see where each entry came from and what merging does to your balance. Then choose "Merge into one", or "Keep both" if you really paid twice. → Duplicates | Duplicates |
| `currency` | Why does a total leave something out? | An amount in another currency needs an exchange rate before it can be added up. The page names what it left out. Add the rate once and it counts everywhere. → Exchange rates `/settings?view=currencies` | Settings |
| **plan** `budget` | How do I set a budget? | Choose "Add budget", then the categories it covers and an amount. Budgets shows what is left, and a mark on the bar shows where you should be by now. → Add budget `/budgets?open=new` | Budgets |
| `over` | I am over a budget. What can I do? | Choose "Move money" on that budget and take the amount from another one. This changes your plan only. No money moves at your bank. → Budgets | Budgets |
| `bill` | Does CashFlux pay my bills? | No. It reminds you and keeps track, but it cannot move money at your bank. Pay there, then choose "Mark as paid" here. → Bills & recurring | Bills & recurring |
| `goal` | How do I save for something? | Choose "Add goal", then an amount and, if you like, a day. Goals tells you what to set aside each month. Money you set aside can stay in its account, but no longer counts as free to spend. → Add goal `/goals?open=new` | Goals |
| **household** `someone` | How do I add somebody to the household? | Choose "Add person" under Household, and say whether they can edit or only look. You can then split costs and see what each person has. → Add person `/household?open=new` | Household |
| `whose` | What does it change whose account it is? | An account belongs to one person, to several in shares, or to everyone. Household and Net worth use this to show what each person has. It hides nothing: everybody in the household sees every account. → Accounts; Household | Accounts, Household, Net worth |
| `role` | Why can I look but not change anything? | You are set to "Can look". Only an owner of the household can change that. → Household | Household |
| `device` | Can I use CashFlux on my phone and my computer? | You can open it on both, but they do not share your data yet. That will need CashFlux Cloud, which is not available yet. → Plans | **not yet**: sync |
| **data** `where` | Where is my data? | In this browser, on this device, and nowhere else. This version does not save it yet: what you enter is gone when you reload or close the page. → Privacy and your data `/about` | **not yet**: saving (#695) |
| `backup` | How do I make a backup? | You cannot make one yet. You can take your transactions with you: choose "Download" in the menu of Transactions. That is a list for a spreadsheet, and it does not replace a backup. → Transactions | **not yet**: Settings, "Backup and files" |
| `undo` | I did something by mistake. Can I take it back? | Choose "Undo" in the message right after it. Later, find the change under Activity, which shows what will go back before you undo it. → Activity | Activity |
| `passcode` | Can I lock CashFlux with a passcode? | Not yet. Anybody who can use this device can open it. You can set a PIN for each person under Household, so that nobody picks the wrong name, but it does not protect the data. → Household | **not yet**: Settings, "Lock and sign-ins" |
| `assistant` | What does the assistant get to see? | It works out its answers on this device, and nothing is sent to anybody. You cannot connect an AI service yet, so it answers only what it can work out itself, such as what you can spend and which bills are due. → Assistant | **not yet**: Settings, "AI" |
| `offline` | Does it work without the internet? | Once it is open, yes. Opening it needs a connection, and so do links to other websites. | **not yet**: a service worker |
| **report** `bug` | Something is broken, or I have an idea. | Tell us on GitHub. You need an account there, a connection, and everybody can read it, so leave out names and amounts. → Report a problem `…/issues/new/choose`; See what others reported `…/issues` | |
| `security` | I found a security problem. | Please do not describe it where everybody can read it. Report on GitHub only that you found one, and leave out what it is. This needs an account there and a connection. → Report a problem `…/issues/new/choose` | **not yet**: a private way |

`…` is `https://github.com/monstercameron/CashFlux`. A link without an address in the table goes to the page of that name.

`words`, for example: `import` csv, bank, statement, upload, download, file; `balance` wrong, correct, reconcile; `move` transfer, credit card; `twice` duplicate, double; `currency` exchange rate, foreign, missing; `over` overspent, exceeded; `bill` pay, due, subscription; `someone` partner, family, member, share; `role` read-only, permission, viewer; `device` sync, cloud, phone, tablet; `backup` export, save, restore; `undo` delete, restore, mistake, history; `whose` owner, joint, shared; `assistant` ai, openai, key, privacy; `changes` ai, approve; `erase` wipe, reset, start over, delete; `bug` contact, support, feedback, feature.

## 9. Missing
**9a. Shared parts.** The index and the list of keys are there. The search is missing on a phone while a topic is open: `Topics.Above` leaves with the index.

**9b. `internal/kernel/help`**
```go
type API interface {
	Page(ctx context.Context) (Page, error)
	// Find returns the entries that match line, best first. Every word has to begin a word of the question, the words
	// to search by or the answer; capitals and accents do not matter. A question counts more than a word, a word more than an answer;
	// equals keep their order. An empty line finds nothing. A line that finds nothing because a word is misspelled is searched for again
	// with the nearest word.
	Find(ctx context.Context, line string, entries []Entry) (Found, error)
}
type Found struct {
	IDs     []string
	Instead string // the line that was searched for when a word was misspelled
}
type Entry struct { ID, Question, Answer, Words string } // in the reader's language: the page has the texts, the area the search
type Page struct {
	Steps   []Step // account, transaction, budget, goal. Empty for a viewer, for sample data and when all are done
	Next    StepID // the first open one, "" when Steps is empty
	Hidden  bool   // put away on Home: no sentence, but the list stays
}
type Step struct { ID StepID; Done bool }
```
- The four steps have one definition in the pure package `internal/setup`, used by the areas dashboard and help. Setup keeps its own five, which are about facts. Whether the sample is loaded has to be readable there.
- The old screen shows `Page.Steps` in the same commit, and `internal/help` is deleted.

**9c. A check over all pages.** `TestHelpNamesWhatIsThere` in `internal/webui` holds the answers against the words of the pages they speak about, and `tools/webpreview/pages/help.mjs` follows every link.

**9d. Answers that wait.** Whoever adds one of these changes the answer in the same commit; the text for afterwards is here.

| When this works | Answer | Then |
|---|---|---|
| Saving (#695) | `where` | In this browser, on this device. It leaves the device only if you turn on sync or let an AI service answer. |
| Backups in Settings | `backup` | Choose "Back up now" in Settings, and keep the file somewhere else than on this device. Clearing the browser's data deletes your household, and a backup is the way back. |
| Starting over in Settings | new `erase`, "How do I delete everything?" | Choose "Erase" in Settings. This cannot be undone. |
| The lock | `passcode` | The question becomes "What if I forget my passcode?" Nobody can recover it, because it is what your data is locked with. You can only start again and bring back a backup, so keep a recent one. |
| Sync | `device` | Yes, with sync. Which server and what it costs depends on #636 to #640. |
| An AI service | `assistant`, and new `changes`, "What can the assistant change?" | Nothing leaves this device until you agree. If a question cannot be answered here, you see first what would be sent, to whom, and the most it can cost. |
| Opening without a connection | `offline` | Yes, once it has loaded on this device. |
| A private way to report | `security` | Report it privately, so that it can be fixed before others know of it. |

`TestHelpNamesWhatIsThere` in `internal/webui` compares the quoted names of buttons and the labels of links with the words of the pages, and `tools/webpreview/pages/help.mjs` follows every link and looks for the button there. Every page can help: name the questions people will have in its report.

**9e. Widgets and Werks**: [GoWebFrameWerks#238](https://github.com/monstercameron/GoWebFrameWerks/issues/238), an answer that comes in with a movement can stay unseen.
