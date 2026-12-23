// SPDX-License-Identifier: MIT

package ai

import (
	"bytes"
	"net/url"
	"strings"
)

// NotKept returns a body for /chat/completions that tells OpenAI not to keep the request. Without the word
// a setting of the account decides there, and some accounts keep them. Other services may refuse a word they
// do not know, so they do not get it. Bodies for /responses always have it.
func NotKept(address string, body []byte) []byte {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() != "openai.com" && !strings.HasSuffix(u.Hostname(), ".openai.com") {
		return body
	}
	fields, ok := bytes.CutPrefix(body, []byte("{"))
	if !ok {
		return body
	}
	return append([]byte(`{"store":false,`), fields...)
}
