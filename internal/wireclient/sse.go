// SPDX-License-Identifier: MIT

package wireclient

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

const maxSSELineBytes = 4 << 20

// ParseStatusErrorBody decodes a JSON StatusError response body or builds a
// fallback StatusError carrying status when the body is not a StatusError.
func ParseStatusErrorBody(status int, body []byte) *rpc.StatusError {
	var se rpc.StatusError
	if len(body) > 0 && json.Unmarshal(body, &se) == nil && (se.Code != "" || se.Message != "") {
		if se.Status == 0 {
			se.Status = status
		}
		return &se
	}
	return &rpc.StatusError{
		Status:  status,
		Code:    "request_failed",
		Message: http.StatusText(status),
	}
}

// ReadSSEStream parses Server-Sent Event frames from r until EOF or an end
// event, reporting whether an explicit end event was received.
func ReadSSEStream(r io.Reader, onData func([]byte), onErr func(error)) (ended bool, err error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), maxSSELineBytes)

	var eventName string
	var dataLines []string
	flush := func() bool {
		if len(dataLines) == 0 && eventName == "" {
			return false
		}
		payload := strings.Join(dataLines, "\n")
		ev := eventName
		eventName = ""
		dataLines = dataLines[:0]
		switch ev {
		case "", "data":
			if payload != "" && onData != nil {
				onData([]byte(payload))
			}
		case "error":
			if onErr != nil {
				onErr(ParseStatusErrorBody(http.StatusInternalServerError, []byte(payload)))
			}
		case "end":
			ended = true
			return true
		}
		return false
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if flush() {
				return true, nil
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			eventName = strings.TrimSpace(value)
		case "data":
			dataLines = append(dataLines, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return false, err
	}
	flush()
	return ended, nil
}
