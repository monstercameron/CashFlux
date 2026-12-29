// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
)

// wide is the package whose tests go through whole households. They run one after the other and, with the
// race detector, take longer than patience allows. So CI deals them out to this many processes at once.
const (
	wide  = "./" + kernelDir + "/apphost"
	hands = 3
)

// runTests runs the tests of the packages with these arguments. With a profile it returns the files that say
// what they covered; whoever calls it removes them.
func runTests(args, packages []string, profile string) (profiles, problems []string) {
	run := func(number int, more ...string) []string {
		all := slices.Clone(args)
		if profile != "" {
			all = append(all, "-coverprofile="+profiles[number])
		}
		if out, err := build(nil, append(all, more...)...); err != nil {
			return failure(out)
		}
		return nil
	}
	if profile != "" {
		for number := range hands + 1 {
			profiles = append(profiles, fmt.Sprintf("%s.%d", profile, number))
		}
	}
	if os.Getenv("CI") == "" || !slices.Contains(packages, wide) {
		return profiles[:min(1, len(profiles))], run(0, packages...)
	}
	if rest := slices.DeleteFunc(slices.Clone(packages), func(p string) bool { return p == wide }); len(rest) == 0 {
		profiles = profiles[:min(hands, len(profiles))]
	} else {
		problems = run(hands, rest...)
	}
	list, err := build(nil, "test", "-list", ".", wide)
	if err != nil {
		return profiles, append(problems, tail(list, 20)...)
	}
	found := make([][]string, hands)
	var all sync.WaitGroup
	for number := range hands {
		all.Go(func() {
			found[number] = run(number, "-run", "^("+strings.Join(dealt(list, number+1, hands), "|")+")$", wide)
		})
	}
	all.Wait()
	return profiles, append(problems, slices.Concat(found...)...)
}
