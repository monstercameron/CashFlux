// SPDX-License-Identifier: MIT

// Command kernelgate runs the quality gates of docs/adr/0001-kernel.md. Run it from the module
// root before every commit that touches internal/kernel, internal/webui, internal/money,
// internal/currency or formal:
//
//	go run ./tools/kernelgate          every gate, including TLA+ and Lean
//	go run ./tools/kernelgate -quick   everything but TLA+ and Lean (what CI runs on commits, trains and main)
//	go run ./tools/kernelgate -proofs  only TLA+ and Lean (what proofs.yml runs on main, nightly, and on demand)
//	go run ./tools/kernelgate -update  rewrite the API listings, the test numbers and the screens budget
//	go run ./tools/kernelgate -listing rewrite only the API listings and the screens budget, and check nothing;
//	                                   with -area the budget stays as it is
//	go run ./tools/kernelgate -area accounts,rules
//	                                   the core and these areas only, while others are at work
//	go run ./tools/kernelgate -web     what a change to the interface alone can break
//	go run ./tools/kernelgate -web -part 2/4
//	                                   one of four parts of it, as CI does at the same time
//	go run ./tools/kernelgate -quick -logic
//	                                   what is left when -web runs elsewhere
//	go run ./tools/kernelgate -quick -logic -part 2/4
//	                                   one of four parts of the tests of whole households. With CI set, -logic
//	                                   alone leaves the race detector out for them
//	go run ./tools/kernelgate -since main
//	                                   tests only of the packages that differ from main, as CI does
//	                                   for a single commit, before all of them run on the train
//
// The TLA+ gate needs Java and tla2tools.jar, the Lean gate needs lake. They are looked for in
// ~/tools/tla and ~/tools/lean, then on PATH; TLA_HOME and LEAN_HOME override the folders.
package main

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

type gate struct {
	name   string
	formal bool
	run    func(update bool) (summary string, problems []string)
}

func main() {
	quick := flag.Bool("quick", false, "skip the TLA+ and Lean gates")
	proofs := flag.Bool("proofs", false, "run only the TLA+ and Lean gates")
	flag.BoolVar(&web, "web", false, "vet and test the interface only, and skip the TLA+ and Lean gates")
	flag.BoolVar(&logic, "logic", false, "vet and test everything but the interface, whose tests CI runs beside it")
	flag.StringVar(&part, "part", "", "with -web or -logic, run only one part of the tests, such as 2/4")
	update := flag.Bool("update", false, "rewrite the API listings, the test numbers and the screens budget")
	listing := flag.Bool("listing", false, "only rewrite the API listings and the screens budget, and check nothing")
	flag.Func("area", "check only the core and these areas, separated by commas", func(value string) error {
		only = strings.Split(value, ",")
		return nil
	})
	flag.StringVar(&since, "since", "", "test only the packages that differ from this commit")
	flag.Parse()

	gates := []gate{
		{name: "format", run: checkFormat},
		{name: "imports", run: checkImports},
		{name: "test circles", run: checkCircles},
		{name: "source rules", run: checkSource},
		{name: "API listing", run: checkAPI},
		{name: "screens budget", run: checkScreens},
		{name: "vet", run: checkVet},
		{name: "TLA+", formal: true, run: checkTLA},
		{name: "Lean", formal: true, run: checkLean},
		{name: "tests and coverage", run: checkTests},
	}
	if *listing {
		*update = true
		gates = slices.DeleteFunc(gates, func(g gate) bool { return g.name != "API listing" && g.name != "screens budget" })
	} else if *proofs {
		gates = slices.DeleteFunc(gates, func(g gate) bool { return !g.formal })
	}
	failed := 0
	for _, g := range gates {
		if g.formal && !*proofs && (*quick || web) {
			fmt.Printf("SKIP  %-20s runs on main, nightly, and on demand (proofs.yml)\n", g.name)
			continue
		}
		start := time.Now()
		summary, problems := g.run(*update)
		took := time.Since(start).Round(100 * time.Millisecond)
		if len(problems) == 0 {
			fmt.Printf("ok    %-20s %s (%s)\n", g.name, summary, took)
			continue
		}
		failed++
		fmt.Printf("FAIL  %-20s (%s)\n        %s\n", g.name, took, strings.Join(problems, "\n        "))
	}
	if failed > 0 {
		fmt.Printf("%d gates failed\n", failed)
		os.Exit(1)
	}
}
