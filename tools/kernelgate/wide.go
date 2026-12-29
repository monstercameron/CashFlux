// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"slices"
	"sync"
)

// wide is the package whose tests go through whole households, one after the other. With the race detector
// they take longer than all others together, so CI deals them out to machines of their own.
const wide = "./" + kernelDir + "/apphost"

// runTests runs the tests of the packages with these arguments. With a profile it returns the files that say
// what they covered; whoever calls it removes them.
//
// Where CI runs the logic in parts beside it, the tests of whole households count here for the coverage only
// and run without the race detector, which the parts have.
func runTests(args, packages []string, profile string) (profiles, problems []string) {
	runs := [][]string{append(slices.Clone(args), packages...)}
	if logic && os.Getenv("CI") != "" && slices.Contains(packages, wide) {
		rest := slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return p == wide })
		unwatched := slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return arg == "-race" })
		runs = [][]string{append(slices.Clone(args), rest...), append(unwatched, wide)}
	}
	found := make([][]string, len(runs))
	var all sync.WaitGroup
	for i, run := range runs {
		if profile != "" {
			profiles = append(profiles, profile+string(rune('a'+i)))
			run = slices.Insert(run, 1, "-coverprofile="+profiles[i])
		}
		all.Go(func() {
			if out, err := build(nil, run...); err != nil {
				found[i] = failure(out)
			}
		})
	}
	all.Wait()
	return profiles, slices.Concat(found...)
}
