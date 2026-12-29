// SPDX-License-Identifier: MIT

//go:build js && wasm

package artifactstore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func webLocks() (js.Value, error) {
	navigator := js.Global().Get("navigator")
	if !navigator.Truthy() || !navigator.Get("locks").Truthy() {
		return js.Undefined(), errors.New("artifactstore: the browser has no locks")
	}
	return navigator.Get("locks"), nil
}

// holding asks for a lock and runs work while it has it. Work gets false when ifAvailable is set and
// somebody else has the lock.
func holding(name, mode string, ifAvailable bool, work func(got bool)) error {
	return holdingContext(context.Background(), name, mode, ifAvailable, work)
}

// holdingContext is holding bounded by ctx while waiting to acquire the lock. Once the lock is
// granted, work runs to completion; a grant that arrives after ctx ended is released at once.
func holdingContext(ctx context.Context, name, mode string, ifAvailable bool, work func(got bool)) (err error) {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	locks, err := webLocks()
	if err != nil {
		return err
	}
	options := js.Global().Get("Object").New()
	options.Set("mode", mode)
	options.Set("ifAvailable", ifAvailable)
	var stop js.Value
	if !ifAvailable && ctx != nil && ctx.Done() != nil {
		if abortCtor := js.Global().Get("AbortController"); abortCtor.Truthy() {
			stop = abortCtor.New()
			options.Set("signal", stop.Get("signal"))
		}
	}
	acquiredCh, settled := make(chan struct{}), make(chan error, 1)
	var acqOnce, setOnce sync.Once
	var stateMu sync.Mutex
	var acquired, abandoned bool
	var held js.Func
	granted := js.FuncOf(func(_ js.Value, args []js.Value) any {
		stateMu.Lock()
		if abandoned {
			stateMu.Unlock()
			return js.Undefined()
		}
		acquired = true
		stateMu.Unlock()
		got := len(args) > 0 && args[0].Truthy()
		held = js.FuncOf(func(_ js.Value, args []js.Value) any {
			release := args[0]
			acqOnce.Do(func() { close(acquiredCh) })
			go func() {
				defer release.Invoke()
				work(got)
			}()
			return nil
		})
		return js.Global().Get("Promise").New(held)
	})
	done := js.FuncOf(func(js.Value, []js.Value) any { setOnce.Do(func() { settled <- nil }); return nil })
	failed := js.FuncOf(func(_ js.Value, args []js.Value) any {
		setOnce.Do(func() { settled <- errors.New(reason(args...)) })
		return nil
	})
	releaseFuncs := func() {
		granted.Release()
		done.Release()
		failed.Release()
		if held.Truthy() {
			held.Release()
		}
	}
	defer func() {
		if cause := recover(); cause != nil {
			releaseFuncs()
			err = fmt.Errorf("artifactstore: %v", cause)
		}
	}()
	locks.Call("request", name, options, granted).Call("then", done, failed)
	select {
	case <-acquiredCh:
		err = <-settled
		releaseFuncs()
		return err
	case err = <-settled:
		releaseFuncs()
		return err
	case <-ctx.Done():
		stateMu.Lock()
		if acquired {
			stateMu.Unlock()
			err = <-settled
			releaseFuncs()
			return err
		}
		abandoned = true
		stateMu.Unlock()
		if stop.Truthy() {
			func() { defer func() { _ = recover() }(); stop.Call("abort") }()
		}
		go func() { <-settled; releaseFuncs() }()
		return ctx.Err()
	}
}

// attend counts this window among those that are open, until it closes.
func attend() error {
	if _, err := webLocks(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), attendWaitLimit)
	defer cancel()
	var mu sync.Mutex
	var counted, abandoned bool
	gotOpen := make(chan struct{})
	openDone := make(chan error, 1)
	var failed error
	err := holdingContext(ctx, gateLock, "shared", false, func(bool) {
		openCtx, cancelOpen := context.WithCancel(ctx)
		defer cancelOpen()
		go func() {
			openDone <- holdingContext(openCtx, openLock, "shared", false, func(bool) {
				mu.Lock()
				if abandoned {
					mu.Unlock()
					return
				}
				counted = true
				close(gotOpen)
				mu.Unlock()
				select {} // the browser takes the lock back when the window closes
			})
		}()
		select {
		case <-gotOpen:
		case openErr := <-openDone:
			failed = openErr
		case <-ctx.Done():
			mu.Lock()
			if !counted {
				abandoned = true
				failed = ctx.Err()
			}
			mu.Unlock()
		}
	})
	if err != nil {
		return errors.Join(err, failed)
	}
	mu.Lock()
	ok := counted
	mu.Unlock()
	if !ok {
		if failed != nil {
			return failed
		}
		return context.DeadlineExceeded
	}
	return nil
}

// Alone implements Disk.
func (d *BrowserDisk) Alone(work func() error) error {
	if !d.attended {
		return kernel.ErrOpenElsewhere // it cannot be known
	}
	var failed error
	err := holding(gateLock, "exclusive", true, func(got bool) {
		if !got {
			failed = kernel.ErrOpenElsewhere
			return
		}
		windows, err := openWindows()
		switch {
		case err != nil:
			failed = err
		case windows != 1:
			failed = kernel.ErrOpenElsewhere
		default:
			failed = work()
		}
	})
	return errors.Join(err, failed)
}

func openWindows() (int, error) {
	locks, err := webLocks()
	if err != nil {
		return 0, err
	}
	state, err := await(locks.Call("query"))
	if err != nil {
		return 0, err
	}
	windows, held := 0, state.Get("held")
	for i := range held.Length() {
		if held.Index(i).Get("name").String() == openLock {
			windows++
		}
	}
	return windows, nil
}
