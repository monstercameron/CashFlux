// SPDX-License-Identifier: MIT

package kerneltext

// artifacts is what internal/kernel/artifacts says about files.
var artifacts = texts{
	"artifacts.problem.empty":        "This file is empty. Choose another one.",
	"artifacts.problem.tooLarge":     "This file is larger than %d MB. Choose a smaller one.",
	"artifacts.problem.unnamed":      "This file has no name. Give it one on your device, then choose it again.",
	"artifacts.problem.type":         "Files that can run as a page, such as HTML and SVG, cannot be added. Save it as a PDF or a picture first.",
	"artifacts.problem.picture":      "This picture is damaged or cannot be read. Choose another one.",
	"artifacts.problem.noRoom":       "There is no room left on this device. Free some space and try again.",
	"artifacts.problem.noRoomFor":    "There is no room for this file on this device. It needs %d MB more. Free some space and try again.",
	"artifacts.problem.name":         "Give the file a name.",
	"artifacts.problem.target":       "Choose a transaction or an account to attach the file to.",
	"artifacts.problem.missing":      "The file itself is not on this device. Open it on the device where it was added, or choose it again here.",
	"artifacts.problem.damaged":      "The contents of this file are damaged and cannot be opened. Choose the file again.",
	"artifacts.problem.notBroken":    "This file can be opened, so nothing was replaced.",
	"artifacts.problem.inUse":        "%s cannot be deleted, because %s still uses it. Take it off there first.",
	"artifacts.problem.inUseUnnamed": "%s cannot be deleted, because an import still uses it.",
	"artifacts.problem.inUseHidden":  "%s cannot be deleted, because something you cannot see uses it.",
	"artifacts.problem.unsure":       "Something saved on this device cannot be read, so CashFlux cannot tell which stored files are still needed. Settings names it under “Check the records”.",
	"artifacts.problem.strayDamaged": "This file is damaged and cannot be opened.",
	"artifacts.notice.differs":       "This is not the same file as before.",
	"artifacts.final.restore":        "The contents were gone before, so there is nothing to go back to.",
	"artifacts.add":                  "Add a file",
}
