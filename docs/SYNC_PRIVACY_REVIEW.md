# File sync and privacy review (2026-12-27)

The first part describes the app as it is now. The second part is about the app before it, which uploaded files. That app is no longer built, and its review of 2026-10-20 is kept here in short, because its servers can still hold what it sent.

## What the app does with files

**Records of files are synced. Their contents are not.** A file that somebody adds stays on the device where they added it. Another device learns its name, kind, size, day and digest, and what the file is attached to.

**The rows of a table are the exception.** When somebody adds a CSV file, the app reads its rows into the record, because tiles and pages show them. They are synced with the record and sealed like every record. The original file stays on the device like any other. A table of the earliest versions has no original, only its rows.

| Step | What happens | Where |
| --- | --- | --- |
| Adding | The contents go to the store for files on this device, and then the record is written. Contents and MIME type are sealed with the key of the device's protected storage and bound to the ID of the file. The store itself can read the ID, the size and the time. | `internal/kernel/files.go`, `internal/artifactstore`, `formal/artifacts/Files.tla` |
| Sending | Whole households and single changes leave the device without the contents of files, also when these are still in a record after a restore. What is sent is sealed with a passcode that the server does not get. The app never calls the server's service for files. | `ExportJSONForOthers` and `ChangesForOthers` in `internal/appstate` |
| Receiving | The record arrives without contents. When this device has the contents in its own record of the file, they stay there. The device notes for itself that the file came without them. | `ChangesForHere` and `KeepOwn` in `internal/appstate` |
| Showing | A file that came by sync is "on another device", which is no fault. A file that was here and is gone is "missing", and one whose contents have changed is "damaged"; both are told as a fault. When nothing is noted, for example of files from before the notes began, the app only says that the file is not on this device. | `internal/artifacts/places.go`, `internal/kernel/artifacts` |
| Backup and restore | A backup carries the contents of every file that this device can open, for all its households, and names those that it leaves out. It is only encrypted when somebody gives it a password. After a restore the contents are in the records first. The app then moves them to the store for files, and lets go of the copy in a record only after it has read the other one back. | `Backup` in `internal/device/files.go`, `internal/device/movefiles.go`, `formal/artifacts/MoveOut.tla` |
| Deleting | Contents that no record, no undo and nothing else on the device names are deleted later, and never while another window is open. Deleting the record on another device does not send anything about contents. | `TidyFiles` in `internal/kernel/files.go` |

The notes about where files are belong to the device. They are not synced and are in no backup. They hold a short hash of each file's ID and one letter.

What follows for people:

- To have a file on a second device, open it on the first one and add it there again, or carry it over in a backup.
- **Files are only as safe as the device they are on.** Sync is no backup of them. When that device is lost, so are its files, unless there is a backup. The app says so where sync is turned on.
- The server's copy of a household is sealed, and has no contents of files that this app added, except the rows of tables.

What whoever runs the server can read in this sync:

- the user name of the account, the names of its devices, and the network addresses in the list of sign-ins and other security events,
- the IDs of households, devices and changes, how many there are, and when each came,
- the size of each change and of the whole household.

What nobody can read there is the household itself. Records, amounts and notes are sealed with a passcode that the server does not get, and so are the name of a household and the names of files. The sealed name takes the same room whether it is short or long.

The passcode has at least 12 characters and is not one that everybody tries (`PassphraseProblem` in `internal/kernel/settings/passphrase.go`). When it changes, the server's changes, its copies and the name are sealed with the new one in one step (`internal/syncengine/reseal.go`, `formal/sync/Reseal.tla`). Copies that the operator of the server has made before stay as they were until the operator deletes them.

Settings, Sync says this in short, for people who have sync and for those who do not yet.

## Evidence

- `internal/websync/files_records_only_test.go`: two devices and a real server. The contents never reach the other device, neither beside the record nor in it, and nothing it does takes them away where they are. The rows of a table do reach it.
- `internal/appstate/ownfiles_test.go`: what leaves a device, what arrives, and what is noted.
- `internal/device/movefiles_test.go` and `internal/routines/files_test.go`: contents move out of the records after a restore, in any order of events.
- `internal/server/workspace_label_test.go`: the server refuses a household's name that is not sealed.
- `formal/artifacts/Files.tla` and `formal/artifacts/MoveOut.tla`, each with a broken configuration for every guard.

No test used the production server, an account of a customer or a customer's data.

## Limits

1. **Contents only on one device.** There is no way to send a file to another device except a backup. Syncing contents would need a design of its own: what the server may learn from sizes and equal files, a quota, and what happens when a file is deleted.
2. **The server's export is no backup.** `/v1/account/export` returns the snapshots of the app before this one and a list of its uploaded files without their contents. Of what the present app synced it says only how much there is and when it came, because the server cannot read it, and that a backup on a device takes the records along (`exportSealed` in `internal/server/export_sealed.go`).
3. **A backup without a password** can be read by whoever has it, files included.
4. **Size.** The app takes files of up to 20 MB.

## The app before this one

It uploaded files, and this part is about what that left behind.

- It encrypted each file with the App Lock passcode, uploaded the ciphertext under its SHA-256 hash, and put a reference to it into the record. A second device downloaded and decrypted it. The server got ciphertext and `application/octet-stream`, not the name or kind of the file.
- The server could read sizes, hashes, times and the IDs of accounts and workspaces, and the names of workspaces. An identical file uploaded twice from the same installation had the same hash, so the server could tell that the two were equal.
- Still earlier versions had uploaded files without encryption. That a household was encrypted afterwards did not prove that every old file, server backup or operator backup was erased.
- The server still has the service for these files (`/v1/blobs/{hash}`). It takes only sealed uploads and still gives out what is stored. The present app does not call it. Files that nothing refers to go when the operator runs the clean-up of `docs/SELF_HOSTING.md`; backups of the operator follow their own rules.
- Backups made by early versions could contain a key for the AI service. Treat them as sensitive.

Its evidence was in browser tests (`e2e/regression/sv0_*.spec.mjs`, `local_artifact_migration.spec.mjs`, `backup_multi_workspace_files.spec.mjs`), which drove that app and say nothing about the present one. For erasing a device see `docs/DEVICE_ERASURE_AUDIT.md`.

General design references: [OWASP Cryptographic Storage Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cryptographic_Storage_Cheat_Sheet.html), [OWASP HTML5 Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/HTML5_Security_Cheat_Sheet.html), and [MDN IndexedDB transaction durability](https://developer.mozilla.org/en-US/docs/Web/API/IDBTransaction/durability). The implementation and tests above are the evidence for CashFlux-specific claims.
