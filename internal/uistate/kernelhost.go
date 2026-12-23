// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminclient"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/serverlink"
)

var (
	kernelHost   *apphost.Host
	kernelHostOf uint64
	keptFiles    kernel.Files
)

// KeepFiles keeps the contents of files in the browser's storage, encrypted. Until it is called, and
// when the browser has no such storage, no file can be added or opened.
func KeepFiles() {
	disk, err := artifactstore.OpenBrowserDisk()
	if err != nil {
		slog.Warn("files cannot be kept on this device", "err", err)
		return
	}
	keptFiles, kernelHost = artifactstore.NewFiles(disk, browserstore.LocalArtifactCipher{}, time.Now, nil), nil
}

// onDisk returns once everything app holds is in the browser's storage. It waits for the browser, so it
// must not run inside an event callback.
func onDisk(app *appstate.App) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		done := make(chan error, 1)
		app.RequestDurable(func(result appstate.DurableResult) { done <- result.Err })
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// ServerCredential returns the address of the server the app is connected to and the credential of the
// present sign-in there, both empty while the connection is turned off. internal/app replaces it at
// the start, because only that package knows which server a session's credential belongs to. Until
// then only the credential from the settings is sent, which the person gave for this address.
var ServerCredential = func() (address, token string) {
	pr := LoadPrefs().Normalize()
	if pr.BackendDisabled {
		return "", ""
	}
	return pr.ServerURL, pr.ServerToken
}

// Kernel returns the kernel on the open dataset, or an error before the dataset is ready. Its
// commits are saved and redraw the screens by themselves.
func Kernel() (*apphost.Host, error) {
	app := appstate.Default
	if app == nil {
		return nil, errors.New("uistate: the dataset is not open yet")
	}
	if kernelHost != nil && kernelHostOf == app.InstanceID() {
		return kernelHost, nil
	}
	host, err := apphost.New(app, apphost.Options{
		Device:     memberDevice{},
		FileReader: fileReader{app},
		Files:      keptFiles,
		Save:       onDisk(app),
		Server:     adminclient.New(serverlink.NoRedirectClient(0), func() (string, string) { return ServerCredential() }),
		Asker:      &asker{app: app},
		// Only the currencies and the calendar are used here: the old screens do the rest themselves, and
		// the assistant reaches the AI service through Asker.
		Settings:  device.New(app, device.Options{}),
		Observers: []kernel.Observer{redraw{}},
	})
	if err != nil {
		return nil, err
	}
	kernelHost, kernelHostOf = host, app.InstanceID()
	return host, nil
}

type redraw struct{}

func (redraw) Committed(_ context.Context, receipt kernel.Receipt) {
	followPrefs()
	RequestPersist()
	BumpDataRevision()
	// What a reaction decided for the person, for example that a task closed by itself. A page
	// that says something about the same command afterwards takes the notice's place.
	if text := KernelNotices(receipt.Notices); text != "" {
		PostNotice(text, false)
	}
}

// KernelNotices returns the wording for a receipt's notices. Notice codes are copy keys.
func KernelNotices(notices []kernel.Notice) string {
	return kernelcopy.Notices(notices, T)
}

// PostKernelUndo shows a toast whose Undo button takes a kernel command back.
func PostKernelUndo(text string, receipt kernel.Receipt) {
	PostUndoableAction(text, func() {
		host, err := Kernel()
		if err == nil {
			_, err = host.Kernel.Undo(context.Background(), receipt)
		}
		if err != nil {
			PostNotice(KernelProblem(err), true)
		}
	})
}

// KernelProblem returns the wording for an error from the kernel. Problem codes are copy keys.
func KernelProblem(err error) string { return kernelcopy.Problem(err, T) }
