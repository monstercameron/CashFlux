// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package jev

import "net/http"

func quiet(*http.Request) {}
