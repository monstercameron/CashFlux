// SPDX-License-Identifier: MIT

// Package kernel is the core every CashFlux page and background job goes through to read and
// change the household's records. docs/adr/0001-kernel.md is its contract.
//
// Reads run inside Query, which gives a function one consistent view of the data. Writes run
// inside Kernel.Do, which takes a Command: a name, the access it needs and a plan. The plan reads
// through a Tx and stages records on it. The kernel then runs the registered reactions and
// invariants over the staged records and commits everything in one step, or nothing at all.
//
//	receipt, err := k.Do(ctx, kernel.Command{
//		Name:  "events.rename",
//		Needs: kernel.EditRecords,
//		Plan: func(tx *kernel.Tx) error {
//			event, err := kernel.Require(tx, kernel.Events, id)
//			if err != nil {
//				return err
//			}
//			event.Name = name
//			return kernel.Put(tx, kernel.Events, event)
//		},
//	})
//
// A plan may run more than once, so it must depend only on what it reads from the Tx and on its
// input. Anything outside the dataset (network, notifications, navigation) belongs after Do, or
// in an Observer.
//
// The commit rules are specified in formal/kernel/KernelCommit.tla and checked with TLC.
//
// Area packages below this one (internal/kernel/events, internal/kernel/accounts, …) hold the
// business logic of a part of the app and publish it as one interface named API.
package kernel
