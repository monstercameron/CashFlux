// SPDX-License-Identifier: MIT

// Package ai holds the OpenAI client used for CashFlux's Phase 2 intelligence
// features. The request/response shapes and their JSON codec live here as pure
// Go (unit-tested via round-trips, no network); the browser fetch transport that
// actually sends a request with the user's key lives in a thin js/wasm layer.
//
// Calls are made client-side with the user's own key (from Settings); no data
// leaves the device except to OpenAI on an explicit action.
package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Role constants for chat messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message is one chat message. ToolCalls is set on an assistant turn that asks to
// run tools; ToolCallID and Name are set on a role:"tool" message returning a tool's
// result (see ToolResultMessage).
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
	// ReasoningRaw carries the Responses API "reasoning" output items verbatim, so an
	// assistant tool-call turn can echo them in the next request's input (the Responses
	// API requires the reasoning items alongside their function_call for reasoning
	// models). It never serializes on the chat-completions path (json:"-") and is unused
	// there; it only rides along in-memory during a Responses tool loop.
	ReasoningRaw []json.RawMessage `json:"-"`
}

// ChatRequest is an OpenAI chat-completions request body.
type ChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
}

// APIError is the error object OpenAI returns on failure.
type APIError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    string `json:"code"`
}

// Usage is the token accounting OpenAI returns.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatResponse is an OpenAI chat-completions response body. FinishReason says why
// the model stopped ("stop", "length", "content_filter", "tool_calls") — without it
// an empty reply cannot be explained, only observed.
type ChatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage     `json:"usage"`
	Error *APIError `json:"error,omitempty"`
}

// BuildRequest marshals a chat request body to JSON.
func BuildRequest(model string, messages []Message, temperature float64) ([]byte, error) {
	return json.Marshal(ChatRequest{Model: model, Messages: messages, Temperature: temperature})
}

// ChatOptions are the optional knobs on a chat-completions request. Zero values
// omit their field, so the zero ChatOptions builds the same body as BuildRequest.
type ChatOptions struct {
	// Temperature is dropped for reasoning models, which only accept the default.
	Temperature float64
	// MaxCompletionTokens caps the whole completion allowance — reasoning included.
	// Without it a reasoning model can spend the entire allowance thinking and
	// return empty content, which is indistinguishable from a broken feature.
	MaxCompletionTokens int
	// ReasoningEffort is "low"/"medium"/"high" and applies to reasoning models only.
	ReasoningEffort string
	// Within is how long the service has for the answer, for a request that is sent once and never again:
	// what took too long may have cost already. Without it there is a second attempt, and 45 seconds for
	// each. It is not sent.
	Within time.Duration
}

