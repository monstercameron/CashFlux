// SPDX-License-Identifier: MIT

package webui

import (
	"fmt"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// languages are the texts in all languages but English. They are read once.
var languages = sync.OnceValue(func() map[string]language.Texts {
	out := map[string]language.Texts{}
	for _, tag := range language.Tags() {
		// What cannot be read stays English. A test reads every file.
		if texts, err := language.Read(tag); err == nil {
			out[tag] = texts
		}
	}
	return out
})

// saidDays writes the days in what the kernel says in the language of the app.
var saidDays = kernelcopy.Days(func(day time.Time) string { return design.DaySaid(day, design.DayFull) })

// translated says what the kernel says in the language of the app, or in English where that has no words for it.
func translated(english func(key string, args ...any) string) func(key string, args ...any) string {
	return func(key string, args ...any) string {
		words, ok := languages()[design.Language()].Kernel[key]
		if !ok {
			return english(key, args...)
		}
		if len(args) == 0 {
			return words
		}
		return fmt.Sprintf(words, args...)
	}
}
