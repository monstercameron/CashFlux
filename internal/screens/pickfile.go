// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"encoding/base64"
	"fmt"
	"strings"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/uistate"
)

// pickFile opens a native file picker for the given accept filter and calls onData
// with the chosen file's name, MIME type, and raw bytes (decoded from the reader's
// data URL). Cleans up its JS callbacks. A no-op if nothing is chosen.
func pickFile(accept string, onData func(name, mime string, data []byte)) {
	pickFileLimited(accept, 0, func(size, limit int) {
		uistate.PostNotice(uistate.T("impc.fileTooLarge", artifactFileKind("", ""), fileLimitLabel(limit)), true)
	}, onData)
}

func pickFileLimited(accept string, maxBytes int, onTooLarge func(size, limit int), onData func(name, mime string, data []byte)) {
	doc := js.Global().Get("document")
	input := doc.Call("createElement", "input")
	input.Set("type", "file")
	input.Set("accept", accept)

	var onChange, onLoad js.Func
	var fileName string
	var fileMime string
	onLoad = js.FuncOf(func(this js.Value, _ []js.Value) any {
		mime, data := decodeDataURL(this.Get("result").String())
		onData(fileName, mime, data)
		onLoad.Release()
		return nil
	})
	onChange = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		files := input.Get("files")
		if files.Length() > 0 {
			f := files.Index(0)
			fileName = f.Get("name").String()
			fileMime = f.Get("type").String()
			size := f.Get("size").Int()
			limit := maxBytes
			if limit <= 0 {
				limit = artifactFileLimit(fileName, fileMime)
			}
			if size > limit {
				if onTooLarge != nil {
					onTooLarge(size, limit)
				}
				onLoad.Release()
				onChange.Release()
				return nil
			}
			reader := js.Global().Get("FileReader").New()
			reader.Set("onload", onLoad)
			reader.Call("readAsDataURL", f)
		} else {
			onLoad.Release()
		}
		onChange.Release()
		return nil
	})
	input.Set("onchange", onChange)
	input.Call("click")
}

func artifactFileLimit(name, mime string) int {
	if strings.HasPrefix(mime, "image/") || strings.HasPrefix(strings.ToLower(name), ".") && strings.HasSuffix(strings.ToLower(name), ".png") {
		return 10 * 1024 * 1024
	}
	if strings.HasSuffix(strings.ToLower(name), ".csv") || mime == "text/csv" {
		return 25 * 1024 * 1024
	}
	// The hosted blob service defaults to 32 MiB per encrypted payload. Its
	// JSON envelope base64-encodes the ciphertext, expanding it by about 4/3.
	// Leave room for that expansion so an accepted PDF can sync by default.
	if strings.HasSuffix(strings.ToLower(name), ".pdf") || mime == "application/pdf" {
		return 23 * 1024 * 1024
	}
	return 45 * 1024 * 1024
}

func artifactFileKind(name, mime string) string {
	if strings.HasPrefix(mime, "image/") {
		return "image"
	}
	if strings.HasSuffix(strings.ToLower(name), ".csv") || mime == "text/csv" {
		return "CSV"
	}
	return "file"
}

func fileLimitLabel(limit int) string {
	return fmt.Sprintf("%d MB", limit/(1024*1024))
}

// decodeDataURL splits a `data:<mime>;base64,<payload>` URL into its MIME type and
// decoded bytes. Returns empty values if the URL isn't a base64 data URL.
func decodeDataURL(url string) (string, []byte) {
	if !strings.HasPrefix(url, "data:") {
		return "", nil
	}
	comma := strings.IndexByte(url, ',')
	if comma < 0 {
		return "", nil
	}
	meta := url[len("data:"):comma]
	mime := meta
	if i := strings.IndexByte(meta, ';'); i >= 0 {
		mime = meta[:i]
	}
	data, err := base64.StdEncoding.DecodeString(url[comma+1:])
	if err != nil {
		return mime, nil
	}
	return mime, data
}