// chatRequestWithOptions is a chat-completions body carrying the optional knobs.
type chatRequestWithOptions struct {
	Model               string    `json:"model"`
	Messages            []Message `json:"messages"`
	Temperature         float64   `json:"temperature,omitempty"`
	MaxCompletionTokens int       `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string    `json:"reasoning_effort,omitempty"`
}

// BuildRequestWithOptions marshals a chat-completions body, applying each option
// only where the model accepts it: every model gets the output budget, reasoning
// models additionally get a thinking level and no temperature, and every other
// model gets the temperature and no reasoning field. Callers pass what they want
// and the model's own rules decide what is actually sent.
func BuildRequestWithOptions(model string, messages []Message, opts ChatOptions) ([]byte, error) {
	req := chatRequestWithOptions{Model: model, Messages: messages, MaxCompletionTokens: opts.MaxCompletionTokens}
	if ReasoningModel(model) {
		req.ReasoningEffort = strings.TrimSpace(opts.ReasoningEffort)
		return json.Marshal(req)
	}
	req.Temperature = opts.Temperature
	return json.Marshal(req)
}

// ReasoningModel reports whether a model id names a reasoning model — the gpt-5.x
// family and the o-series. These think before they answer, which is why they need
// an output budget large enough to cover the thinking AND the answer, and why they
// reject a custom temperature.
func ReasoningModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "gpt-5") || strings.HasPrefix(m, "gpt-6") ||
		strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") ||
		strings.HasPrefix(m, "o4") || strings.HasPrefix(m, "o5")
}

// Finish-reason values OpenAI returns, named so the empty-reply explanations below
// can be matched against them rather than against loose string literals.
const (
	FinishStop          = "stop"
	FinishLength        = "length"
	FinishContentFilter = "content_filter"
	FinishToolCalls     = "tool_calls"
)

// EmptyReplyMessage turns a billed-but-empty completion into a plain-English
// sentence the user can act on. An empty reply always has a cause — the model ran
// out of room mid-thought, a filter blocked it, or it genuinely produced nothing —
// and naming that cause is the difference between "this feature is broken" and
// "ask me again with a lower thinking level".
func EmptyReplyMessage(finishReason string) string {
	switch strings.TrimSpace(strings.ToLower(finishReason)) {
	case FinishLength:
		return "The model used its whole response budget thinking and had no room left to answer. Try a lower thinking level, or ask a shorter question."
	case FinishContentFilter:
		return "The model's safety filter stopped this reply. Try rewording the question."
	default:
		return "The model finished without writing an answer. Ask again — this usually clears on a retry."
	}
}

// FinancialContext is the minimal, aggregate snapshot sent to the model for
// insights. By construction it holds only pre-formatted totals and an account
// count — never account names/numbers, payees, or any per-transaction detail —
// so an insights prompt can't leak identifying data. Callers format the money at
// the edge and hand over only these aggregates.
type FinancialContext struct {
	NetWorth string
	Income   string
	Spending string
	Accounts int
}

// Line renders the context as one plain-English sentence for a prompt.
func (c FinancialContext) Line() string {
	return fmt.Sprintf("Net worth %s, this month's income %s, spending %s, across %d active accounts.",
		c.NetWorth, c.Income, c.Spending, c.Accounts)
}

// JSONSchema names a JSON Schema for an OpenAI structured-output request. Strict
// constrains the model to match the schema exactly.
type JSONSchema struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Strict bool            `json:"strict,omitempty"`
}

// ResponseFormat is the OpenAI response_format that requests schema-constrained
// JSON output ("structured outputs").
type ResponseFormat struct {
	Type       string     `json:"type"` // "json_schema"
	JSONSchema JSONSchema `json:"json_schema"`
}

// structuredRequest is a chat request that constrains the reply to a JSON schema.
type structuredRequest struct {
	Model               string         `json:"model"`
	Messages            []Message      `json:"messages"`
	Temperature         float64        `json:"temperature,omitempty"`
	MaxCompletionTokens int            `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string         `json:"reasoning_effort,omitempty"`
	ResponseFormat      ResponseFormat `json:"response_format"`
}

// BuildStructuredRequest marshals a chat request that asks the model to return
// JSON conforming to the given JSON Schema (OpenAI "structured outputs"), so the
// reply can be decoded straight into a Go struct instead of being coaxed out of
// prose. schemaName is a short identifier OpenAI echoes back; schema is the raw
// JSON Schema. The reply's content is a JSON string — read it with ParseResponse,
// then json.Unmarshal into your target type.
func BuildStructuredRequest(model string, messages []Message, temperature float64, schemaName string, schema json.RawMessage) ([]byte, error) {
	return BuildStructuredRequestWithOptions(model, messages, ChatOptions{Temperature: temperature}, schemaName, schema)
}

// BuildStructuredRequestWithOptions builds a strict-schema request using only
// sampling options supported by the selected model, with a bounded completion.
func BuildStructuredRequestWithOptions(model string, messages []Message, opts ChatOptions, schemaName string, schema json.RawMessage) ([]byte, error) {
	req := structuredRequest{
		Model:               model,
		Messages:            messages,
		MaxCompletionTokens: opts.MaxCompletionTokens,
		ResponseFormat: ResponseFormat{
			Type:       "json_schema",
			JSONSchema: JSONSchema{Name: schemaName, Schema: schema, Strict: true},
		},
	}
	if ReasoningModel(model) {
		req.ReasoningEffort = strings.TrimSpace(opts.ReasoningEffort)
	} else {
		req.Temperature = opts.Temperature
	}
	return json.Marshal(req)
}

