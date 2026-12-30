// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"strings"
	"testing"
)

// TestMeasuredAppGivesTurnsLikeTheRealOne reads both programs, because neither can run here. What is
// measured has to leave the browser its turns the same way as what people use, or the pauses in the table
// of page speed are not theirs.
func TestMeasuredAppGivesTurnsLikeTheRealOne(t *testing.T) {
	for _, path := range []string{"main.go", "../../../cmd/cashflux-web/main.go"} {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		program := strings.Join(strings.Fields(string(source)), " ")
		if !strings.Contains(program, "GiveTurn: scheduler.Yield,") {
			t.Errorf("%s does not hand long work over with scheduler.Yield", path)
		}
		if !strings.Contains(program, "func main() { heaproom.Give()") {
			t.Errorf("%s does not give the memory its room first", path)
		}
	}
}
