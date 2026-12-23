# Files
The address stays `/artifacts`; "artifact", "vault" and "dataset" are not used in any text. Issues #431, #432. Baseline: [pages/artifacts.md](../pages/artifacts.md).

## 1. Question and kind
**Where is that receipt or contract, and can I still open it?** On an ordinary day somebody photographs a receipt before losing it, or looks for a guarantee. On a bad day the insurer or the tax office wants a paper, the file does not open, or the device is full. A **register**.

Every week: add a photo, say what it belongs to. A few times a year: find one and download it. Once a year: throw out what nothing needs. People remember the shop and not `IMG_2231.jpg`, so **a row says what the file is for, and search finds a file by the shop, account or goal it belongs to**.

**The border with Documents.** Documents turns a statement into transactions: a task with an end. Files keeps papers: a place to come back to. People need both, but not two entries in the menu that sound the same.

| | Documents | Files |
| --- | --- | --- |
| Owns | reading, checking, importing, the history of imports | every kept file, whoever added it: finding, opening, naming, attaching, deleting, space |
| Does not | keep or delete files | read amounts out of a file, or make transactions |
| Link | its copy of a statement is a file here, and it says so | "Import as transactions" goes to `/documents?file=<id>`; a saved statement links to `/documents?open=<import id>` |

Both designs ask for the same: the menu calls Documents "Imports", and both entries stay. Accounts, Transactions, Goals and custom pages add and show their own files where they are used; Files is the one place that shows all of them.