// ParseResponse decodes a chat response and returns the assistant's first
// message content. It surfaces an API error (with its message) and reports an
// empty/garbled response as an error — including the case that reads as success
// on the wire but carries no text, which is explained by its finish reason rather
// than passed on as an empty string. Returning "" with a nil error would let a
// blank answer travel all the way to the screen looking like a working feature.
func ParseResponse(data []byte) (string, error) {
	var r ChatResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return "", fmt.Errorf("ai: could not read the response: %w", err)
	}
	if r.Error != nil {
		return "", fmt.Errorf("ai: %s", r.Error.Message)
	}
	if len(r.Choices) == 0 {
		return "", errors.New("ai: the response was empty")
	}
	content := r.Choices[0].Message.Content
	if strings.TrimSpace(content) == "" {
		return "", errors.New(EmptyReplyMessage(r.Choices[0].FinishReason))
	}
	return content, nil
}

// CutOff reports whether an answer broke off because it reached its longest length.
func CutOff(data []byte) bool {
	var r ChatResponse
	return json.Unmarshal(data, &r) == nil && len(r.Choices) > 0 && r.Choices[0].FinishReason == "length"
}

// ParseUsage decodes just the token usage from a response (zero Usage on error).
func ParseUsage(data []byte) Usage {
	var r ChatResponse
	_ = json.Unmarshal(data, &r)
	return r.Usage
}

// ModelPricing is a model's USD price per 1,000,000 input and output tokens.
type ModelPricing struct {
	Input  float64
	Output float64
}

// DefaultModelID is the default chat/reasoning model when the user has not
// picked one explicitly yet.
const DefaultModelID = "gpt-6.2-sol"

// DefaultModelIDs is the curated fallback list shown before a live /v1/models
// fetch succeeds (e.g. before an API key is added). Live fetches always replace
// this list with whatever the account's OpenAI endpoint returns.
var DefaultModelIDs = []string{
	"gpt-6.2-sol",
	"gpt-6.2-astra",
	"gpt-6.1-terra",
	"gpt-6-luna",
}

// modelPricing maps known models to standard per-1M-token USD pricing. It is a
// best-effort estimate: cached input, long-context, and processing-tier rates
// can differ. Dated model names use the longest matching prefix.
var modelPricing = map[string]ModelPricing{
	"gpt-6.2-astra": {Input: 8.00, Output: 40.00},
	"gpt-6.2-sol":   {Input: 2.00, Output: 10.00},
	"gpt-6.1-terra": {Input: 1.00, Output: 5.00},
	"gpt-6-luna":    {Input: 0.10, Output: 0.50},
	"gpt-5.5":       {Input: 5.00, Output: 30.00},
	"gpt-5.4-mini":  {Input: 0.75, Output: 4.50},
	"o4-mini":       {Input: 1.10, Output: 4.40},
}

// pricingFor returns the pricing for a model, matching exactly first, then by the
// longest known prefix (so "gpt-5.4-mini-2026-xx-xx" resolves to gpt-5.4-mini, not
// gpt-5.5). ok is false when no entry matches.
func pricingFor(model string) (ModelPricing, bool) {
	if p, ok := modelPricing[model]; ok {
		return p, true
	}
	best := ""
	for k := range modelPricing {
		if strings.HasPrefix(model, k) && len(k) > len(best) {
			best = k
		}
	}
	if best != "" {
		return modelPricing[best], true
	}
	return ModelPricing{}, false
}

// PriceOf returns what a model costs, with ok=false when that isn't known.
func PriceOf(model string) (price ModelPricing, ok bool) { return pricingFor(model) }

// EstimateCostUSD returns the approximate USD cost of a completion from its token
// usage and model, with ok=false when the model's pricing isn't known.
func EstimateCostUSD(model string, u Usage) (float64, bool) {
	p, ok := pricingFor(model)
	if !ok {
		return 0, false
	}
	return float64(u.PromptTokens)/1e6*p.Input + float64(u.CompletionTokens)/1e6*p.Output, true
}

// FormatCostUSD renders an estimated cost compactly and honestly: a true zero
// (no tokens) as "$0.00"; a sub-cent amount as three decimals ("$0.004") so a
// fraction of a cent stays visible; anything below a tenth of a cent — but still
// nonzero — as "<$0.001" rather than a misleading "$0.00"; and a cent or more
// with the usual two decimals. The rule guarantees a nonzero spend never reads as
// free.
func FormatCostUSD(cost float64) string {
	switch {
	case cost <= 0:
		return "$0.00"
	case cost < 0.001:
		return "<$0.001"
	case cost < 0.01:
		return fmt.Sprintf("$%.3f", cost)
	default:
		return fmt.Sprintf("$%.2f", cost)
	}
}

