//go:build js && wasm

package app

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall/js"
	"time"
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
