// SPDX-License-Identifier: MIT

package rpcworker

import (
	"errors"
	"net/url"
)

// workerSchemes are the document schemes the services worker can start from:
// the web app over http(s), and the desktop shell's privileged app:// origin.
var workerSchemes = map[string]bool{"http": true, "https": true, "app": true}

func workerURLFromBase(raw string) (string, error) {
	base, err := url.Parse(raw)
	if err != nil || base == nil || !workerSchemes[base.Scheme] || base.Host == "" {
		return "", errors.New("rpc worker: document base URL is invalid")
	}
	return base.ResolveReference(&url.URL{Path: "services-worker.js"}).String(), nil
}