// FormatTokens renders a token count with comma thousands separators
// ("8166" → "8,166"), so the long counts in the per-message usage line stay
// readable. A negative count (never expected) prints plainly.
func FormatTokens(n int) string {
	if n < 0 {
		return fmt.Sprintf("%d", n)
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// MaxRetries is how many times a transient OpenAI failure is retried before
// giving up (so up to MaxRetries+1 total attempts).
const MaxRetries = 1

// IsRetryable reports whether a failure is worth retrying: rate limiting (429),
// server errors (5xx), or a network-level failure (status 0). Client errors like
// 400/401/404 are not retried — they won't succeed on a repeat.
func IsRetryable(status int) bool {
	return status == 0 || status == 429 || status >= 500
}

// RetryDelayMS returns the backoff delay in milliseconds before retry attempt n
// (0-indexed) and whether another attempt should be made at all. Delays grow
// exponentially from 500ms (500, 1000, 2000) up to MaxRetries.
func RetryDelayMS(attempt int) (ms int, retry bool) {
	if attempt < 0 || attempt >= MaxRetries {
		return 0, false
	}
	return 500 << attempt, true
}

// IsAuthError reports whether a friendly or raw AI error indicates that the
// configured key or credentials were rejected by the provider.
func IsAuthError(msg string) bool {
	low := strings.ToLower(strings.TrimSpace(msg))
	if low == "" {
		return false
	}
	for _, token := range []string{"didn't accept your api key", "invalid api key", "incorrect api key", "invalid_api_key", "unauthorized", "http 401", "authentication failed"} {
		if strings.Contains(low, token) {
			return true
		}
	}
	return false
}

// ErrorMessage turns a failed response of the service at an address (its status code and body) into a
// concise, plain-English message that says what the person can do. It recognizes a rejected key, a rate
// limit, a spent quota, a missing model and server trouble. Otherwise it gives the service's own message,
// or a line that names the status code.
func ErrorMessage(address string, status int, body []byte) string {
	service := ServiceName(address)
	detail := apiErrorMessage(body)
	low := strings.ToLower(detail)
	if status != 401 && mentionsNonChatModelError(low) {
		return "This model can't be used for chat. Choose a chat-capable model in Settings."
	}
	switch {
	case status == 401:
		return service + " didn't accept your API key. Check it in Settings."
	case status == 403:
		return service + " refused this request — your key may not have access to this model. Check your plan or pick another model in Settings."
	case status == 429:
		if strings.Contains(low, "quota") || strings.Contains(low, "billing") || strings.Contains(low, "insufficient") {
			return "Your account with " + service + " is out of quota. Check your billing, then try again."
		}
		return service + " is rate-limiting requests. Wait a few seconds and try again."
	case status == 404:
		return service + " couldn't find that model. Pick a different model in Settings."
	case status >= 500:
		return service + " is having server trouble. Try again in a moment."
	case status == 400 && detail != "":
		return service + " rejected the request: " + detail
	case detail != "":
		return detail
	default:
		return fmt.Sprintf("%s returned an unexpected error (HTTP %d).", service, status)
	}
}

func mentionsNonChatModelError(detail string) bool {
	if !strings.Contains(detail, "model") {
		return false
	}
	for _, hint := range []string{"not supported", "does not support", "not compatible", "can't be used", "cannot be used", "not available for", "does not exist"} {
		if strings.Contains(detail, hint) {
			return true
		}
	}
	return false
}

// apiErrorMessage extracts OpenAI's error.message from a response body, or "" when
// the body isn't a recognizable error object.
func apiErrorMessage(body []byte) string {
	var r ChatResponse
	if err := json.Unmarshal(body, &r); err == nil && r.Error != nil {
		return strings.TrimSpace(r.Error.Message)
	}
	return ""
}

// modelListResponse is the shape of OpenAI's GET /v1/models body: {"data":[{"id":...}]}.
type modelListResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// nonChatModelHints are id fragments used to label model types that may not work
// with chat (embeddings, audio, image, moderation, etc.).
var nonChatModelHints = []string{
	"embedding", "whisper", "tts", "audio", "realtime", "transcribe",
	"image", "dall-e", "moderation", "-search", "instruct", "codex",
	"davinci", "babbage", "computer-use",
}

// ParseModelIDs extracts every model id from an OpenAI /v1/models response body,
// de-duplicated. Returns an error if the body isn't the expected list shape.
func ParseModelIDs(data []byte) ([]string, error) {
	var r modelListResponse
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parse model list: %w", err)
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(r.Data))
	for _, m := range r.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// modelsRejectingEffort remembers non-gpt-5 models learned at runtime to reject
// reasoning_effort alongside function tools on /chat/completions. The whole gpt-5.x
// family is handled by prefix in EffortRejectedWithTools (no learning needed). Reset
// each page load (a fresh wasm instance).
var modelsRejectingEffort = map[string]bool{}

// EffortRejectedWithTools reports whether a model rejects reasoning_effort when
// function tools are advertised on /chat/completions. The entire gpt-5.x family does
// — it requires /v1/responses for that combination (confirmed for gpt-5.4-mini and
// gpt-5.6-luna) — so we skip it by prefix; other models are learned at runtime via a
// one-time failed request. Callers use this to skip the effort AND to hide the
// thinking-level control where it has no effect. o-series (o1/o3/o4) DO accept it.
func EffortRejectedWithTools(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(m, "gpt-5") {
		return true
	}
	return modelsRejectingEffort[m]
}

// noteEffortRejected records that a model rejects reasoning_effort with tools.
func noteEffortRejected(model string) { modelsRejectingEffort[strings.TrimSpace(model)] = true }

// mentionsEffortUnsupported reports whether an API error is the "reasoning_effort not
// supported with function tools" rejection (so we can retry without the effort).
func mentionsEffortUnsupported(msg string) bool {
	return strings.Contains(strings.ToLower(msg), "reasoning_effort")
}

// ChatModelIDs is retained for compatibility and now returns every model id from
// an OpenAI /v1/models response. Some listed models may not support chat; callers
// should show them and explain a request-time rejection instead of hiding them.
func ChatModelIDs(data []byte) ([]string, error) {
	all, err := ParseModelIDs(data)
	if err != nil {
		return nil, err
	}
	return SortModelIDs(all, ""), nil
}

// ModelGroup classifies a model for display without implying support guarantees.
type ModelGroup string

const (
	// ModelGroupChat includes ids commonly used for chat and text generation.
	ModelGroupChat ModelGroup = "Chat"
	// ModelGroupReasoning includes known reasoning model families.
	ModelGroupReasoning ModelGroup = "Reasoning"
	// ModelGroupOther includes model types that may not support chat.
	ModelGroupOther ModelGroup = "Other — may not work for chat"
)

// GroupModelID returns a display group for an id. This heuristic never filters
// models and is not used to decide whether a request may be sent.
func GroupModelID(id string) ModelGroup {
	model := strings.ToLower(strings.TrimSpace(id))
	for _, hint := range nonChatModelHints {
		if strings.Contains(model, hint) {
			return ModelGroupOther
		}
	}
	if strings.HasPrefix(model, "o1") || strings.HasPrefix(model, "o3") ||
		strings.HasPrefix(model, "o4") || strings.HasPrefix(model, "o5") ||
		strings.HasPrefix(model, "gpt-5") || strings.HasPrefix(model, "gpt-6") {
		return ModelGroupReasoning
	}
	if strings.HasPrefix(model, "gpt-") || strings.HasPrefix(model, "chatgpt") {
		return ModelGroupChat
	}
	return ModelGroupOther
}

// SortModelIDs orders all ids with selected first, then reasoning/chat models,
// then other model types, alphabetically within each group. It never drops ids.
func SortModelIDs(ids []string, selected string) []string {
	out := append([]string(nil), ids...)
	selected = strings.TrimSpace(selected)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a == selected) != (b == selected) {
			return a == selected
		}
		pa, pb := modelGroupPriority(GroupModelID(a)), modelGroupPriority(GroupModelID(b))
		if pa != pb {
			return pa < pb
		}
		return strings.ToLower(a) < strings.ToLower(b)
	})
	return out
}

func modelGroupPriority(group ModelGroup) int {
	switch group {
	case ModelGroupReasoning:
		return 0
	case ModelGroupChat:
		return 1
	default:
		return 2
	}
}
