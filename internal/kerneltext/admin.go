// SPDX-License-Identifier: MIT

package kerneltext

// admin is why internal/kernel/admin could not read or change the server.
var admin = texts{
	// Why the kernel has no answer
	"admin.problem.unreachable": "The server does not answer. Check that it is running and that you are online.",
	"admin.problem.failed":      "The server answered with an error (%v). Try again in a moment.",
	"admin.problem.unreadable":  "The server's answer could not be read. Try again, and check that the server and CashFlux are up to date.",
}