## 2. The answer
From `Page.Opening`. The size is of the files alone, never of the app (#603).

| State | Sentences |
| --- | --- |
| Normal | Your **23 files** take up **41 MB**. Nothing uses 4 of the files. They take up 12 MB. → "Show the files that nothing uses" |
| All are used, or none is | … Each of them is used. / … Nothing uses any of them yet. |
| One | Your one file takes up **2.1 MB**. It is used. |
| Some cannot | **2 of your 23 files** cannot be opened on this device. |
| All cannot, for example on a new device | None of your **23 files** can be opened on this device. |
| Cannot know: the browser gives no access to the contents | You have **23 files**. This browser does not let CashFlux open them. |
| Empty | No answer. The empty view starts the first one. |

**Attention**, worst first, each only when true:
1. Red: "Garage lease.pdf is missing from this device." / "2 files are missing or damaged." → "Show" (`?open=<id>` for one, `?show=broken` for several).
2. Amber: "This device is nearly full." → "Show the largest" (`?sort=size`). From the browser's own limit, `Space.Nearly`.

Papers that run out soon are not repeated here: they are to-dos already. Their row says it.

## 3. Phone and wide
```
┌────────────────────────────────┐   ┌────────────────────────────────┐
│ Files                       (+)│   │ ✕  greenfield-receipt          │
│ Your 23 files take up 41 MB.   │   │ This is for Greenfield Market, │
│ Nothing uses 4 of the files.   │   │ −$142.80 on Jun 22.            │
│ [Filters]             [Select] │   │ [Download]  Attach   Rename  ⋯ │
│ December 2026  3               │   │ ┌────────────────────────────┐ │
│ ▣ IMG_2231              Dec 19 │   │ │         (picture)          │ │
│   Not used yet   3.4 MB        │   │ └────────────────────────────┘ │
│   Attach                     ⋯ │   │ Used for                       │
│ ▤ Home insurance         Dec 3 │   │ Greenfield Market     −$142.80 │
│   Joint Savings  0.4 MB        │   │ Everyday Card, Jun 22 Take off │
│   Runs out Jan 14            ⋯ │   │ Details                        │
│ June 2026  5                   │   │ Kind              Picture      │
│ ▣ greenfield-receipt    Jun 22 │   │ Size              1.2 MB       │
│   Greenfield Market, −$142.80 ⋯│   │ Added             Jun 22       │
│ [Show 20 more]                 │   │ File name  greenfield-receipt… │
└────────────────────────────────┘   └────────────────────────────────┘
┌ rail ─┬──────────────────────────────────────────────────────────────────────┐
│ …     │ Files                                                    [Add files] │
│       │ Your 23 files take up 41 MB. Nothing uses 4 of the files.            │
│       │ [Search files or what they are for        ] [Filters]       [Select] │
│       │ December 2026  3                                                     │
│       │ ▣ IMG_2231        Not used yet   3.4 MB               Dec 19 Attach ⋯│
│       │ ▤ Home insurance  Joint Savings  Runs out Jan 14  0.4 MB      Dec 3 ⋯│
│       │ Space on this device                                                 │
│       │ ▓░░░░░░░░░░░░░░░░░  96 MB of 2.1 GB, everything in CashFlux included │
└───────┴──────────────────────────────────────────────────────────────────────┘
```

A wide window adds: facts beside the name, the search field on the page, the drawer at the side. One column at every width.

## 4. Parts
| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`; `Main` "Add files" when `CanEdit` and there are files; no scope, no "More" | `Page` | `?open=new` |
| Picture | `design.Showpiece` with `SharesPicture`: "Pictures take up the most space", one bar by kind, largest first; choosing a part filters the list to that kind, and a row and its part light each other up. Only with two kinds or more | `Space.Kinds` | `?kind=` |
| Filters | `design.Filters`, `Search`, three filters: `show`, `kind`, `sort`; `Matches` "Show 5 files" | `Page.Found` | address |
| List | `design.Rows` with `Groups` from `Page.Groups`: a month when newest first, otherwise one group titled by its order. 20 rows, then `More` "Show 20 more". `Selection` | `Row` | title → `?open=<id>` |
| A row | `Picture`: a picture shows itself, small and read only when it comes near the window; any other file has the mark of its kind; `Title` name; `Facts`: first use, or "Not used yet"; "and 2 more"; "Runs out Jan 14" (Watch when `Soon`, Bad when `Over`); size; "Missing" or "Damaged" (Bad). `Reading`: the day it was added. `Actions`: "Attach" when it is not used, "Choose again" when it is missing; on a phone they are only in the menu, where a button would take a line of its own. `Menu`: Download, Rename, Attach, Delete (at once when not used, otherwise `?remove=<id>`) | | below |
| Several at once | `design.SelectionBar`: "Download", "Delete" | `Page.IDs` | `Remove`, refused as a whole when one is in use |
| Space | panel below the list: `kit.Meter` (`Max` 100) and its sentence, the look for leftover files, link "Save a backup" to `/settings?view=data&open=backup` | `Page.Space` | |
| A file, `?open=<id>` | `design.Drawer` with `design.Record`, inside an `h.Key` on state and uses, since its buttons depend on them | `File` | below |
| Adding, `?open=new` | `design.Drawer` with `design.PickFiles{Multiple: true}` (new, 9a). Each added file becomes a line with a link "Say what it is for" (`?attach=<id>`). "Done" closes | | `Add` |
| Attaching, `?attach=<id>` | `design.Editor`: `ChoiceInput` "It belongs to" (A transaction, An account), `PickInput` "Which one" by that choice | `Targets` | `Attach` |
| Renaming, `?edit=<id>` | `design.Editor`: `TextInput` "Name" | `File.Name`, `Stamp` | `Rename` |
| Deleting a file in use, `?remove=<id>` | every place that uses it as `design.Rows` with links, then "Delete the file" and "Keep it" | `File.Uses`, `CanRemoveUsed` | `RemoveUsed` with the places the person has read |
| Leftover files, `?open=leftovers` | `design.Drawer`: a sentence with their number and size, `design.Rows` (kind, size, day stored; "Download", "Delete"), "Delete all" for several, `design.ConfirmName` before anything is deleted | `Stray`, `StrayContents` | `DropStray` |
| Choosing again, `?restore=<id>` | `design.PickFiles` for one file | `File` | `Restore` |

**The drawer of a file**, in `Record`'s order:
1. Answer, from the first use: "This is for Greenfield Market, −$142.80 on Jun 22." / "This is kept with Joint Savings. It runs out on Jan 14." / "This is the photo of your goal Portugal." / "This is shown on your page Side hustle." / "This is a statement you imported on Dec 3." / "This is not used for anything yet."
2. Attention: "Its contents are missing from this device. Choose the file again, or open CashFlux where it was added." → "Choose again". Damaged: "Its contents are damaged and cannot be opened." → the same.
3. Main "Download"; when it cannot be opened, "Choose again" is main and Download is absent. Beside it "Attach", "Rename". Behind ⋯: "Import as transactions" for a table or PDF, "Delete".
4. Contents, without a heading: `design.FileView` for a picture; for a table `widgets.DataTable` with the first 50 rows, `NoStack: false`, and "50 of 312 rows"; for a PDF or anything else a line, "Download it to read it." Opening a PDF in a tab follows Werks#218.
5. "Used for": `design.Rows`, `Plain`, one row for each use with a link to the record, "Take off" for transactions and accounts, and "Change it there" (the link alone) for goals, pages and imports. Hidden when there are none.
6. "Details": kind, size, day added, original file name, rows and columns of a table.

**Adding.** From the drawer, or dropped anywhere on the page ("Drop to add"). Any number of pictures, PDFs, tables (CSV) or other papers, up to 20 MB each. `docfile.Check` judges all of them, wherever they are added; the four limits of today become one. One file after the other, so that memory holds one at a time. **On a phone there is "Take photo" beside "Choose files"**; each photo is saved before the next is taken. Photos are made smaller (2000 px) once Werks#219 exists; until then they are kept as they are. A file that fails stays in the list with its reason and "Try again"; the others go on.
**Deleting.** A file that nothing uses goes at once with Undo, no question. One that transactions, accounts or goals use first names each place, and then goes from all of them in one step; one Undo brings back the file and its places. One that a page, a tile, an import or something out of sight needs stays, and the drawer says why and leads there. Its contents leave the device in the kernel's sweep, after Undo is over.

**Leftover files.** Earlier versions kept the contents of deleted files (#601). CashFlux never deletes those by itself: "Look for leftover files", under the space panel and only for who may edit, opens a drawer that lists them. Each can be downloaded first. Deleting asks, because it cannot be undone. The search reads everything saved on the device, so it runs only when the drawer opens. When a saved value cannot be read, the drawer says so and lists nothing; while CashFlux is open in another window, nothing can be deleted. Without any file the panel is not there, and only the address opens the drawer.

## 5. States
- **Loading**: six rows. Small pictures fill in as they come into view; until then the symbol of the kind keeps their place. **Empty**: Title, text, "Add files". **Nothing matches**: "No file matches", "Clear filters".
- **Failed**: message with "Try again"; what was there stays. If only the contents cannot be reached, the list still shows, with the answer "This browser does not let …", without pictures, Download and Add.
- **Device full while adding**: the file stays in the list with "There is no room left on this device. Delete something, or free some space, and try again." Nothing that was there changes.
- **View-only**: the line in the head. Open and Download stay; Add, Attach, Rename, Choose again, Take off, Delete and Select go. **Conflict** (`Rename`): as in every `Editor`. `Attach` and `Take off` are safe to repeat and need none.
- **Partial**: the browser does not say how much room there is: no meter, only sizes by kind. **Gone**: `design.Gone`.
- **A picture the browser cannot draw**, such as HEIC in Chrome: "This picture cannot be shown here. Download it to see it."

## 6. What moved, merged or went away
| Baseline | Now |
| --- | --- |
| Upload image, Import CSV | One "Add files"; the kernel recognises the kind |
| Large size, bar, two sizes, sentence; limits of 10 and 50 MB | The answer, and "Space on this device", from one count and the browser's own limit |
| Advice to export a backup when nearly full | "Save a backup" in the panel, always |
| Counts of kinds and uses | Kinds in the picture. Uses are the choices of the filter; no counts |
| "Referenced by", "Used by custom page" | What it is for, by name, for all five kinds of use |
| First three rows of a table in the list | 50 rows in the drawer. In the list they made rows of different heights |
| Order by id, pages of ten | Newest first, by month; "Show 20 more" |
| Rename dialog; question before deleting; Download | A form in the drawer that refuses an empty name; Undo; still in the menu, and in the drawer |

New: search, filter, order; opening a file; attaching to a transaction or an account; missing files named, and choosing them again; several at once; Take photo. Nothing is dropped.

## 7. Addresses and keys
`/artifacts` with `q`, `show=transaction|account|goal|page|import|nothing|broken`, `kind=picture|pdf|table|other`, `sort=name|size` (left out: newest), and one drawer: `open=<id>`, `open=new`, `open=leftovers`, `attach=<id>`, `edit=<id>`, `restore=<id>`, `remove=<id>`. **Other pages link to one file with `/artifacts?open=<id>`**; the assistant does so for its sources. A form that was opened from a file leads back to it when it closes; one opened from the list leads to the list. "Say what it is for" after adding leads to the list too, where the other new files wait at the top. Keys: `n` adds, `/` searches, arrows, Enter and Space as in every register, Esc closes.

## 8. Copy
Keys start with `web.artifacts.`. Plural forms are written one / other. `{size}` comes from `design.Bytes`.

| About | Key and text |
| --- | --- |
| page | `title` Files<br>`add` Add files<br>`search` Search files or what they are for<br>`matches` Show {count} file / Show {count} files |
| answer | `answer` Your one file takes up {size}. / Your {files} take up {size}.<br>`answer.files` {count} file / {count} files<br>`answer.some` {broken} of your {count} files cannot be opened on this device.<br>`answer.none` Your one file cannot be opened on this device. / None of your {files} can be opened on this device.<br>`answer.closed` You have {files}. This browser does not let CashFlux open them. |
| attention | `alert.missing` {file} is missing from this device. / {count} files are missing or damaged.<br>`alert.damaged` {file} is damaged.<br>`alert.show` Show<br>`alert.full` This device is nearly full.<br>`alert.largest` Show the largest |
| filters | `show` Show<br>`show.all` All files<br>`show.transaction` For transactions<br>`show.account` For accounts<br>`show.goal` For goals<br>`show.page` On your pages<br>`show.import` Imported statements<br>`show.nothing` Not used<br>`show.broken` Cannot be opened<br>`sort` Order<br>`sort.newest` Newest first<br>`sort.name` Name<br>`sort.size` Largest first<br>`more` Show {count} more |
| facts | `for.transaction` {name}, {amount}<br>`for.account` {name}<br>`for.goal` Photo of {name}<br>`for.page` On {name}<br>`for.import` Imported statement<br>`for.nothing` Not used yet<br>`for.more` and {count} more<br>`until` Runs out {day}<br>`until.over` Ran out {day}<br>`missing` Missing<br>`damaged` Damaged<br>`unnamed` File without a name |
| actions | `attach` Attach<br>`rename` Rename<br>`download` Download<br>`delete` Delete<br>`again` Choose again<br>`import` Import as transactions<br>`off` Take off<br>`off.name` Take off {name}<br>`backup` Save a backup |
| one file | `is.transaction` This is for {name}, {amount} on {day}.<br>`is.account` This is kept with {name}.<br>`is.accountUntil` This is kept with {name}. It runs out on {day}.<br>`is.accountOver` This is kept with {name}. It ran out on {day}.<br>`is.goal` This is the photo of your goal {name}.<br>`is.page` This is shown on your page {name}.<br>`is.import` This is a statement you imported on {day}.<br>`is.nothing` This is not used for anything yet.<br>`is.missing` Its contents are missing from this device. Choose the file again, or open CashFlux where it was added.<br>`is.damaged` Its contents are damaged and cannot be opened. Choose the file again.<br>`toRead` Download it to read it.<br>`undrawable` This picture cannot be shown here. Download it to see it.<br>`rows` The only row / The first {shown} of {count} rows<br>`rows.all` All {count} rows |
| its sections | `uses` Used for<br>`uses.transaction` {account}, {day}<br>`uses.there` Change it there<br>`details` Details<br>`details.kind` Kind<br>`details.size` Size<br>`details.added` Added<br>`details.file` File name<br>`details.table` Rows and columns<br>`details.tableValue` {rows} by {columns}<br>`kind.picture` Picture<br>`kind.pdf` PDF<br>`kind.table` Table<br>`kind.other` Other |
| adding | `new.title` Add files<br>`new.text` Pictures, PDFs, tables and other papers, up to {limit} each.<br>`new.for` Say what it is for<br>`new.done` Done |
| forms | `attach.title` What is {file} for?<br>`attach.to` It belongs to<br>`attach.transaction` A transaction<br>`attach.account` An account<br>`attach.which` Which one<br>`attach.choice` {name}, {amount}, {day}<br>`attach.save` Attach<br>`name` Name<br>`name.save` Save name<br>`again.title` Choose {file} again<br>`again.text` It takes the place of the missing contents. Everything it is attached to stays. |
| messages | `did.added` File added / {count} files added<br>`did.attached` File attached<br>`did.off` File taken off<br>`did.renamed` Name saved<br>`did.restored` File is back<br>`did.deleted` File deleted / {count} files deleted |
| space | `space` Space on this device<br>`space.meter` {used} of {allowed}, everything in CashFlux included<br>`space.kind` {size} in {count} file / {size} in {count} files<br>`space.pictures` Pictures<br>`space.pdfs` PDFs<br>`space.tables` Tables<br>`space.others` Other files |
| leftover files | `leftover` Leftover files<br>`leftover.look` Look for leftover files<br>`leftover.count` {count} stored file belongs to nothing any more. It takes up {size}. / {count} stored files belong to nothing any more. They take up {size}.<br>`leftover.text` Earlier versions left files behind when what they belonged to was deleted. Look at them before you delete any: they cannot be brought back.<br>`leftover.earlier` Stored by an earlier version<br>`leftover.stored` Stored {day}<br>`leftover.unknown` File<br>`leftover.all` Delete all<br>`leftover.ask` Delete a stored file of {size}? / Delete {count} stored files of {size}?<br>`leftover.ask.text` They cannot be brought back.<br>`leftover.none` Nothing is left over<br>`leftover.none.text` Every file stored on this device belongs to something. |
| nothing there | `empty.title` Keep receipts and papers here<br>`empty.text` Take a photo of a receipt or add a contract. You can attach each one to a transaction or an account, and find it again by name.<br>`none.title` No file matches<br>`none.clear` Clear filters |

Problem codes in `internal/i18n`: empty, too large ("This file is larger than 20 MB."), a type that is not allowed ("Files that can run as a page, such as HTML and SVG, cannot be added.") A page or script that earlier versions kept can only be downloaded; an SVG drawing they kept is shown, only as a picture in an `<img>` and inside a frame of its own, so that nothing in it runs even when somebody opens the address of the picture ([#742](https://github.com/monstercameron/CashFlux/issues/742)). Further codes: no room, name missing, still in use ("{name} still uses it. Take it off there first."), and the notice that a file chosen again differs from the first one.

## 9. Missing
**9a. Shared parts**, most needed first. Accounts (documents), Transactions (receipts), Goals (photo), Documents and Studio need the first four as well.
```go
// internal/webui/design
type PickFilesOpts struct {
	Label kit.Text; Accept string; Multiple bool // Accept "" takes everything docfile allows
	// Add keeps one file. id comes from kernel.NewID and stays the same for "Try again".
	Add  func(ctx context.Context, id string, f PickedFile) (kernel.Receipt, error)
	Line func(id string) *widgets.Action // a link beside an added file; nil leaves it out
}
type PickedFile struct { Name, MIME string; Data []byte }
func PickFiles(ctx context.Context, o PickFilesOpts) h.Node // zone, "Take photo" under a coarse pointer (kit.FileField, Capture "environment"), a line for each file, one at a time
func FileInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *PickedFile, set func(*T, *PickedFile), accept string) widgets.FormField[T] // one file inside a form, for ?attach= on Accounts
type FileViewOpts struct { ID string; Name kit.Text; Load func(ctx context.Context, id string) (PickedFile, error) }
func FileView(ctx context.Context, o FileViewOpts) h.Node    // a picture in full; says when it is missing or cannot be drawn
func DownloadFile(ctx context.Context, f PickedFile) error   // device.DownloadBlob
Row.Picture *RowPicture // type RowPicture struct{ FileID string; Icon Icon }; read when it comes into view, from Runtime.Files
func Bytes(ctx context.Context, n int64) string              // as in the Admin design
```

**9b. Kernel port** (coordinator; `kernel/ports.go`, in `apphost` over `KeepFile`, `GetBlobForArtifact`, `DropFile`, and `web/storage.Estimate`):
```go
// Files keeps the contents of files on this device, outside the dataset. All workspaces share it.
type Files interface {
	Keep(ctx context.Context, fileID, mime string, data []byte) error  // ErrFull leaves everything as it was
	Read(ctx context.Context, fileID string) ([]byte, error)           // ErrNotFound, ErrDamaged
	Kept(ctx context.Context) (map[string]int64, error)                // sizes by id, without reading contents
	Drop(ctx context.Context, fileIDs ...string) error
	Room(ctx context.Context) (used, allowed int64, err error)         // 0, 0 when the browser does not say
}
```

**9c. `artifacts.API`** (#429) is `internal/kernel/artifacts/api.go`, and its comments are the specification. Changed since this design was accepted: a member sees a file when they may see what it belongs to, and `File.HiddenUses` counts the rest; `Order` is `Sort`; there is a state `unknown` for a browser that gives no access; `Sweep` is not in it, because no page calls it: the area drops contents by itself once Undo is over.

- One function lists the uses, for `Page`, `File`, `Remove` and `accounts`' `filesInUse` (#605); it belongs in `internal/artifactref`. An amount is the transaction's own, with its sign, never converted. A table keeps its file (#606), and its size is measured, not read from the record. `accounts.AttachDocument`, the receipts of Transactions and the photo of Goals should take the port instead of `Kept bool`, so that the page never handles where contents are.
- Documents keeps a statement through `Add` with `Draft.ImportID`, which is saved with the file; without it an imported statement always looks unused.
- **Other pages**: `/documents?file=<id>` and `?open=<import id>`; `/transactions?open=<id>`, `/accounts?open=<id>`, `/goals?open=<id>`, `/p/<slug>`; `/settings?view=data&open=backup`.

**9d. Libraries.** Filed: [Werks#218](https://github.com/monstercameron/GoWebFrameWerks/issues/218) show or open a file held as bytes: **without it, or a stand-in in `stopgap`, no stored picture can be drawn**; [Werks#219](https://github.com/monstercameron/GoWebFrameWerks/issues/219) make a photo smaller before reading it; [Widgets#217](https://github.com/monstercameron/GoWebFrameWidgets/issues/217) `Image` and `Lightbox` for pictures from the device: until then the drawer shows the picture without a viewer. **Sample data** for `cmd/cashflux-web`: a drawable receipt, a PDF, one file without contents, one that nothing uses. The sample's charts are SVG, which may not be added any more; they should become tables or PNG.
