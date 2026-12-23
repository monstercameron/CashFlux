//go:build js && wasm

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

var (
	reproClickActive atomic.Bool
	reproClickStart  atomic.Int64
	reproClickTag    atomic.Value
)

func init() {
	reproClickTag.Store("")
	js.Global().Set("__cfDumpStacks", js.FuncOf(func(js.Value, []js.Value) any {
		return reproAllStacks()
	}))
	js.Global().Set("__cfHouseholdSummary", js.FuncOf(func(js.Value, []js.Value) any {
		a := appstate.Default
		if a == nil {
			return "{}"
		}
		raw, err := localDatasetExport(a)
		hash := ""
		if err == nil {
			sum := sha256.Sum256(raw)
			hash = hex.EncodeToString(sum[:8])
		}
		out := map[string]any{
			"accounts":     len(a.Accounts()),
			"transactions": len(a.Transactions()),
			"budgets":      len(a.Budgets()),
			"goals":        len(a.Goals()),
			"categories":   len(a.Categories()),
			"rules":        len(a.Rules()),
			"artifacts":    len(a.Artifacts()),
			"datasetHash":  hash,
			"datasetBytes": len(raw),
			"serverURL":    uistate.LoadPrefs().Normalize().ServerURL,
			"sampleActive": uistate.SampleActive(),
		}
		b, _ := json.Marshal(out)
		return string(b)
	}))
	go func() {
		dumpedFor := int64(0)
		for {
			time.Sleep(500 * time.Millisecond)
			if !reproClickActive.Load() {
				continue
			}
			started := reproClickStart.Load()
			if started == 0 || started == dumpedFor {
				continue
			}
			elapsed := time.Since(time.Unix(0, started))
			if elapsed >= 4*time.Second {
				dumpedFor = started
				tag, _ := reproClickTag.Load().(string)
				reproDiagLog(fmt.Sprintf("WATCHDOG: %s in-flight for %s\n=== ALL GOROUTINES ===\n%s", tag, elapsed.Round(time.Millisecond), reproAllStacks()))
			}
		}
	}()
}

func reproAllStacks() string {
	buf := make([]byte, 512*1024)
	n := runtime.Stack(buf, true)
	return string(buf[:n])
}

func reproDiagLog(msg string) {
	if c := js.Global().Get("console"); c.Truthy() {
		c.Call("log", "[REPRO-DIAG] "+msg)
	}
}

func reproEnterClick(tag string) {
	reproClickTag.Store(tag)
	reproClickStart.Store(time.Now().UnixNano())
	reproClickActive.Store(true)
	reproDiagLog("ENTER " + tag)
}

func reproLeaveClick(tag string) {
	reproClickActive.Store(false)
	reproDiagLog("LEAVE " + tag)
}
