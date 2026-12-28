// SPDX-License-Identifier: MIT

package kerneltext

// artifacts is what internal/kernel/artifacts says about files.
var artifacts = texts{
	"artifacts.problem.empty":        "This file is empty.",
	"artifacts.problem.tooLarge":     "This file is larger than %d MB.",
	"artifacts.problem.unnamed":      "This file has no name.",
	"artifacts.problem.type":         "Files that can run as a page, such as HTML and SVG, cannot be added.",
	"artifacts.problem.picture":      "This picture is damaged or cannot be read.",
	"artifacts.problem.noRoom":       "There is no room left on this device. Free some space and try again.",
	"artifacts.problem.noRoomFor":    "There is no room for this file on this device. It needs %d MB more. Free some space and try again.",
	"artifacts.problem.name":         "Give the file a name.",
	"artifacts.problem.target":       "A file can be attached to a transaction or an account.",
	"artifacts.problem.missing":      "The file itself is not on this device. Open it on the device where it was added, or choose it again here.",
	"artifacts.problem.damaged":      "The contents of this file are damaged and cannot be opened. Choose the file again.",
	"artifacts.problem.notBroken":    "This file can be opened, so nothing was replaced.",
	"artifacts.problem.inUse":        "%s cannot be deleted, because %s still uses it. Take it off there first.",
	"artifacts.problem.inUseUnnamed": "%s cannot be deleted, because an import still uses it.",
	"artifacts.problem.inUseHidden":  "%s cannot be deleted, because something you cannot see uses it.",
	"artifacts.problem.unsure":       "Something saved on this device cannot be read, so CashFlux cannot tell which stored files are still needed.",
	"artifacts.problem.strayDamaged": "This file is damaged and cannot be opened.",
	"artifacts.notice.differs":       "This is not the same file as before.",
	"artifacts.final.restore":        "The contents were gone before, so there is nothing to go back to.",
	"artifacts.add":                  "Add a file",
}
