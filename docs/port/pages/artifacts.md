# Artifacts: what the page does today

Route `/artifacts`, in the menu under Tools as "Artifacts", with the line "Images and datasets for your pages". Code: `internal/screens/artifacts.go`, `artifact_image.go`, and the rename form in `dataedit_forms.go:591`. Logic: `internal/artifactview` (counts), `internal/artifacts` (kinds, tables, sizes), `internal/artifactstore` (contents), `internal/appstate/artifact_ops.go`. Read from the code on 2026-12-22; nothing was run or measured.

## What it is for

A list of every file CashFlux keeps, and how much space they take. A person can add a picture or a table, rename, download and delete.

## Where files come from, and who uses them

| Way in | Kind | Limit | Checked by `docfile`? | Used by |
| --- | --- | --- | --- | --- |
| Upload image, here | `image` | 10 MB | no, any `image/*`, SVG too | a picture on a custom page |
| Import CSV, here | `csv` | 25 MB | no | a table on a custom page |
| Receipt, in a transaction (`transaction_edit_form.go:463`) | `image` | 10 MB | no | that transaction, any number each |
| Document of an account (`kernel/accounts/documents.go`) | `image`, `document` | 20 MB | yes | that account, with a label and a day it runs out |
| Photo of a goal (`goals_image.go:67`) | `image` | 10 MB | no | that goal |
| Copy of an imported PDF, when ticked in Documents (`import_status.go:109`) | `pdf` | 23 MB | no | nothing: neither file nor import knows of the other |

`json` exists as a kind, but nothing makes one.

A file is a record (`domain.Artifact`: id, name, kind, media type, size, day added, columns and rows of a table, or a `BlobRef` to the server's copy) and its contents. Contents of `image`, `pdf` and `document` are encrypted in IndexedDB under the file's id, shared by all workspaces; without IndexedDB they stay in the record. Older unencrypted contents are encrypted at the first read (`artifactstore/encrypted.go:55`), and a failure makes the read fail. A table lives in its record only.

## From top to bottom

1. **Your files**: "{n} files · receipts and datasets, stored locally"; under "On this device" one large size; a bar; "Saved images: {a} · {b} total", or "Local storage in use: {b}" when a is 0.
   - Large size and b: the length of the exported records plus a. a: what the browser says the whole site uses.
   - The bar is full at 10 MB and changes tone above 80% (`artifacts.go:571`).
2. **Counts**, each only above 0: Images, Datasets (every kind but image and pdf), Statements (`pdf`), Attached to transactions (files with at least one), Used by pages.
3. **A sentence**: "2 images and 1 dataset take 3.1 MB of this device's storage." From 45 MB (90% of 50 MB) also: "You're close to the practical limit — consider exporting a backup and clearing old receipts." Without files: "Nothing stored yet — upload a receipt image or import a CSV dataset below."
4. **In the vault**: Upload image (main button), Import CSV, a line of explanation, then the files.

**A row**: small picture (images only); name; "Referenced by 2 transactions" or "Not referenced by any transaction"; "Used by 1 custom page"; kind, for tables "csv · 6 rows", and size; "Uploaded Jun 22, 2026"; for a table its headings and **first three rows**. Buttons: Rename, and a menu with Download and Delete.

**Order**: by record id, which is random. Ten per page, with previous, next and "1 to 10 of 23". No search, no filter, no sorting. The first three rows are drawn at once, the others after the first paint.

## Actions

| Action | What happens |
| --- | --- |
| Upload image | One file. Contents are stored first, then the record. No message on success |
| Import CSV | The first row gives the headings; rows are padded or cut to that width, cells trimmed. An empty or unreadable file shows the technical error |
| Rename | A dialog with one field. An empty name closes it and changes nothing |
| Download | The stored contents; a table is written anew as CSV. "Couldn't download {name} — its data isn't available on this device." |
| Delete | Refused with a message while a custom page uses the file. Otherwise asks "Delete the file …? This can't be undone." Transactions, accounts and goals are not mentioned |

A file cannot be opened from here, and cannot be attached to anything.

## States

- **Loading**: none. Pictures appear when they are decrypted.
- **Empty**: "No artifacts yet. Upload an image or import a dataset."
- **Contents missing or damaged**: no picture and no word about it; found out by pressing Download. A picture whose size differs from the record is not shown, but can be downloaded. A picture the browser cannot draw shows a symbol. Settings, Data lists the missing files by name and warns that a backup would lack them. `App.RestoreArtifactBytes`, which puts a file back, is not called by any screen.
- **Records unreadable**: one line instead of the page.
- **Too large**: "This file is too large. Choose a file no larger than 10 MB."
- **Storage full**: the browser's error text.
- **Read-only member**: sees all buttons; pressing one shows an error.
- **Viewing as** a member changes nothing here.

## Addresses, keys, memory

No parameters, no shortcuts, nothing remembered. Links here: "past imports" in the review step of Documents, and the assistant's answers from tables, which cannot name the file.

## The sample household

Five receipts, each the first twelve bytes of a PNG that no browser can draw, so they show the symbol; ten tables; six charts as SVG. Two custom pages use files. Its tables have no stored size, so their rows say "0 B".

## Documents and this page

Documents (`/documents`, not in the old menu) reads a statement or a receipt and turns it into transactions. It keeps a history of imports: name, day, rows, and the values read, not the file. A person who looks for "that statement" therefore finds the import there and, if they ticked "save a copy", the file here, with no link between them.

## Defects and confusing behaviour

Filed:

- #601 deleting a file leaves its contents on the device, and unused files pile up.
- #603 the storage figure counts the app itself, counts the records twice, and the bar and the warning use different limits. **This is the "storage used" the baseline issue asks for: do not copy it.** Storage by type was never shown.
- #605 files of accounts and goals look unused; files in use can be deleted; several counts are wrong; the page promises that uploads can be attached.
- #606 a table that is downloaded is not the file that was uploaded, and cells can be lost.

Left for the new page:

- Three names for one thing: artifact, file, vault; and "dataset" for a table.
- The same size three times on one screen, but no way to see which files take it.
- Names such as "IMG_2231.jpg" say nothing, and the row does not say which purchase it belongs to.
- "Uploaded", "rows", "page" and the kinds are not translated.
