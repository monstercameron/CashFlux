// SPDX-License-Identifier: MIT

package importdraft

import (
	"encoding/base64"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importmap"
	"github.com/monstercameron/CashFlux/internal/money"
)

// AIFailureKind classifies a Smart+ extraction failure without exposing raw
// provider text to the user.
type AIFailureKind string

const (
	AIFailureUnknown   AIFailureKind = "unknown"
	AIFailureConfig    AIFailureKind = "config"
	AIFailureTransient AIFailureKind = "transient"
	AIFailureFormat    AIFailureKind = "format"
)

// ClassifyAIError separates provider configuration/auth errors, transient
// network/rate-limit/server errors, and unsupported-format errors.
func ClassifyAIError(message string) AIFailureKind {
	lower := strings.ToLower(strings.TrimSpace(message))
	if lower == "" {
		return AIFailureUnknown
	}
	for _, token := range []string{"401", "403", "unauthorized", "invalid api key", "incorrect api key", "authentication", "not configured", "missing key", "forbidden"} {
		if strings.Contains(lower, token) {
			return AIFailureConfig
		}
	}
	for _, token := range []string{"429", "rate limit", "too many requests", "timeout", "timed out", "network", "failed to fetch", "500", "502", "503", "504", "temporarily", "unavailable", "connection"} {
		if strings.Contains(lower, token) {
			return AIFailureTransient
		}
	}
	for _, token := range []string{"400", "415", "422", "unsupported", "invalid format", "invalid_request_error", "context_length", "too large", "unreadable"} {
		if strings.Contains(lower, token) {
			return AIFailureFormat
		}
	}
	return AIFailureUnknown
}

// FriendlyError classifies an AI extraction failure into plain-English copy
// without echoing raw provider errors or imported text. Why nothing was sent is shown as it is, because
// it is our own wording and says what to do.
func FriendlyError(message string, translate Translate) string {
	if strings.TrimSpace(message) == "" {
		return ""
	}
	if ai.Refused(message) {
		return message
	}
	switch ClassifyAIError(message) {
	case AIFailureConfig:
		return translate("imb.aiConfigError")
	case AIFailureTransient:
		return translate("imb.aiTransientError")
	case AIFailureFormat:
		return translate("imb.aiFormatError")
	default:
		return translate("imb.aiFailed")
	}
}

// ImportedTransactionIDs selects durable imported identities in outcome order.
// The projection keeps the persistence result type outside the pure draft model.
func ImportedTransactionIDs[T any](outcomes []T, project func(T) (status, id string)) []string {
	var ids []string
	for _, outcome := range outcomes {
		status, id := project(outcome)
		if status == "imported" {
			ids = append(ids, id)
		}
	}
	return ids
}

// ParsedMessage describes mapped rows and their capped failure/ambiguity details.
func ParsedMessage(count int, failures []importmap.RowError, warnings []importmap.RowWarning, translate Translate) string {
	text := translate("documents.stmtParsed", translate(CountKey(count, "row"), count))
	if len(failures) > 0 {
		text += " " + CSVSkipDetail(MapErrors(failures, translate), translate)
	}
	if len(warnings) > 0 {
		text += " " + MapWarningSummary(warnings, translate)
	}
	return text
}

// ReceiptTotal initializes only an empty total when receipt mode is enabled.
func ReceiptTotal(rows []extract.Row, current string, decimals int, enabled bool) string {
	if enabled && strings.TrimSpace(current) == "" {
		if sum, err := Receipt(rows, "", "").LinesTotalMinor(decimals); err == nil {
			return money.FormatMinor(sum, decimals)
		}
	}
	return current
}

// PDFDataURL retains the selected MIME type and losslessly encodes source bytes.
func PDFDataURL(mime string, data []byte) string {
	if mime == "" {
		mime = "application/pdf"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}
